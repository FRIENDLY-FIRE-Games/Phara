//go:build phara_quiet_pair_fixture

package messenger

import (
    "bytes"
    "context"
    "crypto/ed25519"
    "crypto/rand"
    "crypto/sha256"
    "crypto/tls"
    "crypto/x509"
    "encoding/json"
    "encoding/pem"
    "fmt"
    "math/big"
    "net"
    "net/http"
    "net/http/httptest"
    "os"
    "strings"
    "testing"
    "time"

    "github.com/gorilla/websocket"
    "github.com/jackc/pgx/v5/pgxpool"
    "phara/internal/auth"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
    "phara/internal/schema13"
)

func TestProspectiveRingActualPairedRuntime(t *testing.T){
    if os.Getenv("PHARA_QUIET_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("exact disposable hosted fixture only")}
    ctx,cancel:=context.WithTimeout(t.Context(),20*time.Second);defer cancel()
    connect:=func(host,name,user,env string)*pgxpool.Pool{
        t.Helper()
        cfg,e:=pgxpool.ParseConfig("postgresql://"+user+"@"+host+"/"+name+"?sslmode=disable");if e!=nil||cfg.ConnConfig.Host!=host||cfg.ConnConfig.Database!=name||cfg.ConnConfig.User!=user||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
        cfg.ConnConfig.Password=os.Getenv(env);if len(cfg.ConnConfig.Password)!=64{t.Fatal("fixture password unavailable")}
        db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};t.Cleanup(db.Close);return db
    }
    od:=connect("postgres","phara","phara","PHARA_PAIR_OWNER_PASSWORD")
    md:=connect("messenger-postgres","messenger","phara_messenger","PHARA_PAIR_WRITER_PASSWORD")
    var ready bool
    if e:=md.QueryRow(ctx,`SELECT current_user='phara_messenger' AND current_database()='messenger' AND current_user=session_user AND (SELECT max(version) FROM messenger_schema_migrations)=13 AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_attempts) AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM messenger_channels)`).Scan(&ready);e!=nil||!ready{t.Fatal("not exact empty fixture",e)}
    scope:=os.Getenv("PHARA_QUIET_WRITER_SCOPE");if !platform.ValidID(scope){t.Fatal("fixture scope")}
    if e:=schema13.Check(ctx,md,scope);e!=nil{t.Fatal("exact M013 paired runtime fixture",e)}
    pub,priv,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
    witnessPub,witnessKey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
    permitPub,permitKey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
    signer:=platform.Signer{KeyID:"pair-fixture",Key:priv}
    verifier:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"pair-fixture":pub}}
    roots,cert,mtls,pin:=quietPairTLS(t)
    addresses,e:=net.LookupHost("app");if e!=nil||len(addresses)!=1||addresses[0]!="127.0.0.1"{t.Fatal("fixture app alias",e)}
    listener,e:=net.Listen("tcp4","127.0.0.1:0");if e!=nil{t.Fatal(e)}
    _,port,e:=net.SplitHostPort(listener.Addr().String());if e!=nil{t.Fatal(e)}
    f,e:=auth.NewQuietPairFixture(ctx,od,"app:"+port,pin,verifier,witnessKey,permitKey);if e!=nil{t.Fatal(e)}
    ownerServer:=&http.Server{Handler:f.Handler,TLSConfig:&tls.Config{MinVersion:tls.VersionTLS13,MaxVersion:tls.VersionTLS13,ClientAuth:tls.RequireAndVerifyClientCert,ClientCAs:roots,Certificates:[]tls.Certificate{cert}},ReadHeaderTimeout:2*time.Second,ReadTimeout:2*time.Second,WriteTimeout:2*time.Second}
    done:=make(chan error,1);go func(){done<-ownerServer.ServeTLS(listener,"","")}();defer func(){ownerServer.Close();<-done}()
    owner,e:=quietdelivery.NewRingReceiverV2ClientReview("https://app:"+port,mtls,witnessPub);if e!=nil{t.Fatal(e)};defer owner.Close()
    instance,event:=platform.RandomID(),platform.RandomID()
    exec:=func(q string,args ...any){t.Helper();if _,e:=md.Exec(ctx,q,args...);e!=nil{t.Fatal(e)}}
    exec(`INSERT INTO messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,deadline,drain_state,terminal_at) VALUES($1,$2,$3,'global',0,123,$4,clock_timestamp(),'unconfirmed',clock_timestamp())`,event,scope,f.Incarnation,bytes.Repeat([]byte{1},32))
    exec(`INSERT INTO messenger_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,owner_approval_sha256,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,writer_instance,prepared_at,expires_at,owner_commit_sha256,committed_at) VALUES($1,$2,$3,$4,'unconfirmed',$5,$6,$6,$6,$6,$7,clock_timestamp()-interval '10 seconds',clock_timestamp()+interval '1 minute',$8,clock_timestamp())`,f.Epoch,scope,f.Incarnation,event,platform.RandomID(),bytes.Repeat([]byte{2},32),instance,bytes.Repeat([]byte{3},32))
    exec(`INSERT INTO messenger_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,phase,projected_at) VALUES($1,0,1,$2,'current',clock_timestamp()),($1,$3,1,$4,'current',clock_timestamp())`,f.Epoch,f.GlobalDigest[:],f.Recipient,f.RecipientDigest[:])
    store:=Store{DB:md,Scope:scope}
    sender,second:=f.Recipient+1,f.Recipient+2
    room,e:=store.CreateChannel(ctx,sender,channelInput{Kind:"voice",Visibility:"private",Name:"Quiet paired fixture"});if e!=nil{t.Fatal(e)}
    for _,a:=range []int64{f.Recipient,second}{if e=store.ChangeMember(ctx,sender,room.ID,a,true);e!=nil{t.Fatal(e)}}
    identity:=&socialFixtureIdentity{tickets:map[string]bool{}}
    transport:=&socialFixtureTransport{active:map[string]map[string]bool{}}
    const origin="http://127.0.0.1:8080"
    server:=Server{Store:store,Identity:identity,Tickets:verifier,PublicOrigin:origin,prospectiveRing:&prospectiveRingRuntime{config:prospectiveRingAttemptConfig{Scope:scope,Incarnation:f.Incarnation,DeliveryEpoch:f.Epoch,WriterInstance:instance,WitnessKey:witnessPub,PermitKey:permitPub,Tickets:verifier},owner:owner}}
    v,e:=NewVoiceController(scope,"voice-quiet-fixture",voiceTestSecret,server.AuthorizeVoice,transport,2,8);if e!=nil{t.Fatal(e)};server.Voice=v
    type actor struct{cap platform.Capability;ticket,client string;view VoiceSessionView;header http.Header}
    makeActor:=func(account int64,session,client string)actor{
        t.Helper()
        ticket,e:=signer.Issue(platform.Capability{Subject:account,SessionID:session,SessionEpoch:1,Permissions:[]string{"messenger:access"}},time.Now(),scope,time.Now().Add(time.Minute));if e!=nil{t.Fatal(e)}
        cap,e:=verifier.Verify(ticket,time.Now());if e!=nil{t.Fatal(e)}
        identity.add(ticket)
        h:=make(http.Header);h.Set("Origin",origin);h.Set("X-Phara-Capability",ticket);h.Set("X-Phara-Account",fmt.Sprint(account));h.Set("Content-Type","application/json")
        join,e:=v.Join(ctx,cap,ticket,room.ID,client);if e!=nil{t.Fatal(e)}
        transport.connect(v.room(room.ID),join.Session.ParticipantID)
        return actor{cap,ticket,client,join.Session,h}
    }
    a:=makeActor(sender,platform.RandomID(),voiceTabA);b:=makeActor(f.Recipient,f.Session,voiceTabB);d:=makeActor(second,platform.RandomID(),voiceTabC)
    srv:=httptest.NewServer(server.Handler());defer srv.Close()
    conn,_,e:=websocket.DefaultDialer.DialContext(ctx,"ws"+strings.TrimPrefix(srv.URL,"http")+"/api/messenger/v1/voice/events",b.header);if e!=nil{t.Fatal(e)};defer conn.Close()
    if e=conn.WriteJSON(voiceSocialSubscribe{Type:"subscribe",Version:2,SessionID:b.view.ID,ClientID:b.client,AccountID:b.cap.Subject,PresenceHandle:f.Handle});e!=nil{t.Fatal(e)}
    var hello struct{Type string};_ =conn.SetReadDeadline(time.Now().Add(5*time.Second));if e=conn.ReadJSON(&hello);e!=nil||hello.Type!="ready"{t.Fatal("v2 ready",e)}
    ring:=func(a actor)string{
        t.Helper();id:=platform.RandomID();raw,_:=json.Marshal(map[string]string{"clientId":a.client,"requestId":id,"participantId":b.view.ParticipantID})
        req,e:=http.NewRequestWithContext(ctx,"POST",fmt.Sprintf("%s/api/messenger/v1/voice/%s/ring/%d",srv.URL,a.view.ID,b.cap.Subject),bytes.NewReader(raw));if e!=nil{t.Fatal(e)};req.Header=a.header.Clone()
        res,e:=http.DefaultClient.Do(req);if e!=nil{t.Fatal(e)};res.Body.Close();if res.StatusCode!=202{t.Fatal("ring response",res.StatusCode)};return id
    }
    challenge:=func(){
        t.Helper();var ch ringReceiverV2Frame;_ =conn.SetReadDeadline(time.Now().Add(3*time.Second));if e=conn.ReadJSON(&ch);e!=nil||ch.Type!="ring.receiver.challenge.v2"{t.Fatal("challenge",e)}
        raw,_:=json.Marshal(ringReceiverV2Echo{Type:"ring.receiver.echo.v2",Connection:ch.Connection,Challenge:ch.Challenge});if e=conn.WriteMessage(websocket.TextMessage,raw);e!=nil{t.Fatal(e)}
    }
    id:=ring(a);challenge()
    var delivery ringReceiverDeliveryV2
    if e=conn.ReadJSON(&delivery);e!=nil||delivery.Type!="ring.receiver.delivery.v2"||delivery.Dispatch!=id||delivery.Event.AccountID!=sender{t.Fatal("actual delivery frame",e)}
    rawAck,_:=json.Marshal(ringReceiverAckV2{Type:"ring.receiver.ack.v2",Connection:delivery.Connection,Challenge:delivery.Challenge,Dispatch:delivery.Dispatch,Nonce:delivery.Nonce});if e=conn.WriteMessage(websocket.TextMessage,rawAck);e!=nil{t.Fatal(e)}
    acked:=false
    for end:=time.Now().Add(time.Second);time.Now().Before(end);time.Sleep(10*time.Millisecond){
        var ack bool;if e=md.QueryRow(ctx,`SELECT acknowledged_at IS NOT NULL FROM messenger_quiet_prospective_attempts WHERE dispatch_id=$1`,id).Scan(&ack);e==nil&&ack{acked=true;break}
    }
    if !acked{t.Fatal("actual socket ACK not durably recorded")}
    // Change actual owner DND without projecting it; current proof must deny.
    if _,e=od.Exec(ctx,`UPDATE phara_presence_review_choices SET mode='dnd',version=version+1,availability_revision=availability_revision+1 WHERE account_id=$1`,f.Recipient);e!=nil{t.Fatal(e)}
    suppressed:=ring(d);challenge();_ =conn.SetReadDeadline(time.Now().Add(1100*time.Millisecond))
    if e=conn.ReadJSON(&delivery);e==nil{t.Fatal("stale policy delivered ring")}
    var attempts,permits int
    if e=md.QueryRow(ctx,`SELECT count(*) FROM messenger_quiet_prospective_attempts`).Scan(&attempts);e!=nil||attempts!=1{t.Fatal("unexpected writer attempts",e)}
    if e=od.QueryRow(ctx,`SELECT count(*) FROM phara_quiet_prospective_permit_epochs WHERE dispatch_id=$1`,suppressed).Scan(&permits);e!=nil||permits!=0{t.Fatal("suppressed owner permit",e)}
    t.Log("PASS actual paired PostgreSQL owner/messenger, pinned mTLS, current membership and v2 WebSocket one delivery/ACK; stale DND suppressed; synthetic SFU and app peer")
}

func quietPairTLS(t *testing.T)(*x509.CertPool,tls.Certificate,platform.PrivateMTLSConfigReview,[32]byte){
    t.Helper();now:=time.Now();caPub,caKey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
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
    return roots,server,platform.PrivateMTLSConfigReview{OwnerRootPEM:caPEM,ClientCertPEM:clientCert,ClientKeyPEM:clientKey,OwnerSPKI:serverPin},clientPin
}
