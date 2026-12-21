package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"goallet-api/internal/adapters/handlers/middleware"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
	"google.golang.org/api/idtoken"
)

type testAuthSession struct {
	expiresAt      time.Time
	lastActivityAt time.Time
	revoked        bool
}

type testAuthSessionRepository struct {
	sessions map[string]testAuthSession
}

func newTestAuthSessionRepository() *testAuthSessionRepository {
	return &testAuthSessionRepository{sessions: make(map[string]testAuthSession)}
}

func (r *testAuthSessionRepository) Create(_ context.Context, sessionID string, expiresAt time.Time) error {
	r.sessions[sessionID] = testAuthSession{
		expiresAt:      expiresAt,
		lastActivityAt: time.Now(),
	}
	return nil
}

func (r *testAuthSessionRepository) Touch(_ context.Context, sessionID string, idleTimeout time.Duration) (bool, error) {
	session, exists := r.sessions[sessionID]
	if !exists || session.revoked || !session.expiresAt.After(time.Now()) ||
		!session.lastActivityAt.After(time.Now().Add(-idleTimeout)) {
		session.revoked = true
		r.sessions[sessionID] = session
		return false, nil
	}
	session.lastActivityAt = time.Now()
	r.sessions[sessionID] = session
	return true, nil
}

func (r *testAuthSessionRepository) Revoke(_ context.Context, sessionID string) error {
	session, exists := r.sessions[sessionID]
	if exists {
		session.revoked = true
		r.sessions[sessionID] = session
	}
	return nil
}

func TestGoogleLoginRedirectsWithStateCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewAuthHandler(newTestAuthSessionRepository(), GoogleAuthConfig{
		ClientID:     "google-client",
		ClientSecret: "google-secret",
		RedirectURL:  "http://localhost/api/v1/auth/google/callback",
	})

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/login", nil)

	handler.GoogleLogin(context)

	if response.Code != http.StatusFound {
		t.Fatalf("esperado status %d, obtenido %d", http.StatusFound, response.Code)
	}

	location, err := url.Parse(response.Header().Get("Location"))
	if err != nil {
		t.Fatalf("URL de redirección inválida: %v", err)
	}
	if location.Host != "accounts.google.com" {
		t.Fatalf("redirección inesperada: %s", location.String())
	}
	if location.Query().Get("state") == "" {
		t.Fatal("se esperaba un parámetro state")
	}

	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != googleOAuthStateCookie {
		t.Fatalf("cookie OAuth inesperada: %#v", cookies)
	}
	if cookies[0].Value != location.Query().Get("state") {
		t.Fatal("la cookie state no coincide con el parámetro state")
	}
	if cookies[0].Secure {
		t.Fatal("la cookie OAuth no debe ser Secure cuando se usa HTTP local")
	}
}

func TestGenerarTokenWithCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sessions := newTestAuthSessionRepository()
	handler := NewAuthHandler(sessions, GoogleAuthConfig{
		Username: "admin",
		Password: "secret",
	})

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(
		http.MethodPost,
		"/api/v1/auth/token",
		strings.NewReader(`{"usuario":"admin","password":"secret"}`),
	)
	context.Request.Header.Set("Content-Type", "application/json")

	handler.GenerarToken(context)

	if response.Code != http.StatusOK {
		t.Fatalf("esperado status %d, obtenido %d: %s", http.StatusOK, response.Code, response.Body.String())
	}
	tokenString := extractToken(t, response.Body.String())
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
		return middleware.JwtSecret, nil
	})
	if err != nil || !token.Valid {
		t.Fatalf("JWT interno inválido: %v", err)
	}
	claims := token.Claims.(jwt.MapClaims)
	sessionID, ok := claims["jti"].(string)
	if !ok || sessionID == "" {
		t.Fatal("el JWT no contiene un identificador de sesión")
	}
	if _, exists := sessions.sessions[sessionID]; !exists {
		t.Fatal("la sesión del JWT no fue persistida")
	}
}

func TestGenerarTokenRejectsInvalidCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewAuthHandler(newTestAuthSessionRepository(), GoogleAuthConfig{
		Username: "admin",
		Password: "secret",
	})

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(
		http.MethodPost,
		"/api/v1/auth/token",
		strings.NewReader(`{"usuario":"admin","password":"incorrecta"}`),
	)
	context.Request.Header.Set("Content-Type", "application/json")

	handler.GenerarToken(context)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("esperado status %d, obtenido %d", http.StatusUnauthorized, response.Code)
	}
}

func TestCerrarSesionRevokesCurrentSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sessions := newTestAuthSessionRepository()
	handler := NewAuthHandler(sessions)
	if err := sessions.Create(context.Background(), "session-to-revoke", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("no se pudo crear sesión de prueba: %v", err)
	}

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	context.Set("session_id", "session-to-revoke")

	handler.CerrarSesion(context)
	context.Writer.WriteHeaderNow()

	if response.Code != http.StatusNoContent {
		t.Fatalf("esperado status %d, obtenido %d", http.StatusNoContent, response.Code)
	}
	active, err := sessions.Touch(context.Request.Context(), "session-to-revoke", 5*time.Minute)
	if err != nil {
		t.Fatalf("no se pudo verificar la sesión: %v", err)
	}
	if active {
		t.Fatal("la sesión debería haber sido revocada")
	}
}

