package messenger

import (
    "context"
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "net/url"
    "strings"
    "sync"
    "errors"
    "net/netip"
    "testing"
    "time"

    "phara/internal/platform"
)

func canaryTestObservation(now time.Time) voiceCanaryObservation {
    ip := netip.MustParseAddr("8.8.8.8") // inert fixture value, never contacted
    return voiceCanaryObservation{observedAt: now, siteAt: now, turnAt: now, router: ip, external: ip, node: ip, site: [2]netip.Addr{ip,ip}, turn: [2]netip.Addr{ip,ip}, dnsVerified:true, certificateHealthy:true, runtimeIdentityVerified:true, revocationHealthy:true}
}
func canaryFixture(t *testing.T) (*VoiceController, *fakeVoiceSFU, *time.Time, map[int64]bool) {
    t.Helper()
    now := time.Unix(1_800_000_000,0)
    permit := voiceCanaryPermit{scope:voiceScope,channel:voiceChannel,accounts:[2]int64{1,2},start:now.Add(-time.Minute),end:now.Add(10*time.Minute)}
    f := &fakeVoiceSFU{rooms:map[string]int{},active:map[string]bool{}}
    permitted:=map[int64]bool{1:true,2:true,3:true}
    v, _, err := newVoiceCanaryReviewController(permit,"voice-key-1",voiceTestSecret,func(_ context.Context,cap platform.Capability,ticket,channel string)error{
        if !permitted[cap.Subject] || ticket!="ticket" { return errVoiceDenied }; return nil
    },f)
    if err!=nil { t.Fatal(err) }; v.now=func()time.Time{return now}
    return v,f,&now,permitted
}
func TestVoiceCanaryReviewExactGrantAndACL(t *testing.T) {
    v,f,now,allowed:=canaryFixture(t);ctx:=context.Background()
    a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now)
    b:=voiceCap(2,"55555555-5555-4555-8555-555555555555",*now)
    c:=voiceCap(3,"66666666-6666-4666-8666-666666666666",*now)
    if _,err:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);!errors.Is(err,errVoiceDenied){t.Fatal("missing observation allowed",err)}
    o:=canaryTestObservation(*now);o.turnAt=now.Add(-25*time.Second)
    if !v.observeCanaryReview(o){t.Fatal("fixture observation denied")}
    for _,test:=range []struct{cap platform.Capability;ticket,channel string}{{c,"ticket",voiceChannel},{a,"ticket",voiceOtherChannel},{a,"wrong-ticket",voiceChannel}}{
        if _,err:=v.Join(ctx,test.cap,test.ticket,test.channel,voiceTabA);!errors.Is(err,errVoiceDenied){t.Fatal("scope/account/ACL allowed",err)}
    }
    allowed[1]=false
    if _,err:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);!errors.Is(err,errVoiceDenied){t.Fatal("membership/capability bypassed",err)}
    allowed[1]=true
    ja,err:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if err!=nil{t.Fatal(err)}
    if !ja.TokenExpiresAt.Equal(now.Add(35*time.Second)){t.Fatal("token outlives oldest observation",ja.TokenExpiresAt)}
    claims,err:=v.parse(ja.Token);if err!=nil || !claims.Video.CanPublish || !sameVoiceSources(claims.Video.CanPublishSources,[]string{"microphone"}) || claims.Video.CanPublishData || claims.Video.CanUpdateOwnMetadata{t.Fatal("not audio-only",err)}
    for _,sources:=range [][]string{{"microphone","camera"},{"screen_share"},{},{"microphone","screen_share_audio"}}{
        changed:=claims;changed.Video.CanPublishSources=sources;token,_:=v.sign(changed)
        if _,err:=v.parse(token);!errors.Is(err,errVoiceDenied){t.Fatal("broad signed token accepted",sources,err)}
    }
    alt:=a;alt.SessionID="77777777-7777-4777-8777-777777777777"
    if _,err:=v.Join(ctx,alt,"ticket",voiceChannel,voiceTabC);!errors.Is(err,errVoiceConflict){t.Fatal("duplicate account took second slot",err)}
    jb,err:=v.Join(ctx,b,"ticket",voiceChannel,voiceTabB);if err!=nil{t.Fatal(err)}
    if len(f.rooms)!=1 || f.rooms[claims.Video.Room]!=2 || jb.Session.AccountID!=2{t.Fatal("room cap mismatch")}
    if _,_,err=v.AuthorizeSignal(ctx,c,"ticket",ja.Token,voiceTabA,false);!errors.Is(err,errVoiceDenied){t.Fatal("outsider replay accepted",err)}
    if _,_,err=v.AuthorizeSignal(ctx,a,"ticket",ja.Token,voiceTabA,false);err!=nil{t.Fatal("valid signal denied",err)}
}

