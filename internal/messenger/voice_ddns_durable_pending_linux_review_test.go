//go:build linux

package messenger

import (
 "context"
 "crypto/ed25519"
 "encoding/json"
 "errors"
 "os"
 "path/filepath"
 "testing"
)
func voiceDDNSPendingTestRecord(t *testing.T,v *VoiceController)(*voiceDDNSLocalFence,voiceDDNSPendingPin,[]byte){
 t.Helper();f,e:=v.acquireVoiceDDNSLocalFence();if e!=nil{t.Fatal(e)}
 pub,priv,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};defer clear(priv)
 p:=voiceDDNSPendingPin{Scope:v.scope,PresenceIncarnation:"66666666-6666-4666-8666-666666666666",ReleaseDigest:[32]byte{1},VoiceDigest:[32]byte{2},OldControllerInstance:[32]byte{3}}
 copy(p.CoordinatorPublic[:],pub)
 r:=voiceDDNSPendingRecord{Version:1,Scope:p.Scope,PresenceIncarnation:p.PresenceIncarnation,ReleaseDigest:p.ReleaseDigest,VoiceDigest:p.VoiceDigest,OldControllerInstance:p.OldControllerInstance,HolderNonce:f.nonce,AcquiredUnix:f.acquired.Unix(),DeadlineUnix:f.deadline.Unix()}
 body,e:=voiceDDNSPendingBytes(r);if e!=nil{t.Fatal(e)}
 raw,e:=json.Marshal(voiceDDNSSignedPending{Record:r,Signature:ed25519.Sign(priv,body)});if e!=nil{t.Fatal(e)}
 return f,p,raw
}
func voiceDDNSPendingTestRoot(t *testing.T)(string,*os.Root){
 t.Helper()
 if os.Geteuid()!=0{t.Skip("separate isolated root-owned scratch directory fixture")}
 path:=t.TempDir();if e:=os.Chmod(path,0755);e!=nil{t.Fatal(e)}
 root,e:=os.OpenRoot(path);if e!=nil{t.Fatal(e)};t.Cleanup(func(){root.Close()})
 return path,root
}
func TestVoiceDDNSDurablePendingExclusivePersistRestart(t *testing.T){
 v,_,now,_:=voiceFixture(t)
 f,p,raw:=voiceDDNSPendingTestRecord(t,v)
 path,root:=voiceDDNSPendingTestRoot(t)
 if _,e:=readVoiceDDNSPendingAt(root,p);!errors.Is(e,errVoiceUnavailable){t.Fatal("absence admitted",e)}
 if e:=persistVoiceDDNSPendingAt(root,p,raw);e!=nil{t.Fatal(e)}
 if e:=persistVoiceDDNSPendingAt(root,p,raw);!errors.Is(e,errVoiceUnavailable){t.Fatal("overwrite admitted",e)}
 hold,e:=readVoiceDDNSPendingAt(root,p);if e!=nil{t.Fatal(e)}
 if e=v.bindVoiceDDNSPersistedHold(f,hold);e!=nil{t.Fatal(e)}
 if e=v.abortVoiceDDNSLocalFence(f);!errors.Is(e,errVoiceUnavailable){t.Fatal("durable hold reopened",e)}
 if e=root.Close();e!=nil{t.Fatal(e)}
 reopened,e:=os.OpenRoot(path);if e!=nil{t.Fatal(e)};defer reopened.Close()
 readAgain,e:=readVoiceDDNSPendingAt(reopened,p);if e!=nil{t.Fatal(e)}
 fresh,_,freshNow,_:=voiceFixture(t);*freshNow=now.Add(voiceDDNSLocalLifetime)
 if e=fresh.restoreVoiceDDNSPersistedHold(readAgain);e!=nil{t.Fatal(e)}
 a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*freshNow)
 if _,e=fresh.Join(context.Background(),a,"ticket",voiceChannel,voiceTabA);!errors.Is(e,errVoiceUnavailable){t.Fatal("restart or expiry reopened",e)}
 if _,e=fresh.inspectVoiceDDNSLocalFence(fresh.ddnsFence);!errors.Is(e,errVoiceUnavailable){t.Fatal("expired inspection authorized",e)}
 if e=fresh.abortVoiceDDNSLocalFence(fresh.ddnsFence);!errors.Is(e,errVoiceUnavailable){t.Fatal("restart durable fence aborted",e)}
 if e=fresh.restoreVoiceDDNSPersistedHold(readAgain);!errors.Is(e,errVoiceUnavailable){t.Fatal("duplicated restoration",e)}
}
func TestVoiceDDNSDurablePendingTamperPinAndFileDenial(t *testing.T){
 v,_,_,_:=voiceFixture(t);_,p,raw:=voiceDDNSPendingTestRecord(t,v)
 for _,mutate:=range []func(*voiceDDNSPendingPin){
  func(p *voiceDDNSPendingPin){p.Scope="77777777-7777-4777-8777-777777777777"},
  func(p *voiceDDNSPendingPin){p.PresenceIncarnation="77777777-7777-4777-8777-777777777777"},
  func(p *voiceDDNSPendingPin){p.ReleaseDigest[0]^=1},func(p *voiceDDNSPendingPin){p.VoiceDigest[0]^=1},
  func(p *voiceDDNSPendingPin){p.OldControllerInstance[0]^=1},func(p *voiceDDNSPendingPin){p.CoordinatorPublic[0]^=1},
 }{bad:=p;mutate(&bad);if _,e:=decodeVoiceDDNSPending(raw,bad);!errors.Is(e,errVoiceUnavailable){t.Fatal("wrong pin accepted",e)}}
 var signed voiceDDNSSignedPending;if e:=json.Unmarshal(raw,&signed);e!=nil{t.Fatal(e)}
 signed.Signature[0]^=1;tampered,e:=json.Marshal(signed);if e!=nil{t.Fatal(e)}
 if _,e=decodeVoiceDDNSPending(tampered,p);!errors.Is(e,errVoiceUnavailable){t.Fatal("tampered signature",e)}
 if _,e=decodeVoiceDDNSPending(append(raw,'\n'),p);!errors.Is(e,errVoiceUnavailable){t.Fatal("noncanonical accepted",e)}
 path,root:=voiceDDNSPendingTestRoot(t)
 marker:=filepath.Join(path,voiceDDNSPendingFile)
 // A partial crash file has no authority, cannot be overwritten.
 if e=os.WriteFile(marker,[]byte("partial"),0600);e!=nil{t.Fatal(e)}
 if _,e=readVoiceDDNSPendingAt(root,p);!errors.Is(e,errVoiceUnavailable){t.Fatal("partial pending accepted",e)}
 if e=persistVoiceDDNSPendingAt(root,p,raw);!errors.Is(e,errVoiceUnavailable){t.Fatal("partial pending overwritten",e)}
 // Test-owned scratch file only, not a production recovery path.
 if e=os.Remove(marker);e!=nil{t.Fatal(e)}
 if e=os.Symlink(filepath.Join(path,"missing"),marker);e!=nil{t.Fatal(e)}
 if _,e=readVoiceDDNSPendingAt(root,p);!errors.Is(e,errVoiceUnavailable){t.Fatal("symlink accepted",e)}
 if e=persistVoiceDDNSPendingAt(root,p,raw);!errors.Is(e,errVoiceUnavailable){t.Fatal("symlink overwritten",e)}
}