func TestGoogleCallbackIssuesInternalJWT(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewAuthHandler(newTestAuthSessionRepository(), GoogleAuthConfig{
		ClientID:     "google-client",
		ClientSecret: "google-secret",
		RedirectURL:  "http://localhost/api/v1/auth/google/callback",
	})
	handler.exchangeCode = func(context.Context, string) (*oauth2.Token, error) {
		return (&oauth2.Token{}).WithExtra(map[string]any{"id_token": "google-id-token"}), nil
	}
	handler.validateToken = func(context.Context, string, string) (*idtoken.Payload, error) {
		return &idtoken.Payload{
			Subject: "google-subject",
			Claims: map[string]any{
				"email":          "user@example.com",
				"email_verified": true,
				"name":           "Example User",
			},
		}, nil
	}

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/v1/auth/google/callback?state=expected-state&code=authorization-code",
		nil,
	)
	context.Request.Header.Set("Cookie", googleOAuthStateCookie+"=expected-state")

	handler.GoogleCallback(context)

	if response.Code != http.StatusOK {
		t.Fatalf("esperado status %d, obtenido %d: %s", http.StatusOK, response.Code, response.Body.String())
	}
	tokenString := extractToken(t, response.Body.String())
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
		return middleware.JwtSecret, nil
	})
	if err != nil || !token.Valid {
		t.Fatalf("JWT interno inválido: %v", err)
	}
	claims := token.Claims.(jwt.MapClaims)
	if claims["sub"] != "google-subject" {
		t.Fatalf("subject inesperado: %v", claims["sub"])
	}
	if claims["email"] != "user@example.com" {
		t.Fatalf("email inesperado: %v", claims["email"])
	}
}

func TestGoogleCallbackRejectsInvalidState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewAuthHandler(newTestAuthSessionRepository(), GoogleAuthConfig{
		ClientID:     "google-client",
		ClientSecret: "google-secret",
		RedirectURL:  "http://localhost/api/v1/auth/google/callback",
	})

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/v1/auth/google/callback?state=wrong-state&code=authorization-code",
		nil,
	)
	context.Request.Header.Set("Cookie", googleOAuthStateCookie+"=expected-state")

	handler.GoogleCallback(context)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("esperado status %d, obtenido %d", http.StatusBadRequest, response.Code)
	}
}

func TestGoogleCallbackRedirectsToFrontend(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewAuthHandler(newTestAuthSessionRepository(), GoogleAuthConfig{
		ClientID:     "google-client",
		ClientSecret: "google-secret",
		RedirectURL:  "http://localhost/api/v1/auth/google/callback",
		FrontendURL:  "http://localhost:5175",
	})
	handler.exchangeCode = func(context.Context, string) (*oauth2.Token, error) {
		return (&oauth2.Token{}).WithExtra(map[string]any{"id_token": "google-id-token"}), nil
	}
	handler.validateToken = func(context.Context, string, string) (*idtoken.Payload, error) {
		return &idtoken.Payload{
			Subject: "google-subject",
			Claims: map[string]any{
				"email":          "user@example.com",
				"email_verified": true,
				"name":           "Example User",
			},
		}, nil
	}

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/v1/auth/google/callback?state=expected-state&code=authorization-code",
		nil,
	)
	context.Request.Header.Set("Cookie", googleOAuthStateCookie+"=expected-state")

	handler.GoogleCallback(context)

	if response.Code != http.StatusTemporaryRedirect {
		t.Fatalf("esperado status %d, obtenido %d: %s", http.StatusTemporaryRedirect, response.Code, response.Body.String())
	}
	location := response.Header().Get("Location")
	if !strings.HasPrefix(location, "http://localhost:5175/auth/callback#token=") {
		t.Fatalf("redirección inesperada: %s", location)
	}
}

func TestGoogleAuthConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		config  GoogleAuthConfig
		wantErr bool
	}{
		{name: "disabled", config: GoogleAuthConfig{}},
		{
			name: "complete",
			config: GoogleAuthConfig{
				ClientID:     "client-id",
				ClientSecret: "client-secret",
				RedirectURL:  "http://localhost/callback",
			},
		},
		{
			name: "partial",
			config: GoogleAuthConfig{
				ClientID: "client-id",
			},
			wantErr: true,
		},
		{
			name: "partial credentials",
			config: GoogleAuthConfig{
				Username: "admin",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func extractToken(t *testing.T, body string) string {
	t.Helper()
	var response struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		t.Fatalf("respuesta JSON inválida: %v", err)
	}
	if response.Token == "" {
		t.Fatalf("token no encontrado en: %s", body)
	}
	return response.Token
}