func TestVoiceCanaryReviewStickyWANAndRemovalRetry(t *testing.T){
    v,f,now,_:=canaryFixture(t);ctx:=context.Background();o:=canaryTestObservation(*now)
    if !v.observeCanaryReview(o){t.Fatal("observation denied")}
    a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now);b:=voiceCap(2,"55555555-5555-4555-8555-555555555555",*now)
    ja,err:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if err!=nil{t.Fatal(err)}
    jb,err:=v.Join(ctx,b,"ticket",voiceChannel,voiceTabB);if err!=nil{t.Fatal(err)}
    sa,release,err:=v.AuthorizeSignal(ctx,a,"ticket",ja.Token,voiceTabA,true);if err!=nil{t.Fatal(err)};defer release()
    sb,releaseB,err:=v.AuthorizeSignal(ctx,b,"ticket",jb.Token,voiceTabB,true);if err!=nil{t.Fatal(err)};defer releaseB()
    f.active[ja.Session.ParticipantID]=true;f.active[jb.Session.ParticipantID]=true
    f.removeErr=true;bad:=o;bad.node=netip.MustParseAddr("1.1.1.1")
    if v.observeCanaryReview(bad){t.Fatal("mismatched WAN admitted")}
    for _,signal:=range []context.Context{sa,sb}{select{case <-signal.Done():default:t.Fatal("signal remained open")}}
    v.Reconcile(ctx);if len(v.blocked)!=2 || len(f.removed)!=0{t.Fatal("failed removal lost")}
    if v.observeCanaryReview(o){t.Fatal("observation reopened sticky close")}
    if _,_,err=v.AuthorizeSignal(ctx,a,"ticket",ja.Token,voiceTabA,false);!errors.Is(err,errVoiceDenied){t.Fatal("revoked replay allowed",err)}
    f.removeErr=false;v.Reconcile(ctx)
    if len(v.blocked)!=0 || len(f.removed)!=2 || len(f.active)!=0{t.Fatal("removal retry not proven")}
    if _,err=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);!errors.Is(err,errVoiceDenied){t.Fatal("closed pilot reopened",err)}
}

func TestVoiceCanaryReviewStaleAndPermitExpiry(t *testing.T){
    v,f,now,_:=canaryFixture(t);ctx:=context.Background();o:=canaryTestObservation(*now);o.siteAt=now.Add(-50*time.Second)
    if !v.observeCanaryReview(o){t.Fatal("fresh observation denied")}
    a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now)
    ja,err:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if err!=nil{t.Fatal(err)}
    signal,release,err:=v.AuthorizeSignal(ctx,a,"ticket",ja.Token,voiceTabA,true);if err!=nil{t.Fatal(err)};defer release()
    *now=now.Add(10*time.Second);v.Reconcile(ctx)
    select{case <-signal.Done():default:t.Fatal("stale observation did not revoke signal")}
    if len(f.removed)!=1{t.Fatal("stale observation did not remove SFU")}
    if v.observeCanaryReview(canaryTestObservation(*now)){t.Fatal("stale gap silently reopened")}
    // Fresh evidence cannot extend an exact permit window.
    v,_,now,_=canaryFixture(t);v.canary.permit.end=now.Add(4*time.Second)
    if !v.observeCanaryReview(canaryTestObservation(*now)){t.Fatal("fresh observation denied")}
    ja,err=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if err!=nil || !ja.TokenExpiresAt.Equal(now.Add(4*time.Second)){t.Fatal("window expiry ignored",err)}
    *now=now.Add(4*time.Second);if _,err=v.Heartbeat(ctx,a,"ticket",ja.Session.ID,voiceTabA,false,false);!errors.Is(err,errVoiceDenied){t.Fatal("expired permit heartbeat admitted",err)}
}

