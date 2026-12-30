package main

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/001_bootstrap.sql
var migration001 string

//go:embed migrations/002_accounts.sql
var migration002 string

//go:embed migrations/003_registration.sql
var migration003 string

//go:embed migrations/004_recovery.sql
var migration004 string

//go:embed migrations/005_teams.sql
var migration005 string

//go:embed migrations/006_spaces.sql
var migration006 string

//go:embed migrations/007_documents.sql
var migration007 string

//go:embed migrations/008_document_media.sql
var migration008 string

//go:embed migrations/009_document_history.sql
var migration009 string

//go:embed migrations/010_collaborative_documents.sql
var migration010 string

//go:embed migrations/011_document_transitions.sql
var migration011 string

//go:embed migrations/012_document_search.sql
var migration012 string

//go:embed migrations/013_cli_access.sql
var migration013 string

//go:embed migrations/014_audit.sql
var migration014 string

//go:embed migrations/015_agent_queue.sql
var migration015 string

//go:embed migrations/016_openai_agent.sql
var migration016 string

//go:embed migrations/017_task_cards.sql
var migration017 string

//go:embed migrations/018_task_status_history.sql
var migration018 string

//go:embed migrations/019_task_transitions.sql
var migration019 string

//go:embed migrations/020_task_completion.sql
var migration020 string

//go:embed migrations/021_task_status_order.sql
var migration021 string

//go:embed migrations/022_task_status_archive.sql
var migration022 string

//go:embed migrations/023_task_assignee.sql
var migration023 string

//go:embed migrations/024_task_documents.sql
var migration024 string

//go:embed migrations/025_task_archive.sql
var migration025 string

//go:embed migrations/026_task_hierarchy.sql
var migration026 string

//go:embed migrations/027_task_dependencies.sql
var migration027 string

//go:embed migrations/028_task_views.sql
var migration028 string

//go:embed migrations/029_task_personal_filters.sql
var migration029 string

//go:embed migrations/030_task_comments.sql
var migration030 string

//go:embed migrations/031_task_notifications.sql
var migration031 string

//go:embed migrations/032_task_notification_mutes.sql
var migration032 string

//go:embed migrations/033_task_comment_mentions.sql
var migration033 string

//go:embed migrations/034_space_time_zone.sql
var migration034 string

//go:embed migrations/035_task_date_fields.sql
var migration035 string

//go:embed migrations/036_task_deadline_notifications.sql
var migration036 string

//go:embed migrations/037_task_search.sql
var migration037 string

//go:embed migrations/038_task_text_fields.sql
var migration038 string

//go:embed migrations/039_cli_task_creation.sql
var migration039 string

//go:embed migrations/040_task_bulk.sql
var migration040 string

//go:embed migrations/041_task_attachments.sql
var migration041 string

//go:embed migrations/042_task_copies.sql
var migration042 string

//go:embed migrations/043_agent_task_targets.sql
var migration043 string

//go:embed migrations/044_agent_prerequisites.sql
var migration044 string

//go:embed migrations/045_agent_creation.sql
var migration045 string

//go:embed migrations/046_agent_creation_skip.sql
var migration046 string

//go:embed migrations/047_agent_attachment_sources.sql
var migration047 string

//go:embed migrations/048_agent_attachment_inputs.sql
var migration048 string

//go:embed migrations/049_task_number_fields.sql
var migration049 string

//go:embed migrations/050_task_checkbox_fields.sql
var migration050 string

//go:embed migrations/051_task_list_fields.sql
var migration051 string

//go:embed migrations/052_task_employee_fields.sql
var migration052 string

//go:embed migrations/053_remember_me.sql
var migration053 string

//go:embed migrations/054_navigation_preferences.sql
var migration054 string

//go:embed migrations/055_space_emoji.sql
var migration055 string

//go:embed migrations/056_space_links.sql
var migration056 string

//go:embed migrations/057_task_timeline.sql
var migration057 string

//go:embed migrations/058_task_board_fields.sql
var migration058 string

//go:embed migrations/059_profile_identity.sql
var migration059 string

//go:embed migrations/060_task_description_mentions.sql
var migration060 string

//go:embed migrations/061_document_person_mentions.sql
var migration061 string

//go:embed migrations/062_document_tree.sql
var migration062 string

