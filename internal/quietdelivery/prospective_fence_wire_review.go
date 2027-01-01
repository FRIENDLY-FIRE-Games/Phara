package quietdelivery

// Dormant typed, directional fence protocol. No network, epoch creation or
// permission to send. Seed digest must match the independently committed
// owner's and writer's epoch policy_snapshot_sha256, not a request value.
import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"phara/internal/platform"
)

var errFenceWire=errors.New("invalid prospective fence wire binding")

type ProspectiveFenceBinding struct {
	Scope,Incarnation,DeliveryEpoch,WriterInstance string
}
func(b ProspectiveFenceBinding) valid()bool{
	return platform.ValidID(b.Scope)&&platform.ValidID(b.Incarnation)&&platform.ValidID(b.DeliveryEpoch)&&platform.ValidID(b.WriterInstance)&&b.DeliveryEpoch!=b.Incarnation&&b.WriterInstance!=b.DeliveryEpoch
}
type ProspectiveFenceSeedTarget struct{
	Recipient int64
	PolicyDigest [32]byte
}
type ProspectiveFenceSeed struct{
	Binding ProspectiveFenceBinding
	OwnerKey,WriterKey [32]byte
	Targets []ProspectiveFenceSeedTarget // strictly sorted, global 0 first
}
func canonicalFenceBytes(domain string,v any)([]byte,error){
	raw,e:=json.Marshal(v);if e!=nil{return nil,e}
	return append([]byte(domain+"\x00"),raw...),nil
}
func fenceHash(domain string,v any)([32]byte,error){
	raw,e:=canonicalFenceBytes(domain,v);if e!=nil{return [32]byte{},e};return sha256.Sum256(raw),nil
}
func(s ProspectiveFenceSeed) Digest()([32]byte,error){
	if !s.Binding.valid()||s.OwnerKey==([32]byte{})||s.WriterKey==([32]byte{})||s.OwnerKey==s.WriterKey||len(s.Targets)<1||len(s.Targets)>4096||s.Targets[0].Recipient!=0{return [32]byte{},errFenceWire}
	for i,t:=range s.Targets{if t.Recipient<0||t.PolicyDigest==([32]byte{})||(i>0&&t.Recipient<=s.Targets[i-1].Recipient){return [32]byte{},errFenceWire}}
	return fenceHash("phara-prospective-quiet-epoch-seed-v1",s)
}
func(s ProspectiveFenceSeed) Initial(recipient int64)([32]byte,bool){
	for _,t:=range s.Targets{if t.Recipient==recipient{return t.PolicyDigest,true}}
	return [32]byte{},false
}
func(s ProspectiveFenceSeed) KeyDistinct(keys ...ed25519.PublicKey)bool{
	if _,e:=s.Digest();e!=nil{return false}
	for _,k:=range keys{if len(k)!=ed25519.PublicKeySize||bytes.Equal(k,s.OwnerKey[:])||bytes.Equal(k,s.WriterKey[:]){return false}}
	return true
}
func validFencePrivate(k ed25519.PrivateKey,pub [32]byte)bool{
	return len(k)==ed25519.PrivateKeySize&&bytes.Equal(k,ed25519.NewKeyFromSeed(k.Seed()))&&bytes.Equal(k.Public().(ed25519.PublicKey),pub[:])
}

