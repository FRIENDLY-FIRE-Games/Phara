// Package schema73 contains the exact measured successor admission and
// guarded migration functions. Ordinary startup, deployment and feature
// capability are not switched by this package alone.
package schema73

import (
    "context"
    "embed"
    "fmt"
    "strings"

    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
    "phara/internal/schema71"
    "phara/internal/schema72"
    "phara/internal/schema11"
)

const OwnerVersion=73
const MessengerVersion=12
const OwnerPin="be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78"
const MessengerPin="3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85"

//go:embed sql/*.query sql/*.sql
var queries embed.FS

func query(name string)(string,error){
    raw,e:=queries.ReadFile("sql/"+name);if e!=nil{return "",e}
    var lines []string
    for _,line:=range strings.Split(string(raw),"\n"){
        switch strings.TrimSpace(line){case "BEGIN READ ONLY;","COMMIT;","SET LOCAL search_path=pg_catalog;":continue}
        lines=append(lines,line)
    };return strings.Join(lines,"\n"),nil
}
func scope(ctx context.Context,tx pgx.Tx,public bool)error{
    q:="SET LOCAL search_path=pg_catalog";if public{q="SET LOCAL search_path=public,pg_catalog"}
    _,e:=tx.Exec(ctx,q);return e
}
func digest(ctx context.Context,tx pgx.Tx,name,pin string)error{
    q,e:=query(name);if e!=nil{return e}
    var actual string;if e=tx.QueryRow(ctx,q).Scan(&actual);e!=nil||actual!=pin{return fmt.Errorf("schema73 exact catalogue mismatch: %s",name)}
    return nil
}
func acl(ctx context.Context,tx pgx.Tx,name string)error{
    q,e:=query(name);if e!=nil{return e}
    var valid bool;if e=tx.QueryRow(ctx,q).Scan(&valid);e!=nil||!valid{return fmt.Errorf("schema73 exact ACL mismatch: %s",name)}
    return nil
}
func CheckOwnerTx(ctx context.Context,tx pgx.Tx)error{
    if tx==nil{return fmt.Errorf("schema73 owner transaction unavailable")}
    if e:=scope(ctx,tx,true);e!=nil{return e}
    if e:=digest(ctx,tx,"prior-voice-m069-catalog.query",schema71.VoicePin);e!=nil{return e}
    if e:=acl(ctx,tx,"voice-target73-acl.query");e!=nil{return e}
    if e:=scope(ctx,tx,false);e!=nil{return e}
    q,e:=query("historical-target73-acl.query");if e!=nil{return e};if _,e=tx.Exec(ctx,q);e!=nil{return fmt.Errorf("schema73 historical ACL mismatch: %w",e)}
    if e=digest(ctx,tx,"prior-board-target-catalog.query",schema71.BoardPin);e!=nil{return e}
    if e=acl(ctx,tx,"board-target73-acl.query");e!=nil{return e}
    if e=digest(ctx,tx,"owner-catalog73.query",OwnerPin);e!=nil{return e}
    return scope(ctx,tx,true)
}
func CheckMessengerTx(ctx context.Context,tx pgx.Tx,expected string)error{
    if tx==nil||!platform.ValidID(expected){return fmt.Errorf("schema12 exact admission unavailable")}
    if e:=scope(ctx,tx,false);e!=nil{return e}
    var valid bool
    if e:=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope=$1::uuid)`,expected).Scan(&valid);e!=nil||!valid{return fmt.Errorf("schema12 scope mismatch")}
    if e:=digest(ctx,tx,"messenger-catalog12.query",MessengerPin);e!=nil{return e}
    if e:=digest(ctx,tx,"messenger-quiet-catalog12.query",schema72.MessengerPin);e!=nil{return e}
    if e:=acl(ctx,tx,"messenger-acl12.query");e!=nil{return e}
    return scope(ctx,tx,true)
}
type beginner interface{BeginTx(context.Context,pgx.TxOptions)(pgx.Tx,error)}
func CheckOwner(ctx context.Context,db beginner)error{
    if db==nil{return fmt.Errorf("schema73 owner DB unavailable")}
    return pgx.BeginTxFunc(ctx,db,pgx.TxOptions{AccessMode:pgx.ReadOnly,IsoLevel:pgx.RepeatableRead},func(tx pgx.Tx)error{return CheckOwnerTx(ctx,tx)})
}
func CheckMessenger(ctx context.Context,db beginner,expected string)error{
    if db==nil{return fmt.Errorf("schema12 writer DB unavailable")}
    return pgx.BeginTxFunc(ctx,db,pgx.TxOptions{AccessMode:pgx.ReadOnly,IsoLevel:pgx.RepeatableRead},func(tx pgx.Tx)error{return CheckMessengerTx(ctx,tx,expected)})
}
// Ordinary caller must also bind protected paired maintenance proof;
// exact pin alone is not consent or permission to activate delivery.
func MigrateOwnerTx(ctx context.Context,tx pgx.Tx,approval string)error{
    if tx==nil||approval!=OwnerPin{return fmt.Errorf("M073 requires reviewed paired maintenance approval")}
    if e:=schema72.CheckOwnerTx(ctx,tx);e!=nil{return e}
    q,e:=query("073_quiet_prospective_owner.sql");if e!=nil{return e}
    if _,e=tx.Exec(ctx,q);e!=nil{return e}
    return CheckOwnerTx(ctx,tx)
}
func MigrateMessengerTx(ctx context.Context,tx pgx.Tx,expected,approval string)error{
    if tx==nil||approval!=MessengerPin{return fmt.Errorf("M012 requires reviewed paired maintenance approval")}
    if e:=schema11.CheckTx(ctx,tx,expected);e!=nil{return e}
    q,e:=query("012_quiet_prospective_messenger.sql");if e!=nil{return e}
    if _,e=tx.Exec(ctx,q);e!=nil{return e}
    return CheckMessengerTx(ctx,tx,expected)
}
