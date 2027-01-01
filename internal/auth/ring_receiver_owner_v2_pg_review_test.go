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
    "encoding/pem"
    "crypto/rand"
    "net"
    "math/big"
    "net/http"
    "os"
    "testing"
    "time"

    "github.com/jackc/pgx/v5"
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

    roots,serverCert,tlsConfig,clientPin,foreignTLS := quietOwnerFixtureCerts(t)
    // The guarded disposable container has an explicit local app hostname.
    // Verify that before listening; no external DNS or live app may be used.
    addresses,err:=net.LookupHost("app")
    if err!=nil||len(addresses)!=1||addresses[0]!="127.0.0.1"{t.Fatal("not exact isolated app hostname",err)}
    listener,err:=net.Listen("tcp4","127.0.0.1:0");if err!=nil{t.Fatal(err)}
    _,port,err:=net.SplitHostPort(listener.Addr().String());if err!=nil{t.Fatal(err)}
    c := prospectiveRingReceiverOwnerConfig{Host:"app:"+port,Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,PeerSPKI:clientPin,Tickets:platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}},SigningKey:proofKey}
    s := &Service{db:db}
    permitPub,permitKey,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
    mux:=http.NewServeMux();mux.Handle(quietdelivery.RingReceiverV2Path,s.prospectiveRingReceiverOwnerHandlerReview(c));permitHandler:=s.prospectiveRingPermitHandlerReview(c,permitKey);mux.Handle(quietdelivery.RingPermitIssuePath,permitHandler);mux.Handle(quietdelivery.RingPermitRevalidatePath,permitHandler)
    server:=&http.Server{Handler:mux,TLSConfig:&tls.Config{MinVersion:tls.VersionTLS13,MaxVersion:tls.VersionTLS13,ClientAuth:tls.RequireAndVerifyClientCert,ClientCAs:roots,Certificates:[]tls.Certificate{serverCert}},ReadHeaderTimeout:2*time.Second,ReadTimeout:2*time.Second,WriteTimeout:2*time.Second}
    done:=make(chan error,1)
    go func(){done<-server.ServeTLS(listener,"","")}()
    defer func(){server.Close();<-done}()
    origin:="https://"+c.Host
    client,err:=quietdelivery.NewRingReceiverV2ClientReview(origin,tlsConfig,proofPub);if err!=nil{t.Fatal(err)};defer client.Close()
    foreignClient,err:=quietdelivery.NewRingReceiverV2ClientReview(origin,foreignTLS,proofPub);if err!=nil{t.Fatal(err)};defer foreignClient.Close()
    wrongPin:=tlsConfig;wrongPin.OwnerSPKI=sha256.Sum256([]byte("unexpected pin"))
    wrongServer,err:=quietdelivery.NewRingReceiverV2ClientReview(origin,wrongPin,proofPub);if err!=nil{t.Fatal(err)};defer wrongServer.Close()
    wrongPub,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
    wrongSignature,err:=quietdelivery.NewRingReceiverV2ClientReview(origin,tlsConfig,wrongPub);if err!=nil{t.Fatal(err)};defer wrongSignature.Close()

    call := func(subject int64, sid string, generation int64, opaque string, want bool) {
        t.Helper()
        now := time.Now()
        ticket,e := signer.Issue(platform.Capability{Subject:subject,SessionID:sid,SessionEpoch:generation,Permissions:[]string{"messenger:access"}},now,scope,now.Add(time.Minute))
        if e != nil { t.Fatal(e) }
        q := quietdelivery.RingReceiverV2Request{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,Connection:platform.RandomID(),Challenge:platform.RandomID(),EchoObservedAt:now.UnixMilli(),ChallengeExpiresAt:now.Add(quietdelivery.RingReceiverV2ProofTTL).UnixMilli(),Handle:opaque}

        p,sig,e := client.Fetch(ctx,ticket,q)

        if !want { if e == nil || len(sig) != 0 || p != (quietdelivery.RingReceiverV2OwnerProof{}) { t.Fatal("unexpected owner proof") }; return }
        if e != nil || !quietdelivery.VerifyRingReceiverV2Signature(proofPub,p,sig) || p.Recipient != member || p.SessionID != session || p.DeviceLease != lease || p.Connection != q.Connection || p.Challenge != q.Challenge || p.ExpiresAt > q.ChallengeExpiresAt { t.Fatal("actual owner witness missing or wrong",e) }
    }
    call(member,session,1,handle,true)
    for _,bad:=range []*quietdelivery.RingReceiverV2ClientReview{foreignClient,wrongServer,wrongSignature}{
        old:=client
        client=bad
        call(member,session,1,handle,false)
        client=old
    }

    call(foreign,otherSession,1,handle,false)
    call(member,session,2,handle,false)
    unknown,_ := newToken()
    call(member,session,1,unknown,false)
    exec(`UPDATE phara_presence_review_leases SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`,lease)
    call(member,session,1,handle,false)
    exec(`UPDATE phara_presence_review_leases SET expires_at=clock_timestamp()+interval '5 minutes' WHERE id=$1`,lease)
    call(member,session,1,handle,true)
    for _,bad:=range []*quietdelivery.RingReceiverV2ClientReview{foreignClient,wrongServer,wrongSignature}{
        old:=client
        client=bad
        call(member,session,1,handle,false)
        client=old
    }

    exec(`DELETE FROM phara_web_sessions WHERE platform_session_id=$1`,session)
    call(member,session,1,handle,false)
    exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1)`,sessionHash,member,session)
    checkProspectiveActualPolicyFixture(t,db,scope,inc,epoch,member)

    freshWitness:=func()(string,quietdelivery.RingReceiverV2OwnerProof,[]byte){
        t.Helper()
        now:=time.Now()
        ticket,e:=signer.Issue(platform.Capability{Subject:member,SessionID:session,SessionEpoch:1,Permissions:[]string{"messenger:access"}},now,scope,now.Add(time.Minute));if e!=nil{t.Fatal(e)}
        q:=quietdelivery.RingReceiverV2Request{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,Connection:platform.RandomID(),Challenge:platform.RandomID(),EchoObservedAt:now.UnixMilli(),ChallengeExpiresAt:now.Add(quietdelivery.RingReceiverV2ProofTTL).UnixMilli(),Handle:handle}
        proof,sig,e:=client.Fetch(ctx,ticket,q);if e!=nil{t.Fatal(e)}
        return ticket,proof,sig
    }
    ticket,witness,witnessSig:=freshWitness()
    dispatch:=platform.RandomID()
    permit,permitSig,e:=client.IssuePermit(ctx,permitPub,ticket,dispatch,witness,witnessSig)
    if e!=nil||!quietdelivery.VerifyProspectiveRingPermit(permitPub,time.Now(),permit,permitSig,witness,dispatch){t.Fatal("actual signed permit missing",e)}
    if quietdelivery.VerifyProspectiveRingPermit(permitPub,time.Now(),permit,permitSig,witness,platform.RandomID()){t.Fatal("wrong dispatch accepted")}
    nonce:=platform.RandomID()
    confirmation,confirmationSig,e:=client.RevalidatePermit(ctx,permitPub,ticket,nonce,witness,witnessSig,permit,permitSig)
    if e!=nil||!quietdelivery.VerifyProspectiveRingRevalidation(permitPub,time.Now(),permit,nonce,confirmation,confirmationSig){t.Fatal("actual final owner confirmation missing",e)}
    if quietdelivery.VerifyProspectiveRingRevalidation(permitPub,time.Now(),permit,platform.RandomID(),confirmation,confirmationSig){t.Fatal("wrong confirmation nonce accepted")}

    if _,sig,e:=client.IssuePermit(ctx,permitPub,ticket,dispatch,witness,witnessSig);e==nil||len(sig)!=0{t.Fatal("duplicate permit authorized")}
    altered:=witness;altered.Recipient=foreign
    if _,sig,e:=s.issueProspectiveRingPermitReview(ctx,c,permitKey,ticket,platform.RandomID(),altered,witnessSig);e==nil||len(sig)!=0{t.Fatal("altered witness authorized")}
    // New policy invalidates previous map and cannot issue a new permit.
    exec(`UPDATE phara_presence_review_choices SET mode='dnd',version=version+1,availability_revision=availability_revision+1 WHERE account_id=$1`,member)

    if _,sig,e:=client.RevalidatePermit(ctx,permitPub,ticket,platform.RandomID(),witness,witnessSig,permit,permitSig);e==nil||len(sig)!=0{t.Fatal("stale policy revalidated existing permit")}

    ticket,witness,witnessSig=freshWitness()
    if _,sig,e:=s.issueProspectiveRingPermitReview(ctx,c,permitKey,ticket,platform.RandomID(),witness,witnessSig);e==nil||len(sig)!=0{t.Fatal("stale policy authorized")}
    var burned int
    if e=db.QueryRow(ctx,`SELECT count(*) FROM phara_quiet_prospective_permit_epochs`).Scan(&burned);e!=nil||burned!=1{t.Fatal("exactly one distinct durable burn expected",e)}
    t.Log("PASS actual pinned-mTLS signed one-use owner permit and final confirmation; stale policy/forged witness/reused dispatch rejected, durable exact burn")

    exec(`UPDATE phara_quiet_prospective_epochs SET retired_at=clock_timestamp() WHERE delivery_epoch=$1`,epoch)
    call(member,session,1,handle,false)
    t.Log("PASS actual owner DB fresh recipient witness; foreign, stale, unknown, expired, revoked and retired rejected; real pinned mutual TLS, wrong peer/server/signature rejected")
}

func quietOwnerFixtureCerts(t *testing.T)(*x509.CertPool,tls.Certificate,platform.PrivateMTLSConfigReview,[32]byte,platform.PrivateMTLSConfigReview){
    t.Helper()
    now:=time.Now()
    caPub,caKey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
    ca:=&x509.Certificate{SerialNumber:big.NewInt(1),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),IsCA:true,BasicConstraintsValid:true,KeyUsage:x509.KeyUsageCertSign}
    caDER,e:=x509.CreateCertificate(rand.Reader,ca,ca,caPub,caKey);if e!=nil{t.Fatal(e)}
    caCert,e:=x509.ParseCertificate(caDER);if e!=nil{t.Fatal(e)}
    roots:=x509.NewCertPool();roots.AddCert(caCert)
    caPEM:=pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:caDER})
    leaf:=func(n int64,name string,usage x509.ExtKeyUsage)(tls.Certificate,[]byte,[]byte,[32]byte){
        pub,key,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
        cert:=&x509.Certificate{SerialNumber:big.NewInt(n),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),DNSNames:[]string{name},KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{usage}}
        der,e:=x509.CreateCertificate(rand.Reader,cert,caCert,pub,caKey);if e!=nil{t.Fatal(e)}
        parsed,e:=x509.ParseCertificate(der);if e!=nil{t.Fatal(e)}
        keyDER,e:=x509.MarshalPKCS8PrivateKey(key);if e!=nil{t.Fatal(e)}
        return tls.Certificate{Certificate:[][]byte{der,caDER},PrivateKey:key},pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der}),pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:keyDER}),sha256.Sum256(parsed.RawSubjectPublicKeyInfo)
    }
    server,_,_,serverPin:=leaf(2,"app",x509.ExtKeyUsageServerAuth)
    _,clientCert,clientKey,clientPin:=leaf(3,"messenger",x509.ExtKeyUsageClientAuth)
    _,foreignCert,foreignKey,_:=leaf(4,"messenger",x509.ExtKeyUsageClientAuth)
    return roots,server,platform.PrivateMTLSConfigReview{OwnerRootPEM:caPEM,ClientCertPEM:clientCert,ClientKeyPEM:clientKey,OwnerSPKI:serverPin},clientPin,platform.PrivateMTLSConfigReview{OwnerRootPEM:caPEM,ClientCertPEM:foreignCert,ClientKeyPEM:foreignKey,OwnerSPKI:serverPin}
}

func checkProspectiveActualPolicyFixture(t *testing.T,db *pgxpool.Pool,scope,inc,epoch string,member int64){
    t.Helper()
    ctx:=t.Context()
    exec:=func(q string,args ...any){t.Helper();if _,e:=db.Exec(ctx,q,args...);e!=nil{t.Fatal(e)}}
    exec(`INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,'available')`,member)
    project:=func(){
        t.Helper()
        if e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
            p,e:=lockProspectivePolicyActual(ctx,tx,scope,inc,epoch,member);if e!=nil{return e}
            // Synthetic fixture only: mimic a previously committed current map.
            // No actual policy mutation/epoch approval or signed fence yet.
            for _,r:=range []struct{id int64;digest [32]byte}{{0,p.GlobalDigest},{member,p.RecipientDigest}}{
                if _,e=tx.Exec(ctx,`INSERT INTO phara_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,projected_at) VALUES($1,$2,1,$3,clock_timestamp()) ON CONFLICT(delivery_epoch,recipient_id) DO UPDATE SET generation=phara_quiet_prospective_policy_fences.generation+1,policy_binding_sha256=excluded.policy_binding_sha256,projected_at=excluded.projected_at`,epoch,r.id,r.digest[:]);e!=nil{return e}
            };return nil
        });e!=nil{t.Fatal(e)}
    }
    check:=func(want bool,unknown bool){
        t.Helper()
        var allowed bool
        e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
            p,e:=lockProspectivePolicyCurrent(ctx,tx,scope,inc,epoch,member);if e!=nil{return e}
            allowed,e=p.permitsOptional(p.ObservedAt.Add(500*time.Millisecond));return e
        })
        if unknown {if e==nil{t.Fatal("missing or stale policy projection accepted")};return}
        if e!=nil||allowed!=want{t.Fatalf("actual policy result=%t want=%t err=%v",allowed,want,e)}
    }
    check(false,true)
    project();check(true,false)
    exec(`UPDATE phara_presence_review_choices SET mode='dnd',version=version+1,availability_revision=availability_revision+1 WHERE account_id=$1`,member)
    check(false,true);project();check(false,false)
    exec(`UPDATE phara_presence_review_choices SET mode='away',version=version+1,availability_revision=availability_revision+1 WHERE account_id=$1`,member)
    check(false,true);project();check(true,false)
    now:=time.Now().UTC();minute:=now.Hour()*60+now.Minute()
    start,end:=(minute+1380)%1440,(minute+60)%1440
    exec(`UPDATE phara_draft_notification_quiet_policy SET version=version+1,enabled=true,zone='UTC',start_minute=$1,end_minute=$2 WHERE singleton`,start,end)
    check(false,true);project();check(false,false)
    exec(`INSERT INTO phara_draft_notification_quiet_preferences(account_id,version,overridden,enabled,zone,start_minute,end_minute) VALUES($1,1,true,false,'UTC',0,0)`,member)
    check(false,true);project();check(true,false)
    exec(`UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=true WHERE singleton`)
    check(false,true);project();check(false,false)
    exec(`UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=false,enabled=false,zone='UTC',start_minute=0,end_minute=0 WHERE singleton`)
    check(false,true);project();check(true,false)
    t.Log("PASS actual current quiet policy: DND, inherited quiet hours, personal override, mandatory override, stale and missing projection deny")
}
