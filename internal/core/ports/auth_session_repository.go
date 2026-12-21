package ports

import (
	"context"
	"time"
)

type AuthSessionRepository interface {
	Create(ctx context.Context, sessionID string, expiresAt time.Time) error
	Touch(ctx context.Context, sessionID string, idleTimeout time.Duration) (bool, error)
	Revoke(ctx context.Context, sessionID string) error
}
