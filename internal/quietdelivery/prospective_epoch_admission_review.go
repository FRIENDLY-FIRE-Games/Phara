package quietdelivery

// Dormant epoch admission protocol. All signatures describe separate steps;
// writer preparation is NOT owner commit and neither enables runtime delivery.
import (
	"crypto/ed25519"
	"crypto/sha256"
	"time"

	"phara/internal/platform"
)

const ProspectiveEpochTTL=2*time.Minute

func epochTime(t time.Time)time.Time{return t.UTC().Truncate(time.Microsecond)}
func epochWindow(start,end time.Time)bool{return !start.IsZero()&&end.After(start)&&end.Sub(start)<=ProspectiveEpochTTL}
func epochLive(now,start,end time.Time)bool{return epochWindow(start,end)&&!now.Before(start)&&now.Before(end)}
func epochSignedDigest(domain string,body,sig []byte)[32]byte{return sha256.Sum256(append(append([]byte(domain+"\x00"),body...),sig...))}
func epochVerify(key [32]byte,body,sig []byte)bool{return key!=([32]byte{})&&len(sig)==ed25519.SignatureSize&&ed25519.Verify(key[:],body,sig)}

// Actual writer proves terminal old global fence and closed legacy writer,
// bound to the exact prospective binding and reviewed release.
type ProspectiveEpochClosure struct{
	Binding ProspectiveFenceBinding
	ReleaseDigest [32]byte
	PriorIncarnation,PredecessorEvent string
	PriorGeneration int64
	PriorBodyDigest [32]byte
	ObservedAt,ExpiresAt time.Time
}
func closureBytes(c ProspectiveEpochClosure)([]byte,error){
	if !c.Binding.valid()||c.ReleaseDigest==([32]byte{})||!platform.ValidID(c.PriorIncarnation)||!platform.ValidID(c.PredecessorEvent)||c.PredecessorEvent==c.Binding.DeliveryEpoch||c.PriorGeneration<=0||c.PriorBodyDigest==([32]byte{})||!epochWindow(c.ObservedAt,c.ExpiresAt){return nil,errFenceWire}
	c.ObservedAt,c.ExpiresAt=epochTime(c.ObservedAt),epochTime(c.ExpiresAt)
	return canonicalFenceBytes("phara-prospective-epoch-terminal-closure-v1",c)
}
func SignProspectiveEpochClosure(c ProspectiveEpochClosure,k ed25519.PrivateKey,pub [32]byte)([]byte,error){b,e:=closureBytes(c);if e!=nil||!validFencePrivate(k,pub){return nil,errFenceWire};return ed25519.Sign(k,b),nil}
func VerifyProspectiveEpochClosure(c ProspectiveEpochClosure,sig []byte,pub [32]byte,now time.Time)([32]byte,error){b,e:=closureBytes(c);if e!=nil||!epochVerify(pub,b,sig)||!epochLive(now,c.ObservedAt,c.ExpiresAt){return [32]byte{},errFenceWire};return epochSignedDigest("phara-prospective-epoch-signed-closure-v1",b,sig),nil}

