//go:build phara_quiet_pair_fixture

package messenger

import (
	"context"
 "bytes"
 "crypto/rand"
 "crypto/sha256"
 "crypto/x509"
 "encoding/pem"
 "math/big"
 "net"
 "phara/internal/quietdelivery"
	"crypto/ed25519"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/schema13"
)

// Separate fresh exact paired fixture with real virgin writer absence,
// fresh owner password/TOTP, actual writer receipt and both signed commits.
// Private signed writer transport is exercised only after actual owner admission.
func TestProspectiveFenceRuntimeActualPairedReview(t *testing.T){
	if os.Getenv("PHARA_QUIET_FENCE_RUNTIME_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("separate marked hosted fence runtime pair")}
	ctx,cancel:=context.WithTimeout(t.Context(),70*time.Second);defer cancel()
	connect:=func(host,name,user,env string)*pgxpool.Pool{
		t.Helper()
		cfg,e:=pgxpool.ParseConfig("postgresql://"+user+"@"+host+"/"+name+"?sslmode=disable")
		if e!=nil||cfg.ConnConfig.Host!=host||cfg.ConnConfig.Database!=name||cfg.ConnConfig.User!=user||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
		cfg.ConnConfig.Password=os.Getenv(env);if len(cfg.ConnConfig.Password)!=64{t.Fatal("fixture password unavailable")}
		db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};t.Cleanup(db.Close);return db
	}
	od:=connect("postgres","phara","phara","PHARA_PAIR_OWNER_PASSWORD");md:=connect("messenger-postgres","messenger","phara_messenger","PHARA_PAIR_WRITER_PASSWORD")
	scope:=os.Getenv("PHARA_QUIET_WRITER_SCOPE");if !platform.ValidID(scope){t.Fatal("fixture scope")}
	var ready bool
	if e:=md.QueryRow(ctx,"SELECT current_user='phara_messenger' AND current_database()='messenger' AND current_user=session_user AND (SELECT max(version) FROM messenger_schema_migrations)=13 AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context) AND NOT EXISTS(SELECT 1 FROM messenger_channels)").Scan(&ready);e!=nil||!ready{t.Fatal("fresh writer",e)}
	if e:=schema13.Check(ctx,md,scope);e!=nil{t.Fatal(e)}
	key:=func()(ed25519.PublicKey,ed25519.PrivateKey){t.Helper();p,k,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};return p,k}
	ticketPub,_:=key();witnessPub,witness:=key();permitPub,_:=key();ownerPub,owner:=key();writerPub,writer:=key()
	var op,wp [32]byte;copy(op[:],ownerPub);copy(wp[:],writerPub)
	release:=[32]byte{91};epoch,instance:=platform.RandomID(),platform.RandomID()
	tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}}
	f,e:=auth.NewQuietVirginEpochAdmissionFixture(ctx,od,tickets,witness,permitPub,owner,wp,release,epoch);if e!=nil{t.Fatal(e)}
	ring:=prospectiveRingAttemptConfig{Scope:scope,Incarnation:f.Incarnation,DeliveryEpoch:epoch,WriterInstance:instance,WitnessKey:witnessPub,PermitKey:permitPub,Tickets:tickets}
	config:=prospectiveEpochWriterConfig{Ring:ring,OwnerKey:op,ReceiptKey:writer,ReleaseDigest:release};store:=Store{DB:md,Scope:scope}
	p,psig,e:=store.signProspectiveVirginWriterAbsenceReview(ctx,config);if e!=nil{t.Fatal(e)}
	prepared,e:=f.PrepareVirgin(ctx,p,psig);if e!=nil{t.Fatal(e)}
	a,asig,e:=f.ApproveVirgin(ctx,p,psig,prepared,true);if e!=nil{t.Fatal(e)}
	r,rsig,e:=store.prepareProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig);if e!=nil{t.Fatal(e)}
	commit,commitSig,e:=f.CommitVirgin(ctx,p,psig,prepared,a,asig,r,rsig);if e!=nil{t.Fatal(e)}
	if e=store.commitProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig,r,rsig,commit,commitSig);e!=nil{t.Fatal(e)}
 seed:=prepared.Seed;d,e:=seed.Digest();if e!=nil{t.Fatal(e)}
 clientTLS,serverTLS,clientPin:=fenceRuntimePairTLS(t)
 server,e:=store.PrepareOrdinaryQuietFenceWriter(ctx,"1",OrdinaryQuietFenceWriterConfig{Seed:seed,ExpectedSeed:d,ReceiptKey:writer,WitnessPublic:witnessPub,PermitPublic:permitPub,Tickets:tickets,ClientSPKI:clientPin,TLS:serverTLS});if e!=nil{t.Fatal(e)}
 listener,e:=net.Listen("tcp4","127.0.0.1:0");if e!=nil{t.Fatal(e)}
 done:=make(chan error,1);go func(){done<-server.ServeTLS(listener,"","")}()
 defer func(){server.Close();<-done}()
 client,e:=quietdelivery.NewProspectiveFenceRuntimeClient(seed,clientTLS);if e!=nil{t.Fatal(e)};defer client.Close()
 if e=client.BindLoopbackFixture(listener.Addr().String());e!=nil{t.Fatal(e)}
 if acted,e:=f.RuntimeFenceDrain(ctx,seed,client);e!=nil||acted{t.Fatal("empty drain",acted,e)}
 if e=f.RuntimeFenceMutation(ctx,seed,1);e!=nil{t.Fatal("DND mutation",e)}
 if e=f.RuntimeFenceMutation(ctx,seed,2);e!=nil{t.Fatal("quiet mutation",e)}
 envelope,sig,e:=f.RuntimeFenceEnvelope(ctx,seed);if e!=nil{t.Fatal(e)}
 badTLS:=clientTLS;badTLS.OwnerSPKI[0]^=1
 bad,e:=quietdelivery.NewProspectiveFenceRuntimeClient(seed,badTLS);if e!=nil{t.Fatal(e)};defer bad.Close()
 if e=bad.BindLoopbackFixture(listener.Addr().String());e!=nil{t.Fatal(e)}
 if _,_,e=bad.Deliver(ctx,envelope,sig);e==nil{t.Fatal("wrong TLS pin accepted")}
 if _,_,e=client.Deliver(ctx,envelope,make([]byte,64));e==nil{t.Fatal("forged signature accepted")}
 var n int
 if e=md.QueryRow(ctx,"SELECT count(*) FROM messenger_quiet_prospective_fence_events").Scan(&n);e!=nil||n!=0{t.Fatal("invalid transport changed writer",n,e)}
 // Simulate owner crash/lost response: writer committed but owner did not
 // attach. Actual next drain must replay generation 2 and receive same receipt.
 rr,ss,e:=client.Deliver(ctx,envelope,sig);if e!=nil{t.Fatal(e)}
 receipt,e:=quietdelivery.ProspectiveFenceReceiptDigest(seed,envelope,rr,ss);if e!=nil{t.Fatal(e)}
 if e=od.QueryRow(ctx,"SELECT count(*) FROM phara_quiet_prospective_fence_events WHERE writer_receipt_sha256 IS NOT NULL").Scan(&n);e!=nil||n!=0{t.Fatal("owner inferred receipt",n,e)}
 for i:=0;i<2;i++{if acted,e:=f.RuntimeFenceDrain(ctx,seed,client);e!=nil||!acted{t.Fatal("actual signed drain",i,acted,e)}}
 if acted,e:=f.RuntimeFenceDrain(ctx,seed,client);e!=nil||acted{t.Fatal("unexpected repeat after receipts",acted,e)}
 var digest []byte
 if e=od.QueryRow(ctx,"SELECT writer_receipt_sha256 FROM phara_quiet_prospective_fence_events WHERE recipient_id=$1 AND generation=2",f.Actor).Scan(&digest);e!=nil||!bytes.Equal(digest,receipt[:]){t.Fatal("replayed receipt mismatch",e)}
 if e=od.QueryRow(ctx,"SELECT count(*) FROM phara_quiet_prospective_fence_events WHERE writer_receipt_sha256 IS NOT NULL AND received_at IS NOT NULL").Scan(&n);e!=nil||n!=2{t.Fatal("owner durable receipt count",n,e)}
 if e=md.QueryRow(ctx,"SELECT count(*) FROM messenger_quiet_prospective_fence_events").Scan(&n);e!=nil||n!=2{t.Fatal("writer durable receipt count",n,e)}
 var coherent bool
 if e=md.QueryRow(ctx,"SELECT generation=3 AND phase='current' FROM messenger_quiet_prospective_policy_fences WHERE recipient_id=$1 AND delivery_epoch=$2::uuid",f.Actor,epoch).Scan(&coherent);e!=nil||!coherent{t.Fatal("writer current projection",e)}
 t.Log("PASS actual fresh virgin epoch, DND/quiet owner events, exact mTLS signed writer receipt, lost-response replay and durable exact attachment, no fake receipt")
}
func fenceRuntimePairTLS(t *testing.T)(platform.PrivateMTLSConfigReview,platform.PrivateMTLSServerConfigReview,[32]byte){
 t.Helper();now:=time.Now();caPub,caKey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
 ca:=&x509.Certificate{SerialNumber:big.NewInt(1),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),IsCA:true,BasicConstraintsValid:true,KeyUsage:x509.KeyUsageCertSign}
 caDER,e:=x509.CreateCertificate(rand.Reader,ca,ca,caPub,caKey);if e!=nil{t.Fatal(e)}
 cert,e:=x509.ParseCertificate(caDER);if e!=nil{t.Fatal(e)}
 caPEM:=pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:caDER})
 leaf:=func(n int64,name string,usage x509.ExtKeyUsage)([]byte,[]byte,[32]byte){
  pub,key,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
  tmpl:=&x509.Certificate{SerialNumber:big.NewInt(n),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),DNSNames:[]string{name},KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{usage}}
  der,e:=x509.CreateCertificate(rand.Reader,tmpl,cert,pub,caKey);if e!=nil{t.Fatal(e)}
  parsed,e:=x509.ParseCertificate(der);if e!=nil{t.Fatal(e)}
  pk,e:=x509.MarshalPKCS8PrivateKey(key);if e!=nil{t.Fatal(e)}
  return pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der}),pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:pk}),sha256.Sum256(parsed.RawSubjectPublicKeyInfo)
 }
 sc,sk,sp:=leaf(2,"messenger",x509.ExtKeyUsageServerAuth);cc,ck,cp:=leaf(3,"app",x509.ExtKeyUsageClientAuth)
 return platform.PrivateMTLSConfigReview{OwnerRootPEM:caPEM,ClientCertPEM:cc,ClientKeyPEM:ck,OwnerSPKI:sp},platform.PrivateMTLSServerConfigReview{ClientRootsPEM:caPEM,ServerCertPEM:sc,ServerKeyPEM:sk},cp
}
