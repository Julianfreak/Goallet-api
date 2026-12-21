package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"goallet-api/internal/adapters/handlers"

	"github.com/gin-gonic/gin"
)

func TestNewRouterKeepsPublicAndProtectedRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := handlers.NewRouter(nil, nil, func(c *gin.Context) {
		c.Next()
	}, nil)

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{name: "public health check", method: http.MethodGet, path: "/health", wantStatus: http.StatusOK},
		{name: "public token endpoint", method: http.MethodPost, path: "/api/v1/auth/token", wantStatus: http.StatusBadRequest},
		{name: "google login endpoint is public", method: http.MethodGet, path: "/api/v1/auth/google/login", wantStatus: http.StatusServiceUnavailable},
		{name: "activity endpoint requires authentication", method: http.MethodPost, path: "/api/v1/auth/activity", wantStatus: http.StatusUnauthorized},
		{name: "logout endpoint requires authentication", method: http.MethodPost, path: "/api/v1/auth/logout", wantStatus: http.StatusUnauthorized},
		{name: "account endpoint requires authentication", method: http.MethodGet, path: "/api/v1/cuentas", wantStatus: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, nil)
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Errorf("esperado status %d, obtenido %d", tt.wantStatus, response.Code)
			}
		})
	}
}