// Private owner challenge. Session hash is never included in the exported
// approval. The signed challenge is consumed by the real fresh owner
// password+TOTP transaction and becomes unique durable epoch evidence.
type ProspectiveEpochIntent struct{
	Binding ProspectiveFenceBinding
	SeedDigest,ReleaseDigest,ClosureDigest [32]byte
	PredecessorEvent,ApprovalNonce,Challenge string
	Actor,SessionEpoch,AuthorityRevision int64
	SessionHash [32]byte
	IssuedAt,ExpiresAt time.Time
}
func epochIntentBytes(i ProspectiveEpochIntent)([]byte,error){
	if !i.Binding.valid()||i.SeedDigest==([32]byte{})||i.ReleaseDigest==([32]byte{})||i.ClosureDigest==([32]byte{})||!platform.ValidID(i.PredecessorEvent)||!platform.ValidID(i.ApprovalNonce)||!platform.ValidID(i.Challenge)||i.ApprovalNonce==i.Binding.DeliveryEpoch||i.Challenge==i.ApprovalNonce||i.Actor<=0||i.SessionEpoch<=0||i.AuthorityRevision<0||i.SessionHash==([32]byte{})||!epochWindow(i.IssuedAt,i.ExpiresAt){return nil,errFenceWire}
	i.IssuedAt,i.ExpiresAt=epochTime(i.IssuedAt),epochTime(i.ExpiresAt)
	return canonicalFenceBytes("phara-prospective-epoch-owner-challenge-v1",i)
}
func SignProspectiveEpochIntent(i ProspectiveEpochIntent,k ed25519.PrivateKey,pub [32]byte)([]byte,error){b,e:=epochIntentBytes(i);if e!=nil||!validFencePrivate(k,pub){return nil,errFenceWire};return ed25519.Sign(k,b),nil}
func VerifyProspectiveEpochIntent(i ProspectiveEpochIntent,sig []byte,pub [32]byte,now time.Time)([32]byte,[32]byte,error){
	b,e:=epochIntentBytes(i);if e!=nil||!epochVerify(pub,b,sig)||!epochLive(now,i.IssuedAt,i.ExpiresAt){return [32]byte{},[32]byte{},errFenceWire}
	return sha256.Sum256(b),sha256.Sum256([]byte("phara-prospective-epoch-challenge-v1\x00"+i.Challenge)),nil
}

// Public-to-pinned-writer proof contains no session hash or credentials.
type ProspectiveEpochApproval struct{
	Binding ProspectiveFenceBinding
	SeedDigest,ReleaseDigest,ClosureDigest,IntentDigest,ChallengeDigest [32]byte
	PredecessorEvent,ApprovalNonce string
	Actor,SessionEpoch,AuthorityRevision int64
	ApprovedAt,ExpiresAt time.Time
}
func approvalBytes(s ProspectiveFenceSeed,a ProspectiveEpochApproval)([]byte,error){
	h,e:=s.Digest();if e!=nil||a.Binding!=s.Binding||a.SeedDigest!=h||a.ReleaseDigest==([32]byte{})||a.ClosureDigest==([32]byte{})||a.IntentDigest==([32]byte{})||a.ChallengeDigest==([32]byte{})||!platform.ValidID(a.PredecessorEvent)||!platform.ValidID(a.ApprovalNonce)||a.ApprovalNonce==a.Binding.DeliveryEpoch||a.Actor<=0||a.SessionEpoch<=0||a.AuthorityRevision<0||!epochWindow(a.ApprovedAt,a.ExpiresAt){return nil,errFenceWire}
	a.ApprovedAt,a.ExpiresAt=epochTime(a.ApprovedAt),epochTime(a.ExpiresAt)
	return canonicalFenceBytes("phara-prospective-epoch-owner-approved-v1",a)
}
func SignProspectiveEpochApproval(s ProspectiveFenceSeed,a ProspectiveEpochApproval,k ed25519.PrivateKey)([]byte,error){b,e:=approvalBytes(s,a);if e!=nil||!validFencePrivate(k,s.OwnerKey){return nil,errFenceWire};return ed25519.Sign(k,b),nil}
func VerifyProspectiveEpochApproval(s ProspectiveFenceSeed,a ProspectiveEpochApproval,sig []byte,now time.Time)([32]byte,error){b,e:=approvalBytes(s,a);if e!=nil||!epochVerify(s.OwnerKey,b,sig)||!epochLive(now,a.ApprovedAt,a.ExpiresAt){return [32]byte{},errFenceWire};return epochSignedDigest("phara-prospective-epoch-signed-approval-v1",b,sig),nil}

