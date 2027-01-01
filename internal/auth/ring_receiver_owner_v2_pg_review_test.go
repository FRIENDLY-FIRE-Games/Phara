package auth

// Test-only actual ordinary PostgreSQL owner transaction. The dedicated
// hosted fixture installs the unregistered draft + synthetic ledger entry
// only after checking an empty disposable cluster. No real owner approval,
// production route, transport or delivery is claimed.
import (
    "bytes"
    "crypto/ed25519"
    "crypto/sha256"
    "crypto/tls"
    "crypto/x509"
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "os"
    "testing"
    "time"

    "github.com/jackc/pgx/v5/pgxpool"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
)

func TestProspectiveRingReceiverOwnerActualPostgres(t *testing.T) {
    if os.Getenv("PHARA_QUIET_OWNER_PG_FIXTURE") != "1" { t.Skip("isolated hosted fixture only") }
    if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" { t.Fatal("not hosted fixture") }
    ctx := t.Context()
    cfg, err := pgxpool.ParseConfig("postgresql://phara@/phara?host=/var/run/postgresql&sslmode=disable")
    if err != nil { t.Fatal(err) }
    if cfg.ConnConfig.Host != "/var/run/postgresql" || cfg.ConnConfig.Database != "phara" || cfg.ConnConfig.User != "phara" || len(cfg.ConnConfig.Fallbacks) != 0 { t.Fatal("unexpected fixture connection") }
    db, err := pgxpool.NewWithConfig(ctx,cfg)
    if err != nil { t.Fatal(err) }
    defer db.Close()
    var ready bool
    if err = db.QueryRow(ctx, `SELECT current_user='phara' AND current_database()='phara' AND current_user=session_user AND inet_client_addr() IS NULL AND (SELECT max(version) FROM phara_schema_migrations)=73 AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled) AND to_regclass('public.quiet_owner_synthetic_fixture') IS NOT NULL`).Scan(&ready); err != nil || !ready { t.Fatal("not empty marked synthetic fixture",err) }
    exec := func(q string, args ...any) { t.Helper(); if _, e := db.Exec(ctx,q,args...); e != nil { t.Fatal("fixture operation",e) } }
    var scope,inc string
    if err = db.QueryRow(ctx,`SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open'`).Scan(&scope,&inc); err != nil { t.Fatal(err) }
    var member, foreign int64
    for _, item := range []struct{email string; id *int64}{{"observer@example.test",&member},{"other@example.test",&foreign}} {
        if err = db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activated_at) VALUES($1,clock_timestamp()) RETURNING id`,item.email).Scan(item.id); err != nil { t.Fatal(err) }
    }
    session, otherSession, lease, epoch, event := platform.RandomID(),platform.RandomID(),platform.RandomID(),platform.RandomID(),platform.RandomID()
    handle,digest := newToken()
    _, sessionHash := newToken()
    _, otherHash := newToken()
    exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1),($4,$5,clock_timestamp()+interval '5 minutes',$6,1)`,sessionHash,member,session,otherHash,foreign,otherSession)
    exec(`INSERT INTO phara_presence_review_leases(id,connection_id,account_id,incarnation,session_id,session_epoch,confirmed_at,expires_at) VALUES($1,$2,$3,$4,$5,1,clock_timestamp()-interval '10 seconds',clock_timestamp()+interval '5 minutes')`,lease,platform.RandomID(),member,inc,session)
    exec(`INSERT INTO phara_presence_review_connection_handles(handle_hash,lease_id) VALUES($1,$2)`,digest,lease)
    exec(`INSERT INTO phara_draft_quiet_fence_outbox(event_id,server_scope,incarnation,kind,recipient_id,generation,drain_state,drain_terminal_at) VALUES($1,$2,$3,'global',0,123,'unconfirmed',clock_timestamp())`,event,scope,inc)
    exec(`INSERT INTO phara_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,actor_id,session_hash,session_epoch,authority_revision,challenge_hash,intent_hash,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,approved_at,expires_at,writer_receipt_sha256,committed_at) VALUES($1,$2,$3,$4,'unconfirmed',$5,$6,$7,1,0,$8,$8,$8,$8,$8,clock_timestamp()-interval '5 seconds',clock_timestamp()+interval '1 minute',$9,clock_timestamp())`,epoch,scope,inc,event,platform.RandomID(),member,sessionHash,bytes.Repeat([]byte{1},32),bytes.Repeat([]byte{2},32))
    ticketPub,ticketKey,err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
    proofPub,proofKey,err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
    signer := platform.Signer{KeyID:"fixture",Key:ticketKey}
    leaf := &x509.Certificate{Raw:[]byte("synthetic-cert"),RawSubjectPublicKeyInfo:[]byte("synthetic-spki")}
    c := prospectiveRingReceiverOwnerConfig{Host:"app:8444",Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,PeerSPKI:sha256.Sum256(leaf.RawSubjectPublicKeyInfo),Tickets:platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}},SigningKey:proofKey}
    s := &Service{db:db}
    call := func(subject int64, sid string, generation int64, opaque string, want bool) {
        t.Helper()
        now := time.Now()
        ticket,e := signer.Issue(platform.Capability{Subject:subject,SessionID:sid,SessionEpoch:generation,Permissions:[]string{"messenger:access"}},now,scope,now.Add(time.Minute))
        if e != nil { t.Fatal(e) }
        q := quietdelivery.RingReceiverV2Request{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,Connection:platform.RandomID(),Challenge:platform.RandomID(),EchoObservedAt:now.UnixMilli(),ChallengeExpiresAt:now.Add(quietdelivery.RingReceiverV2ProofTTL).UnixMilli(),Handle:opaque}
        raw,_ := json.Marshal(q)
        req := httptest.NewRequest(http.MethodPost,"https://app:8444"+prospectiveRingReceiverOwnerPath,bytes.NewReader(raw))
        req.Header.Set("Content-Type","application/json")
        req.Header.Set("X-Phara-Capability",ticket)
        req.TLS = &tls.ConnectionState{HandshakeComplete:true,Version:tls.VersionTLS13,PeerCertificates:[]*x509.Certificate{leaf},VerifiedChains:[][]*x509.Certificate{{leaf}}}
        p,sig,e := s.prospectiveRingReceiverOwnerReview(ctx,c,req)
        if !want { if e == nil || len(sig) != 0 || p != (quietdelivery.RingReceiverV2OwnerProof{}) { t.Fatal("unexpected owner proof") }; return }
        if e != nil || !quietdelivery.VerifyRingReceiverV2Signature(proofPub,p,sig) || p.Recipient != member || p.SessionID != session || p.DeviceLease != lease || p.Connection != q.Connection || p.Challenge != q.Challenge || p.ExpiresAt > q.ChallengeExpiresAt { t.Fatal("actual owner witness missing or wrong",e) }
    }
    call(member,session,1,handle,true)
    call(foreign,otherSession,1,handle,false)
    call(member,session,2,handle,false)
    unknown,_ := newToken()
    call(member,session,1,unknown,false)
    exec(`UPDATE phara_presence_review_leases SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`,lease)
    call(member,session,1,handle,false)
    exec(`UPDATE phara_presence_review_leases SET expires_at=clock_timestamp()+interval '5 minutes' WHERE id=$1`,lease)
    call(member,session,1,handle,true)
    exec(`DELETE FROM phara_web_sessions WHERE platform_session_id=$1`,session)
    call(member,session,1,handle,false)
    exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1)`,sessionHash,member,session)
    exec(`UPDATE phara_quiet_prospective_epochs SET retired_at=clock_timestamp() WHERE delivery_epoch=$1`,epoch)
    call(member,session,1,handle,false)
    t.Log("PASS actual owner DB fresh recipient witness; foreign, stale, unknown, expired, revoked and retired rejected; synthetic TLS state only")
}
