package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/quietdelivery"
	"phara/internal/schema74"
)

const ordinaryWorkspaceAlertRoute="/api/auth/personal/workspace-alert-review/ws"
var errOrdinaryWorkspaceAlertStartup=errors.New("Workspace optional alerts require exact approved current owner epoch, key pins and ordinary presence")

// Explicit operator-selected startup inputs only. No raw request keys or
// automatic seed/epoch creation. The expected seed binding must already be
// actually committed by the owner with verified writer receipt.
type OrdinaryWorkspaceAlertConfig struct{
	Seed quietdelivery.ProspectiveFenceSeed
	ExpectedSeed [32]byte
	AlertKey,OwnerEventKey,RingWitnessKey ed25519.PrivateKey
	ExpectedAlertPublic,PermitPublic ed25519.PublicKey
	Tickets platform.Verifier
}
func(c OrdinaryWorkspaceAlertConfig) compile()(prospectiveWorkspaceAlertConfig,error){
	bad:=func()(prospectiveWorkspaceAlertConfig,error){return prospectiveWorkspaceAlertConfig{},errOrdinaryWorkspaceAlertStartup}
	d,e:=c.Seed.Digest();if e!=nil||d!=c.ExpectedSeed||d==([32]byte{})||len(c.AlertKey)!=ed25519.PrivateKeySize||len(c.OwnerEventKey)!=ed25519.PrivateKeySize||len(c.RingWitnessKey)!=ed25519.PrivateKeySize||len(c.ExpectedAlertPublic)!=32||len(c.PermitPublic)!=32||c.Tickets.Scope!=c.Seed.Binding.Scope||c.Tickets.Audience!="messenger"||len(c.Tickets.Keys)<1||len(c.Tickets.Keys)>2{return bad()}
	// Explicit distinct key roles, including ticket verifier and seed keys.
	keys:=[][]byte{c.Seed.OwnerKey[:],c.Seed.WriterKey[:],c.ExpectedAlertPublic,c.PermitPublic,c.RingWitnessKey.Public().(ed25519.PublicKey)}
	tickets:=platform.Verifier{Scope:c.Tickets.Scope,Audience:c.Tickets.Audience,Keys:map[string]ed25519.PublicKey{},KeyNotAfter:map[string]time.Time{}}
	for id,k:=range c.Tickets.Keys{
		if !platform.ValidKeyID(id)||len(k)!=ed25519.PublicKeySize{return bad()}
		keys=append(keys,k);tickets.Keys[id]=bytes.Clone(k)
	}
	for id,until:=range c.Tickets.KeyNotAfter{if _,ok:=tickets.Keys[id];!ok||until.IsZero(){return bad()};tickets.KeyNotAfter[id]=until}
	for i,k:=range keys{if len(k)!=32||bytes.Equal(k,make([]byte,32)){return bad()};for _,previous:=range keys[:i]{if bytes.Equal(k,previous){return bad()}}}
	if !bytes.Equal(c.ExpectedAlertPublic,c.AlertKey.Public().(ed25519.PublicKey))||!bytes.Equal(c.Seed.OwnerKey[:],c.OwnerEventKey.Public().(ed25519.PublicKey)){return bad()}
	for _,key:=range []ed25519.PrivateKey{c.AlertKey,c.OwnerEventKey,c.RingWitnessKey}{if bytes.Equal(key.Seed(),make([]byte,32))||!bytes.Equal(key,ed25519.NewKeyFromSeed(key.Seed())){return bad()}}
	seed:=c.Seed;seed.Targets=append([]quietdelivery.ProspectiveFenceSeedTarget(nil),seed.Targets...)
	b:=seed.Binding
	out:=prospectiveWorkspaceAlertConfig{Fence:prospectiveFenceOwnerConfig{Ring:prospectiveRingReceiverOwnerConfig{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,Tickets:tickets,SigningKey:bytes.Clone(c.RingWitnessKey)},PermitKey:bytes.Clone(c.PermitPublic),Seed:seed,EventKey:bytes.Clone(c.OwnerEventKey)},AlertKey:bytes.Clone(c.AlertKey)}
	if !out.valid(){return bad()};return out,nil
}

