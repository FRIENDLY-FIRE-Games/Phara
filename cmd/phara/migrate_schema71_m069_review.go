//go:build phara_voice_m069_review

package main

import (
	"context"
	"github.com/jackc/pgx/v5"
)

func migrateRegisteredSchema(context.Context, pgx.Tx, int) error { return nil }
func checkRegisteredSchema(ctx context.Context, db schemaReader) error {
	return checkVoiceOwnerReviewSchema(ctx, db)
}