//go:embed migrations/063_task_rich_text.sql
var migration063 string

//go:embed migrations/064_emoji_picker.sql
var migration064 string

//go:embed migrations/065_platform_contracts.sql
var migration065 string

//go:embed migrations/066_account_deactivation_revoke.sql
var migration066 string

//go:embed migrations/067_profile_details.sql
var migration067 string

//go:embed migrations/068_workspace_ranked_order.sql
var migration068 string

func migrate(ctx context.Context, db *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Serialize migration commands for this database.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(719780326240143)`); err != nil {
			return fmt.Errorf("lock schema migrations: %w", err)
		}
		if _, err := tx.Exec(ctx, migration001); err != nil {
			return fmt.Errorf("migration 001: %w", err)
		}
		version, err := readSchemaVersion(ctx, tx)
		if err != nil {
			return err
		}
		if version == 1 {
			if _, err := tx.Exec(ctx, migration002); err != nil {
				return fmt.Errorf("migration 002: %w", err)
			}
		}
		if version <= 2 {
			if _, err := tx.Exec(ctx, migration003); err != nil {
				return fmt.Errorf("migration 003: %w", err)
			}
		}
		if version <= 3 {
			if _, err := tx.Exec(ctx, migration004); err != nil {
				return fmt.Errorf("migration 004: %w", err)
			}
		}
		if version <= 4 {
			if _, err := tx.Exec(ctx, migration005); err != nil {
				return fmt.Errorf("migration 005: %w", err)
			}
		}
		if version <= 5 {
			if _, err := tx.Exec(ctx, migration006); err != nil {
				return fmt.Errorf("migration 006: %w", err)
			}
		}
		if version <= 6 {
			if _, err := tx.Exec(ctx, migration007); err != nil {
				return fmt.Errorf("migration 007: %w", err)
			}
		}
		if version <= 7 {
			if _, err := tx.Exec(ctx, migration008); err != nil {
				return fmt.Errorf("migration 008: %w", err)
			}
		}
		if version <= 8 {
			if _, err := tx.Exec(ctx, migration009); err != nil {
				return fmt.Errorf("migration 009: %w", err)
			}
		}
		if version <= 9 {
			if _, err := tx.Exec(ctx, migration010); err != nil {
				return fmt.Errorf("migration 010: %w", err)
			}
		}
		if version <= 10 {
			if _, err := tx.Exec(ctx, migration011); err != nil {
				return fmt.Errorf("migration 011: %w", err)
			}
		}
		if version <= 11 {
			if _, err := tx.Exec(ctx, migration012); err != nil {
				return fmt.Errorf("migration 012: %w", err)
			}
		}
		if version <= 12 {
			if _, err := tx.Exec(ctx, migration013); err != nil {
				return fmt.Errorf("migration 013: %w", err)
			}
		}
		if version <= 13 {
			if _, err := tx.Exec(ctx, migration014); err != nil {
				return fmt.Errorf("migration 014: %w", err)
			}
		}
		if version <= 14 {
			if _, err := tx.Exec(ctx, migration015); err != nil {
				return fmt.Errorf("migration 015: %w", err)
			}
		}
		if version <= 15 {
			if _, err := tx.Exec(ctx, migration016); err != nil {
				return fmt.Errorf("migration 016: %w", err)
			}
		}
		if version <= 16 {
			if _, err := tx.Exec(ctx, migration017); err != nil {
				return fmt.Errorf("migration 017: %w", err)
			}
		}
		if version <= 17 {
			if _, err := tx.Exec(ctx, migration018); err != nil {
				return fmt.Errorf("migration 018: %w", err)
			}
		}
		if version <= 18 {
			if _, err := tx.Exec(ctx, migration019); err != nil {
				return fmt.Errorf("migration 019: %w", err)
			}
		}
		if version <= 19 {
			if _, err := tx.Exec(ctx, migration020); err != nil {
				return fmt.Errorf("migration 020: %w", err)
			}
		}
		if version <= 20 {
			if _, err := tx.Exec(ctx, migration021); err != nil {
				return fmt.Errorf("migration 021: %w", err)
			}
		}
		if version <= 21 {
			if _, err := tx.Exec(ctx, migration022); err != nil {
				return fmt.Errorf("migration 022: %w", err)
			}
		}
		if version <= 22 {
			if _, err := tx.Exec(ctx, migration023); err != nil {
				return fmt.Errorf("migration 023: %w", err)
			}
		}
		if version <= 23 {
			if _, err := tx.Exec(ctx, migration024); err != nil {
				return fmt.Errorf("migration 024: %w", err)
			}
		}
		if version <= 24 {
			if _, err := tx.Exec(ctx, migration025); err != nil {
				return fmt.Errorf("migration 025: %w", err)
			}
		}
		if version <= 25 {
			if _, err := tx.Exec(ctx, migration026); err != nil {
				return fmt.Errorf("migration 026: %w", err)
			}
		}
		if version <= 26 {
			if _, err := tx.Exec(ctx, migration027); err != nil {
				return fmt.Errorf("migration 027: %w", err)
			}
		}
		if version <= 27 {
			if _, err := tx.Exec(ctx, migration028); err != nil {
				return fmt.Errorf("migration 028: %w", err)
			}
		}
		if version <= 28 {
			if _, err := tx.Exec(ctx, migration029); err != nil {
				return fmt.Errorf("migration 029: %w", err)
			}
		}
		if version <= 29 {
			if _, err := tx.Exec(ctx, migration030); err != nil {
				return fmt.Errorf("migration 030: %w", err)
			}
		}
		if version <= 30 {
			if _, err := tx.Exec(ctx, migration031); err != nil {
				return fmt.Errorf("migration 031: %w", err)
			}
		}
		if version <= 31 {
			if _, err := tx.Exec(ctx, migration032); err != nil {
				return fmt.Errorf("migration 032: %w", err)
			}
		}
		if version <= 32 {
			if _, err := tx.Exec(ctx, migration033); err != nil {
				return fmt.Errorf("migration 033: %w", err)
			}
		}
		if version <= 33 {
			if _, err := tx.Exec(ctx, migration034); err != nil {
				return fmt.Errorf("migration 034: %w", err)
			}
		}
		if version <= 34 {
			if _, err := tx.Exec(ctx, migration035); err != nil {
				return fmt.Errorf("migration 035: %w", err)
			}
		}
		if version <= 35 {
			if _, err := tx.Exec(ctx, migration036); err != nil {
				return fmt.Errorf("migration 036: %w", err)
			}
		}
		if version <= 36 {
			if _, err := tx.Exec(ctx, migration037); err != nil {
				return fmt.Errorf("migration 037: %w", err)
			}
		}
		if version <= 37 {
			if _, err := tx.Exec(ctx, migration038); err != nil {
				return fmt.Errorf("migration 038: %w", err)
			}
		}
		if version <= 38 {
			if _, err := tx.Exec(ctx, migration039); err != nil {
				return fmt.Errorf("migration 039: %w", err)
			}
		}
		if version <= 39 {
			if _, err := tx.Exec(ctx, migration040); err != nil {
				return fmt.Errorf("migration 040: %w", err)
			}
		}
		if version <= 40 {
			if _, err := tx.Exec(ctx, migration041); err != nil {
				return fmt.Errorf("migration 041: %w", err)
			}
		}
		if version <= 41 {
			if _, err := tx.Exec(ctx, migration042); err != nil {
				return fmt.Errorf("migration 042: %w", err)
			}
		}
		if version <= 42 {
			if _, err := tx.Exec(ctx, migration043); err != nil {
				return fmt.Errorf("migration 043: %w", err)
			}
		}
		if version <= 43 {
			if _, err := tx.Exec(ctx, migration044); err != nil {
				return fmt.Errorf("migration 044: %w", err)
			}
		}
		if version <= 44 {
			if _, err := tx.Exec(ctx, migration045); err != nil {
				return fmt.Errorf("migration 045: %w", err)
			}
		}
		if version <= 45 {
			if _, err := tx.Exec(ctx, migration046); err != nil {
				return fmt.Errorf("migration 046: %w", err)
			}
		}
		if version <= 46 {
			if _, err := tx.Exec(ctx, migration047); err != nil {
				return fmt.Errorf("migration 047: %w", err)
			}
		}
		if version <= 47 {
			if _, err := tx.Exec(ctx, migration048); err != nil {
				return fmt.Errorf("migration 048: %w", err)
			}
		}
		if version <= 48 {
			if _, err := tx.Exec(ctx, migration049); err != nil {
				return fmt.Errorf("migration 049: %w", err)
			}
		}
		if version <= 49 {
			if _, err := tx.Exec(ctx, migration050); err != nil {
				return fmt.Errorf("migration 050: %w", err)
			}
		}
		if version <= 50 {
			if _, err := tx.Exec(ctx, migration051); err != nil {
				return fmt.Errorf("migration 051: %w", err)
			}
		}
		if version <= 51 {
			if _, err := tx.Exec(ctx, migration052); err != nil {
				return fmt.Errorf("migration 052: %w", err)
			}
		}
		if version <= 52 {
			if _, err := tx.Exec(ctx, migration053); err != nil {
				return fmt.Errorf("migration 053: %w", err)
			}
		}
		if version <= 53 {
			if _, err := tx.Exec(ctx, migration054); err != nil {
				return fmt.Errorf("migration 054: %w", err)
			}
		}
		if version <= 54 {
			if _, err := tx.Exec(ctx, migration055); err != nil {
				return fmt.Errorf("migration 055: %w", err)
			}
		}
		if version <= 55 {
			if _, err := tx.Exec(ctx, migration056); err != nil {
				return fmt.Errorf("migration 056: %w", err)
			}
		}
		if version <= 56 {
			if _, err := tx.Exec(ctx, migration057); err != nil {
				return fmt.Errorf("migration 057: %w", err)
			}
		}
		if version <= 57 {
			if _, err := tx.Exec(ctx, migration058); err != nil {
				return fmt.Errorf("migration 058: %w", err)
			}
		}
		if version <= 58 {
			if _, err := tx.Exec(ctx, migration059); err != nil {
				return fmt.Errorf("migration 059: %w", err)
			}
		}
		if version <= 59 {
			if _, err := tx.Exec(ctx, migration060); err != nil {
				return fmt.Errorf("migration 060: %w", err)
			}
		}
		if version <= 60 {
			if _, err := tx.Exec(ctx, migration061); err != nil {
				return fmt.Errorf("migration 061: %w", err)
			}
		}
		if version <= 61 {
			if _, err := tx.Exec(ctx, migration062); err != nil {
				return fmt.Errorf("migration 062: %w", err)
			}
		}
		if version <= 62 {
			if _, err := tx.Exec(ctx, migration063); err != nil {
				return fmt.Errorf("migration 063: %w", err)
			}
		}
		if version <= 63 {
			if _, err := tx.Exec(ctx, migration064); err != nil {
				return fmt.Errorf("migration 064: %w", err)
			}
		}
		if version <= 64 {
			if _, err := tx.Exec(ctx, migration065); err != nil {
				return fmt.Errorf("migration 065: %w", err)
			}
		}
		if version <= 65 {
			if _, err := tx.Exec(ctx, migration066); err != nil {
				return fmt.Errorf("migration 066: %w", err)
			}
		}
		if version <= 66 {
			if _, err := tx.Exec(ctx, migration067); err != nil {
				return fmt.Errorf("migration 067: %w", err)
			}
		}
		if version <= 67 {
			var public bool
			if err := tx.QueryRow(ctx, `SELECT current_schema()='public'`).Scan(&public); err != nil || !public {
				return fmt.Errorf("migration 068 requires isolated public application schema")
			}
			if _, err := tx.Exec(ctx, migration068); err != nil {
				return fmt.Errorf("migration 068: %w", err)
			}
		}
		if err := migrateVoiceOwnerReview(ctx, tx, version); err != nil {
			return err
		}
		if err := migrateRegisteredSchema(ctx, tx, version); err != nil { return err }
		return checkSchema(ctx, tx)
	})
}

type schemaReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readSchemaVersion(ctx context.Context, db schemaReader) (int, error) {
	var version int
	if err := db.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM phara_schema_migrations`).Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

func checkSchema(ctx context.Context, db schemaReader) error {
	version, err := readSchemaVersion(ctx, db)
	if err != nil {
		return err
	}
	if version != schemaVersion {
		return fmt.Errorf("schema version is %d, expected %d", version, schemaVersion)
	}
	return checkRegisteredSchema(ctx, db)
}
