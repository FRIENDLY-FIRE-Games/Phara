package messenger

import (
 "context"
 "errors"
 "sync"
 "testing"
 "time"
)
func TestVoiceDDNSLocalFenceHolderExpiryAndAdmission(t *testing.T){
 v,_,now,_:=voiceFixture(t);ctx:=context.Background()
 a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now)
 f,e:=v.acquireVoiceDDNSLocalFence();if e!=nil{t.Fatal(e)}
 if s,e:=v.inspectVoiceDDNSLocalFence(f);e!=nil||!s.PriorHistoryUnknown||!s.SignedThrough.IsZero()||s.UpgradeAdmitted{t.Fatal("empty process cannot prove previous SFU history",e)}
 if _,e=v.acquireVoiceDDNSLocalFence();!errors.Is(e,errVoiceUnavailable){t.Fatal("second holder",e)}
 clone:=*f
 if e=v.abortVoiceDDNSLocalFence(&clone);!errors.Is(e,errVoiceUnavailable){t.Fatal("copied holder released",e)}
 if _,e=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);!errors.Is(e,errVoiceUnavailable){t.Fatal("fenced join",e)}
 *now=now.Add(voiceDDNSLocalLifetime)
 if _,e=v.inspectVoiceDDNSLocalFence(f);!errors.Is(e,errVoiceUnavailable){t.Fatal("expired inspection",e)}
 a=voiceCap(1,a.SessionID,*now)
 if _,e=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);!errors.Is(e,errVoiceUnavailable){t.Fatal("timeout reopened admission",e)}
 if e=v.abortVoiceDDNSLocalFence(f);e!=nil{t.Fatal(e)}
 if _,e=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);e!=nil{t.Fatal("ordinary join after exact pre-stop abort",e)}
}
func TestVoiceDDNSLocalFenceUnusedAndReplacedTokenHighWater(t *testing.T){
 v,sfu,now,_:=voiceFixture(t);ctx:=context.Background()
 a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now)
 first,e:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if e!=nil{t.Fatal(e)}
 if _,e=v.acquireVoiceDDNSLocalFence();!errors.Is(e,errVoiceUnavailable){t.Fatal("unused reservation admitted fence",e)}
 *now=now.Add(5*time.Second);a=voiceCap(1,a.SessionID,*now)
 second,e:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if e!=nil||!second.TokenExpiresAt.After(first.TokenExpiresAt){t.Fatal("duplicate refresh",e)}
 if _,e=v.acquireVoiceDDNSLocalFence();!errors.Is(e,errVoiceUnavailable){t.Fatal("active reservation admitted fence",e)}
 sfu.removeErr=true
 if e=v.Leave(ctx,a,second.Session.ID,voiceTabA);e==nil{t.Fatal("failed removal appeared complete")}
 if _,e=v.acquireVoiceDDNSLocalFence();!errors.Is(e,errVoiceUnavailable){t.Fatal("blocked revocation admitted fence",e)}
 sfu.removeErr=false;v.Reconcile(ctx)
 f,e:=v.acquireVoiceDDNSLocalFence();if e!=nil{t.Fatal(e)}
 s,e:=v.inspectVoiceDDNSLocalFence(f);if e!=nil||!s.SignedThrough.Equal(second.TokenExpiresAt)||!s.SignedThrough.After(*now)||!s.PriorHistoryUnknown||s.UpgradeAdmitted{t.Fatal("outstanding signed token high water missing",e)}
 for _,token:=range []string{first.Token,second.Token}{if _,release,e:=v.AuthorizeSignal(ctx,a,"ticket",token,voiceTabA,true);e==nil{release();t.Fatal("old token admitted")}}
}
func TestVoiceDDNSLocalFenceSignalProxyLifetime(t *testing.T){
 v,_,now,_:=voiceFixture(t);ctx:=context.Background()
 a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now)
 j,e:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if e!=nil{t.Fatal(e)}
 _,validateRelease,e:=v.AuthorizeSignal(ctx,a,"ticket",j.Token,voiceTabA,false);if e!=nil{t.Fatal(e)}
 signal,release,e:=v.AuthorizeSignal(ctx,a,"ticket",j.Token,voiceTabA,true);if e!=nil{t.Fatal(e)}
 if e=v.Leave(ctx,a,j.Session.ID,voiceTabA);e!=nil||signal.Err()==nil{t.Fatal("expected revoked signal",e)}
 if _,e=v.acquireVoiceDDNSLocalFence();!errors.Is(e,errVoiceUnavailable){t.Fatal("in-flight proxy accepted",e)}
 release();release()
 if _,e=v.acquireVoiceDDNSLocalFence();!errors.Is(e,errVoiceUnavailable){t.Fatal("in-flight validation accepted",e)}
 validateRelease();validateRelease()
 f,e:=v.acquireVoiceDDNSLocalFence();if e!=nil{t.Fatal(e)}
 s,e:=v.inspectVoiceDDNSLocalFence(f);if e!=nil||!s.UpgradeAdmitted||!s.PriorHistoryUnknown{t.Fatal("possible SFU refresh history lost",e)}
}
type voiceDDNSBlockingRoom struct {*fakeVoiceSFU;entered,unblock chan struct{}}
func(f *voiceDDNSBlockingRoom) EnsureRoom(ctx context.Context,room string,max int)error{
 close(f.entered)
 select{case <-f.unblock:case <-ctx.Done():return ctx.Err()}
 return f.fakeVoiceSFU.EnsureRoom(ctx,room,max)
}
func TestVoiceDDNSLocalFenceReservationInvalidatedBeforeRoomRPCReturns(t *testing.T){
 v,sfu,now,_:=voiceFixture(t);ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel()
 a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now)
 transport:=&voiceDDNSBlockingRoom{fakeVoiceSFU:sfu,entered:make(chan struct{}),unblock:make(chan struct{})}
 v.transport=transport
 var once sync.Once;unblock:=func(){once.Do(func(){close(transport.unblock)})};defer unblock()
 done:=make(chan error,1)
 go func(){_,e:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);done<-e}()
 select{case <-transport.entered:case <-ctx.Done():t.Fatal("room RPC not reached")}
 if _,e:=v.acquireVoiceDDNSLocalFence();!errors.Is(e,errVoiceUnavailable){t.Fatal("pending reservation admitted",e)}
 v.Invalidate(a.Subject,voiceChannel,a.SessionID,a.SessionEpoch);v.Reconcile(ctx)
 if _,e:=v.acquireVoiceDDNSLocalFence();!errors.Is(e,errVoiceUnavailable){t.Fatal("removed reservation still in SFU RPC",e)}
 unblock()
 select{case e:=<-done:if !errors.Is(e,errVoiceDenied){t.Fatal("invalidated reservation issued grant",e)};case <-ctx.Done():t.Fatal("room RPC stalled")}
 f,e:=v.acquireVoiceDDNSLocalFence();if e!=nil{t.Fatal(e)}
 s,e:=v.inspectVoiceDDNSLocalFence(f);if e!=nil||!s.SignedThrough.IsZero()||!s.PriorHistoryUnknown{t.Fatal("room call is not a token issuance",e)}
}
