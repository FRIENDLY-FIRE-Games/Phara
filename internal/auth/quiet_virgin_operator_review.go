package auth

// Explicit owner-only virgin epoch operator. No default startup, no policy
// or delivery activation. One bounded prepared challenge per configured
// maintenance instance; passwords/TOTP are never retained or forwarded.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/hex"
 "encoding/json"
 "net/http"
 "sync/atomic"
 "time"

 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
 "phara/internal/schema75"
)

const ordinaryVirginEpochRoute="/api/auth/admin/quiet-virgin-epoch-review/"
type OrdinaryVirginEpochOwnerConfig struct {
 Pin quietdelivery.VirginEpochPin
 OwnerKey,WitnessKey ed25519.PrivateKey
 PermitPublic ed25519.PublicKey
 Tickets platform.Verifier
 WriterTLS platform.PrivateMTLSConfigReview
 WriterIP string
}
type virginOwnerPending struct{
 prepared prospectiveEpochPrepared
 absence quietdelivery.VirginEpochAbsence
 attempted bool
 approval *quietdelivery.VirginEpochPrepare
 receipt *quietdelivery.VirginEpochPrepared
 commit *quietdelivery.VirginEpochCommit
 confirmed *quietdelivery.SignedVirginEpochCommitted
}
type ordinaryVirginEpochOperator struct{
 pin quietdelivery.VirginEpochPin
 config prospectiveEpochOwnerConfig
 writer *quietdelivery.VirginEpochClient
 slot chan struct{}
 pending *virginOwnerPending
 closed atomic.Bool
}
func(c OrdinaryVirginEpochOwnerConfig) compile()(prospectiveEpochOwnerConfig,error){
 deny:=func()(prospectiveEpochOwnerConfig,error){return prospectiveEpochOwnerConfig{},errProspectivePolicy}
 if !c.Pin.Valid()||len(c.OwnerKey)!=ed25519.PrivateKeySize||len(c.WitnessKey)!=ed25519.PrivateKeySize||!bytes.Equal(c.OwnerKey.Public().(ed25519.PublicKey),c.Pin.OwnerKey[:])||c.Tickets.Scope!=c.Pin.Binding.Scope||c.Tickets.Audience!="messenger"||len(c.Tickets.Keys)<1||len(c.Tickets.Keys)>2{return deny()}
 for _,k:=range []ed25519.PrivateKey{c.OwnerKey,c.WitnessKey}{if bytes.Equal(k.Seed(),make([]byte,32))||!bytes.Equal(k,ed25519.NewKeyFromSeed(k.Seed())){return deny()}}
 keys:=[][]byte{c.Pin.OwnerKey[:],c.Pin.WriterKey[:],c.WitnessKey.Public().(ed25519.PublicKey),c.PermitPublic}
 tickets:=platform.Verifier{Scope:c.Tickets.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{},KeyNotAfter:map[string]time.Time{}}
 for id,k:=range c.Tickets.Keys{if !platform.ValidKeyID(id){return deny()};keys=append(keys,k);tickets.Keys[id]=bytes.Clone(k)}
 for id,t:=range c.Tickets.KeyNotAfter{if _,ok:=tickets.Keys[id];!ok||t.IsZero(){return deny()};tickets.KeyNotAfter[id]=t}
 for i,k:=range keys{if len(k)!=32||bytes.Equal(k,make([]byte,32)){return deny()};for _,p:=range keys[:i]{if bytes.Equal(k,p){return deny()}}}
 b:=c.Pin.Binding
 out:=prospectiveEpochOwnerConfig{Ring:prospectiveRingReceiverOwnerConfig{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,Tickets:tickets,SigningKey:bytes.Clone(c.WitnessKey)},PermitKey:bytes.Clone(c.PermitPublic),OwnerKey:bytes.Clone(c.OwnerKey),WriterKey:c.Pin.WriterKey,ReleaseDigest:c.Pin.ReleaseDigest}
 if _,e:=out.seedSkeleton(b);e!=nil{return deny()};return out,nil
}
// Explicit configuration before Register, separate from runtime delivery.
// No environment reads, no automatic writer proof/owner action. HTTPS
// ordinary service is mandatory; the writer transport has independent mTLS.
func(s *Service) ConfigureOrdinaryVirginEpochOperator(parent context.Context,flag string,input OrdinaryVirginEpochOwnerConfig)(func(),error){
 off:=func(){}
 if flag==""||flag=="0"{return off,nil}
 if flag!="1"||s==nil||s.db==nil||!s.secure||s.virginEpochOperator!=nil||s.workspaceAlertReviewConfig!=nil||s.quietFenceRuntimeActive.Load(){return nil,errProspectivePolicy}
 c,e:=input.compile();if e!=nil{return nil,e}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 if !s.ordinaryPresenceCurrent(ctx){return nil,errProspectivePolicy}
 if e=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  if e:=schema75.CheckOwnerTx(ctx,tx);e!=nil{return e}
  var scope,inc string
  if e:=tx.QueryRow(ctx,"SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open'").Scan(&scope,&inc);e!=nil||scope!=input.Pin.Binding.Scope||inc!=input.Pin.Binding.Incarnation{return errProspectivePolicy};return nil
 });e!=nil{return nil,e}
 var writer *quietdelivery.VirginEpochClient
 if input.WriterIP!="" {writer,e=quietdelivery.NewPinnedVirginEpochClient(input.Pin,input.WriterTLS,input.WriterIP)}else{writer,e=quietdelivery.NewVirginEpochClient(input.Pin,input.WriterTLS)}
 if e!=nil{return nil,e}
 op:=&ordinaryVirginEpochOperator{pin:input.Pin,config:c,writer:writer,slot:make(chan struct{},1)}
 s.virginEpochOperator=op
 return func(){op.slot<-struct{}{};defer func(){<-op.slot}();op.closed.Store(true);op.writer.Close();clear(op.config.OwnerKey);clear(op.config.Ring.SigningKey);op.pending=nil},nil
}
func(s *Service) registerOrdinaryVirginEpochOperator(mux *http.ServeMux){
 if s.virginEpochOperator!=nil{for _,action:=range []string{"prepare","approve","resume"}{mux.HandleFunc("POST "+ordinaryVirginEpochRoute+action,s.ordinaryVirginEpochOperatorHTTP)}}
}
func(s *Service) virginOperatorAuthority(parent context.Context,op *ordinaryVirginEpochOperator,actor int64,hash []byte,p *virginOwnerPending)error{
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 return pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  if e:=schema75.CheckOwnerTx(ctx,tx);e!=nil{return e}
  f,e:=s.lockFreshOwnerIdentityForPurpose(ctx,tx,actor,hash,false,freshOwnerVirginQuietEpoch)
  if e!=nil||f.authority.scope!=op.pin.Binding.Scope||f.authority.incarnation!=op.pin.Binding.Incarnation{return errProspectivePolicy}
  if p!=nil{i:=p.prepared.Intent;if i.Actor!=actor||i.SessionHash!=f.authority.sessionDigest||i.SessionEpoch!=f.authority.epoch||i.AuthorityRevision!=f.authority.revision||!s.now().UTC().Before(i.ExpiresAt){return errProspectivePolicy}}
  return nil
 })
}
type virginEpochCapability struct{
 Version int `json:"version"`
 Account int64 `json:"accountId"`
 Scope string `json:"scope"`
 Incarnation string `json:"incarnation"`
 DeliveryEpoch string `json:"deliveryEpoch"`
 WriterInstance string `json:"writerInstance"`
 ReleaseDigest string `json:"releaseDigest"`
 PinDigest string `json:"pinDigest"`
}
func(s *Service) currentVirginEpochCapability(r *http.Request,account browserSession)*virginEpochCapability{
 op:=s.virginEpochOperator
 if op==nil||op.closed.Load()||!account.Admin||!account.MFA||s.workspaceAlertReviewConfig!=nil||s.quietFenceRuntimeActive.Load(){return nil}
 hash:=hashToken(s.cookieToken(r,"phara_session"));defer clear(hash)
 if e:=s.virginOperatorAuthority(r.Context(),op,account.ID,hash,nil);e!=nil{return nil}
 d,e:=op.pin.Digest();if e!=nil{return nil};b:=op.pin.Binding
 return &virginEpochCapability{Version:1,Account:account.ID,Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,WriterInstance:b.WriterInstance,ReleaseDigest:hex.EncodeToString(op.pin.ReleaseDigest[:]),PinDigest:hex.EncodeToString(d[:])}
}
type virginOperatorSummary struct{
 Challenge string `json:"challenge"`
 SeedDigest string `json:"seedDigest"`
 ReleaseDigest string `json:"releaseDigest"`
 Targets int `json:"targets"`
 Expires time.Time `json:"expires"`
 State string `json:"state"`
}
func virginSummary(p *virginOwnerPending,state string)virginOperatorSummary{
 i:=p.prepared.Intent
 out:=virginOperatorSummary{Challenge:i.Challenge,SeedDigest:hex.EncodeToString(i.SeedDigest[:]),ReleaseDigest:hex.EncodeToString(i.ReleaseDigest[:]),Targets:len(p.prepared.Seed.Targets),Expires:i.ExpiresAt,State:state}
 return out
}
func(s *Service) virginOperatorContinue(ctx context.Context,op *ordinaryVirginEpochOperator,p *virginOwnerPending)error{
 if p.approval==nil{return errProspectivePolicy}
 // Even exact replay revalidates the live committed owner and writer rows;
 // no cached positive confirmation can substitute after an authority change.
 if p.receipt==nil{r,e:=op.writer.Prepare(ctx,*p.approval);if e!=nil{return e};p.receipt=&r}
 a:=p.approval;receipt:=p.receipt
 c,sig,e:=s.commitProspectiveVirginEpochReview(ctx,op.config,a.Absence.Proof,a.Absence.Signature,a.Seed,a.Approval,a.Signature,receipt.Receipt,receipt.Signature);if e!=nil{return e}
 if p.commit!=nil&&(p.commit.Commit!=c||!bytes.Equal(p.commit.Signature,sig)){return errProspectivePolicy}
 p.commit=&quietdelivery.VirginEpochCommit{Prepare:*a,Writer:*receipt,Commit:c,Signature:sig}
 confirmed,e:=op.writer.Commit(ctx,*p.commit);if e!=nil{return e};p.confirmed=&confirmed
 return nil
}
func strictVirginOperatorRequest(raw []byte,out any,keys ...string)bool{
 var fields map[string]json.RawMessage;if !platform.DecodeStrictJSON(raw,&fields)||fields==nil||len(fields)!=len(keys){return false};for _,key:=range keys{v,ok:=fields[key];if !ok||bytes.Equal(bytes.TrimSpace(v),[]byte("null")){return false}};return platform.DecodeStrictJSON(raw,out)
}
func(s *Service) ordinaryVirginEpochOperatorHTTP(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 op:=s.virginEpochOperator
 if op==nil||s.workspaceAlertReviewConfig!=nil||s.quietFenceRuntimeActive.Load(){http.NotFound(w,r);return}
 if r.Method!=http.MethodPost||r.URL.RawPath!=""||r.URL.RawQuery!=""||r.URL.ForceQuery||len(r.Header.Values("Origin"))!=1||r.Header.Get("Origin")!=s.origin{http.Error(w,"forbidden",http.StatusForbidden);return}
 scopes:=r.Header.Values("X-Phara-Presence-Scope");actor:=ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
 if len(scopes)!=1||scopes[0]!=op.pin.Binding.Scope||actor==0{invalidCredentials(w);return}
 a,ok:=s.requireAccount(w,r);if !ok{return};if a.ID!=actor{invalidCredentials(w);return}
 hash:=hashToken(s.cookieToken(r,"phara_session"));defer clear(hash)
 select{case op.slot<-struct{}{}:defer func(){<-op.slot}();default:respond(w,409,map[string]string{"error":"epoch-busy"});return}
 if op.closed.Load(){http.NotFound(w,r);return}
 deny:=func(){respond(w,403,map[string]string{"error":"epoch-unavailable"})}
 ctx,cancel:=context.WithTimeout(r.Context(),12*time.Second);defer cancel()
 var raw json.RawMessage;if !readJSON(w,r,&raw,4096){return};defer clear(raw)
 switch r.URL.Path{
 case ordinaryVirginEpochRoute+"prepare":
  var q map[string]json.RawMessage;if !platform.DecodeStrictJSON(raw,&q)||q==nil||len(q)!=0{deny();return}
  if e:=s.virginOperatorAuthority(ctx,op,actor,hash,nil);e!=nil{deny();return}
  if old:=op.pending;old!=nil{
   if old.attempted||s.now().UTC().Before(old.prepared.Intent.ExpiresAt){respond(w,409,map[string]string{"error":"epoch-existing-challenge"});return}
   op.pending=nil
  }
  absence,e:=op.writer.Absence(ctx);if e!=nil{deny();return}
  prepared,e:=s.prepareProspectiveVirginEpochReview(ctx,op.config,absence.Proof,absence.Signature,actor,hash);if e!=nil{deny();return}
  op.pending=&virginOwnerPending{prepared:prepared,absence:absence}
  respond(w,200,virginSummary(op.pending,"prepared"))
 case ordinaryVirginEpochRoute+"approve",ordinaryVirginEpochRoute+"resume":
  p:=op.pending;if p==nil||s.virginOperatorAuthority(ctx,op,actor,hash,p)!=nil{deny();return}
  if r.URL.Path==ordinaryVirginEpochRoute+"approve"{
   var q struct{Challenge string `json:"challenge"`;Password string `json:"password"`;Code string `json:"code"`}
   if !strictVirginOperatorRequest(raw,&q,"challenge","password","code")||q.Challenge!=p.prepared.Intent.Challenge||len(q.Password)==0||len(q.Password)>maxPasswordBytes||len(q.Code)!=6||p.attempted{deny();return}
   p.attempted=true
   approval,sig,e:=s.approveProspectiveVirginEpochReview(ctx,op.config,p.absence.Proof,p.absence.Signature,p.prepared,actor,hash,q.Password,q.Code)
   q.Password="";q.Code=""
   if e!=nil{deny();return}
   p.approval=&quietdelivery.VirginEpochPrepare{Seed:p.prepared.Seed,Absence:p.absence,Approval:approval,Signature:sig}
  }else{
   var q struct{Challenge string `json:"challenge"`}
   if !strictVirginOperatorRequest(raw,&q,"challenge")||q.Challenge!=p.prepared.Intent.Challenge||!p.attempted{deny();return}
   if p.approval==nil{
    approval,sig,e:=s.resumeProspectiveVirginApprovalReview(ctx,op.config,p.absence.Proof,p.absence.Signature,p.prepared,actor,hash);if e!=nil{deny();return}
    p.approval=&quietdelivery.VirginEpochPrepare{Seed:p.prepared.Seed,Absence:p.absence,Approval:approval,Signature:sig}
   }
  }
  if e:=s.virginOperatorContinue(ctx,op,p);e!=nil{respond(w,202,virginSummary(p,"pending"));return}
  if e:=s.virginOperatorAuthority(ctx,op,actor,hash,p);e!=nil{deny();return}
  respond(w,200,virginSummary(p,"committed"))
 default:http.NotFound(w,r)
 }
}
