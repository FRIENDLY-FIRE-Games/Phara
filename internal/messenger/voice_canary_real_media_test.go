package messenger

// Hosted-only real PG membership + private LiveKit media acceptance. The normal
// messenger binary/route never constructs the review canary. The SDK runs in
// the same no-network namespace, on synthetic tokens over private loopback.
import (
    "bufio"
    "bytes"
    "context"
    "crypto/ed25519"
    "encoding/json"
    "errors"
    "io"
    "net"
    "net/netip"
    "strconv"
    "os"
    "os/exec"
    "runtime"
    "strings"
    "testing"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
    "phara/internal/platform"
)

type canaryRealRemoval struct { *LiveKitVoice; failOnce bool }
func (r *canaryRealRemoval) RemoveParticipant(ctx context.Context, room, participant string) error {
    if r.failOnce { r.failOnce=false;return errVoiceUnavailable }
    return r.LiveKitVoice.RemoveParticipant(ctx,room,participant)
}

func TestVoiceCanaryRealPGAndSFUMediaReview(t *testing.T) {
    if os.Getenv("PHARA_CANARY_REAL_FIXTURE")!="1" {t.Skip("explicit disposable hosted fixture required")}
    if runtime.GOOS!="linux" || os.Getenv("GITHUB_ACTIONS")!="true" || os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted" || os.Getuid()==0 {t.Fatal("isolated hosted fixture required")}
    ns,e:=os.Readlink("/proc/self/ns/net"); if e!=nil || ns!=os.Getenv("PHARA_CANARY_EXPECTED_NS") || ns==os.Getenv("PHARA_CANARY_HOST_NS"){t.Fatal("network namespace mismatch")}
    status,e:=os.ReadFile("/proc/self/status");if e!=nil || !strings.Contains(string(status),"NoNewPrivs:\t1"){t.Fatal("fixture privilege mismatch")}
    for _,cap:=range []string{"CapInh","CapPrm","CapEff","CapBnd","CapAmb"}{if !strings.Contains(string(status),cap+":\t0000000000000000"){t.Fatal("fixture capability mismatch")}}
    uid,e:=strconv.Atoi(os.Getenv("PHARA_CANARY_UID"));gid,e2:=strconv.Atoi(os.Getenv("PHARA_CANARY_GID"));if e!=nil||e2!=nil||uid<=0||gid<=0||os.Getuid()!=uid||os.Getgid()!=gid{t.Fatal("fixture uid/gid mismatch")}
    // Exact two SFU bridge IPs were verified against real Docker membership;
    // independently recheck interfaces before any PG/SFU connection in Go.
    expected:=strings.Fields(os.Getenv("PHARA_CANARY_BRIDGE_IPS"));if len(expected)!=2||expected[0]==expected[1]{t.Fatal("fixture bridge receipt absent")}
    interfaces,e:=net.Interfaces();if e!=nil||len(interfaces)!=3{t.Fatal("fixture interfaces mismatch")};seen:=map[string]bool{}
    for _,iface:=range interfaces{addrs,e:=iface.Addrs();if e!=nil{t.Fatal("fixture interface read failed")};for _,a:=range addrs{prefix,e:=netip.ParsePrefix(a.String());if e!=nil{t.Fatal("fixture address parse failed")};ip:=prefix.Addr();if iface.Name=="lo"{if !ip.IsLoopback(){t.Fatal("loopback mismatch")};continue};if ip.Is4(){if !ip.IsPrivate()||(ip.String()!=expected[0]&&ip.String()!=expected[1])||seen[ip.String()]{t.Fatal("unexpected bridge address")};seen[ip.String()]=true}else if !ip.IsLinkLocalUnicast(){t.Fatal("unexpected bridge IPv6")}}}
    if len(seen)!=2{t.Fatal("missing bridge address")}
    pgIP,e:=netip.ParseAddr(os.Getenv("PHARA_CANARY_PG_IP"));if e!=nil||!pgIP.Is4()||!pgIP.IsPrivate()||seen[pgIP.String()]{t.Fatal("PG control receipt mismatch")}
    cfg,e:=pgxpool.ParseConfig(os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL"));if e!=nil || cfg.ConnConfig.Host!=pgIP.String() || cfg.ConnConfig.Port!=5432 || cfg.ConnConfig.Database!="phara_messenger_fixture" {t.Fatal("disposable PG identity mismatch")}
    ctx,cancel:=context.WithTimeout(t.Context(),90*time.Second);defer cancel()
    admin,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil {t.Fatal("fixture PG pool failed")};defer admin.Close()
    schema:="canary_"+strings.ReplaceAll(platform.RandomID(),"-","");quoted:=pgx.Identifier{schema}.Sanitize()
    if _,e=admin.Exec(ctx,"CREATE SCHEMA "+quoted);e!=nil{t.Fatal("fixture schema creation failed")}
    defer func(){c,stop:=context.WithTimeout(context.Background(),5*time.Second);defer stop();if _,e:=admin.Exec(c,"DROP SCHEMA "+quoted+" CASCADE");e!=nil{t.Error("fixture schema cleanup failed")}}()
    local:=cfg.Copy();local.ConnConfig.RuntimeParams["search_path"]=schema
    db,e:=pgxpool.NewWithConfig(ctx,local);if e!=nil{t.Fatal("fixture PG schema pool failed")};defer db.Close()
    store:=Store{DB:db,Scope:platform.RandomID()};if e=store.Migrate(ctx);e!=nil{t.Fatal("fixture migrations failed")}
    var version int;if e=db.QueryRow(ctx,`SELECT max(version) FROM messenger_schema_migrations`).Scan(&version);e!=nil||version!=schemaVersion{t.Fatal("fixture schema version mismatch")}
    room,e:=store.CreateChannel(ctx,1,channelInput{Kind:"voice",Visibility:"private",Name:"Synthetic canary"});if e!=nil{t.Fatal("fixture room creation failed")}
    pub,priv,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal("fixture signing setup failed")}
    signer:=platform.Signer{KeyID:"canary-fixture",Key:priv};verifier:=platform.Verifier{Scope:store.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"canary-fixture":pub}}
    identity:=&socialFixtureIdentity{tickets:map[string]bool{}};server:=Server{Store:store,Identity:identity,Tickets:verifier,PublicOrigin:"http://127.0.0.1:19081"}
    key,secret:=os.Getenv("PHARA_CANARY_KEY"),[]byte(os.Getenv("PHARA_CANARY_SECRET"));if !strings.HasPrefix(key,"canary-fixture-")||len(secret)!=64{t.Fatal("fixture key shape mismatch")}
    live,e:=NewLiveKitVoice("http://127.0.0.1:7880",key,secret);if e!=nil{t.Fatal("fixture private SFU setup failed")};transport:=&canaryRealRemoval{LiveKitVoice:live}
    base:=time.Now();now:=base;permit:=voiceCanaryPermit{scope:store.Scope,channel:room.ID,accounts:[2]int64{1,2},start:base.Add(-time.Minute),end:base.Add(time.Minute)}
    v,_,e:=newVoiceCanaryReviewController(permit,key,secret,server.AuthorizeVoice,transport);if e!=nil{t.Fatal("canary setup failed")};v.now=func()time.Time{return now};v.SetModerationStore(store)
    observation:=canaryTestObservation(base);observation.siteAt=base.Add(-35*time.Second);if !v.observeCanaryReview(observation){t.Fatal("fixture WAN evidence denied")}
    actor:=func(account int64)(platform.Capability,string){t.Helper();cap:=platform.Capability{Subject:account,SessionID:platform.RandomID(),SessionEpoch:1,Permissions:[]string{"messenger:access"}};ticket,e:=signer.Issue(cap,time.Now(),store.Scope,time.Now().Add(time.Hour));if e!=nil{t.Fatal("fixture ticket issue failed")};cap,e=verifier.Verify(ticket,time.Now());if e!=nil{t.Fatal("fixture ticket verification failed")};identity.add(ticket);return cap,ticket}
    a,at:=actor(1);b,bt:=actor(2);c,ct:=actor(3)
    if _,e=v.Join(ctx,b,bt,room.ID,voiceTabB);!errors.Is(e,errVoiceDenied){t.Fatal("allowlisted nonmember bypassed actual PG ACL")}
    if e=store.ChangeMember(ctx,1,room.ID,2,true);e!=nil{t.Fatal("fixture member add failed")}
    if _,e=v.Join(ctx,c,ct,room.ID,voiceTabC);!errors.Is(e,errVoiceDenied){t.Fatal("outsider gained grant")}
    ja,e:=v.Join(ctx,a,at,room.ID,voiceTabA);if e!=nil{t.Fatal("member A grant failed")};jb,e:=v.Join(ctx,b,bt,room.ID,voiceTabB);if e!=nil{t.Fatal("member B grant failed")}
    sa,releaseA,e:=v.AuthorizeSignal(ctx,a,at,ja.Token,voiceTabA,true);if e!=nil{t.Fatal("A signal ACL failed")};defer releaseA()
    sb,releaseB,e:=v.AuthorizeSignal(ctx,b,bt,jb.Token,voiceTabB,true);if e!=nil{t.Fatal("B signal ACL failed")};defer releaseB()
    // The test SDK connects DIRECTLY to private SFU, never a production route.
    // Token inputs remain stdin only; the browser process reports fixed metrics.
    cmd:=exec.CommandContext(ctx,os.Getenv("PHARA_CANARY_NODE"),"deploy/load/messenger-canary-real-browser.mjs");var browserError bytes.Buffer;cmd.Stderr=&browserError
    out,e:=cmd.StdoutPipe();if e!=nil{t.Fatal("browser media pipe failed")};in,e:=cmd.StdinPipe();if e!=nil{t.Fatal("browser input pipe failed")}
    if e=cmd.Start();e!=nil{t.Fatal("fixture browser start failed")};defer func(){_ = in.Close();_ = cmd.Process.Kill();_ = cmd.Wait()}()
    if e=json.NewEncoder(in).Encode([]string{ja.Token,jb.Token});e!=nil{t.Fatal("fixture grant handoff failed")}
    scan:=bufio.NewScanner(out);scan.Buffer(make([]byte,1024),8192)
    if !scan.Scan()||!strings.HasPrefix(scan.Text(),"MEDIA_OK "){_ = cmd.Wait();for _,phase:=range []string{"preflight","connect-two","deny-video","bidirectional-generated-audio"}{if strings.Contains(browserError.String(),"Synthetic canary media failed: "+phase){t.Log("browser stage: "+phase)}};t.Fatal("generated audio fixture did not report success")}
    var media struct{Packets,Samples [2]int; Selected [2]int; CameraDenied,ScreenDenied,ZeroCapture bool}
    if e=json.Unmarshal([]byte(strings.TrimPrefix(scan.Text(),"MEDIA_OK ")),&media);e!=nil||media.Packets[0]<50||media.Packets[1]<50||media.Samples[0]<10000||media.Samples[1]<10000||media.Selected[0]<1||media.Selected[1]<1||!media.CameraDenied||!media.ScreenDenied||!media.ZeroCapture{t.Fatal("actual audio or grant evidence incomplete")}
    active,e:=live.ActiveParticipants(ctx,v.room(room.ID));if e!=nil||len(active)!=2||!active[ja.Session.ParticipantID]||!active[jb.Session.ParticipantID]{t.Fatal("real SFU active participant set mismatch")}
    // Verify actual SFU publication permission, not only local SDK denial.
    var list struct{Participants []struct{Identity string `json:"identity"`; Permission json.RawMessage `json:"permission"`} `json:"participants"`}
    if e=live.call(ctx,"ListParticipants",v.room(room.ID),false,map[string]string{"room":v.room(room.ID)},&list);e!=nil||len(list.Participants)!=2{t.Fatal("SFU permission receipt missing")}
    permissionSeen:=map[string]bool{}
    for _,p:=range list.Participants{
        if !active[p.Identity]||permissionSeen[p.Identity]{t.Fatal("SFU permission receipt participant set mismatch")};permissionSeen[p.Identity]=true
        g,receiptErr:=normalizeCanaryPermissionReceipt(p.Permission)
        // Fixed booleans, source enum counts and alias counts only. There are
        // no account/participant IDs, raw permission object, token or key.
        t.Logf("SFU permission receipt: publish=%t subscribe=%t data=%t source enum counts unknown/camera/mic/screen/screen_audio=%v snake fields=%d camel fields=%d",g.publish,g.subscribe,g.data,g.sources,g.snakeFields,g.camelFields)
        if receiptErr!=nil{t.Fatal("real SFU permission receipt invalid",receiptErr)}
        if !g.audioOnly(){t.Fatal("real SFU audio-only permission mismatch")}
    }
    // Only the WAN evidence expires here: heartbeat and permit still valid.
    now=base.Add(26*time.Second);for _,s:=range v.sessions{if !s.expires.After(now){t.Fatal("heartbeat expired before WAN test")}}
    transport.failOnce=true;v.Reconcile(ctx)
    for _,signal:=range []context.Context{sa,sb}{select{case <-signal.Done():default:t.Fatal("stale WAN failed to cancel signal")}}
    if len(v.sessions)!=0||len(v.blocked)!=1{t.Fatal("controlled failed removal not retained")}
    v.Reconcile(ctx);if len(v.blocked)!=0{t.Fatal("actual private SFU removal retry failed")}
    end:=time.Now().Add(5*time.Second);for {active,e=live.ActiveParticipants(ctx,v.room(room.ID));if e==nil&&len(active)==0{break};if time.Now().After(end){t.Fatal("actual SFU participants remain after revoke")};time.Sleep(100*time.Millisecond)}
    _,_=io.WriteString(in,"REVOKED\n");_ = in.Close()
    if !scan.Scan()||scan.Text()!="DISCONNECTED_BOTH"{t.Fatal("both real clients did not disconnect")}
    if e=cmd.Wait();e!=nil{t.Fatal("SDK fixture cleanup failed")}
    t.Logf("PASS real PG ACL, pinned SFU audio-only permissions, two receiving clients: packets=%v decoded samples=%v selected loopback pairs=%v, camera/screen denied, stale WAN canceled both and actual removal retry completed",media.Packets,media.Samples,media.Selected)
}