// Default off: no DB/key reads or route. Call only once before Register.
// No ordinary global DND, quiet controls, ringing or writer transport enabled.
func(s *Service) ConfigureOrdinaryWorkspaceAlerts(parent context.Context,flag string,c OrdinaryWorkspaceAlertConfig)(func(),error){
	return s.configureOrdinaryWorkspaceAlerts(parent,flag,c,nil)
}
// The only callback is optional transient fixture observation. Production
// entry always passes nil and never writes an ACK ledger.
func(s *Service) configureOrdinaryWorkspaceAlerts(parent context.Context,flag string,c OrdinaryWorkspaceAlertConfig,verified func(workspaceAlertSocketAckReview))(func(),error){
	off:=func(){}
	if flag==""||flag=="0"{if s!=nil&&s.workspaceAlertReviewConfig!=nil{return nil,errOrdinaryWorkspaceAlertStartup};return off,nil}
	if flag!="1"||s==nil||s.db==nil||s.presenceReview==nil||s.workspaceAlertReviewConfig!=nil{return nil,errOrdinaryWorkspaceAlertStartup}
	config,e:=c.compile();if e!=nil{return nil,e}
	b:=config.Fence.Seed.Binding
	if s.presenceReview.Scope!=b.Scope||s.presenceIncarnation!=b.Incarnation{return nil,errOrdinaryWorkspaceAlertStartup}
	ctx,cancel:=context.WithTimeout(parent,3*time.Second);defer cancel()
	if e=schema74.CheckOwner(ctx,s.db);e!=nil{return nil,errOrdinaryWorkspaceAlertStartup}
	e=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		// Exact committed seed and current global map (and prior closure).
		// Individual recipient policy/identity is always rechecked before
		// capability/admission/permit/write, not trusted from startup.
		if _,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,config.Fence,0);e!=nil{return e}
		var ids []int64
		if e:=tx.QueryRow(ctx,"SELECT array_agg(recipient_id ORDER BY recipient_id) FROM public.phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid",b.DeliveryEpoch).Scan(&ids);e!=nil||len(ids)!=len(config.Fence.Seed.Targets){return errOrdinaryWorkspaceAlertStartup}
		for i,id:=range ids{if config.Fence.Seed.Targets[i].Recipient!=id{return errOrdinaryWorkspaceAlertStartup}}
		return nil
	})
	if e!=nil||ctx.Err()!=nil{return nil,errOrdinaryWorkspaceAlertStartup}
	handler,stop,e:=s.prepareWorkspaceAlertBrokerReview(config,verified);if e!=nil{return nil,e}
	s.workspaceAlertReviewConfig=&config;s.workspaceAlertReviewHandler=handler
	return stop,nil
}

type ordinaryWorkspaceAlertCapability struct{
	Version int `json:"version"`
	Account int64 `json:"accountId"`
	Scope string `json:"scope"`
	Incarnation string `json:"incarnation"`
	DeliveryEpoch string `json:"deliveryEpoch"`
	PublicKey string `json:"publicKey"`
}
func(s *Service) registerOrdinaryWorkspaceAlerts(mux *http.ServeMux){
	if s!=nil&&s.workspaceAlertReviewHandler!=nil&&s.workspaceAlertReviewConfig!=nil{mux.Handle("GET "+ordinaryWorkspaceAlertRoute,s.workspaceAlertReviewHandler)}
}
func(s *Service) currentOrdinaryWorkspaceAlertCapability(r *http.Request,account int64)*ordinaryWorkspaceAlertCapability{
	if s.workspaceAlertReviewConfig==nil||s.presenceReview==nil||account<=0||account>9007199254740991{return nil}
	c:=*s.workspaceAlertReviewConfig;b:=c.Fence.Seed.Binding
	ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second);defer cancel()
	if !s.ordinaryPresenceCurrent(ctx){return nil}
	e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		if _,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,c.Fence,account);e!=nil{return e}
		f,e:=lockPresenceReviewIdentity(ctx,tx,account,hashToken(s.cookieToken(r,"phara_session")));if e!=nil||f.proof.Binding.Scope!=b.Scope||f.proof.Binding.Incarnation!=b.Incarnation{return errProspectivePolicy}
		return presenceReviewIdentityStillCurrent(ctx,tx,f)
	})
	if e!=nil||ctx.Err()!=nil{return nil}
	return &ordinaryWorkspaceAlertCapability{Version:1,Account:account,Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,PublicKey:base64.StdEncoding.EncodeToString(c.AlertKey.Public().(ed25519.PublicKey))}
}

// Opt-in alert authority must not let ordinary Available/Away writes stale
// the current recipient map. Preserve the existing choice CAS, allowed
// modes and active status semantics; record the actual immutable owner
// event in the same transaction. No new DND option, writer send or voice
// preference modification here. Newly created accounts absent from the
// approved seed continue ordinary presence without optional alert authority.
func(s *Service) selectWorkspaceAlertOrdinaryModeReview(ctx context.Context,tx pgx.Tx,account int64,sessionHash []byte,scope string,expected int64,mode presence.Mode)(presence.Settings,error){
	var out presence.Settings
    if mode==presence.DoNotDisturb&&!s.ordinaryPresenceDNDEntryAllowed(){return out,presence.ErrInvalid}
	c:=s.workspaceAlertReviewConfig;if c==nil{return out,errProspectivePolicy}
	b:=c.Fence.Seed.Binding
	if scope!=""&&scope!=b.Scope{return out,presence.ErrDenied}
	p,e:=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,account);if e!=nil{return out,e}
	// DND transitions use the same signed owner mutation as Available/Away.
	want:=prospectiveRecipientExpectation{GlobalGeneration:p.GlobalGeneration,RecipientGeneration:p.RecipientGeneration,GlobalVersion:p.Global.Version,PersonalVersion:p.Recipient.PersonalVersion,AvailabilityRevision:p.Recipient.AvailabilityRevision}
	if e=mutateProspectiveModeTx(ctx,tx,prospectiveMutationBinding{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch},account,sessionHash,want,expected,mode);e!=nil{return out,e}
	e=tx.QueryRow(ctx,"SELECT mode,COALESCE(label_id::text,''),version,availability_revision FROM phara_presence_review_choices WHERE account_id=$1 FOR SHARE",account).Scan(&out.Mode,&out.LabelID,&out.Version,&out.AvailabilityRevision)
	return out,e
}
