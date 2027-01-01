package messenger

// DDNS review-only process-local admission barrier. There is deliberately no
// startup/HTTP/root control route, SFU stop method, or positive idle receipt.
// A successful acquire says only that this controller has no admission work
// and is fenced. Previous process and SFU refresh/reconnect history is unknown.
import (
 "sync"
 "time"
)

const voiceDDNSLocalLifetime=2*time.Minute

type voiceDDNSLocalFence struct {
 scope,nonce string
 acquired,deadline time.Time
 durable bool
}
type voiceDDNSLocalSnapshot struct {
 // High water of every successfully signed app token in this process,
// including unused, replaced and revoked sessions. Never lowered.
 SignedThrough time.Time
 // A websocket may have reached SFU and obtained a refreshed token even
 // after leaving and app token expiry. This bit is conservative, not proof.
 UpgradeAdmitted bool
 // Always true until a separately reviewed durable SFU/controller binding
 // proves prior incarnation history; no such integration exists here.
 PriorHistoryUnknown bool
}
func(v *VoiceController) acquireVoiceDDNSLocalFence()(*voiceDDNSLocalFence,error){
 if v==nil{return nil,errVoiceUnavailable}
 v.mu.Lock();defer v.mu.Unlock()
 if v.ddnsFence!=nil||len(v.sessions)!=0||len(v.blocked)!=0||v.ddnsJoinRPC!=0||v.ddnsSignalRPC!=0{return nil,errVoiceUnavailable}
 nonce,e:=voiceRandom();if e!=nil{return nil,errVoiceUnavailable}
 now:=v.now();f:=&voiceDDNSLocalFence{scope:v.scope,nonce:nonce,acquired:now,deadline:now.Add(voiceDDNSLocalLifetime)}
 v.ddnsFence=f;return f,nil
}
func(v *VoiceController) inspectVoiceDDNSLocalFence(f *voiceDDNSLocalFence)(voiceDDNSLocalSnapshot,error){
 var zero voiceDDNSLocalSnapshot
 if v==nil||f==nil{return zero,errVoiceUnavailable}
 v.mu.Lock();defer v.mu.Unlock()
 now:=v.now()
 if v.ddnsFence!=f||f.scope!=v.scope||!validVoiceClientID(f.nonce)||now.Before(f.acquired)||!now.Before(f.deadline)||len(v.sessions)!=0||len(v.blocked)!=0||v.ddnsJoinRPC!=0||v.ddnsSignalRPC!=0{return zero,errVoiceUnavailable}
 return voiceDDNSLocalSnapshot{SignedThrough:v.ddnsSignedThrough,UpgradeAdmitted:v.ddnsUpgradeAdmitted,PriorHistoryUnknown:true},nil
}
// Explicit pre-stop abort only. No timer or timeout reopens admission; expired
// inspection cannot authorize a stop. A future transition coordinator needs a
// separate durable fail-closed protocol across process replacement. Do not
// call this after starting a service stop or uncertain transition.
func(v *VoiceController) abortVoiceDDNSLocalFence(f *voiceDDNSLocalFence)error{
 if v==nil||f==nil{return errVoiceUnavailable}
 v.mu.Lock();defer v.mu.Unlock()
 if v.ddnsFence!=f||f.scope!=v.scope||f.durable{return errVoiceUnavailable}
 v.ddnsFence=nil;return nil
}
func(v *VoiceController) trackVoiceDDNSSignalLocked(upgrade bool,cleanup func())func(){
 v.ddnsSignalRPC++
 if upgrade{v.ddnsUpgradeAdmitted=true}
 var once sync.Once
 return func(){once.Do(func(){
  v.mu.Lock();defer v.mu.Unlock()
  if cleanup!=nil{cleanup()}
  v.ddnsSignalRPC--
 })}
}
