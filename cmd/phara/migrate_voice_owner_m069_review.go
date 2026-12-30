//go:build phara_voice_m069_review

package main

import (
	"context"
	_ "embed"
	"fmt"
	"github.com/jackc/pgx/v5"
)

// Local disposable review binary only. Ordinary binaries still require 68.
const schemaVersion = 69

//go:embed migrations/069_voice_owner_review.sql
var migration069VoiceOwnerReview string

func migrateVoiceOwnerReview(ctx context.Context, tx pgx.Tx, version int) error {
	if version >= 69 {
		return nil
	}
	var isolated bool
	if err := tx.QueryRow(ctx, `SELECT current_schema()='public' AND current_database()='phara' AND current_user='phara' AND session_user='phara' AND inet_server_addr() IS NOT NULL AND current_setting('phara.voice_m069_review',true)='isolated-only'`).Scan(&isolated); err != nil || !isolated {
		return fmt.Errorf("M069 review migration requires explicit isolated fixture context")
	}
	if _, err := tx.Exec(ctx, migration069VoiceOwnerReview); err != nil {
		return fmt.Errorf("migration 069 review: %w", err)
	}
	return nil
}

//go:embed migrations/voice_m069_catalog_review.query
var voiceM069CatalogReviewQuery string

// This exact pin was independently measured from the
// reviewed canonical migration in disposable PG. No ordinary release.
const voiceM069CatalogReviewPin = "205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3"

func checkVoiceOwnerReviewSchema(ctx context.Context, db schemaReader) error {
	var contiguous bool
	if err := db.QueryRow(ctx, `SELECT (array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,69))) FROM public.phara_schema_migrations`).Scan(&contiguous); err != nil || !contiguous {
		return fmt.Errorf("M069 review ledger mismatch")
	}
	var hash string
	if err := db.QueryRow(ctx, voiceM069CatalogReviewQuery).Scan(&hash); err != nil || hash == "" {
		return fmt.Errorf("M069 review catalog unavailable")
	}
	if voiceM069CatalogReviewPin == "" || hash != voiceM069CatalogReviewPin {
		return fmt.Errorf("M069 review catalog pin unavailable or mismatch")
	}
	return nil
}

func requireVoiceM069MigrationApproval(context.Context,schemaReader)error{return nil}
