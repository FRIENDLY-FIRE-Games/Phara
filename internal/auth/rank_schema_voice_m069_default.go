//go:build !phara_voice_m069_review

package auth

import (
	"context"
	_ "embed"
	"errors"
	"github.com/jackc/pgx/v5"
	"phara/internal/schema74"
	"strings"
)

//go:embed voice_m069_catalog_review.query
var rankVoiceM069CatalogQuery string

//go:embed voice_m069_owner_acl.query
var rankVoiceM069OwnerACLQuery string

const rankVoiceM069CatalogPin = "205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3"

// The proposed ordinary OFF release requires the exact additive
// ledger and exact independently measured voice catalog. Original rank guard
// function/trigger/table/ACL metadata checks are unchanged and still execute
// in the same repeatable-read transaction for startup and every request.
func rankGuardForCurrentSchema(ctx context.Context, tx pgx.Tx) (string, error) {
	var version int
	if err := tx.QueryRow(ctx, `SELECT max(version) FROM public.phara_schema_migrations`).Scan(&version); err != nil {
		return "", errors.New("rank review ledger unavailable")
	}
	if version != schema74.OwnerVersion {
		return "", errors.New("rank review exact ledger unavailable")
	}
	if e := schema74.CheckOwnerTx(ctx, tx); e != nil {
		return "", errors.New("rank review measured schema unavailable")
	}
	var hash string
	if err := tx.QueryRow(ctx, rankVoiceM069CatalogQuery).Scan(&hash); err != nil || hash != rankVoiceM069CatalogPin {
		return "", errors.New("rank review voice catalog mismatch")
	}
	if strings.Count(rankVoiceM069OwnerACLQuery, "generate_series(1,69)") != 1 {
		return "", errors.New("rank review voice ACL source drift")
	}
	var acl bool
	if e := tx.QueryRow(ctx, strings.Replace(rankVoiceM069OwnerACLQuery, "generate_series(1,69)", "generate_series(1,74)", 1)).Scan(&acl); e != nil || !acl {
		return "", errors.New("rank review owner ACL mismatch")
	}
	out := rankSchemaGuard
	for _, p := range [][2]string{{"(SELECT count(*) FROM public.phara_schema_migrations)<>68", "(SELECT count(*) FROM public.phara_schema_migrations)<>74"}, {"(SELECT max(version) FROM public.phara_schema_migrations)<>68", "(SELECT max(version) FROM public.phara_schema_migrations)<>74"}, {"generate_series(1,68)", "generate_series(1,74)"}} {
		if strings.Count(out, p[0]) != 1 {
			return "", errors.New("rank review guard source drift")
		}
		out = strings.Replace(out, p[0], p[1], 1)
	}
	return out, nil
}
