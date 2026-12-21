package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"goallet-api/internal/core/ports"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

const sessionIdleTimeout = 5 * time.Minute

// El arranque de producción reemplaza este valor mediante ConfigureJWTSecret.
var JwtSecret = []byte("goallet_super_secret_jwt_key_2026")

func ConfigureJWTSecret(secret string) error {
	if len(secret) < 32 {
		return errors.New("JWT_SECRET debe tener al menos 32 caracteres")
	}

	JwtSecret = []byte(secret)
	return nil
}

func AuthMiddleware(sessions ports.AuthSessionRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "se requiere token de autorización en el encabezado Authorization"})
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "formato de token inválido. Use: Bearer <token>"})
			c.Abort()
			return
		}

		tokenString := parts[1]

		token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
			if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, jwt.ErrSignatureInvalid
			}
			return JwtSecret, nil
		})

		if err != nil || !token.Valid {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "token inválido o expirado"})
			c.Abort()
			return
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "token inválido o expirado"})
			c.Abort()
			return
		}

		sessionID, ok := claims["jti"].(string)
		if !ok || sessionID == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "sesión de autenticación inválida"})
			c.Abort()
			return
		}
		if sessions == nil {
			slog.Error("No se configuró el repositorio de sesiones")
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "no se pudo validar la sesión"})
			c.Abort()
			return
		}

		active, err := sessions.Touch(c.Request.Context(), sessionID, sessionIdleTimeout)
		if err != nil {
			slog.Error("No se pudo validar la sesión de autenticación", "error", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "no se pudo validar la sesión"})
			c.Abort()
			return
		}
		if !active {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "sesión revocada, expirada o inactiva"})
			c.Abort()
			return
		}

		c.Set("session_id", sessionID)
		c.Set("usuario_id", claims["sub"])
		c.Next()
	}
}
