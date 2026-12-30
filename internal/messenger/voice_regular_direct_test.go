package messenger

import (
 "context"
 "errors"
 "fmt"
 "strings"
 "testing"
 "time"
 "phara/internal/platform"
)
func TestRegularDirectAudioOrdinaryMembersAndCurrentRevocation(t *testing.T){
 ctx:=context.Background();now:=time.Unix(1_800_000_000,0);allowed:=map[int64]bool{1:true,2:true,3:true,4:true};f:=&fakeVoiceSFU{rooms:map[string]int{},active:map[string]bool{}};v,e:=newVoiceRegularAudioController(voiceScope,"voice-key-1",voiceTestSecret,func(_ context.Context,c platform.Capability,ticket,channel string)error{if !allowed[c.Subject]||ticket!="ticket"||(channel!=voiceChannel&&channel!=voiceOtherChannel){return errVoiceDenied};return nil},f);if e!=nil{t.Fatal(e)};v.now=func()time.Time{return now};mods:=&canaryModerationFixture{muted:map[int64]bool{}};v.SetModerationStore(mods)
 if v.canary!=nil||!v.regularAudioOnly()||!(Server{Voice:v}).voiceSocialDisabled()||v.maxRooms!=2||v.maxParticipants!=8{t.Fatal("wrong ordinary policy")}
 capFor:=func(account int64)platform.Capability{return voiceCap(account,fmt.Sprintf("44444444-4444-4444-8444-%012d",account),now)};tabs:=[]string{voiceTabA,voiceTabB,voiceTabC,"dddddddddddddddddddddddddddddddd"};a:=capFor(1);j1,e:=v.Join(ctx,a,"ticket",voiceChannel,tabs[0]);if e!=nil||!j1.Session.Muted||j1.MediaPolicy!=regularVoiceMediaPolicy{t.Fatal("ordinary first join",e)};var target VoiceJoinResult;for account:=int64(2);account<=4;account++{channel:=voiceChannel;if account==4{channel=voiceOtherChannel};joined,e:=v.Join(ctx,capFor(account),"ticket",channel,tabs[account-1]);if e!=nil||joined.MediaPolicy!=regularVoiceMediaPolicy{t.Fatal("authorized ordinary member denied",account,e)};if account==2{target=joined}}
 if len(f.rooms)!=2{t.Fatal("two ordinary rooms not admitted")};claims,e:=v.parse(j1.Token);if e!=nil||!claims.Video.CanPublish||!sameVoiceSources(claims.Video.CanPublishSources,[]string{"microphone"})||claims.Video.CanPublishData||claims.Video.CanUpdateOwnMetadata{t.Fatal("nonmic or invalid publication",e)};other:=claims;other.Video.CanPublishSources=[]string{"microphone","camera"};bad,_:=v.sign(other);if _,e=v.parse(bad);!errors.Is(e,errVoiceDenied){t.Fatal("camera token admitted")}
 if _,e=v.Join(ctx,capFor(99),"ticket",voiceChannel,"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee");!errors.Is(e,errVoiceDenied){t.Fatal("outsider admitted")};if _,_,e=v.AuthorizeSignal(ctx,capFor(2),"ticket",j1.Token,tabs[0],true);!errors.Is(e,errVoiceDenied){t.Fatal("foreign token admitted")};sig,release,e:=v.AuthorizeSignal(ctx,a,"ticket",j1.Token,tabs[0],true);if e!=nil{t.Fatal(e)};defer release();f.active[j1.Session.ParticipantID]=true;targetCap:=capFor(2);targetSignal,targetRelease,e:=v.AuthorizeSignal(ctx,targetCap,"ticket",target.Token,tabs[1],true);if e!=nil{t.Fatal(e)};defer targetRelease();f.active[target.Session.ParticipantID]=true
 // Ordinary call lives beyond one-minute token by normal current authenticated
 // heartbeat; no owner permit/selected pair/60s call cutoff.
 for i:=0;i<4;i++{now=now.Add(20*time.Second);a=capFor(1);if _,e=v.Heartbeat(ctx,a,"ticket",j1.Session.ID,tabs[0],false,false);e!=nil{t.Fatal("ordinary heartbeat expired at synthetic time",i,e)};targetCap=capFor(2);if _,e=v.Heartbeat(ctx,targetCap,"ticket",target.Session.ID,tabs[1],false,false);e!=nil{t.Fatal("target heartbeat",e)}};if sig.Err()!=nil{t.Fatal("ordinary call closed at 60 seconds")}
 // Creator moderation never invokes old AV publisher; it revokes and next
 // normal join uses durable mute. Actual membership loss cancels signalling.
 if e=v.Moderate(ctx,a,"ticket",voiceChannel,2,true);e!=nil{t.Fatal(e)};if len(f.moderated)!=0||targetSignal.Err()==nil||sig.Err()!=nil||len(f.removed)==0{t.Fatal("mic-only moderation used AV updater or did not close")};j2,e:=v.Join(ctx,targetCap,"ticket",voiceChannel,tabs[1]);if e!=nil{t.Fatal(e)};c,e:=v.parse(j2.Token);if e!=nil||c.Video.CanPublish||len(c.Video.CanPublishSources)!=0{t.Fatal("durable mute did not deny publication",e)};sig2,release2,e:=v.AuthorizeSignal(ctx,targetCap,"ticket",j2.Token,tabs[1],true);if e!=nil{t.Fatal(e)};defer release2();allowed[2]=false;v.Reconcile(ctx);if sig2.Err()==nil{t.Fatal("membership revocation left signal")};v.regular.closed.Store(true);if _,e=v.Join(ctx,capFor(1),"ticket",voiceChannel,tabs[0]);!errors.Is(e,errVoiceDenied){t.Fatal("closed ordinary controller reopened")}
}
func TestRegularDirectPrivateMediaAndRoomBounds(t *testing.T){
 for _,ip:=range []string{"127.0.0.1","8.8.8.8","livekit","192.168.10.2:7880","https://192.168.10.2","::1"}{if _,e:=newRegularDirectLiveKit(ip,"voice-key-1",voiceTestSecret);e==nil{t.Fatal("nonprivate SFU target accepted",ip)}};l,e:=newRegularDirectLiveKit("192.168.10.2","voice-key-1",voiceTestSecret);if e!=nil||l.endpoint.String()!="http://192.168.10.2:7880"{t.Fatal("private target",e)}
 valid:=`{"rooms":[{"name":"phara-`+strings.Repeat("a",32)+`"}]}`;for _,raw:=range []string{"{}",`{"rooms":[]}`,valid}{if !regularRoomsBounded([]byte(raw)){t.Fatal("valid local room response denied")}};for _,raw:=range []string{`{"rooms":null}`,`{"rooms":[],"rooms":[]}`,`{"rooms":[{"name":"outside"}]}`,`{"rooms":[],"unexpected":true}`,valid+"{}"}{if regularRoomsBounded([]byte(raw)){t.Fatal("invalid local room response accepted")}}
}
