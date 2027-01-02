//go:build !phara_voice_m069_review

package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/schema73"
	"phara/internal/schema74"
	"phara/internal/schema75"
)

func TestPasswordPolicyM074HostedReview(t *testing.T) {
	if os.Getenv("PHARA_PASSWORD_POLICY_FIXTURE")!="1" {t.Skip("requires separate fresh hosted disposable M073 owner fixture")}
	if os.Getenv("GITHUB_ACTIONS")!="true" || os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted" {t.Fatal("not hosted fixture")}
	ctx,cancel:=context.WithTimeout(t.Context(),40*time.Second);defer cancel()
	cfg,err:=pgxpool.ParseConfig("postgresql://phara@postgres/phara?sslmode=disable")
	if err!=nil || cfg.ConnConfig.Host!="postgres" || cfg.ConnConfig.Database!="phara" || cfg.ConnConfig.User!="phara" || len(cfg.ConnConfig.Fallbacks)!=0 {t.Fatal("fixture config mismatch",err)}
	cfg.ConnConfig.Password=os.Getenv("PHARA_PAIR_OWNER_PASSWORD")
	if len(cfg.ConnConfig.Password)!=64 {t.Fatal("fixture credential missing")}
	db,err:=pgxpool.NewWithConfig(ctx,cfg);if err!=nil {t.Fatal(err)};defer db.Close()
	if err=schema73.CheckOwner(ctx,db);err!=nil {t.Fatal("exact M073 required",err)}
	var empty bool
	if err=db.QueryRow(ctx,`SELECT NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='public.phara_auth_settings'::regclass AND attname='password_min_length' AND NOT attisdropped)`).Scan(&empty);err!=nil || !empty {t.Fatal("fresh synthetic owner required",err)}
	token:=func(n byte)string {b:=make([]byte,32);b[0]=n;return base64.RawURLEncoding.EncodeToString(b)}
	hash:=func(raw string)[]byte {b:=sha256.Sum256([]byte(raw));return b[:]}
	exec:=func(q string,args ...any){t.Helper();if _,e:=db.Exec(ctx,q,args...);e!=nil{t.Fatal(e)}}
	var admin,member int64
	if err=db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES('password-policy-admin@example.test',now(),'',true) RETURNING id`).Scan(&admin);err!=nil{t.Fatal(err)}
	if err=db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activation_hash,activation_expires_at) VALUES('password-policy-member@example.test',$1,now()+interval '1 hour') RETURNING id`,hash(token(1))).Scan(&member);err!=nil{t.Fatal(err)}
	adminToken,memberToken:=token(2),token(3)
	exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,now()+interval '1 hour',true)`,hash(adminToken),admin)
	const origin="http://127.0.0.1:8080"
	app,err:=auth.New(db,origin,base64.StdEncoding.EncodeToString(make([]byte,32)));if err!=nil{t.Fatal(err)}
	mux:=http.NewServeMux();app.Register(mux);app.RegisterAccountMail(ctx,mux,auth.SMTP{})
	request:=func(method,path,body,cookie,requestOrigin string,want int)map[string]any{
		t.Helper()
		r:=httptest.NewRequestWithContext(ctx,method,origin+path,strings.NewReader(body));r.Header.Set("Content-Type","application/json")
		r.Header.Set("Origin",requestOrigin)
		if cookie!="" {r.AddCookie(&http.Cookie{Name:"phara_session",Value:cookie})}
		w:=httptest.NewRecorder();mux.ServeHTTP(w,r)
		if w.Code!=want{t.Fatalf("%s %s => %d want %d: %s",method,path,w.Code,want,w.Body)}
		var response map[string]any;if e:=json.Unmarshal(w.Body.Bytes(),&response);e!=nil{t.Fatal(e)}
		return response
	}
	checkPolicy:=func(response map[string]any,minimum int,configurable *bool){
		t.Helper()
		if response["minimumLength"]!=float64(minimum){t.Fatal("wrong policy",response)}
		if configurable!=nil && response["configurable"]!=*configurable{t.Fatal("wrong configuration availability",response)}
	}
	const public="/api/auth/password-policy"
	const settings="/api/auth/admin/password-policy"
	off,on:=false,true
	checkPolicy(request("GET",public,"","",origin,200),15,nil)
	checkPolicy(request("GET",settings,"",adminToken,origin,200),15,&off)
	request("PUT",settings,`{"minimumLength":8}`,adminToken,origin,409)
	activate:=func(raw,password string,want int)map[string]any{return request("POST","/api/auth/activate",fmt.Sprintf(`{"token":%q,"password":%q}`,raw,password),"",origin,want)}
	checkPolicy(activate(token(1),"12345678901234",400),15,nil)
	oldPassword:="123456789012345";activate(token(1),oldPassword,200)
	exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,now()+interval '1 hour',false)`,hash(memberToken),member)
	if checkSchema(ctx,db)==nil {t.Fatal("new runtime admitted M073")}
	t.Setenv("PHARA_WORKSPACE_M075_APPROVAL",schema75.MigrationPin)
	for _,bad:=range []string{"","true",schema73.OwnerPin} {
		t.Setenv("PHARA_WORKSPACE_M074_APPROVAL",bad)
		if requireVoiceM069MigrationApproval(ctx,db)==nil || migrate(ctx,db)==nil {t.Fatal("unapproved migration succeeded")}
		if err=schema73.CheckOwner(ctx,db);err!=nil{t.Fatal(err)}
	}
	t.Setenv("PHARA_WORKSPACE_M074_APPROVAL",schema74.MigrationPin)
	if err=requireVoiceM069MigrationApproval(ctx,db);err!=nil{t.Fatal("guarded M074 preflight",err)}
	if err=migrate(ctx,db);err!=nil{t.Fatal("guarded ordinary M074 migration",err)}
	t.Setenv("PHARA_WORKSPACE_M074_APPROVAL","")
	t.Setenv("PHARA_WORKSPACE_M075_APPROVAL","")
	if err=requireVoiceM069MigrationApproval(ctx,db);err!=nil{t.Fatal("idempotent M074 preflight",err)}
	if err=migrate(ctx,db);err!=nil{t.Fatal("idempotent M074 migrate",err)}
	if err=checkSchema(ctx,db);err!=nil{t.Fatal("ordinary current readiness",err)}
	if schema73.CheckOwner(ctx,db)==nil{t.Fatal("old exact readiness accepted M074")}
	if err=auth.CheckRankedSchema(ctx,db);err!=nil{t.Fatal("rank current readiness",err)}
	if err=app.EnableVisualBoardRead(ctx);err!=nil{t.Fatal("Board read",err)}
	if err=app.EnableVisualBoardComments(ctx);err!=nil{t.Fatal("Board comments",err)}
	if err=app.EnableVisualBoardLive(ctx);err!=nil{t.Fatal("Board live",err)}
	if err=app.ConfigureOrdinaryPresence(ctx,"1");err!=nil{t.Fatal("Presence current readiness",err)}

	check:=func()error{return pgx.BeginTxFunc(ctx,db,pgx.TxOptions{AccessMode:pgx.ReadOnly},func(tx pgx.Tx)error{return schema75.CheckOwnerTx(ctx,tx)})}
	if err=check();err!=nil{t.Fatal(err)}
	checkPolicy(request("GET",settings,"",adminToken,origin,200),15,&on)
	request("GET",settings,"","",origin,401)
	request("GET",settings,"",memberToken,origin,403)
	request("PUT",settings,`{"minimumLength":8}`,memberToken,origin,403)
	request("PUT",settings,`{"minimumLength":8}`,adminToken,"http://example.test",403)
	for _,body:=range []string{`{"minimumLength":7}`,`{"minimumLength":257}`,`{"minimumLength":8.5}`,`{"minimumLength":"8"}`,`{}`,`{"minimumLength":8,"other":true}`}{
		request("PUT",settings,body,adminToken,origin,400)
	}
	set:=func(n int){t.Helper();checkPolicy(request("PUT",settings,fmt.Sprintf(`{"minimumLength":%d}`,n),adminToken,origin,200),n,&on)}
	set(256)
	// Existing passwords remain valid after the policy increases.
	login:=func(email,password string,want int){t.Helper();request("POST","/api/auth/login",fmt.Sprintf(`{"email":%q,"password":%q}`,email,password),"",origin,want)}
	login("password-policy-member@example.test",oldPassword,200)
	var invited,registered int64
	if err=db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activation_hash,activation_expires_at) VALUES('password-policy-invited@example.test',$1,now()+interval '1 hour') RETURNING id`,hash(token(4))).Scan(&invited);err!=nil{t.Fatal(err)}
	checkPolicy(activate(token(4),strings.Repeat("a",255),400),256,nil)
	activate(token(4),strings.Repeat("a",256),200)
	set(8)
	exec(`INSERT INTO phara_registration_domains(domain) VALUES('example.test')`)
	if err=db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activation_hash,activation_expires_at,registration_domain) VALUES('password-policy-registered@example.test',$1,now()+interval '1 hour','example.test') RETURNING id`,hash(token(5))).Scan(&registered);err!=nil{t.Fatal(err)}
	checkPolicy(activate(token(5),"1234567",400),8,nil)
	activate(token(5),"12345678",200)
	login("password-policy-registered@example.test","12345678",200)
	// All links for password recovery (including administrator-requested links)
	// use the identical completion endpoint and locked settings row.
	resetToken:=token(6)
	exec(`INSERT INTO phara_account_recovery(account_id,kind,token_hash,issued_at,expires_at) VALUES($1,'password',$2,now(),now()+interval '1 hour')`,member,hash(resetToken))
	set(20)
	reset:=func(password string,want int)map[string]any{return request("POST","/api/auth/password-reset/complete",fmt.Sprintf(`{"token":%q,"password":%q,"confirmation":%q}`,resetToken,password,password),"",origin,want)}
	checkPolicy(reset("1234567890123456789",400),20,nil)
	reset("12345678901234567890",200)
	login("password-policy-member@example.test","12345678901234567890",200)
	checkPolicy(request("GET",public,"","",origin,200),20,nil)
	// Recreate the service to demonstrate database persistence, not process cache.
	app,err=auth.New(db,origin,base64.StdEncoding.EncodeToString(make([]byte,32)));if err!=nil{t.Fatal(err)}
	mux=http.NewServeMux();app.Register(mux)
	checkPolicy(request("GET",settings,"",adminToken,origin,200),20,&on)
	var auditCount int
	if err=db.QueryRow(ctx,`SELECT count(*) FROM phara_audit_events WHERE action='settings.password-minimum' AND actor_id=$1`,admin).Scan(&auditCount);err!=nil||auditCount!=3 {t.Fatal("audit count",auditCount,err)}
	if err=check();err!=nil{t.Fatal(err)}
	t.Log("PASS M073 compatibility, exact M074 ordinary migration, Board rank Presence readiness, admin authorization, origin, boundaries, invite/self-registration activation, password reset, unchanged login, DB persistence and audit")
}
