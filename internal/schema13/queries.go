// Package schema13 is a review-only exact Messenger M013 admission candidate.
// Ordinary startup, schemaVersion, registry, deploy and capabilities are NOT
// switched by this package. The pin must be measured from an isolated actual PG
// successor before any separately reviewed migration is possible.
package schema13

import (
	"context"
	"embed"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/schema72"
	"phara/internal/schema73"
)

const MessengerVersion = 13
// Independently measured in a disposable PostgreSQL 17.12 loopback cluster:
// exact M012 predecessor and historical quiet pins reproduced before M013;
// successor digest/ACL and rollback confirmed. No registry/activation switch.
const CatalogPin = "247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd"

//go:embed sql/*.query sql/*.sql
var queries embed.FS

func query(name string) (string,error) {
	raw,e:=queries.ReadFile("sql/"+name);if e!=nil{return "",e}
	var lines []string
	for _,line:=range strings.Split(string(raw),"\n"){
		switch strings.TrimSpace(line){case "BEGIN READ ONLY;","COMMIT;","SET LOCAL search_path=pg_catalog;":continue}
		lines=append(lines,line)
	}
	return strings.Join(lines,"\n"),nil
}

// ReviewCandidateDDL returns an inert SQL string for isolated fixture tooling.
// It does not execute, register, approve or activate a migration.
func ReviewCandidateDDL()(string,error){return query("013_discussions.sql")}

type Measurement struct{
	Predecessor string
	Successor string
	Quiet string
}

// MeasureSuccessorTx is read-only catalogue evidence (not admission). It
// verifies actual M012 predecessor projection against the old measured pin,
// all historical quiet authority and exact successor ACL. An unreviewed digest
// is returned exclusively as evidence; caller must never treat it as approval.
func MeasureSuccessorTx(ctx context.Context,tx pgx.Tx,expected string)(Measurement,error){
	var out Measurement
	if tx==nil||!platform.ValidID(expected){return out,fmt.Errorf("M013 measurement unavailable")}
	if _,e:=tx.Exec(ctx,"SET LOCAL search_path=pg_catalog");e!=nil{return out,e}
	var ok bool
	if e:=tx.QueryRow(ctx,`SELECT (SELECT count(*) FROM public.messenger_platform_config)=1 AND EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope=$1::uuid)`,expected).Scan(&ok);e!=nil||!ok{return out,fmt.Errorf("M013 scope mismatch")}
	q,e:=query("messenger-catalog13.query");if e!=nil{return out,e}
	if e=tx.QueryRow(ctx,q).Scan(&out.Predecessor,&out.Successor);e!=nil||out.Predecessor!=schema73.MessengerPin||!validPin(out.Successor){return out,fmt.Errorf("M013 complete predecessor/successor catalogue mismatch")}
	q,e=query("messenger-quiet-catalog13.query");if e!=nil{return out,e}
	if e=tx.QueryRow(ctx,q).Scan(&out.Quiet);e!=nil||out.Quiet!=schema72.MessengerPin{return out,fmt.Errorf("M013 historical quiet catalogue mismatch")}
	q,e=query("messenger-acl13.query");if e!=nil{return out,e}
	if e=tx.QueryRow(ctx,q).Scan(&ok);e!=nil||!ok{return out,fmt.Errorf("M013 exact ordinary ACL mismatch")}
	if _,e=tx.Exec(ctx,"SET LOCAL search_path=public,pg_catalog");e!=nil{return out,e}
	return out,nil
}
func validPin(value string)bool{if len(value)!=64{return false};for _,r:=range value{if !((r>='0'&&r<='9')||(r>='a'&&r<='f')){return false}};return true}

func CheckTx(ctx context.Context,tx pgx.Tx,expected string)error{
	if !validPin(CatalogPin){return fmt.Errorf("M013 independently measured catalogue pin unavailable")}
	got,e:=MeasureSuccessorTx(ctx,tx,expected);if e!=nil{return e}
	if got.Successor!=CatalogPin{return fmt.Errorf("M013 exact successor pin mismatch")}
	return nil
}
type beginner interface{BeginTx(context.Context,pgx.TxOptions)(pgx.Tx,error)}
func Check(ctx context.Context,db beginner,expected string)error{
	if db==nil{return fmt.Errorf("M013 DB unavailable")}
	return pgx.BeginTxFunc(ctx,db,pgx.TxOptions{AccessMode:pgx.ReadOnly,IsoLevel:pgx.RepeatableRead},func(tx pgx.Tx)error{return CheckTx(ctx,tx,expected)})
}

// MigrateTx remains unregistered; refuses missing/wrong measured approval.
// Future ordinary callers must separately bind protected paired
// maintenance/backup-restore proof; pin alone never authorizes activation.
func MigrateTx(ctx context.Context,tx pgx.Tx,expected,approval string)error{
	if tx==nil||!validPin(CatalogPin)||approval!=CatalogPin{return fmt.Errorf("M013 requires independently measured pin and separately reviewed maintenance approval")}
	if _,e:=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(719780326240991)");e!=nil{return e}
	if e:=schema73.CheckMessengerTx(ctx,tx,expected);e!=nil{return e}
	if _,e:=tx.Exec(ctx,"SELECT set_config('phara.discussions_m013.expected_scope',$1,true)",expected);e!=nil{return e}
	ddl,e:=ReviewCandidateDDL();if e!=nil{return e}
	if _,e=tx.Exec(ctx,ddl);e!=nil{return e}
	return CheckTx(ctx,tx,expected)
}
