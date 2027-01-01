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
)
type OrdinaryQuietFenceWriterConfig struct{
 Seed quietdelivery.ProspectiveFenceSeed
 ExpectedSeed [32]byte
 ReceiptKey ed25519.PrivateKey
 WitnessPublic,PermitPublic ed25519.PublicKey
 Tickets platform.Verifier
 ClientSPKI [32]byte
 TLS platform.PrivateMTLSServerConfigReview
}
func(c OrdinaryQuietFenceWriterConfig) compile()(prospectiveFenceWriterConfig,error){
 deny:=func()(prospectiveFenceWriterConfig,error){return prospectiveFenceWriterConfig{},errProspectiveFenceDelivery}
 d,e:=c.Seed.Digest();b:=c.Seed.Binding
 if e!=nil||d!=c.ExpectedSeed||c.ClientSPKI==([32]byte{})||len(c.ReceiptKey)!=ed25519.PrivateKeySize||bytes.Equal(c.ReceiptKey.Seed(),make([]byte,32))||!bytes.Equal(c.ReceiptKey,ed25519.NewKeyFromSeed(c.ReceiptKey.Seed()))||!bytes.Equal(c.ReceiptKey.Public().(ed25519.PublicKey),c.Seed.WriterKey[:])||c.Tickets.Scope!=b.Scope||c.Tickets.Audience!="messenger"||len(c.Tickets.Keys)<1||len(c.Tickets.Keys)>2{return deny()}
 keys:=[][]byte{c.Seed.OwnerKey[:],c.Seed.WriterKey[:],c.WitnessPublic,c.PermitPublic}
 tickets:=platform.Verifier{Scope:b.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{},KeyNotAfter:map[string]time.Time{}}
 for id,k:=range c.Tickets.Keys{if !platform.ValidKeyID(id){return deny()};keys=append(keys,k);tickets.Keys[id]=bytes.Clone(k)}
 for id,t:=range c.Tickets.KeyNotAfter{if _,ok:=tickets.Keys[id];!ok||t.IsZero(){return deny()};tickets.KeyNotAfter[id]=t}
 for i,k:=range keys{if len(k)!=32||bytes.Equal(k,make([]byte,32)){return deny()};for _,p:=range keys[:i]{if bytes.Equal(k,p){return deny()}}}
 seed:=c.Seed;seed.Targets=append([]quietdelivery.ProspectiveFenceSeedTarget(nil),seed.Targets...)
 out:=prospectiveFenceWriterConfig{Seed:seed,ReceiptKey:bytes.Clone(c.ReceiptKey),Ring:prospectiveRingAttemptConfig{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,WriterInstance:b.WriterInstance,WitnessKey:bytes.Clone(c.WitnessPublic),PermitKey:bytes.Clone(c.PermitPublic),Tickets:tickets}}
 if !out.valid(){return deny()};return out,nil
}

// Return an isolated TLS listener configuration, not part of the public
// Server.Handler. Off does not read DB, key or TLS input. Caller must bind an
// exact dedicated private interface; no wildcard service listener.
func(s Store) PrepareOrdinaryQuietFenceWriter(parent context.Context,flag string,input OrdinaryQuietFenceWriterConfig)(*http.Server,error){
 if flag==""||flag=="0"{return nil,nil}
 if flag!="1"||s.DB==nil||s.Scope!=input.Seed.Binding.Scope{return nil,errProspectiveFenceDelivery}
 c,e:=input.compile();if e!=nil{return nil,e}
 ctx,cancel:=context.WithTimeout(parent,3*time.Second);defer cancel()
 if e=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
  if e:=lockProspectiveFenceWriterEpoch(ctx,tx,c);e!=nil{return e}
  g,e:=readProspectiveWriterMap(ctx,tx,c.Seed.Binding.DeliveryEpoch,0,false);if e!=nil{return e};if _,e=verifyProspectiveWriterMap(ctx,tx,c.Seed,0,g);e!=nil{return e}
  var ids []int64;if e=tx.QueryRow(ctx,"SELECT array_agg(recipient_id ORDER BY recipient_id) FROM public.messenger_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid",c.Seed.Binding.DeliveryEpoch).Scan(&ids);e!=nil||len(ids)!=len(c.Seed.Targets){return errProspectiveFenceDelivery}
  for i,id:=range ids{if c.Seed.Targets[i].Recipient!=id{return errProspectiveFenceDelivery}}
  return nil
 });e!=nil{return nil,e}
 tc,e:=platform.NewPrivateMTLSServerReview(input.TLS,"messenger");if e!=nil{return nil,e}
 pin:=input.ClientSPKI
 tc.VerifyConnection=func(cs tls.ConnectionState)error{
  if len(cs.PeerCertificates)==0||len(cs.VerifiedChains)==0||sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)!=pin{return errProspectiveFenceDelivery};return nil
 }
 handler,e:=quietdelivery.NewProspectiveFenceRuntimeHandler(c.Seed,pin,func(ctx context.Context,env quietdelivery.ProspectiveFenceEnvelope,sig []byte)(quietdelivery.ProspectiveFenceReceipt,[]byte,error){return s.applyProspectiveFenceDeliveryReview(ctx,c,env,sig)})
 if e!=nil{return nil,e}
 mux:=http.NewServeMux();mux.Handle(quietdelivery.ProspectiveFenceRuntimePath,handler)
 return &http.Server{Handler:mux,TLSConfig:tc,ReadHeaderTimeout:2*time.Second,ReadTimeout:2*time.Second,WriteTimeout:3*time.Second,IdleTimeout:5*time.Second,MaxHeaderBytes:8192},nil
}
