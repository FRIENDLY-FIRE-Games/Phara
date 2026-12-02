package main

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const schemaVersion = 16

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
	return nil
}
