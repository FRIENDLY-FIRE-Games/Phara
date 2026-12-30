//go:build !phara_voice_m069_review

package main

import (
	"context"
	_ "embed"
	"fmt"
	"github.com/jackc/pgx/v5"
	"os"
	"phara/internal/schema71"
)

//go:embed migrations/070_presence_status.sql
var migration070Presence string

//go:embed migrations/071_visual_board_r0.sql
var migration071Board string

func requireGroupedApproval() error {
	if os.Getenv("PHARA_WORKSPACE_M070_APPROVAL") != schema71.PresencePin || os.Getenv("PHARA_WORKSPACE_M071_APPROVAL") != schema71.BoardPin {
		return fmt.Errorf("M070/M071 grouped migration requires separately reviewed maintenance approval")
	}
	return nil
}
func migrateRegisteredSchema(ctx context.Context, tx pgx.Tx, version int) error {
	if version == schema71.Version {
		return schema71.CheckTx(ctx, tx)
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
	return schema71.CheckTx(ctx, tx)
}
func checkRegisteredSchema(ctx context.Context, db schemaReader) error {
	return schema71.Check(ctx, db)
}
