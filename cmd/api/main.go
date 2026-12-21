package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "goallet-api/docs"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"goallet-api/internal/adapters/handlers"
	"goallet-api/internal/adapters/handlers/middleware"
	"goallet-api/internal/adapters/messaging"
	"goallet-api/internal/adapters/storage"
	"goallet-api/internal/core/services"
	"goallet-api/internal/database"
)

// @title           Goallet API - Motor Transaccional de Billetera Digital
// @version         1.0
// @description     API RESTful para gestión de cuentas, transacciones y auditoría financiera con arquitectura hexagonal.
// @termsOfService  http://swagger.io/terms/

// @contact.name   Julian Dario Serna Saavedra
// @contact.url    https://github.com/Julianfreak/Goallet-api
// @contact.email  julianrideon@gmail.com

// @license.name  MIT
// @license.url   https://opensource.org/licenses/MIT

// @host      localhost:8090
// @BasePath  /api/v1

// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Escribe "Bearer " seguido de tu token JWT. Ejemplo: "Bearer eyJhbGciOi..."

func main() {
	fmt.Println("==========================================================")
	fmt.Println("    Goallet API - Motor Transaccional de Billetera Digital  ")
	fmt.Println("==========================================================")

	ctx := context.Background()

	// 1. Configuración de Logs JSON (slog) hacia la salida estándar (Stdout)
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	// 2. Servidor de Métricas Prometheus en Goroutine paralela (:2112)
	go func() {
		http.Handle("/metrics", promhttp.Handler())
		slog.Info("Servidor de métricas Prometheus escuchando en :2112/metrics")
		if err := http.ListenAndServe(":2112", nil); err != nil {
			slog.Error("Error iniciando servidor de métricas Prometheus", "error", err)
		}
	}()

	// 3. Configuración y Conexión al Pool de PostgreSQL
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "5432")
	dbUser := getEnv("DB_USER", "postgres")
	dbName := getEnv("DB_NAME", "goallet_db")
	dbSSLMode := getEnv("DB_SSLMODE", "require")
	awsRegion := getEnv("AWS_REGION", "us-east-2")

	// Cargar configuración de AWS para inyectar autenticación IAM dinámica
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(awsRegion))
	if err != nil {
		slog.Error("No se pudo cargar la configuración de AWS para IAM Auth", "error", err)
		os.Exit(1)
	}

	dbPool, err := database.NewPool(ctx, database.Config{
		Host:     dbHost,
		Port:     dbPort,
		User:     dbUser,
		Password: getEnv("DB_PASSWORD", ""),
		DBName:   dbName,
		SSLMode:  dbSSLMode,
		Region:   awsRegion,
		Creds:    awsCfg.Credentials,
	})
	if err != nil {
		slog.Error("Error crítico al crear el pool de conexiones a PostgreSQL", "error", err)
		os.Exit(1)
	}
	defer dbPool.Close()

	if err := dbPool.Ping(ctx); err != nil {
		slog.Error("No se pudo establecer conexión con PostgreSQL (Ping fallido)", "error", err)
		os.Exit(1)
	}
	slog.Info("Conexión exitosa y verificada con PostgreSQL")

	rabbitURL := os.Getenv("RABBITMQ_URL")
	if rabbitURL == "" {
		rabbitURL = "amqp://guest:guest@localhost:5672/"
	}

	eventPublisher, err := messaging.NewRabbitMQPublisher(rabbitURL)
	if err != nil {
		log.Printf("Advertencia: No se pudo conectar a RabbitMQ: %v. Las transferencias funcionarán sin eventos.", err)
	} else {
		defer eventPublisher.Close()
		log.Println("Conectado exitosamente a RabbitMQ")
	}
	// Inicializar Consumer de RabbitMQ
	auditRepo := storage.NewAuditRepositoryPostgres(dbPool)
	consumer, err := messaging.NewRabbitMQConsumer(rabbitURL, auditRepo)
	if err != nil {
		slog.Error("No se pudo iniciar el consumidor de eventos", "error", err)
	} else {
		defer consumer.Stop()
		err = consumer.StartConsuming("billetera.notificaciones", "transferencia.completada")
		if err != nil {
			slog.Error("Error al suscribirse a la cola de notificaciones", "error", err)
		}
	}

	auditService := services.NewAuditService(auditRepo, eventPublisher)
	auditService.IniciarWorkerReproceso(5 * time.Minute) // Se ejecuta cada 5 minutos para reprocesar eventos fallidos

	// 4. Instanciamos los adaptadores de salida (Persistencia PostgreSQL)
	cuentaRepo := storage.NewPostgresCuentaStorage(dbPool)
	transaccionRepo := storage.NewPostgresTransaccionStorage(dbPool)
	movimientoRepo := storage.NewMovimientoRepositoryPostgres(dbPool)
	authSessionRepo := storage.NewPostgresAuthSessionRepository(dbPool)

	// Inyectamos ambos repositorios en el Servicio (Núcleo)
	billeteraService := services.NewBilleteraService(cuentaRepo, transaccionRepo, movimientoRepo, eventPublisher, auditRepo)

	// 5. El adaptador HTTP configura rutas y recibe los middleware requeridos.
	if err := middleware.ConfigureJWTSecret(getEnv("JWT_SECRET", "")); err != nil {
		slog.Error("Configuración JWT inválida", "error", err)
		os.Exit(1)
	}

	googleAuthConfig := handlers.GoogleAuthConfig{
		ClientID:     getEnv("GOOGLE_CLIENT_ID", ""),
		ClientSecret: getEnv("GOOGLE_CLIENT_SECRET", ""),
		RedirectURL:  getEnv("GOOGLE_REDIRECT_URL", ""),
		CookieSecure: getEnv("GOOGLE_COOKIE_SECURE", "false") == "true",
		FrontendURL:  getEnv("FRONTEND_URL", ""),
		Username:     getEnv("AUTH_USERNAME", ""),
		Password:     getEnv("AUTH_PASSWORD", ""),
	}
	if err := googleAuthConfig.Validate(); err != nil {
		slog.Error("Configuración de autenticación con Google inválida", "error", err)
		os.Exit(1)
	}

	router := handlers.NewRouter(
		billeteraService,
		dbPool,
		middleware.IdempotencyMiddleware(dbPool),
		authSessionRepo,
		googleAuthConfig,
	)

	// 8. Configuración del Servidor HTTP con soporte para Graceful Shutdown
	srv := &http.Server{
		Addr:    ":8080",
		Handler: router,
	}

	// Canal en goroutine paralela para iniciar el servidor HTTP sin bloquear la ejecución principal
	go func() {
		slog.Info("Servidor HTTP iniciado exitosamente", "url", "http://localhost:8080")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("Error no esperado en el servidor HTTP", "error", err)
			os.Exit(1)
		}
	}()

	// 9. Captura de señales de interrupción del sistema operativo (SIGINT, SIGTERM)
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// Bloquea la ejecución hasta que se reciba una señal de apagado
	sig := <-quit
	slog.Info("Señal de apagado recibida, iniciando cierre elegante...", "signal", sig.String())

	// Contexto con timeout de 10 segundos para dar tiempo a las peticiones activas a finalizar
	ctxShutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Detenemos el servidor HTTP esperando peticiones activas
	if err := srv.Shutdown(ctxShutdown); err != nil {
		slog.Error("Forzando el apagado del servidor HTTP por timeout/error", "error", err)
	} else {
		slog.Info("Servidor HTTP detenido correctamente sin interrumpir peticiones activas")
	}

	// Cierre explícito del pool de conexiones a PostgreSQL
	slog.Info("Cerrando pool de conexiones a PostgreSQL (pgxpool)...")
	dbPool.Close()
	slog.Info("Aplicación Goallet API finalizada limpiamente")
}

// Helper para leer variables de entorno con valor por defecto
func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}
