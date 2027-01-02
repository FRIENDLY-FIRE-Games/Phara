//go:build !phara_voice_m069_review

package main

import (
	"context"
	_ "embed"
	"fmt"
	"github.com/jackc/pgx/v5"
	"os"
	"phara/internal/schema71"
	"phara/internal/schema72"
	"phara/internal/schema73"
	"phara/internal/schema74"
	"phara/internal/schema75"
)

const schemaVersion = schema75.OwnerVersion

// Exact independently proved migration bytes, no ordinary voice activation.
//
//go:embed migrations/069_voice_owner_review.sql
var migration069VoiceOwner string

//go:embed migrations/voice_m069_catalog_review.query
var voiceM069CatalogQuery string

//go:embed migrations/voice_m069_owner_acl.query
var voiceM069OwnerACLQuery string

const voiceM069CatalogPin = "205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3"

// Command-line deployment interlock. An ordinary existing68/fresh migration
// command refuses until the exact separately approved maintenance invocation.
// This matching pin is an accidental-run guard, not owner authorization.
func requireVoiceM069MigrationApproval(ctx context.Context, db schemaReader) error {
	var exists bool
	if e := db.QueryRow(ctx, "SELECT to_regclass('public.phara_schema_migrations') IS NOT NULL").Scan(&exists); e != nil {
		return fmt.Errorf("M069 migration inventory unavailable")
	}
	if exists {
		v, e := readSchemaVersion(ctx, db)
		if e != nil {
			return e
		}
		if v == schemaVersion {
			return checkRegisteredSchema(ctx, db)
		}
		if e = requireCalendarApproval(); e != nil {
			return e
		}
		if v == schema74.OwnerVersion {
			if tx, ok := db.(pgx.Tx); ok {
				return schema74.CheckOwnerTx(ctx, tx)
			}
			if conn, ok := db.(interface {
				BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
			}); ok {
				return schema74.CheckOwner(ctx, conn)
			}
			return fmt.Errorf("M074 predecessor admission transaction unavailable")
		}
		if e = requirePasswordPolicyApproval(); e != nil {return e}
		if v == schema73.OwnerVersion {
			if tx, ok := db.(pgx.Tx); ok { return schema73.CheckOwnerTx(ctx, tx) }
			if conn, ok := db.(interface {
				BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
			}); ok {
				return schema73.CheckOwner(ctx, conn)
			}
			return fmt.Errorf("M073 predecessor admission transaction unavailable")
		}
		if e = requireProspectiveApproval(); e != nil {
			return e
		}
		if v == schema72.OwnerVersion {
			return schema72.CheckOwner(ctx, db)
		}
		if e = requireQuietApproval(); e != nil {
			return e
		}
		if v == schema71.Version {
			return schema71.Check(ctx, db)
		}
		if v > 69 {
			return fmt.Errorf("M070/M071 migration refuses partial or newer schema")
		}
		if v == 69 {
			if e = checkVoiceOwnerReviewSchema(ctx, db); e != nil {
				return e
			}
			return requireGroupedApproval()
		}
	}
	if e := requireCalendarApproval(); e != nil {
		return e
	}
	if e := requirePasswordPolicyApproval(); e != nil {return e}
	if os.Getenv("PHARA_WORKSPACE_M069_APPROVAL") != voiceM069CatalogPin {
		return fmt.Errorf("M069 migration requires separately reviewed maintenance approval")
	}
	if e := requireProspectiveApproval(); e != nil {
		return e
	}
	if e := requireQuietApproval(); e != nil {
		return e
	}
	return requireGroupedApproval()
}

func migrateVoiceOwnerReview(ctx context.Context, tx pgx.Tx, version int) error {
	if version >= 69 {
		return nil
	}
	var exact bool
	if e := tx.QueryRow(ctx, "SELECT current_schema()='public' AND current_user=session_user AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,68)) FROM public.phara_schema_migrations)").Scan(&exact); e != nil || !exact {
		return fmt.Errorf("M069 migration requires exact contiguous public M068")
	}
	if _, e := tx.Exec(ctx, migration069VoiceOwner); e != nil {
		return fmt.Errorf("migration 069: %w", e)
	}
	return nil
}

func checkVoiceOwnerReviewSchema(ctx context.Context, db schemaReader) error {
	var hash string
	if e := db.QueryRow(ctx, voiceM069CatalogQuery).Scan(&hash); e != nil || hash != voiceM069CatalogPin {
		return fmt.Errorf("M069 catalog pin mismatch")
	}
	var acl bool
	if e := db.QueryRow(ctx, voiceM069OwnerACLQuery).Scan(&acl); e != nil || !acl {
		return fmt.Errorf("M069 owner ACL or ledger mismatch")
	}
	return nil
}
