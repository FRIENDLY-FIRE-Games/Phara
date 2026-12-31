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
)

//go:embed migrations/070_presence_status.sql
var migration070Presence string

//go:embed migrations/071_visual_board_r0.sql
var migration071Board string

//go:embed migrations/072_quiet_authority.sql
var migration072Quiet string

func requireQuietApproval() error {
	if os.Getenv("PHARA_WORKSPACE_M072_APPROVAL") != schema72.OwnerPin {
		return fmt.Errorf("M072 quiet migration requires separately reviewed paired maintenance approval")
	}
	return nil
}

func requireGroupedApproval() error {
	if os.Getenv("PHARA_WORKSPACE_M070_APPROVAL") != schema71.PresencePin || os.Getenv("PHARA_WORKSPACE_M071_APPROVAL") != schema71.BoardPin {
		return fmt.Errorf("M070/M071 grouped migration requires separately reviewed maintenance approval")
	}
	return nil
}
func migrateRegisteredSchema(ctx context.Context, tx pgx.Tx, version int) error {
	if version == schema72.OwnerVersion {
		return schema72.CheckOwnerTx(ctx, tx)
	}
	if err := requireQuietApproval(); err != nil {
		return err
	}
	if version == schema71.Version {
		return migrateQuiet72(ctx, tx)
	}
	if version > 69 {
		return fmt.Errorf("M070/M071 refuses partial or newer ledger")
	}
	if err := schema71.CheckPredecessor(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, migration070Presence); err != nil {
		return fmt.Errorf("migration 070: %w", err)
	}
	if err := schema71.CheckPresenceStep(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, migration071Board); err != nil {
		return fmt.Errorf("migration 071: %w", err)
	}
	return migrateQuiet72(ctx, tx)
}
func migrateQuiet72(ctx context.Context, tx pgx.Tx) error {
	if err := requireQuietApproval(); err != nil {
		return err
	}
	if err := schema72.CheckOwnerPredecessor(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, migration072Quiet); err != nil {
		return fmt.Errorf("migration 072: %w", err)
	}
	return schema72.CheckOwnerTx(ctx, tx)
}
func checkRegisteredSchema(ctx context.Context, db schemaReader) error {
	return schema72.CheckOwner(ctx, db)
}
