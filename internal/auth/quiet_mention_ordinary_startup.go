package auth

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
type OrdinaryMentionOwnerConfig struct{
 PeerSPKI [32]byte
 AudienceRequest []byte
 AudienceSigner platform.Signer
 PermitKey ed25519.PrivateKey
 TLS platform.PrivateMTLSServerConfigReview
}
// Independent private-only startup; explicit default off. Exact already
// approved owner74 optional delivery config and receipt runtime are required.
// No ordinary public or direct presence listener composition.
func(s *Service) PrepareOrdinaryMentionOwnerServer(parent context.Context,flag string,input OrdinaryMentionOwnerConfig)(*http.Server,error){
 if flag==""||flag=="0"{return nil,nil}
 if flag!="1"||s==nil||s.workspaceAlertReviewConfig==nil||!s.quietFenceRuntimeActive.Load()||s.presenceReview==nil||input.PeerSPKI==([32]byte{})||!platform.ValidKeyID(input.AudienceSigner.KeyID)||len(input.AudienceSigner.Key)!=ed25519.PrivateKeySize||len(input.PermitKey)!=ed25519.PrivateKeySize{return nil,errOrdinaryFenceRuntime}
 c:=*s.workspaceAlertReviewConfig;b:=c.Fence.Seed.Binding
 for _,k:=range []ed25519.PrivateKey{input.AudienceSigner.Key,input.PermitKey}{if bytes.Equal(k.Seed(),make([]byte,32))||!bytes.Equal(k,ed25519.NewKeyFromSeed(k.Seed())){return nil,errOrdinaryFenceRuntime}}
 if !bytes.Equal(input.PermitKey.Public().(ed25519.PublicKey),c.Fence.PermitKey){return nil,errOrdinaryFenceRuntime}
 roles:=[][]byte{c.Fence.Seed.OwnerKey[:],c.Fence.Seed.WriterKey[:],c.AlertKey.Public().(ed25519.PublicKey),c.Fence.Ring.SigningKey.Public().(ed25519.PublicKey),c.Fence.PermitKey,input.AudienceRequest,input.AudienceSigner.Key.Public().(ed25519.PublicKey)}
 for _,k:=range c.Fence.Ring.Tickets.Keys{roles=append(roles,k)}
 for i,k:=range roles{if len(k)!=32||bytes.Equal(k,make([]byte,32)){return nil,errOrdinaryFenceRuntime};for _,p:=range roles[:i]{if bytes.Equal(k,p){return nil,errOrdinaryFenceRuntime}}}
 for _,a:=range []ed25519.PrivateKey{c.AlertKey,c.Fence.EventKey,c.Fence.Ring.SigningKey,input.PermitKey,input.AudienceSigner.Key}{if bytes.Equal(a.Seed(),input.AudienceRequest){return nil,errOrdinaryFenceRuntime}}
 ctx,cancel:=context.WithTimeout(parent,3*time.Second);defer cancel()
 if !s.ordinaryPresenceCurrent(ctx){return nil,errOrdinaryFenceRuntime}
 if e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{_,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,c.Fence,0);return e});e!=nil{return nil,e}
 ring:=c.Fence.Ring;ring.Host="app:8445";ring.PeerSPKI=input.PeerSPKI
 audience,e:=s.OrdinaryMentionAudienceHandler(ctx,OrdinaryMentionAudienceConfig{Host:ring.Host,Scope:b.Scope,Incarnation:b.Incarnation,PeerSPKI:input.PeerSPKI,Request:bytes.Clone(input.AudienceRequest),Signer:input.AudienceSigner,Verifier:ring.Tickets});if e!=nil{return nil,e}
 tc,e:=platform.NewPrivateMTLSServerReview(input.TLS,"app");if e!=nil{return nil,e}
 pin:=input.PeerSPKI;tc.VerifyConnection=func(cs tls.ConnectionState)error{if len(cs.PeerCertificates)==0||len(cs.VerifiedChains)==0||sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)!=pin{return errOrdinaryFenceRuntime};return nil}
 permit:=s.prospectiveMentionPermitHandlerReview(ring,bytes.Clone(input.PermitKey))
 mux:=http.NewServeMux();mux.Handle("POST "+quietdelivery.RingReceiverV2Path,s.prospectiveRingReceiverOwnerHandlerReview(ring));mux.Handle("POST "+quietdelivery.MentionAudiencePath,audience);mux.Handle("POST "+quietdelivery.MentionPermitIssuePath,permit);mux.Handle("POST "+quietdelivery.MentionPermitRevalidatePath,permit)
 return &http.Server{Handler:mux,TLSConfig:tc,ReadHeaderTimeout:2*time.Second,ReadTimeout:2*time.Second,WriteTimeout:3*time.Second,IdleTimeout:5*time.Second,MaxHeaderBytes:8192},nil
}
