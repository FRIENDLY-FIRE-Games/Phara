package schema73

import (
    "context"
    "os"
    "testing"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
    "phara/internal/platform"
)

func TestProspectiveRegisteredMigrationPair(t *testing.T){
    if os.Getenv("PHARA_QUIET_REGISTRY_FIXTURE")!="1"{t.Skip("exact hosted disposable migration fixture")}
    if os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Fatal("not hosted fixture")}
    ctx,cancel:=context.WithTimeout(t.Context(),20*time.Second);defer cancel()
    open:=func(host,name,user,env string)*pgxpool.Pool{
        t.Helper();cfg,e:=pgxpool.ParseConfig("postgresql://"+user+"@"+host+"/"+name+"?sslmode=disable")
        if e!=nil||cfg.ConnConfig.Host!=host||cfg.ConnConfig.Database!=name||cfg.ConnConfig.User!=user||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
        cfg.ConnConfig.Password=os.Getenv(env);if len(cfg.ConnConfig.Password)!=64{t.Fatal("fixture role credential missing")}
        db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};t.Cleanup(db.Close);return db
    }
    od:=open("postgres","phara","phara","PHARA_PAIR_OWNER_PASSWORD")
    md:=open("messenger-postgres","messenger","phara_messenger","PHARA_PAIR_WRITER_PASSWORD")
    scope:=os.Getenv("PHARA_QUIET_WRITER_SCOPE");if !platform.ValidID(scope){t.Fatal("scope missing")}
    var ready bool
    if e:=od.QueryRow(ctx,`SELECT current_user='phara' AND current_database()='phara' AND (SELECT max(version) FROM phara_schema_migrations)=72 AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND to_regclass('public.phara_quiet_prospective_epochs') IS NULL`).Scan(&ready);e!=nil||!ready{t.Fatal("fresh owner required",e)}
    if e:=md.QueryRow(ctx,`SELECT current_user='phara_messenger' AND current_database()='messenger' AND (SELECT max(version) FROM messenger_schema_migrations)=11 AND to_regclass('public.messenger_quiet_prospective_epochs') IS NULL`).Scan(&ready);e!=nil||!ready{t.Fatal("fresh writer required",e)}
    migrateOwner:=func(pin string)error{return pgx.BeginFunc(ctx,od,func(tx pgx.Tx)error{return MigrateOwnerTx(ctx,tx,pin)})}
    migrateWriter:=func(pin string)error{return pgx.BeginFunc(ctx,md,func(tx pgx.Tx)error{return MigrateMessengerTx(ctx,tx,scope,pin)})}
    if migrateOwner("")==nil||migrateWriter("")==nil{t.Fatal("missing explicit approval accepted")}
    if e:=migrateOwner(OwnerPin);e!=nil{t.Fatal("actual registered owner migration",e)}
    if e:=migrateWriter(MessengerPin);e!=nil{t.Fatal("actual registered messenger migration",e)}
    if e:=CheckOwner(ctx,od);e!=nil{t.Fatal(e)}
    if e:=CheckMessenger(ctx,md,scope);e!=nil{t.Fatal(e)}
    if CheckMessenger(ctx,md,platform.RandomID())==nil{t.Fatal("wrong scope accepted")}
    for _,it:=range []struct{db *pgxpool.Pool;sql string;check func(pgx.Tx)error}{{od,`ALTER TABLE phara_quiet_prospective_epochs ADD COLUMN unexpected integer`,func(tx pgx.Tx)error{return CheckOwnerTx(ctx,tx)}},{md,`ALTER TABLE messenger_quiet_prospective_epochs ADD COLUMN unexpected integer`,func(tx pgx.Tx)error{return CheckMessengerTx(ctx,tx,scope)}}}{
        tx,e:=it.db.Begin(ctx);if e!=nil{t.Fatal(e)}
        if _,e=tx.Exec(ctx,it.sql);e!=nil{t.Fatal(e)}
        if it.check(tx)==nil{t.Fatal("tampered catalogue accepted")}
        if e=tx.Rollback(ctx);e!=nil{t.Fatal(e)}
    }
    if e:=CheckOwner(ctx,od);e!=nil{t.Fatal(e)}
    if e:=CheckMessenger(ctx,md,scope);e!=nil{t.Fatal(e)}
    t.Log("PASS actual exact registered 73/12 migration functions, no approval denied, tampered catalogue refused, no activation")
}
