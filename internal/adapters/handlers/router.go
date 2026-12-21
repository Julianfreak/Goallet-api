package handlers

import (
	"log/slog"
	"time"

	"goallet-api/internal/adapters/handlers/middleware"
	"goallet-api/internal/core/ports"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"golang.org/x/time/rate"
)

func NewRouter(service ports.BilleteraService, healthChecker HealthChecker, idempotency gin.HandlerFunc, sessions ports.AuthSessionRepository, authConfigs ...GoogleAuthConfig) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(jsonLoggerMiddleware())

	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	healthHandler := NewHealthHandler(healthChecker)
	router.GET("/health", healthHandler.HealthCheck)

	billeteraHandler := NewBilleteraHandler(service)
	authHandler := NewAuthHandler(sessions, authConfigs...)

	v1 := router.Group("/api/v1")
	limiter := middleware.NewIPRateLimiter(rate.Limit(10), 20)
	v1.Use(middleware.RateLimitMiddleware(limiter))
	{
		v1.POST("/auth/token", authHandler.GenerarToken)
		v1.GET("/auth/google/login", authHandler.GoogleLogin)
		v1.GET("/auth/google/callback", authHandler.GoogleCallback)

		sesion := v1.Group("/auth")
		sesion.Use(middleware.AuthMiddleware(sessions))
		sesion.POST("/activity", authHandler.RegistrarActividad)
		sesion.POST("/logout", authHandler.CerrarSesion)

		protegidas := v1.Group("/cuentas")
		protegidas.Use(middleware.AuthMiddleware(sessions))
		{
			protegidas.POST("", billeteraHandler.CrearCuenta)
			protegidas.GET("", billeteraHandler.ListarCuentas)
			protegidas.GET("/:id", billeteraHandler.ConsultarCuenta)
			protegidas.PUT("/:id", billeteraHandler.ActualizarTitular)
			protegidas.DELETE("/:id", billeteraHandler.EliminarCuenta)

			protegidas.POST("/:id/depositar", idempotency, billeteraHandler.Depositar)
			protegidas.POST("/:id/retirar", idempotency, billeteraHandler.Retirar)
			protegidas.POST("/:id/transferir", idempotency, billeteraHandler.Transferir)

			protegidas.GET("/:id/movimientos", billeteraHandler.ConsultarMovimientos)
		}
	}

	return router
}

func jsonLoggerMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		raw := c.Request.URL.RawQuery

		c.Next()

		if raw != "" {
			path = path + "?" + raw
		}

		attrs := []any{
			slog.Int("status", c.Writer.Status()),
			slog.String("method", c.Request.Method),
			slog.String("path", path),
			slog.String("ip", c.ClientIP()),
			slog.Duration("latency", time.Since(start)),
		}

		if len(c.Errors) > 0 {
			attrs = append(attrs, slog.String("errors", c.Errors.String()))
			slog.Error("Petición HTTP fallida", attrs...)
		} else if c.Writer.Status() >= 400 {
			slog.Warn("Petición HTTP procesada con error cliente/servidor", attrs...)
		} else {
			slog.Info("Petición HTTP procesada", attrs...)
		}
	}
}
