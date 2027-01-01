// Package schema74 is the separately reviewed owner migration candidate.
// It does not change ordinary schema73 admission or execute migrations itself.
package schema74

import (
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"phara/internal/schema71"
	"phara/internal/schema73"
)

const OwnerVersion = 74
const MigrationPin = "f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149"

//go:embed sql/*.query sql/*.sql
var queries embed.FS

func query(name string) (string,error) {
	raw, err := queries.ReadFile("sql/"+name)
	if err != nil {return "",err}
	var lines []string
	for _, line := range strings.Split(string(raw),"\n") {
		switch strings.TrimSpace(line) {
		case "BEGIN READ ONLY;", "COMMIT;", "SET LOCAL search_path=pg_catalog;":
			continue
		}
		lines=append(lines,line)
	}
	return strings.Join(lines,"\n"),nil
}

func digest(ctx context.Context, tx pgx.Tx, name, pin string) error {
	q, err:=query(name); if err!=nil{return err}
	var actual string
	if err=tx.QueryRow(ctx,q).Scan(&actual);err!=nil || actual!=pin{return fmt.Errorf("schema74 catalogue mismatch: %s",name)}
	return nil
}
func acl(ctx context.Context, tx pgx.Tx, name string) error {
	q,err:=query(name);if err!=nil{return err}
	var valid bool
	if err=tx.QueryRow(ctx,q).Scan(&valid);err!=nil || !valid{return fmt.Errorf("schema74 ACL mismatch: %s",name)}
	return nil
}

// CheckOwnerTx verifies all the previous exact admission checks with only the
// successor ledger expectations changed, plus the new auth settings column.
func CheckOwnerTx(ctx context.Context, tx pgx.Tx) error {
	if tx==nil{return fmt.Errorf("schema74 owner transaction unavailable")}
	if _,err:=tx.Exec(ctx,"SET LOCAL search_path=public,pg_catalog");err!=nil{return err}
	if err:=digest(ctx,tx,"prior-voice-m069-catalog.query",schema71.VoicePin);err!=nil{return err}
	if err:=acl(ctx,tx,"voice-target74-acl.query");err!=nil{return err}
	if _,err:=tx.Exec(ctx,"SET LOCAL search_path=pg_catalog");err!=nil{return err}
	q,err:=query("historical-target74-acl.query");if err!=nil{return err}
	if _,err=tx.Exec(ctx,q);err!=nil{return err}
	if err=digest(ctx,tx,"prior-board-target-catalog.query",schema71.BoardPin);err!=nil{return err}
	if err=acl(ctx,tx,"board-target74-acl.query");err!=nil{return err}
	if err=digest(ctx,tx,"owner-catalog74.query",schema73.OwnerPin);err!=nil{return err}
	if err=acl(ctx,tx,"auth-settings74.query");err!=nil{return err}
	_,err=tx.Exec(ctx,"SET LOCAL search_path=public,pg_catalog")
	return err
}

type beginner interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

func CheckOwner(ctx context.Context, db beginner) error {
	if db == nil { return fmt.Errorf("schema74 owner DB unavailable") }
	return pgx.BeginTxFunc(ctx, db, pgx.TxOptions{AccessMode:pgx.ReadOnly,IsoLevel:pgx.RepeatableRead},func(tx pgx.Tx)error{return CheckOwnerTx(ctx,tx)})
}

func MigrateOwnerTx(ctx context.Context,tx pgx.Tx,approval string) error {
	if tx==nil || approval!=MigrationPin {return fmt.Errorf("M074 requires separately reviewed maintenance approval")}
	if _,err:=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(719780326240143)");err!=nil{return err}
	if err:=schema73.CheckOwnerTx(ctx,tx);err!=nil{return err}
	raw,err:=queries.ReadFile("sql/074_password_policy.sql");if err!=nil{return err}
	if fmt.Sprintf("%x",sha256.Sum256(raw))!=MigrationPin{return fmt.Errorf("M074 migration bytes mismatch")}
	if _,err=tx.Exec(ctx,string(raw));err!=nil{return err}
	return CheckOwnerTx(ctx,tx)
}
