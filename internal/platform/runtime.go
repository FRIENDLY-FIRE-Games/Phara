package platform

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func OpenDB(ctx context.Context) (*pgxpool.Pool, error) {
	value := os.Getenv("DATABASE_URL")
	if value == "" && os.Getenv("PGDATABASE") == "" {
		return nil, errors.New("configure the service database")
	}
	pool, err := pgxpool.New(ctx, value)
	if err != nil {
		return nil, errors.New("invalid service database configuration")
	}
	return pool, nil
}
func Env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
func SecretEnv(name string) ([]byte, error) { return DecodeServiceSecret(os.Getenv(name)) }
func ScopeEnv() (string, error) {
	scope := os.Getenv("PHARA_PLATFORM_SCOPE")
	if !ValidID(scope) {
		return "", errors.New("configure PHARA_PLATFORM_SCOPE")
	}
	return scope, nil
}
func SigningKey() (Signer, error) {
	seed, err := SecretEnv("PHARA_PLATFORM_SIGNING_SEED")
	if err != nil {
		return Signer{}, err
	}
	keyID := os.Getenv("PHARA_PLATFORM_SIGNING_KEY_ID")
	if !ValidKeyID(keyID) {
		return Signer{}, ErrUnauthorized
	}
	return Signer{KeyID: keyID, Key: ed25519.NewKeyFromSeed(seed)}, nil
}
func Serve(ctx context.Context, address string, handler http.Handler) error {
	server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// Optional old verification keys are one-directional and have an absolute
// bounded overlap. The running process checks the deadline for every packet.
func PreviousKey(prefix, currentID string, now time.Time) (string, []byte, time.Time, error) {
	id, raw, deadline := os.Getenv(prefix+"_ID"), os.Getenv(prefix), os.Getenv(prefix+"_UNTIL")
	if id == "" && raw == "" && deadline == "" {
		return "", nil, time.Time{}, nil
	}
	if !ValidKeyID(id) || id == currentID || raw == "" || deadline == "" {
		return "", nil, time.Time{}, errors.New("invalid previous service key")
	}
	until, err := time.Parse(time.RFC3339, deadline)
	if err != nil || until.After(now.Add(24*time.Hour)) {
		return "", nil, time.Time{}, errors.New("previous service key overlap exceeds 24 hours")
	}
	secret, err := DecodeServiceSecret(raw)
	if err != nil {
		return "", nil, time.Time{}, err
	}
	if !now.Before(until) {
		return "", nil, time.Time{}, nil
	}
	return id, secret, until, nil
}