// Writer receipt acknowledges ONLY a durable prepared epoch/seed, not commit.
type ProspectiveEpochReceipt struct{
	Binding ProspectiveFenceBinding
	SeedDigest,ApprovalDigest [32]byte
	PreparedAt,ExpiresAt time.Time
}
func epochReceiptBytes(s ProspectiveFenceSeed,a ProspectiveEpochApproval,asig []byte,r ProspectiveEpochReceipt)([]byte,error){
	h,e:=VerifyProspectiveEpochApproval(s,a,asig,r.PreparedAt);if e!=nil||r.Binding!=a.Binding||r.SeedDigest!=a.SeedDigest||r.ApprovalDigest!=h||!r.ExpiresAt.Equal(a.ExpiresAt){return nil,errFenceWire}
	r.PreparedAt,r.ExpiresAt=epochTime(r.PreparedAt),epochTime(r.ExpiresAt)
	return canonicalFenceBytes("phara-prospective-epoch-writer-prepared-v1",r)
}
func SignProspectiveEpochReceipt(s ProspectiveFenceSeed,a ProspectiveEpochApproval,asig []byte,r ProspectiveEpochReceipt,k ed25519.PrivateKey)([]byte,error){b,e:=epochReceiptBytes(s,a,asig,r);if e!=nil||!validFencePrivate(k,s.WriterKey){return nil,errFenceWire};return ed25519.Sign(k,b),nil}
func VerifyProspectiveEpochReceipt(s ProspectiveFenceSeed,a ProspectiveEpochApproval,asig []byte,r ProspectiveEpochReceipt,rsig []byte,now time.Time)([32]byte,error){b,e:=epochReceiptBytes(s,a,asig,r);if e!=nil||!epochVerify(s.WriterKey,b,rsig)||!epochLive(now,r.PreparedAt,r.ExpiresAt){return [32]byte{},errFenceWire};return epochSignedDigest("phara-prospective-epoch-signed-writer-prepared-v1",b,rsig),nil}

type ProspectiveEpochCommit struct{
	Binding ProspectiveFenceBinding
	SeedDigest,ApprovalDigest,ReceiptDigest [32]byte
	CommittedAt,ExpiresAt time.Time
}
func epochCommitBytes(s ProspectiveFenceSeed,a ProspectiveEpochApproval,asig []byte,r ProspectiveEpochReceipt,rsig []byte,c ProspectiveEpochCommit)([]byte,error){
	h,e:=VerifyProspectiveEpochReceipt(s,a,asig,r,rsig,c.CommittedAt);if e!=nil||c.Binding!=a.Binding||c.SeedDigest!=a.SeedDigest||c.ApprovalDigest!=r.ApprovalDigest||c.ReceiptDigest!=h||!c.ExpiresAt.Equal(a.ExpiresAt){return nil,errFenceWire}
	c.CommittedAt,c.ExpiresAt=epochTime(c.CommittedAt),epochTime(c.ExpiresAt)
	return canonicalFenceBytes("phara-prospective-epoch-owner-commit-v1",c)
}
func SignProspectiveEpochCommit(s ProspectiveFenceSeed,a ProspectiveEpochApproval,asig []byte,r ProspectiveEpochReceipt,rsig []byte,c ProspectiveEpochCommit,k ed25519.PrivateKey)([]byte,error){b,e:=epochCommitBytes(s,a,asig,r,rsig,c);if e!=nil||!validFencePrivate(k,s.OwnerKey){return nil,errFenceWire};return ed25519.Sign(k,b),nil}
func VerifyProspectiveEpochCommit(s ProspectiveFenceSeed,a ProspectiveEpochApproval,asig []byte,r ProspectiveEpochReceipt,rsig []byte,c ProspectiveEpochCommit,csig []byte,now time.Time)([32]byte,error){b,e:=epochCommitBytes(s,a,asig,r,rsig,c);if e!=nil||!epochVerify(s.OwnerKey,b,csig)||!epochLive(now,c.CommittedAt,c.ExpiresAt){return [32]byte{},errFenceWire};return epochSignedDigest("phara-prospective-epoch-signed-owner-commit-v1",b,csig),nil}
