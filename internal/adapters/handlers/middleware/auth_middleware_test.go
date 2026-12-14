package middleware

import "testing"

func TestConfigureJWTSecret(t *testing.T) {
	original := append([]byte(nil), JwtSecret...)
	t.Cleanup(func() {
		JwtSecret = original
	})

	if err := ConfigureJWTSecret("short"); err == nil {
		t.Fatal("se esperaba error para un secreto corto")
	}

	const secret = "01234567890123456789012345678901"
	if err := ConfigureJWTSecret(secret); err != nil {
		t.Fatalf("ConfigureJWTSecret() error = %v", err)
	}
	if got := string(JwtSecret); got != secret {
		t.Fatalf("secreto configurado = %q, esperado %q", got, secret)
	}
}
