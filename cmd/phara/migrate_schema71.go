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

//go:embed migrations/070_presence_status.sql
var migration070Presence string

//go:embed migrations/071_visual_board_r0.sql
var migration071Board string

//go:embed migrations/072_quiet_authority.sql
var migration072Quiet string

func requireProspectiveApproval() error {
	if os.Getenv("PHARA_WORKSPACE_M073_APPROVAL") != schema73.OwnerPin {
		return fmt.Errorf("M073 migration requires separately reviewed paired maintenance approval")
	}
	return nil
}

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
func requirePasswordPolicyApproval() error {
	if os.Getenv("PHARA_WORKSPACE_M074_APPROVAL") != schema74.MigrationPin {
		return fmt.Errorf("M074 migration requires separately reviewed maintenance approval")
	}
	return nil
}

func requireCalendarApproval() error {
	if os.Getenv("PHARA_WORKSPACE_M075_APPROVAL") != schema75.MigrationPin {
		return fmt.Errorf("M075 migration requires separately reviewed maintenance approval")
	}
	return nil
}

func migrateRegisteredSchema(ctx context.Context, tx pgx.Tx, version int) error {
	if version == schema75.OwnerVersion {
		return schema75.CheckOwnerTx(ctx, tx)
	}
	if err := requireCalendarApproval(); err != nil {
		return err
	}
	if version != schema74.OwnerVersion {
		if err := migrateThroughPasswordPolicy(ctx, tx, version); err != nil {
			return err
		}
	}
	return schema75.MigrateOwnerTx(ctx, tx, os.Getenv("PHARA_WORKSPACE_M075_APPROVAL"))
}

func migrateThroughPasswordPolicy(ctx context.Context, tx pgx.Tx, version int) error {
	if err := requirePasswordPolicyApproval(); err != nil {return err}
	if version == schema73.OwnerVersion {
		return migratePasswordPolicy74(ctx, tx)
	}
	if err := requireProspectiveApproval(); err != nil {
		return err
	}
	if version == schema72.OwnerVersion {
		return migrateProspectiveThenPasswordPolicy(ctx, tx)
	}
	if err := requireQuietApproval(); err != nil {
		return err
	}
	if version == schema71.Version {
		return migrateQuietThenProspective(ctx, tx)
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
	return migrateQuietThenProspective(ctx, tx)
}
func migrateProspective73(ctx context.Context, tx pgx.Tx) error {
	if err := requireProspectiveApproval(); err != nil {
		return err
	}
	return schema73.MigrateOwnerTx(ctx, tx, os.Getenv("PHARA_WORKSPACE_M073_APPROVAL"))
}
func migratePasswordPolicy74(ctx context.Context, tx pgx.Tx) error {
	if err := requirePasswordPolicyApproval(); err != nil {return err}
	return schema74.MigrateOwnerTx(ctx, tx, os.Getenv("PHARA_WORKSPACE_M074_APPROVAL"))
}

func migrateProspectiveThenPasswordPolicy(ctx context.Context, tx pgx.Tx) error {
	if err := migrateProspective73(ctx, tx); err != nil {return err}
	return migratePasswordPolicy74(ctx, tx)
}

func migrateQuietThenProspective(ctx context.Context, tx pgx.Tx) error {
	if err := migrateQuiet72(ctx, tx); err != nil {
		return err
	}
	return migrateProspectiveThenPasswordPolicy(ctx, tx)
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
	if tx, ok := db.(pgx.Tx); ok {
		return schema75.CheckOwnerTx(ctx, tx)
	}
	if conn, ok := db.(interface {
		BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
	}); ok {
		return schema75.CheckOwner(ctx, conn)
	}
	return fmt.Errorf("schema75 admission transaction unavailable")
}
