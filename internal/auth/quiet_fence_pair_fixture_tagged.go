//go:build phara_quiet_pair_fixture

package auth

// Only an independently marked disposable hosted paired fixture. Never
// compiled by ordinary binaries; no real epoch approval is manufactured.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/quietdelivery"
	"phara/internal/schema74"
)
type QuietFencePairReviewFixture struct{
	Seed quietdelivery.ProspectiveFenceSeed
	Recipient int64
	PreviousEvent string
	s *Service
	config prospectiveFenceOwnerConfig
	sessionHash []byte
}
func NewQuietFencePairReviewFixture(ctx context.Context,db *pgxpool.Pool,tickets platform.Verifier,witness ed25519.PrivateKey,permit ed25519.PublicKey,eventKey ed25519.PrivateKey,writer ed25519.PublicKey,instance string)(QuietFencePairReviewFixture,error){
	var f QuietFencePairReviewFixture
	if os.Getenv("PHARA_QUIET_FENCE_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||db==nil||len(eventKey)!=ed25519.PrivateKeySize||len(writer)!=ed25519.PublicKeySize||!platform.ValidID(instance){return f,errProspectivePolicy}
	var ready bool
	if e:=db.QueryRow(ctx,"SELECT current_user='phara' AND current_database()='phara' AND current_user=session_user AND (SELECT max(version) FROM phara_schema_migrations)=74 AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND to_regclass('public.quiet_owner_synthetic_fixture') IS NULL AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs)").Scan(&ready);e!=nil||!ready{return f,errProspectivePolicy}
	if e:=schema74.CheckOwner(ctx,db);e!=nil{return f,e}
	f.Seed.Binding=quietdelivery.ProspectiveFenceBinding{DeliveryEpoch:platform.RandomID(),WriterInstance:instance}
	copy(f.Seed.OwnerKey[:],eventKey.Public().(ed25519.PublicKey));copy(f.Seed.WriterKey[:],writer)
	f.PreviousEvent=platform.RandomID()
	e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
		b:=&f.Seed.Binding
		if e:=tx.QueryRow(ctx,"SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open'").Scan(&b.Scope,&b.Incarnation);e!=nil||b.Scope!=tickets.Scope{return errProspectivePolicy}
		if e:=tx.QueryRow(ctx,"INSERT INTO phara_accounts(email,activated_at) VALUES('fence-pair@example.test',clock_timestamp()) RETURNING id").Scan(&f.Recipient);e!=nil{return e}
		_,f.sessionHash=newToken()
		for _,q:=range []struct{sql string;args []any}{
			{"INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1)",[]any{f.sessionHash,f.Recipient,platform.RandomID()}},
			{"INSERT INTO phara_draft_quiet_fence_outbox(event_id,server_scope,incarnation,kind,recipient_id,generation,drain_state,drain_terminal_at) VALUES($1,$2,$3,'global',0,123,'unconfirmed',clock_timestamp())",[]any{f.PreviousEvent,b.Scope,b.Incarnation}},
			{"INSERT INTO phara_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,actor_id,session_hash,session_epoch,authority_revision,challenge_hash,intent_hash,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,approved_at,expires_at,writer_receipt_sha256,committed_at) VALUES($1,$2,$3,$4,'unconfirmed',$5,$6,$7,1,0,$8,$8,$8,$8,$8,clock_timestamp()-interval '5 seconds',clock_timestamp()+interval '1 minute',$9,clock_timestamp())",[]any{b.DeliveryEpoch,b.Scope,b.Incarnation,f.PreviousEvent,platform.RandomID(),f.Recipient,f.sessionHash,bytes.Repeat([]byte{1},32),bytes.Repeat([]byte{2},32)}},
			{"INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,'available')",[]any{f.Recipient}},
		}{if _,e:=tx.Exec(ctx,q.sql,q.args...);e!=nil{return e}}
		p,e:=lockProspectivePolicyActual(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,f.Recipient);if e!=nil{return e}
		f.Seed.Targets=[]quietdelivery.ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:p.GlobalDigest},{Recipient:f.Recipient,PolicyDigest:p.RecipientDigest}}
		d,e:=f.Seed.Digest();if e!=nil{return e}
		// Fixture-only synthetic epoch approval snapshot, never a production path.
		if _,e=tx.Exec(ctx,"UPDATE phara_quiet_prospective_epochs SET policy_snapshot_sha256=$2 WHERE delivery_epoch=$1",b.DeliveryEpoch,d[:]);e!=nil{return e}
		_,e=tx.Exec(ctx,"INSERT INTO phara_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,projected_at) VALUES($1,0,1,$2,clock_timestamp()),($1,$3,1,$4,clock_timestamp())",b.DeliveryEpoch,p.GlobalDigest[:],f.Recipient,p.RecipientDigest[:]);return e
	})
	if e!=nil{return f,e}
	b:=f.Seed.Binding
	f.s=&Service{db:db}
	f.config=prospectiveFenceOwnerConfig{Ring:prospectiveRingReceiverOwnerConfig{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,Tickets:tickets,SigningKey:witness},PermitKey:permit,Seed:f.Seed,EventKey:eventKey}
	return f,nil
}
func(f QuietFencePairReviewFixture) SetMode(ctx context.Context,expectedGeneration,expectedAvailability,choice int64,mode presence.Mode)error{
	b:=f.Seed.Binding
	return f.s.selectProspectiveModeReview(ctx,prospectiveMutationBinding{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch},f.Recipient,f.sessionHash,prospectiveRecipientExpectation{GlobalGeneration:1,RecipientGeneration:expectedGeneration,GlobalVersion:1,PersonalVersion:0,AvailabilityRevision:expectedAvailability},choice,mode)
}
func(f QuietFencePairReviewFixture) Sign(ctx context.Context,generation int64)(quietdelivery.ProspectiveFenceEnvelope,[]byte,error){return f.s.signProspectiveFenceDeliveryReview(ctx,f.config,f.Recipient,generation)}
func(f QuietFencePairReviewFixture) Attach(ctx context.Context,e quietdelivery.ProspectiveFenceEnvelope,osig []byte,r quietdelivery.ProspectiveFenceReceipt,wsig []byte)error{return f.s.attachProspectiveFenceReceiptReview(ctx,f.config,e,osig,r,wsig)}
