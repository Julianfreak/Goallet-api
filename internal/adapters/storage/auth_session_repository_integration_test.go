//go:build integration

package storage

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	postgresContainer "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestPostgresAuthSessionRepositoryEnforcesIdleAndRevocation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	container, err := postgresContainer.Run(ctx, "postgres:16-alpine",
		postgresContainer.WithDatabase("goallet_sessions_test"),
		postgresContainer.WithUsername("postgres"),
		postgresContainer.WithPassword("postgres"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second),
		),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, container.Terminate(context.Background()))
	})

	connectionString, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := pgxpool.New(ctx, connectionString)
	require.NoError(t, err)
	t.Cleanup(db.Close)

	migration, err := os.ReadFile("../../../migrations/000002_auth_sessions.sql")
	require.NoError(t, err)
	_, err = db.Exec(ctx, string(migration))
	require.NoError(t, err)

	repository := NewPostgresAuthSessionRepository(db)
	_, err = db.Exec(ctx, `
		INSERT INTO auth_sessions (id, expires_at)
		VALUES ('expired-session', NOW() - INTERVAL '1 second')
	`)
	require.NoError(t, err)
	require.NoError(t, repository.Create(ctx, "active-session", time.Now().Add(time.Hour)))
	var expiredSessions int
	require.NoError(t, db.QueryRow(ctx, "SELECT COUNT(*) FROM auth_sessions WHERE id = 'expired-session'").Scan(&expiredSessions))
	require.Zero(t, expiredSessions)

	active, err := repository.Touch(ctx, "active-session", 5*time.Minute)
	require.NoError(t, err)
	require.True(t, active)

	_, err = db.Exec(ctx, `
		UPDATE auth_sessions
		SET last_activity_at = NOW() - INTERVAL '6 minutes'
		WHERE id = $1
	`, "active-session")
	require.NoError(t, err)

	active, err = repository.Touch(ctx, "active-session", 5*time.Minute)
	require.NoError(t, err)
	require.False(t, active)

	var revokedAt *time.Time
	err = db.QueryRow(ctx, "SELECT revoked_at FROM auth_sessions WHERE id = $1", "active-session").Scan(&revokedAt)
	require.NoError(t, err)
	require.NotNil(t, revokedAt)

	require.NoError(t, repository.Create(ctx, "logout-session", time.Now().Add(time.Hour)))
	require.NoError(t, repository.Revoke(ctx, "logout-session"))
	active, err = repository.Touch(ctx, "logout-session", 5*time.Minute)
	require.NoError(t, err)
	require.False(t, active)
}
