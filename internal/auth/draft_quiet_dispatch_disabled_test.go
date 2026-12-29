//go:build !phara_quiet_hours_fixture

package auth

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"testing"
)

func testDraftQuietDispatchFixture(*testing.T, context.Context, *pgxpool.Pool) {}
