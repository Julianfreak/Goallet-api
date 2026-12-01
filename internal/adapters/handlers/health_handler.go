package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// HealthResponse es la estructura de respuesta del endpoint de comprobación de estado.
type HealthResponse struct {
	Status    string `json:"status" example:"UP"`
	Service   string `json:"service" example:"goallet-api"`
	Timestamp string `json:"timestamp" example:"2026-11-13T12:00:00Z"`
	Database  string `json:"database,omitempty" example:"connected"`
}

type HealthChecker interface {
	Ping(context.Context) error
}

// HealthHandler maneja las peticiones de comprobación de estado del servicio.
type HealthHandler struct {
	healthChecker HealthChecker
}

// NewHealthHandler crea una nueva instancia del handler de health check.
// Si healthChecker es nil, el endpoint solo reporta liveness (sin verificar la BD).
func NewHealthHandler(healthChecker HealthChecker) *HealthHandler {
	return &HealthHandler{healthChecker: healthChecker}
}

// HealthCheck godoc
// @Summary      Comprobación de estado del servicio
// @Description  Verifica que la API esté operativa y, si hay pool de BD, que la conexión a PostgreSQL responda. Usado por el ALB de AWS ECS Fargate.
// @Tags         Health
// @Produce      json
// @Success      200  {object}  HealthResponse "Servicio operativo"
// @Failure      503  {object}  HealthResponse "Base de datos no disponible"
// @Router       /health [get]
func (h *HealthHandler) HealthCheck(c *gin.Context) {
	response := HealthResponse{
		Status:    "UP",
		Service:   "goallet-api",
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}

	// Si hay pool de BD, verificar conectividad (readiness probe)
	if h.healthChecker != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		if err := h.healthChecker.Ping(ctx); err != nil {
			response.Status = "DOWN"
			response.Database = "disconnected"
			c.JSON(http.StatusServiceUnavailable, response)
			return
		}
		response.Database = "connected"
	}

	c.JSON(http.StatusOK, response)
}
