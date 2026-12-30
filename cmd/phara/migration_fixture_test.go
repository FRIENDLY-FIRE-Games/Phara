package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/testfixture"
)

// The current registered runtime requires fixed phara ownership. Only the
// dedicated marker-bound disposable cluster can allocate a fresh test DB.
func newMigrationFixtureDB(t *testing.T, ctx context.Context, admin *pgxpool.Pool, cfg *pgxpool.Config, prefix string) (*pgxpool.Pool, func()) {
	t.Helper()
	return testfixture.FixedWorkspace(t, ctx, admin, cfg, prefix)
}
