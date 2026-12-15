# syntax=docker/dockerfile:1

# ETAPA 1: Compilación (Builder)
FROM golang:1.27-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN --mount=type=secret,id=host_ca,target=/run/secrets/host_ca \
    SSL_CERT_FILE=/run/secrets/host_ca go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-s -w" \
    -o /app/goallet-api ./cmd/api

# ETAPA 2: Entorno Limpio de Producción
FROM alpine:3.25 AS runner

# Crear grupo y usuario con UID/GID explícitos no privilegiados
RUN --mount=type=secret,id=host_ca,target=/run/secrets/host_ca \
    cp /run/secrets/host_ca /etc/ssl/certs/ca-certificates.crt && \
    chmod 0644 /etc/ssl/certs/ca-certificates.crt && \
    addgroup -g 10001 -S appgroup && \
    adduser -u 10001 -S appuser -G appgroup

WORKDIR /app

# Copiar el binario explícitamente al directorio actual
COPY --chown=appuser:appgroup --from=builder /app/goallet-api ./goallet-api

# Cambiar al usuario sin privilegios de root
USER appuser:appgroup

EXPOSE 8080 2112

ENTRYPOINT ["./goallet-api"]