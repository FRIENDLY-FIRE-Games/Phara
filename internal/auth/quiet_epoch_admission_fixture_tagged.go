//go:build phara_quiet_pair_fixture

package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
	"phara/internal/schema75"
)
type QuietEpochAdmissionFixture struct{
	Scope,Incarnation,PriorIncarnation,Predecessor string
	Actor int64
	Generation int64
	s *Service
	config prospectiveEpochOwnerConfig
	sessionHash,secret []byte
	password,sessionToken string
}
func NewQuietEpochAdmissionFixture(ctx context.Context,db *pgxpool.Pool,tickets platform.Verifier,witness ed25519.PrivateKey,permit ed25519.PublicKey,owner ed25519.PrivateKey,writer [32]byte,release [32]byte,epoch string)(QuietEpochAdmissionFixture,error){
	return newQuietEpochAdmissionFixture(ctx,db,tickets,witness,permit,owner,writer,release,epoch,false)
}
func NewQuietVirginEpochAdmissionFixture(ctx context.Context,db *pgxpool.Pool,tickets platform.Verifier,witness ed25519.PrivateKey,permit ed25519.PublicKey,owner ed25519.PrivateKey,writer [32]byte,release [32]byte,epoch string)(QuietEpochAdmissionFixture,error){
	return newQuietEpochAdmissionFixture(ctx,db,tickets,witness,permit,owner,writer,release,epoch,true)
}
func newQuietEpochAdmissionFixture(ctx context.Context,db *pgxpool.Pool,tickets platform.Verifier,witness ed25519.PrivateKey,permit ed25519.PublicKey,owner ed25519.PrivateKey,writer [32]byte,release [32]byte,epoch string,virgin bool)(QuietEpochAdmissionFixture,error){
	var f QuietEpochAdmissionFixture
	gate:="PHARA_QUIET_EPOCH_PAIR_FIXTURE";if virgin{gate="PHARA_QUIET_VIRGIN_PAIR_FIXTURE"}
	if os.Getenv(gate)!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||db==nil{return f,errProspectivePolicy}
	var ready bool
	if e:=db.QueryRow(ctx,"SELECT current_user='phara' AND current_database()='phara' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND to_regclass('public.quiet_owner_synthetic_fixture') IS NULL AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM phara_draft_quiet_fence_context) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled)").Scan(&ready);e!=nil||!ready{return f,errProspectivePolicy}
	if e:=schema75.CheckOwner(ctx,db);e!=nil{return f,e}
	if e:=db.QueryRow(ctx,"SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open'").Scan(&f.Scope,&f.Incarnation);e!=nil||f.Scope!=tickets.Scope{return f,errProspectivePolicy}
	s,e:=New(db,"http://127.0.0.1:8080",base64.StdEncoding.EncodeToString(make([]byte,32)));if e!=nil{return f,e};f.s=s
	f.password="Synthetic long epoch approval password!"
	hash,e:=newPassword(f.password);if e!=nil{return f,e};defer clear(hash)
	f.secret=bytes.Repeat([]byte{77},20)
	const email="epoch-owner@example.test"
	sealed:=s.secrets.Seal(nil,nil,f.secret,[]byte(email));defer clear(sealed)
	if e=db.QueryRow(ctx,"INSERT INTO phara_accounts(email,activated_at,totp_secret,password_hash,is_first_admin,last_totp_step) VALUES($1,clock_timestamp(),$2,$3,true,-1) RETURNING id",email,sealed,hash).Scan(&f.Actor);e!=nil{return f,e}
	f.sessionToken,f.sessionHash=newToken();f.PriorIncarnation=platform.RandomID();f.Predecessor=platform.RandomID();f.Generation=9
	for index,q:=range []struct{sql string;args []any}{
		{"INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1,true)",[]any{f.sessionHash,f.Actor,platform.RandomID()}},
		{"INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,'available')",[]any{f.Actor}},
		{"INSERT INTO phara_draft_quiet_fence_context VALUES(true,$1,$2,$3,'unknown')",[]any{f.Scope,f.PriorIncarnation,f.Generation}},
		{"INSERT INTO phara_draft_quiet_fence_outbox(event_id,server_scope,incarnation,kind,recipient_id,generation,drain_state,drain_terminal_at) VALUES($1,$2,$3,'global',0,$4,'unconfirmed',clock_timestamp())",[]any{f.Predecessor,f.Scope,f.PriorIncarnation,f.Generation}},
	}{if virgin&&index>=2{continue};if _,e=db.Exec(ctx,q.sql,q.args...);e!=nil{return f,e}}
	f.config=prospectiveEpochOwnerConfig{Ring:prospectiveRingReceiverOwnerConfig{Scope:f.Scope,Incarnation:f.Incarnation,DeliveryEpoch:epoch,Tickets:tickets,SigningKey:witness},PermitKey:permit,OwnerKey:owner,WriterKey:writer,ReleaseDigest:release}
	return f,nil
}
// The prepared challenge type stays private outside tagged fixture call
// sites; closures hold it, including session binding, only in owner fixture.
type QuietEpochPreparedFixture struct{
	Seed quietdelivery.ProspectiveFenceSeed
	prepared prospectiveEpochPrepared
}
func(f QuietEpochAdmissionFixture) Prepare(ctx context.Context,c quietdelivery.ProspectiveEpochClosure,sig []byte)(QuietEpochPreparedFixture,error){p,e:=f.s.prepareProspectiveEpochReview(ctx,f.config,c,sig,f.Actor,f.sessionHash);return QuietEpochPreparedFixture{Seed:p.Seed,prepared:p},e}
func(f QuietEpochAdmissionFixture) Approve(ctx context.Context,c quietdelivery.ProspectiveEpochClosure,csig []byte,p QuietEpochPreparedFixture,correct bool)(quietdelivery.ProspectiveEpochApproval,[]byte,error){password:=f.password;if !correct{password="wrong synthetic password"};return f.s.approveProspectiveEpochReview(ctx,f.config,c,csig,p.prepared,f.Actor,f.sessionHash,password,totpCode(f.secret,f.s.now().Unix()/30))}
func(f QuietEpochAdmissionFixture) Commit(ctx context.Context,c quietdelivery.ProspectiveEpochClosure,csig []byte,p QuietEpochPreparedFixture,a quietdelivery.ProspectiveEpochApproval,asig []byte,r quietdelivery.ProspectiveEpochReceipt,rsig []byte)(quietdelivery.ProspectiveEpochCommit,[]byte,error){return f.s.commitProspectiveEpochReview(ctx,f.config,c,csig,p.Seed,a,asig,r,rsig)}