// Keep exact field order and names of the already deployed owner review
// digest. This is the immutable outbox body, not the signed wire envelope.
type ProspectivePolicyFenceEvent struct{
	Scope,Incarnation,DeliveryEpoch,EventID string
	Recipient,Generation int64
	PolicyDigest [32]byte
	OccurredAt time.Time
}
func ProspectivePolicyFenceDigest(e ProspectivePolicyFenceEvent)([32]byte,error){
	if !platform.ValidID(e.Scope)||!platform.ValidID(e.Incarnation)||!platform.ValidID(e.DeliveryEpoch)||!platform.ValidID(e.EventID)||e.DeliveryEpoch==e.Incarnation||e.EventID==e.DeliveryEpoch||e.Recipient<0||e.Generation<=1||e.PolicyDigest==([32]byte{})||e.OccurredAt.IsZero(){return [32]byte{},errFenceWire}
	e.OccurredAt=e.OccurredAt.UTC().Truncate(time.Microsecond)
	return fenceHash("phara-prospective-quiet-fence-event-v1",e)
}
type ProspectiveFenceEnvelope struct{
	Binding ProspectiveFenceBinding
	SeedDigest [32]byte
	Event ProspectivePolicyFenceEvent
	EventDigest,PreviousPolicyDigest,PreviousEventDigest,PreviousReceiptDigest [32]byte
}
func envelopeBytes(s ProspectiveFenceSeed,e ProspectiveFenceEnvelope)([]byte,error){
	seed,err:=s.Digest();initial,found:=s.Initial(e.Event.Recipient);digest,derr:=ProspectivePolicyFenceDigest(e.Event)
	if err!=nil||derr!=nil||!found||e.Binding!=s.Binding||e.SeedDigest!=seed||e.Event.Scope!=s.Binding.Scope||e.Event.Incarnation!=s.Binding.Incarnation||e.Event.DeliveryEpoch!=s.Binding.DeliveryEpoch||e.EventDigest!=digest||e.PreviousPolicyDigest==([32]byte{})||e.PreviousPolicyDigest==e.Event.PolicyDigest{return nil,errFenceWire}
	if e.Event.Generation==2{
		if e.PreviousPolicyDigest!=initial||e.PreviousEventDigest!=([32]byte{})||e.PreviousReceiptDigest!=([32]byte{}){return nil,errFenceWire}
	}else if e.PreviousEventDigest==([32]byte{})||e.PreviousEventDigest==e.EventDigest||e.PreviousReceiptDigest==([32]byte{}){return nil,errFenceWire}
	e.Event.OccurredAt=e.Event.OccurredAt.UTC().Truncate(time.Microsecond)
	return canonicalFenceBytes("phara-prospective-quiet-fence-owner-delivery-v1",e)
}
func SignProspectiveFence(s ProspectiveFenceSeed,e ProspectiveFenceEnvelope,k ed25519.PrivateKey)([]byte,error){
	b,err:=envelopeBytes(s,e);if err!=nil||!validFencePrivate(k,s.OwnerKey){return nil,errFenceWire}
	return ed25519.Sign(k,b),nil
}
func VerifyProspectiveFence(s ProspectiveFenceSeed,e ProspectiveFenceEnvelope,sig []byte)bool{
	b,err:=envelopeBytes(s,e);return err==nil&&len(sig)==ed25519.SignatureSize&&ed25519.Verify(s.OwnerKey[:],b,sig)
}
func ProspectiveFenceEnvelopeDigest(s ProspectiveFenceSeed,e ProspectiveFenceEnvelope)([32]byte,error){
	b,err:=envelopeBytes(s,e);if err!=nil{return [32]byte{},err};return sha256.Sum256(b),nil
}
type ProspectiveFenceReceipt struct{
	Binding ProspectiveFenceBinding
	SeedDigest,EnvelopeDigest,EventDigest,PolicyDigest [32]byte
	EventID string
	Recipient,Generation int64
	ReceivedAt time.Time
}
func NewProspectiveFenceReceipt(s ProspectiveFenceSeed,e ProspectiveFenceEnvelope,at time.Time)(ProspectiveFenceReceipt,error){
	h,err:=ProspectiveFenceEnvelopeDigest(s,e)
	if err!=nil||at.IsZero()||at.UTC().Truncate(time.Microsecond).Before(e.Event.OccurredAt.UTC().Truncate(time.Microsecond)){return ProspectiveFenceReceipt{},errFenceWire}
	return ProspectiveFenceReceipt{Binding:e.Binding,SeedDigest:e.SeedDigest,EnvelopeDigest:h,EventDigest:e.EventDigest,PolicyDigest:e.Event.PolicyDigest,EventID:e.Event.EventID,Recipient:e.Event.Recipient,Generation:e.Event.Generation,ReceivedAt:at.UTC().Truncate(time.Microsecond)},nil
}
func receiptBytes(s ProspectiveFenceSeed,e ProspectiveFenceEnvelope,r ProspectiveFenceReceipt)([]byte,error){
	want,err:=NewProspectiveFenceReceipt(s,e,r.ReceivedAt);r.ReceivedAt=r.ReceivedAt.UTC().Truncate(time.Microsecond)
	if err!=nil||r!=want{return nil,errFenceWire}
	return canonicalFenceBytes("phara-prospective-quiet-fence-writer-receipt-v1",r)
}
func SignProspectiveFenceReceipt(s ProspectiveFenceSeed,e ProspectiveFenceEnvelope,r ProspectiveFenceReceipt,k ed25519.PrivateKey)([]byte,error){
	b,err:=receiptBytes(s,e,r);if err!=nil||!validFencePrivate(k,s.WriterKey){return nil,errFenceWire};return ed25519.Sign(k,b),nil
}
func ProspectiveFenceReceiptDigest(s ProspectiveFenceSeed,e ProspectiveFenceEnvelope,r ProspectiveFenceReceipt,sig []byte)([32]byte,error){
	b,err:=receiptBytes(s,e,r)
	if err!=nil||len(sig)!=ed25519.SignatureSize||!ed25519.Verify(s.WriterKey[:],b,sig){return [32]byte{},errFenceWire}
	return sha256.Sum256(append(append([]byte("phara-prospective-quiet-fence-signed-receipt-digest-v1\x00"),b...),sig...)),nil
}
