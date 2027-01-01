package quietdelivery

// Distinct signed absence proof: no previous event/dispatch/ACK is asserted.
// The designated closure event and incarnation are NEW identities, created
// as closed terminal fences only after explicit fresh owner authorization.
import(
	"crypto/ed25519"
	"time"
	"phara/internal/platform"
)
type ProspectiveVirginClosureProof struct{
	Binding ProspectiveFenceBinding
	ReleaseDigest [32]byte
	ClosureIncarnation,ClosureEvent string
	ObservedAt,ExpiresAt time.Time
}
func virginProofBytes(p ProspectiveVirginClosureProof)([]byte,error){
	if !p.Binding.valid()||p.ReleaseDigest==([32]byte{})||!platform.ValidID(p.ClosureIncarnation)||!platform.ValidID(p.ClosureEvent)||p.ClosureIncarnation==p.ClosureEvent||p.ClosureIncarnation==p.Binding.Scope||p.ClosureIncarnation==p.Binding.Incarnation||p.ClosureIncarnation==p.Binding.DeliveryEpoch||p.ClosureIncarnation==p.Binding.WriterInstance||p.ClosureEvent==p.Binding.Scope||p.ClosureEvent==p.Binding.Incarnation||p.ClosureEvent==p.Binding.DeliveryEpoch||p.ClosureEvent==p.Binding.WriterInstance||!epochWindow(p.ObservedAt,p.ExpiresAt){return nil,errFenceWire}
	p.ObservedAt,p.ExpiresAt=epochTime(p.ObservedAt),epochTime(p.ExpiresAt)
	return canonicalFenceBytes("phara-prospective-epoch-verified-virgin-absence-v1",p)
}
func SignProspectiveVirginClosure(p ProspectiveVirginClosureProof,k ed25519.PrivateKey,pub [32]byte)([]byte,error){
	b,e:=virginProofBytes(p);if e!=nil||!validFencePrivate(k,pub){return nil,errFenceWire};return ed25519.Sign(k,b),nil
}
func VerifyProspectiveVirginClosure(p ProspectiveVirginClosureProof,sig []byte,pub [32]byte,now time.Time)([32]byte,error){
	b,e:=virginProofBytes(p);if e!=nil||!epochVerify(pub,b,sig)||!epochLive(now,p.ObservedAt,p.ExpiresAt){return [32]byte{},errFenceWire};return epochSignedDigest("phara-prospective-epoch-signed-virgin-absence-v1",b,sig),nil
}
// Durable writer inbox body identifies a real no-delivery closure acceptance,
// NOT a historic dispatch or app ACK. Both signed proof digests are retained
// by the associated prospective epoch row.
func ProspectiveVirginClosureBodyDigest(absence,approval [32]byte)([32]byte,error){
	if absence==([32]byte{})||approval==([32]byte{}){return [32]byte{},errFenceWire}
	return fenceHash("phara-prospective-epoch-virgin-terminal-closure-v1",struct{Absence,Approval [32]byte}{absence,approval})
}
