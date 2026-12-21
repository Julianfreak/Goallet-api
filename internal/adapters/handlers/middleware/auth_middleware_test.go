package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"goallet-api/internal/core/ports"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

type authSessionRepositoryStub struct {
	active     bool
	err        error
	touchedID  string
	idleWindow time.Duration
}

func (s *authSessionRepositoryStub) Create(context.Context, string, time.Time) error {
	return nil
}

func (s *authSessionRepositoryStub) Touch(_ context.Context, id string, idleWindow time.Duration) (bool, error) {
	s.touchedID = id
	s.idleWindow = idleWindow
	return s.active, s.err
}

func (s *authSessionRepositoryStub) Revoke(context.Context, string) error {
	return nil
}

var _ ports.AuthSessionRepository = (*authSessionRepositoryStub)(nil)

func TestConfigureJWTSecret(t *testing.T) {
	original := append([]byte(nil), JwtSecret...)
	t.Cleanup(func() {
		JwtSecret = original
	})

	if err := ConfigureJWTSecret("short"); err == nil {
		t.Fatal("se esperaba error para un secreto corto")
	}

	const secret = "01234567890123456789012345678901"
	if err := ConfigureJWTSecret(secret); err != nil {
		t.Fatalf("ConfigureJWTSecret() error = %v", err)
	}
	if got := string(JwtSecret); got != secret {
		t.Fatalf("secreto configurado = %q, esperado %q", got, secret)
	}
}

func TestAuthMiddlewareRequiresActiveSession(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name       string
		repository *authSessionRepositoryStub
		wantStatus int
		wantNext   bool
	}{
		{
			name:       "active session",
			repository: &authSessionRepositoryStub{active: true},
			wantStatus: http.StatusNoContent,
			wantNext:   true,
		},
		{
			name:       "inactive session",
			repository: &authSessionRepositoryStub{active: false},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "session storage unavailable",
			repository: &authSessionRepositoryStub{err: errors.New("database unavailable")},
			wantStatus: http.StatusServiceUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nextCalled := false
			router := gin.New()
			router.GET("/protected", AuthMiddleware(tt.repository), func(c *gin.Context) {
				nextCalled = true
				c.Status(http.StatusNoContent)
			})

			token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
				"sub": "user-1",
				"jti": "session-1",
				"exp": time.Now().Add(time.Hour).Unix(),
			})
			tokenString, err := token.SignedString(JwtSecret)
			if err != nil {
				t.Fatalf("no se pudo firmar el token de prueba: %v", err)
			}

			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			request.Header.Set("Authorization", "Bearer "+tokenString)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Fatalf("estado HTTP = %d, esperado %d: %s", response.Code, tt.wantStatus, response.Body.String())
			}
			if nextCalled != tt.wantNext {
				t.Fatalf("middleware continuó = %v, esperado %v", nextCalled, tt.wantNext)
			}
			if tt.repository.err == nil {
				if tt.repository.touchedID != "session-1" {
					t.Errorf("sesión validada = %q, esperado session-1", tt.repository.touchedID)
				}
				if tt.repository.idleWindow != 5*time.Minute {
					t.Errorf("tiempo de inactividad = %s, esperado 5m", tt.repository.idleWindow)
				}
			}
		})
	}
}
