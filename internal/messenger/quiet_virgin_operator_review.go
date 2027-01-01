package messenger

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/sha256"
 "crypto/tls"
 "net/http"
 "time"

 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
 "phara/internal/schema13"
)

type OrdinaryVirginEpochWriterConfig struct {
 Pin quietdelivery.VirginEpochPin
 ReceiptKey ed25519.PrivateKey
 WitnessPublic,PermitPublic ed25519.PublicKey
 Tickets platform.Verifier
 ClientSPKI [32]byte
 TLS platform.PrivateMTLSServerConfigReview
}
func(c OrdinaryVirginEpochWriterConfig) compile()(prospectiveEpochWriterConfig,error){
 deny:=func()(prospectiveEpochWriterConfig,error){return prospectiveEpochWriterConfig{},errProspectiveFenceDelivery}
 if !c.Pin.Valid()||c.ClientSPKI==([32]byte{})||len(c.ReceiptKey)!=ed25519.PrivateKeySize||bytes.Equal(c.ReceiptKey.Seed(),make([]byte,32))||!bytes.Equal(c.ReceiptKey.Public().(ed25519.PublicKey),c.Pin.WriterKey[:])||c.Tickets.Scope!=c.Pin.Binding.Scope||c.Tickets.Audience!="messenger"||len(c.Tickets.Keys)<1||len(c.Tickets.Keys)>2{return deny()}
 keys:=[][]byte{c.Pin.OwnerKey[:],c.Pin.WriterKey[:],c.WitnessPublic,c.PermitPublic}
 tickets:=platform.Verifier{Scope:c.Tickets.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{},KeyNotAfter:map[string]time.Time{}}
 for id,k:=range c.Tickets.Keys{if !platform.ValidKeyID(id){return deny()};keys=append(keys,k);tickets.Keys[id]=bytes.Clone(k)}
 for id,t:=range c.Tickets.KeyNotAfter{if _,ok:=tickets.Keys[id];!ok||t.IsZero(){return deny()};tickets.KeyNotAfter[id]=t}
 for i,k:=range keys{if len(k)!=32||bytes.Equal(k,make([]byte,32)){return deny()};for _,p:=range keys[:i]{if bytes.Equal(k,p){return deny()}}}
 b:=c.Pin.Binding
 out:=prospectiveEpochWriterConfig{Ring:prospectiveRingAttemptConfig{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,WriterInstance:b.WriterInstance,WitnessKey:bytes.Clone(c.WitnessPublic),PermitKey:bytes.Clone(c.PermitPublic),Tickets:tickets},OwnerKey:c.Pin.OwnerKey,ReceiptKey:bytes.Clone(c.ReceiptKey),ReleaseDigest:c.Pin.ReleaseDigest}
 if _,e:=out.writerPublic();e!=nil{return deny()};return out,nil
}
func(s Store) confirmVirginWriterCommit(parent context.Context,c prospectiveEpochWriterConfig,pin quietdelivery.VirginEpochPin,q quietdelivery.VirginEpochCommit)(quietdelivery.SignedVirginEpochCommitted,error){
 var out quietdelivery.SignedVirginEpochCommitted
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 a:=q.Prepare
 e:=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
  ch,e:=lockProspectiveVirginWriter(ctx,tx,c,a.Absence.Proof,a.Absence.Signature,a.Seed,a.Approval,a.Signature);if e!=nil||ch!=a.Approval.ClosureDigest{return errProspectiveFenceDelivery}
  var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return e}
  ah,e:=quietdelivery.VerifyProspectiveEpochApproval(a.Seed,a.Approval,a.Signature,now);if e!=nil{return e}
  h,e:=pin.VerifyCommit(q,now);if e!=nil{return e}
  row,e:=readProspectiveWriterEpoch(ctx,tx,a.Approval,ah);if e!=nil||row.Committed==nil||!bytes.Equal(row.Commit,h[:])||!row.Prepared.Equal(q.Writer.Receipt.PreparedAt)||!row.Expires.Equal(q.Writer.Receipt.ExpiresAt){return errProspectiveFenceDelivery}
  if e=verifyProspectivePreparedSeed(ctx,tx,a.Seed);e!=nil{return e}
  out.Confirmation=quietdelivery.VirginEpochCommitted{Binding:pin.Binding,SeedDigest:q.Commit.SeedDigest,OwnerCommitDigest:h,CommittedAt:*row.Committed}
  out.Signature,e=quietdelivery.SignVirginEpochCommitted(pin,q,out.Confirmation,c.ReceiptKey,now);return e
 })
 if e!=nil||ctx.Err()!=nil{return quietdelivery.SignedVirginEpochCommitted{},errProspectiveFenceDelivery};return out,nil
}
// Return a dedicated private TLS server only. No ordinary public router or
// automatic startup/virgin proof; caller must explicitly bind the reviewed
// private interface. The actual independently signed writer durable steps are
// the only positive replies. No synthetic callback injection.
func(s Store) PrepareOrdinaryVirginEpochWriter(parent context.Context,flag string,input OrdinaryVirginEpochWriterConfig)(*http.Server,error){
 if flag==""||flag=="0"{return nil,nil}
 if flag!="1"||s.DB==nil||s.Scope!=input.Pin.Binding.Scope{return nil,errProspectiveFenceDelivery}
 c,e:=input.compile();if e!=nil{return nil,e}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 if e=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{return schema13.CheckTx(ctx,tx,s.Scope)});e!=nil{return nil,e}
 tc,e:=platform.NewPrivateMTLSServerReview(input.TLS,"messenger");if e!=nil{return nil,e}
 peer:=input.ClientSPKI;pin:=input.Pin
 tc.VerifyConnection=func(cs tls.ConnectionState)error{if len(cs.PeerCertificates)==0||len(cs.VerifiedChains)==0||sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)!=peer{return errProspectiveFenceDelivery};return nil}
 slot:=make(chan struct{},1)
 handler:=http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  deny:=func(){http.Error(w,"unavailable",http.StatusServiceUnavailable)}
  if !quietdelivery.VirginEpochRequestOK(r,peer){http.Error(w,"forbidden",http.StatusForbidden);return}
  select{case slot<-struct{}{}:defer func(){<-slot}();default:deny();return};defer r.Body.Close()
  switch r.URL.Path{
  case quietdelivery.VirginEpochAbsencePath:
   var q quietdelivery.VirginEpochPin;if !quietdelivery.ReadVirginEpochWire(r.Body,&q)||q!=pin{deny();return}
   p,sig,e:=s.signProspectiveVirginWriterAbsenceReview(r.Context(),c);out:=quietdelivery.VirginEpochAbsence{Proof:p,Signature:sig}
   if e!=nil||!pin.VerifyAbsence(out,time.Now().UTC())||!quietdelivery.WriteVirginEpochWire(w,out){deny()}
  case quietdelivery.VirginEpochPreparePath:
   var q quietdelivery.VirginEpochPrepare;if !quietdelivery.ReadVirginEpochWire(r.Body,&q)||!pin.VerifyPrepare(q,time.Now().UTC()){deny();return}
   receipt,sig,e:=s.prepareProspectiveVirginWriterEpochReview(r.Context(),c,q.Seed,q.Absence.Proof,q.Absence.Signature,q.Approval,q.Signature)
   out:=quietdelivery.VirginEpochPrepared{Receipt:receipt,Signature:sig}
   if e!=nil||!pin.VerifyPrepared(q,out,time.Now().UTC())||!quietdelivery.WriteVirginEpochWire(w,out){deny()}
  case quietdelivery.VirginEpochCommitPath:
   var q quietdelivery.VirginEpochCommit;if !quietdelivery.ReadVirginEpochWire(r.Body,&q){deny();return};if _,e:=pin.VerifyCommit(q,time.Now().UTC());e!=nil{deny();return}
   a:=q.Prepare
   if e:=s.commitProspectiveVirginWriterEpochReview(r.Context(),c,a.Seed,a.Absence.Proof,a.Absence.Signature,a.Approval,a.Signature,q.Writer.Receipt,q.Writer.Signature,q.Commit,q.Signature);e!=nil{deny();return}
   out,e:=s.confirmVirginWriterCommit(r.Context(),c,pin,q)
   if e!=nil||!pin.VerifyCommitted(q,out,time.Now().UTC())||!quietdelivery.WriteVirginEpochWire(w,out){deny()}
  default:http.NotFound(w,r)
  }
 })
 mux:=http.NewServeMux();for _,path:=range []string{quietdelivery.VirginEpochAbsencePath,quietdelivery.VirginEpochPreparePath,quietdelivery.VirginEpochCommitPath}{mux.Handle(path,handler)}
 return &http.Server{Handler:mux,TLSConfig:tc,ReadHeaderTimeout:2*time.Second,ReadTimeout:2*time.Second,WriteTimeout:3*time.Second,IdleTimeout:5*time.Second,MaxHeaderBytes:8192},nil
}