func(f QuietEpochAdmissionFixture) PrepareVirgin(ctx context.Context,p quietdelivery.ProspectiveVirginClosureProof,psig []byte)(QuietEpochPreparedFixture,error){v,e:=f.s.prepareProspectiveVirginEpochReview(ctx,f.config,p,psig,f.Actor,f.sessionHash);return QuietEpochPreparedFixture{Seed:v.Seed,prepared:v},e}
func(f QuietEpochAdmissionFixture) ApproveVirgin(ctx context.Context,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,v QuietEpochPreparedFixture,correct bool)(quietdelivery.ProspectiveEpochApproval,[]byte,error){password:=f.password;if !correct{password="wrong synthetic password"};return f.s.approveProspectiveVirginEpochReview(ctx,f.config,p,psig,v.prepared,f.Actor,f.sessionHash,password,totpCode(f.secret,f.s.now().Unix()/30))}
func(f QuietEpochAdmissionFixture) ResumeVirgin(ctx context.Context,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,v QuietEpochPreparedFixture)(quietdelivery.ProspectiveEpochApproval,[]byte,error){return f.s.resumeProspectiveVirginApprovalReview(ctx,f.config,p,psig,v.prepared,f.Actor,f.sessionHash)}
func(f QuietEpochAdmissionFixture) CommitVirgin(ctx context.Context,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,v QuietEpochPreparedFixture,a quietdelivery.ProspectiveEpochApproval,asig []byte,r quietdelivery.ProspectiveEpochReceipt,rsig []byte)(quietdelivery.ProspectiveEpochCommit,[]byte,error){return f.s.commitProspectiveVirginEpochReview(ctx,f.config,p,psig,v.Seed,a,asig,r,rsig)}
