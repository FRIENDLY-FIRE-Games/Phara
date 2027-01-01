package messenger

// Review-only durable pending fence. A signed pending record cannot authorize
// SFU stop or admission reopening. Absence, invalid signature, expiry, or an
// uncertain write never establishes an OPEN state.
import (
 "bytes"
 "crypto/ed25519"
 "encoding/json"
 "time"

 "phara/internal/platform"
)
type voiceDDNSPendingPin struct {
 Scope,PresenceIncarnation string
 ReleaseDigest,VoiceDigest,OldControllerInstance,CoordinatorPublic [32]byte
}
type voiceDDNSPendingRecord struct {
 Version uint8
 Scope,PresenceIncarnation string
 ReleaseDigest,VoiceDigest,OldControllerInstance [32]byte
 HolderNonce string
 AcquiredUnix,DeadlineUnix int64
}
type voiceDDNSSignedPending struct {
 Record voiceDDNSPendingRecord
 Signature []byte
}
// Only the validated durable file reader constructs this opaque local proof.
// It is not a stop/idle receipt or an authorization to clear the file.
type voiceDDNSPersistedHold struct{ record voiceDDNSPendingRecord }

func(p voiceDDNSPendingPin) valid()bool{
 return platform.ValidID(p.Scope)&&platform.ValidID(p.PresenceIncarnation)&&p.Scope!=p.PresenceIncarnation&&p.ReleaseDigest!=([32]byte{})&&p.VoiceDigest!=([32]byte{})&&p.OldControllerInstance!=([32]byte{})&&p.CoordinatorPublic!=([32]byte{})
}
func(p voiceDDNSPendingPin) matches(r voiceDDNSPendingRecord)bool{
 return p.valid()&&r.Version==1&&r.Scope==p.Scope&&r.PresenceIncarnation==p.PresenceIncarnation&&r.ReleaseDigest==p.ReleaseDigest&&r.VoiceDigest==p.VoiceDigest&&r.OldControllerInstance==p.OldControllerInstance&&validVoiceClientID(r.HolderNonce)&&r.AcquiredUnix>0&&r.DeadlineUnix>r.AcquiredUnix&&r.DeadlineUnix-r.AcquiredUnix==int64(voiceDDNSLocalLifetime/time.Second)
}
func voiceDDNSPendingBytes(r voiceDDNSPendingRecord)([]byte,error){raw,e:=json.Marshal(r);if e!=nil{return nil,e};return append([]byte("phara-voice-ddns-pending-v1\x00"),raw...),nil}
func decodeVoiceDDNSPending(raw []byte,p voiceDDNSPendingPin)(voiceDDNSPendingRecord,error){
 var zero voiceDDNSPendingRecord;var signed voiceDDNSSignedPending
 if len(raw)==0||len(raw)>8192||!platform.DecodeStrictJSON(raw,&signed)||!p.matches(signed.Record)||len(signed.Signature)!=ed25519.SignatureSize{return zero,errVoiceUnavailable}
 canonical,e:=json.Marshal(signed);if e!=nil||!bytes.Equal(raw,canonical){return zero,errVoiceUnavailable}
 signedBytes,e:=voiceDDNSPendingBytes(signed.Record)
 if e!=nil||!ed25519.Verify(ed25519.PublicKey(p.CoordinatorPublic[:]),signedBytes,signed.Signature){return zero,errVoiceUnavailable}
 // An expired or future-clock pending record is STILL a hold. Time never
 // authorizes reopening. No OPEN record exists in this review.
 return signed.Record,nil
}
func(v *VoiceController) bindVoiceDDNSPersistedHold(f *voiceDDNSLocalFence,h *voiceDDNSPersistedHold)error{
 if v==nil||f==nil||h==nil{return errVoiceUnavailable}
 v.mu.Lock();defer v.mu.Unlock()
 r:=h.record
 if v.ddnsFence!=f||f.durable||r.Scope!=v.scope||r.HolderNonce!=f.nonce||r.AcquiredUnix!=f.acquired.Unix()||r.DeadlineUnix!=f.deadline.Unix()||len(v.sessions)!=0||len(v.blocked)!=0||v.ddnsJoinRPC!=0||v.ddnsSignalRPC!=0{return errVoiceUnavailable}
 // Sticky after exact durable pending is bound, including if deadline elapsed.
 f.durable=true;return nil
}
// Future startup composition calls this before serving any voice admission,
// only after exact protected read. It does NOT prove previous SFU history.
func(v *VoiceController) restoreVoiceDDNSPersistedHold(h *voiceDDNSPersistedHold)error{
 if v==nil||h==nil{return errVoiceUnavailable}
 v.mu.Lock();defer v.mu.Unlock()
 r:=h.record
 if v.ddnsFence!=nil||r.Scope!=v.scope||len(v.sessions)!=0||len(v.blocked)!=0||v.ddnsJoinRPC!=0||v.ddnsSignalRPC!=0{return errVoiceUnavailable}
 v.ddnsFence=&voiceDDNSLocalFence{scope:r.Scope,nonce:r.HolderNonce,acquired:time.Unix(r.AcquiredUnix,0),deadline:time.Unix(r.DeadlineUnix,0),durable:true}
 return nil
}
