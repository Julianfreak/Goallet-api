package database

import (
	"context"
	"testing"
)

func TestNewPoolUsesConfiguredPassword(t *testing.T) {
	pool, err := NewPool(context.Background(), Config{
		Host:     "localhost",
		Port:     "5432",
		User:     "goallet_user",
		Password: "goallet_password",
		DBName:   "goallet_db",
		SSLMode:  "disable",
	})
	if err != nil {
		t.Fatalf("NewPool() error = %v", err)
	}
	defer pool.Close()

	if got := pool.Config().ConnConfig.Password; got != "goallet_password" {
		t.Fatalf("password = %q, want %q", got, "goallet_password")
	}
	if pool.Config().BeforeConnect != nil {
		t.Fatal("BeforeConnect should not be set when a password is configured")
	}
}
