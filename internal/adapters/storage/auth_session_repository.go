package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"goallet-api/internal/core/ports"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresAuthSessionRepository struct {
	db *pgxpool.Pool
}

func NewPostgresAuthSessionRepository(db *pgxpool.Pool) *PostgresAuthSessionRepository {
	return &PostgresAuthSessionRepository{db: db}
}

func (r *PostgresAuthSessionRepository) Create(ctx context.Context, sessionID string, expiresAt time.Time) error {
	if _, err := r.db.Exec(ctx, `
		DELETE FROM auth_sessions
		WHERE expires_at <= NOW()
	`); err != nil {
		return fmt.Errorf("error al limpiar sesiones expiradas: %w", err)
	}

	_, err := r.db.Exec(ctx, `
		INSERT INTO auth_sessions (id, expires_at)
		VALUES ($1, $2)
	`, sessionID, expiresAt)
	if err != nil {
		return fmt.Errorf("error al crear sesión de autenticación: %w", err)
	}
	return nil
}

func (r *PostgresAuthSessionRepository) Touch(ctx context.Context, sessionID string, idleTimeout time.Duration) (bool, error) {
	if idleTimeout <= 0 {
		return false, errors.New("el tiempo de inactividad debe ser positivo")
	}

	var active bool
	err := r.db.QueryRow(ctx, `
		UPDATE auth_sessions
		SET last_activity_at = CASE
				WHEN revoked_at IS NULL
					AND expires_at > NOW()
					AND last_activity_at > NOW() - ($2 * INTERVAL '1 second')
				THEN NOW()
				ELSE last_activity_at
			END,
			revoked_at = CASE
				WHEN revoked_at IS NULL
					AND (expires_at <= NOW()
						OR last_activity_at <= NOW() - ($2 * INTERVAL '1 second'))
				THEN NOW()
				ELSE revoked_at
			END
		WHERE id = $1
		RETURNING revoked_at IS NULL AND expires_at > NOW()
	`, sessionID, idleTimeout.Seconds()).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("error al validar actividad de sesión: %w", err)
	}
	return active, nil
}

func (r *PostgresAuthSessionRepository) Revoke(ctx context.Context, sessionID string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE auth_sessions
		SET revoked_at = COALESCE(revoked_at, NOW())
		WHERE id = $1
	`, sessionID)
	if err != nil {
		return fmt.Errorf("error al revocar sesión de autenticación: %w", err)
	}
	return nil
}

var _ ports.AuthSessionRepository = (*PostgresAuthSessionRepository)(nil)
