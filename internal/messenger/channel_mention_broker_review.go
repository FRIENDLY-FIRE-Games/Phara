package messenger

// Explicit default-off ordinary route/source wiring candidate. The existing
// production startup guard remains closed, no owner private service listener
// changes or normal browser capability publication in this review.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/json"
 "net/http"
 "slices"
 "sync"
 "time"

 "github.com/gorilla/websocket"
 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
const ordinaryMentionReceiverPath="/api/messenger/v1/mention-events-review"
const mentionBrokerMax=64
type mentionCommittedTarget struct{Dispatch string;Recipient int64}
type mentionCommittedEvent struct{target mentionCommittedTarget;senderTicket string;binding mentionReviewAudienceBinding}
type mentionRecipientSlot struct{account int64;armed,offered bool;event chan mentionCommittedEvent}
type mentionSourceBroker struct{mu sync.Mutex;slots map[int64]*mentionRecipientSlot}
func newMentionSourceBroker()*mentionSourceBroker{return &mentionSourceBroker{slots:map[int64]*mentionRecipientSlot{}}}
func(b *mentionSourceBroker) reserve(account int64)*mentionRecipientSlot{
 b.mu.Lock();defer b.mu.Unlock()
 if account<=0||len(b.slots)>=mentionBrokerMax||b.slots[account]!=nil{return nil}
 s:=&mentionRecipientSlot{account:account,event:make(chan mentionCommittedEvent,1)};b.slots[account]=s;return s
}
func(b *mentionSourceBroker) arm(s *mentionRecipientSlot)bool{b.mu.Lock();defer b.mu.Unlock();if s==nil||b.slots[s.account]!=s{return false};s.armed=true;return true}
func(b *mentionSourceBroker) release(s *mentionRecipientSlot){b.mu.Lock();defer b.mu.Unlock();if s!=nil&&b.slots[s.account]==s{delete(b.slots,s.account)}}
func(b *mentionSourceBroker) offer(ticket string,binding mentionReviewAudienceBinding,targets []mentionCommittedTarget){
 // No poll or replay. At most one ephemeral retained event for each already
 // admitted socket. Unadmitted/busy recipients deliberately lose optional popup.
 if len(ticket)==0||len(ticket)>2048||len(targets)>maxMemberIDs{return}
 binding.Members=slices.Clone(binding.Members)
 b.mu.Lock();defer b.mu.Unlock()
 for _,t:=range targets{if t.Recipient<=0||!platform.ValidID(t.Dispatch){continue};s:=b.slots[t.Recipient];if s==nil||!s.armed||s.offered{continue};s.offered=true;s.event<-mentionCommittedEvent{target:t,senderTicket:ticket,binding:binding}}
}
type ordinaryMentionRuntime struct{config prospectiveMentionSocketConfig;send *mentionReviewSendComposition;broker *mentionSourceBroker;seed quietdelivery.ProspectiveFenceSeed}
type OrdinaryMentionRuntimeConfig struct{
 Seed quietdelivery.ProspectiveFenceSeed
 ExpectedSeed [32]byte
 WitnessPublic,PermitPublic ed25519.PublicKey
 AudienceRequest []byte
 AudienceKeys map[string]ed25519.PublicKey
 TLS platform.PrivateMTLSConfigReview
 OwnerOrigin string
}
func(s *Server) PrepareOrdinaryMentionRuntime(parent context.Context,flag string,input OrdinaryMentionRuntimeConfig)(func(),error){
 off:=func(){};if flag==""||flag=="0"{return off,nil}
 if flag!="1"||s==nil||s.Store.DB==nil||s.mentionRuntime!=nil||s.Identity==nil||s.PublicOrigin==""{return nil,errMentionReviewUnavailable}
 seed:=input.Seed;b:=seed.Binding;d,e:=seed.Digest()
 if e!=nil||d!=input.ExpectedSeed||s.Store.Scope!=b.Scope||s.Tickets.Scope!=b.Scope||s.Tickets.Audience!="messenger"||len(s.Tickets.Keys)<1||len(s.Tickets.Keys)>2||len(input.AudienceKeys)<1||len(input.AudienceKeys)>2{return nil,errMentionReviewUnavailable}
 roles:=[][]byte{seed.OwnerKey[:],seed.WriterKey[:],input.WitnessPublic,input.PermitPublic,input.AudienceRequest}
 tickets:=platform.Verifier{Scope:b.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{},KeyNotAfter:map[string]time.Time{}}
 for id,k:=range s.Tickets.Keys{if !platform.ValidKeyID(id){return nil,errMentionReviewUnavailable};roles=append(roles,k);tickets.Keys[id]=bytes.Clone(k)}
 for id,t:=range s.Tickets.KeyNotAfter{if _,ok:=tickets.Keys[id];!ok||t.IsZero(){return nil,errMentionReviewUnavailable};tickets.KeyNotAfter[id]=t}
 aud:=map[string]ed25519.PublicKey{};for id,k:=range input.AudienceKeys{if !platform.ValidKeyID(id){return nil,errMentionReviewUnavailable};roles=append(roles,k);aud[id]=bytes.Clone(k)}
 for i,k:=range roles{if len(k)!=32||bytes.Equal(k,make([]byte,32)){return nil,errMentionReviewUnavailable};for _,p:=range roles[:i]{if bytes.Equal(k,p){return nil,errMentionReviewUnavailable}}}
 seed.Targets=append([]quietdelivery.ProspectiveFenceSeedTarget(nil),seed.Targets...)
 ring:=prospectiveRingAttemptConfig{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,WriterInstance:b.WriterInstance,WitnessKey:bytes.Clone(input.WitnessPublic),PermitKey:bytes.Clone(input.PermitPublic),Tickets:tickets}
 // This epoch check requires only the public approved seed and actual
 // writer DB, not access to the private writer receipt signing key.
 ctx,cancel:=context.WithTimeout(parent,3*time.Second);defer cancel()
 if e=pgx.BeginFunc(ctx,s.Store.DB,func(tx pgx.Tx)error{
  if e:=lockProspectiveFenceWriterEpoch(ctx,tx,prospectiveFenceWriterConfig{Ring:ring,Seed:seed});e!=nil{return e}
  m,e:=readProspectiveWriterMap(ctx,tx,b.DeliveryEpoch,0,false);if e!=nil{return e};if _,e=verifyProspectiveWriterMap(ctx,tx,seed,0,m);e!=nil{return e}
  var ids []int64;if e=tx.QueryRow(ctx,"SELECT array_agg(recipient_id ORDER BY recipient_id) FROM public.messenger_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid",b.DeliveryEpoch).Scan(&ids);e!=nil||len(ids)!=len(seed.Targets){return errMentionReviewUnavailable}
  for i,id:=range ids{if seed.Targets[i].Recipient!=id{return errMentionReviewUnavailable}};return nil
 });e!=nil{return nil,e}
 owner,e:=quietdelivery.NewRingReceiverV2ClientReview(input.OwnerOrigin,input.TLS,ring.WitnessKey);if e!=nil{return nil,e}
 config:=prospectiveMentionSocketConfig{Ring:ring,Owner:owner,AudienceRequest:bytes.Clone(input.AudienceRequest),AudienceKeys:aud}
 broker:=newMentionSourceBroker();g:=&mentionReviewSendComposition{incarnation:b.Incarnation,audienceKeys:aud,audience:func(ctx context.Context,ticket string,binding mentionReviewAudienceBinding)(mentionReviewSignedOwner,error){return owner.FetchMentionAudience(ctx,config.AudienceRequest,tickets,ticket,binding)},committed:broker.offer}
 s.mentionRuntime=&ordinaryMentionRuntime{config:config,send:g,broker:broker,seed:seed}
 return owner.Close,nil
}
type mentionReceiverSubscribe struct{
 Type string `json:"type"`
 AccountID int64 `json:"accountId"`
 PresenceHandle string `json:"presenceHandle"`
}
func(s Server) mentionReceiverReviewHTTP(w http.ResponseWriter,r *http.Request){
 rt:=s.mentionRuntime;if rt==nil{http.NotFound(w,r);return}
 cap,ok:=s.authorize(w,r);if !ok{return};if _,ok=rt.seed.Initial(cap.Subject);!ok{denied(w);return}
 slot:=rt.broker.reserve(cap.Subject);if slot==nil{unavailable(w);return};defer rt.broker.release(slot)
 up:=websocket.Upgrader{HandshakeTimeout:2*time.Second,ReadBufferSize:2048,WriteBufferSize:2048,CheckOrigin:func(req *http.Request)bool{return req.Header.Get("Origin")==s.PublicOrigin}}
 conn,e:=up.Upgrade(w,r,nil);if e!=nil{return};defer conn.Close();conn.SetReadLimit(2048);_ =conn.SetReadDeadline(time.Now().Add(20*time.Second))
 kind,raw,e:=conn.ReadMessage();var subscribe mentionReceiverSubscribe
 if e!=nil||kind!=websocket.TextMessage||!platform.DecodeStrictJSON(raw,&subscribe)||subscribe.Type!="mention.subscribe.v2"||subscribe.AccountID!=cap.Subject||!validRingPresenceHandle(subscribe.PresenceHandle){return}
 canonical,e:=json.Marshal(subscribe);if e!=nil||!bytes.Equal(canonical,raw){return}
 ticket:=r.Header.Get("X-Phara-Capability");ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
 if _,e=s.socketAuth(ctx,ticket,cap);e!=nil{return}
 in:=startRingReceiverSocketReader(conn);connection:=platform.RandomID();challenge,e:=exchangeRingReceiverV2(ctx,conn,in,connection);if e!=nil{return}
 ring:=rt.config.Ring
 q:=quietdelivery.RingReceiverV2Request{Scope:ring.Scope,Incarnation:ring.Incarnation,DeliveryEpoch:ring.DeliveryEpoch,Connection:challenge.frame.Connection,Challenge:challenge.frame.Challenge,EchoObservedAt:challenge.echoed.UnixMilli(),ChallengeExpiresAt:challenge.frame.ExpiresAt,Handle:subscribe.PresenceHandle}
 witness,sig,e:=rt.config.Owner.Fetch(ctx,ticket,q);if e!=nil||!verifyRingReceiverV2OwnerProof(ring.WitnessKey,time.Now(),ring.Scope,ring.Incarnation,ring.DeliveryEpoch,ticket,cap,challenge,witness,sig){return}
 if !rt.broker.arm(slot){return}
 if e=writeSocket(conn,map[string]any{"type":"mention.receiver.ready.v2","connection":connection});e!=nil{return}
 var event mentionCommittedEvent
 select{case <-ctx.Done():return;case <-in.done:return;case <-in.frames:return;case event=<-slot.event:}
 if event.target.Recipient!=cap.Subject||event.binding.Scope!=ring.Scope||event.binding.Incarnation!=ring.Incarnation{return}
 var claim mentionReviewClaim
 e=pgx.BeginFunc(ctx,s.Store.DB,func(tx pgx.Tx)error{var er error;var accepted bool;claim,accepted,er=s.Store.claimMentionReviewDispatch(ctx,tx,event.target.Dispatch,"in-app",ring.Incarnation);if er!=nil{return er};if !accepted{return nil};return nil})
 if e!=nil||claim.LeaseID==""||claim.Binding.Key.Recipient!=cap.Subject||claim.Binding.Key.Sender!=event.binding.Viewer{return}
 _=s.deliverProspectiveMentionOnSocket(ctx,rt.config,cap,ticket,subscribe.PresenceHandle,connection,event.senderTicket,claim,event.binding,conn,in)
}