type canaryModerationFixture struct{ muted map[int64]bool }
func (m *canaryModerationFixture) VoiceMuted(_ context.Context,_ string,account int64)(bool,error){return m.muted[account],nil}
func(m *canaryModerationFixture) SetVoiceMuted(_ context.Context,actor int64,_ string,target int64,muted,admin bool)error{
    if actor!=1 || target!=2{return errVoiceDenied};m.muted[target]=muted;return nil
}
func TestVoiceCanaryReviewModerationNeverWidens(t *testing.T){
    v,f,now,_:=canaryFixture(t);ctx:=context.Background();v.SetModerationStore(&canaryModerationFixture{muted:map[int64]bool{2:true}})
    if !v.observeCanaryReview(canaryTestObservation(*now)){t.Fatal("fixture observation denied")}
    a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now);b:=voiceCap(2,"55555555-5555-4555-8555-555555555555",*now)
    jb,err:=v.Join(ctx,b,"ticket",voiceChannel,voiceTabB);if err!=nil{t.Fatal(err)}
    grant,err:=v.parse(jb.Token);if err!=nil || grant.Video.CanPublish || len(grant.Video.CanPublishSources)!=0{t.Fatal("muted grant not listen only",err)}
    f.active[jb.Session.ParticipantID]=true
    if err=v.Moderate(ctx,a,"ticket",voiceChannel,2,false);err!=nil{t.Fatal(err)}
    if len(f.moderated)!=0 || len(f.removed)!=1{t.Fatal("unsafe microphone updater invoked or no revoke")}
    fresh,err:=v.Join(ctx,b,"ticket",voiceChannel,voiceTabB);if err!=nil{t.Fatal(err)}
    grant,err=v.parse(fresh.Token);if err!=nil || !grant.Video.CanPublish || !sameVoiceSources(grant.Video.CanPublishSources,[]string{"microphone"}){t.Fatal("unmute widened publish grant",err)}
}

func TestVoiceCanaryReviewActualPrivateHTTPRemoval(t *testing.T){
    v,_,now,_:=canaryFixture(t);ctx:=context.Background();room:=v.room(voiceChannel)
    var mu sync.Mutex
    removed:=map[string]bool{}
    fail:=true
    upstream:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
        mu.Lock();defer mu.Unlock()
        var payload map[string]any
        if r.Method!=http.MethodPost || !strings.HasPrefix(r.Header.Get("Authorization"),"Bearer ") || json.NewDecoder(r.Body).Decode(&payload)!=nil{t.Error("invalid private RPC");w.WriteHeader(400);return}
        switch r.URL.Path{
        case "/twirp/livekit.RoomService/CreateRoom":
            if payload["name"]!=room || payload["maxParticipants"]!=float64(2){t.Error("room/cap bad")}
            _=json.NewEncoder(w).Encode(map[string]any{"name":room,"maxParticipants":2})
        case "/twirp/livekit.RoomService/RemoveParticipant":
            id,ok:=payload["identity"].(string);if !ok || payload["room"]!=room || !strings.HasPrefix(id,"p-"){t.Error("wrong participant RPC");w.WriteHeader(400);return}
            if fail {w.WriteHeader(503);return};removed[id]=true;_,_=w.Write([]byte("{}"))
        default:t.Error("unexpected private operation");w.WriteHeader(400)
        }
    }));defer upstream.Close()
    u,_:=url.Parse(upstream.URL);v.transport=&LiveKitVoice{endpoint:u,key:"voice-key-1",secret:voiceTestSecret,client:upstream.Client(),now:v.now}
    if !v.observeCanaryReview(canaryTestObservation(*now)){t.Fatal("fixture observation denied")}
    a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",*now);b:=voiceCap(2,"55555555-5555-4555-8555-555555555555",*now)
    ja,err:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if err!=nil{t.Fatal(err)}
    jb,err:=v.Join(ctx,b,"ticket",voiceChannel,voiceTabB);if err!=nil{t.Fatal(err)}
    v.closeCanaryReview();v.Reconcile(ctx);if len(v.blocked)!=2{t.Fatal("HTTP503 incorrectly considered removed")}
    mu.Lock();fail=false;mu.Unlock();v.Reconcile(ctx)
    mu.Lock();exact:=len(removed)==2 && removed[ja.Session.ParticipantID] && removed[jb.Session.ParticipantID];mu.Unlock()
    if !exact || len(v.blocked)!=0{t.Fatal("exact private participant removal/retry not proven")}
}