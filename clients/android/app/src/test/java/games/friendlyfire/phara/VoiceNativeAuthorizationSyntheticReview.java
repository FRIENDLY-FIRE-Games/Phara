package games.friendlyfire.phara;

import java.net.CookieHandler;
import java.net.CookieManager;
import java.nio.charset.StandardCharsets;
import java.util.List;

/** Actual pure regular proof/lease test. Fake transport only; never media/network. */
public final class VoiceNativeAuthorizationSyntheticReview {
    static final String ORIGIN="https://voice.fixture.test:18443",TAB="11111111-2222-3333-4444-555555555555",ROOM="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
        PROFILE="phara-12345678-1234-1234-1234-123456789abc",SESSION="a".repeat(32),CLIENT="b".repeat(32),
        COOKIE="__Host-phara_session="+"A".repeat(43),OTHER_COOKIE="__Host-phara_session="+"B".repeat(43),
        META="; domain=voice.fixture.test; path=/; secure; httponly; samesite=strict",
        FRAME=ORIGIN+"/messenger/?nativeInstance="+TAB+"&channel="+ROOM;
    private static void require(boolean value){if(!value)throw new AssertionError("voice-regular-proof");}
    static VoiceNativeAuthorization.Scope scope(long generation,long account){return new VoiceNativeAuthorization.Scope(){
        public String origin(){return ORIGIN;}public String tab(){return TAB;}public long generation(){return generation;}public long account(){return account;}
        public String room(){return ROOM;}public String session(){return SESSION;}public String client(){return CLIENT;}
    };}
    static String response(VoiceNativeAuthorization.Scope s){
        return "{\"id\":\""+s.session()+"\",\"channelId\":\""+s.room()+"\",\"accountId\":"+s.account()+",\"participantId\":\"p-"+"c".repeat(32)+"\",\"muted\":true,\"deafened\":false,\"adminMuted\":false,\"connected\":true,\"mediaPolicy\":\"direct-audio-only\",\"source\":\"microphone\"}\n";
    }
    static VoiceNativeAuthorization.Reply reply(String body){return new VoiceNativeAuthorization.Reply(200,"application/json","no-store",body.getBytes(StandardCharsets.UTF_8));}
    static final class Fixture implements VoiceNativeAuthorization.Source {
        final VoiceNativeAuthorization.Scope scope;long now=100;int calls,captures;
        Object manager=new Object();String profile=PROFILE,frame=FRAME,cookie=COOKIE,metadata=COOKIE+META;
        boolean bundled=true,main=true,foreground=true,selected=true,validated=true;
        VoiceNativeAuthorization.Scope selectedScope;
        VoiceNativeAuthorization.Reply result;Runnable beforeReply=()->{},duringCapture=()->{};
        Fixture(VoiceNativeAuthorization.Scope scope){this.scope=scope;selectedScope=scope;result=reply(response(scope));}
        public VoiceNativeAuthorization.Binding capture(VoiceNativeAuthorization.Scope requested){
            captures++;duringCapture.run();return new VoiceNativeAuthorization.Binding(selectedScope,profile,manager,frame,bundled,main,foreground,selected,validated,cookie,List.of(metadata));
        }
        VoiceNativeAuthorization.Lease check(){return VoiceNativeAuthorization.check(scope,this,()->now,(request,deadline,time)->{
            calls++;require(request.endpoint.equals(ORIGIN+"/api/messenger/v1/voice/"+SESSION+"/validate"));
            require(request.origin.equals(ORIGIN)&&request.account.equals(Long.toString(scope.account()))&&request.cookie.equals(COOKIE));
            require(new String(request.body,StandardCharsets.US_ASCII).equals("{\"clientId\":\""+CLIENT+"\",\"source\":\"microphone\"}"));
            require(!request.toString().contains(COOKIE)&&!request.toString().contains(CLIENT));require(deadline==5100);beforeReply.run();return result;
        });}
    }
    static void exact(VoiceNativeAuthorization.Scope scope){
        Fixture f=new Fixture(scope);VoiceNativeAuthorization.Lease lease=f.check();
        require(lease!=null&&f.calls==1&&f.captures==2&&lease.valid(scope,f));
        require(!lease.claim(scope,new Fixture(scope)));require(!lease.claim(scope(scope.generation()+1,scope.account()),f));
        require(lease.claim(scope,f)&&!lease.claim(scope,f)&&lease.valid(scope,f));
        f.now=5099;require(lease.valid(scope,f));f.now=5100;require(!lease.valid(scope,f));f.now=100;require(!lease.valid(scope,f));
        f=new Fixture(scope);lease=f.check();require(lease!=null);lease.revoke();require(!lease.claim(scope,f)&&!lease.valid(scope,f));
        f=new Fixture(scope);lease=f.check();f.cookie=OTHER_COOKIE;f.metadata=OTHER_COOKIE+META;require(!lease.valid(scope,f));
        f.cookie=COOKIE;f.metadata=COOKIE+META;require(!lease.claim(scope,f));
    }
    static void proof(){
        VoiceNativeAuthorization.Scope scope=scope(4,7);exact(scope);
        // Current UI capture may wait on the main thread. A separate lifecycle
        // revoke must not block behind that external callback or allow a late grant.
        Fixture waiting=new Fixture(scope);VoiceNativeAuthorization.Lease pendingLease=waiting.check();
        require(pendingLease!=null);java.util.concurrent.CountDownLatch entered=new java.util.concurrent.CountDownLatch(1),release=new java.util.concurrent.CountDownLatch(1);
        java.util.concurrent.ExecutorService pool=java.util.concurrent.Executors.newFixedThreadPool(2);
        waiting.duringCapture=()->{entered.countDown();try{if(!release.await(3,java.util.concurrent.TimeUnit.SECONDS))throw new IllegalStateException("fixture-wait");}catch(InterruptedException e){Thread.currentThread().interrupt();throw new IllegalStateException("fixture-wait");}};
        try{
            java.util.concurrent.Future<Boolean> pending=pool.submit(()->pendingLease.claim(scope,waiting));
            require(entered.await(1,java.util.concurrent.TimeUnit.SECONDS));
            pool.submit(pendingLease::revoke).get(1,java.util.concurrent.TimeUnit.SECONDS);
            release.countDown();require(!pending.get(1,java.util.concurrent.TimeUnit.SECONDS));
        }catch(Exception denied){throw new AssertionError("lifecycle cancellation blocked",denied);}
        finally{release.countDown();pool.shutdownNow();}
        // No callback/network before exact selected trusted bundled frame and provider metadata.
        for(int i=0;i<13;i++){
            Fixture f=new Fixture(scope);switch(i){
                case 0:f.bundled=false;break;case 1:f.main=false;break;case 2:f.foreground=false;break;
                case 3:f.selected=false;break;case 4:f.validated=false;break;case 5:f.profile="legacy";break;
                case 6:f.frame=FRAME.replace("18443","18444");break;case 7:f.frame=FRAME+"&nativeInstance="+TAB;break;
                case 8:f.frame=FRAME.replace("/messenger/","/");break;case 9:f.metadata=COOKIE+META.replace("; httponly","");break;
                case 10:f.metadata=COOKIE+META.replace("domain=voice","domain=.voice");break;
                case 11:f.metadata=OTHER_COOKIE+META;break;case 12:f.selectedScope=scope(5,7);break;
            }require(f.check()==null&&f.calls==0);
        }
        String ok=response(scope);
        for(String bad:List.of(ok.replace(",\"source\":\"microphone\"",""),ok.replace("microphone","camera"),ok.replace("direct-audio-only","supervised-direct-audio-only"),
            ok.replace("\"adminMuted\":false","\"adminMuted\":true"),ok.replace("\"connected\":true","\"connected\":false"),
            ok.replace(SESSION,"d".repeat(32)),ok.replace(ROOM,"cccccccc-bbbb-cccc-dddd-eeeeeeeeeeee"),ok.replace("\"accountId\":7","\"accountId\":8"),
            ok.replace("\"source\":\"microphone\"","\"source\":\"microphone\",\"source\":\"microphone\""),ok.trim(),ok+"{}")){
            Fixture f=new Fixture(scope);f.result=reply(bad);require(f.check()==null&&f.calls==1);
        }
        for(VoiceNativeAuthorization.Reply bad:List.of(new VoiceNativeAuthorization.Reply(403,"application/json","no-store",ok.getBytes(StandardCharsets.UTF_8)),
            new VoiceNativeAuthorization.Reply(200,"text/html","no-store",ok.getBytes(StandardCharsets.UTF_8)),
            new VoiceNativeAuthorization.Reply(200,"application/json","public",ok.getBytes(StandardCharsets.UTF_8)),
            new VoiceNativeAuthorization.Reply(200,"application/json","no-store",new byte[4097]),
            new VoiceNativeAuthorization.Reply(200,"application/json","no-store",new byte[]{(byte)0xff}))){
            Fixture f=new Fixture(scope);f.result=bad;require(f.check()==null&&f.calls==1);
        }
        // Every identity transition during the actual request denies result.
        for(int i=0;i<6;i++){
            Fixture f=new Fixture(scope);final int type=i;f.beforeReply=()->{switch(type){
                case 0:f.manager=new Object();break;case 1:f.cookie=OTHER_COOKIE;f.metadata=OTHER_COOKIE+META;break;
                case 2:f.frame=ORIGIN+"/messenger/?nativeInstance="+TAB;break;case 3:f.foreground=false;break;
                case 4:f.now=5100;break;case 5:f.now=99;break;
            }};require(f.check()==null&&f.calls==1);
        }
        CookieHandler previous=CookieHandler.getDefault();try{
            CookieHandler.setDefault(new CookieManager());Fixture f=new Fixture(scope);require(f.check()==null&&f.calls==0);
        }finally{CookieHandler.setDefault(previous);}
    }
    public static void main(String[] args){proof();System.out.println("PASS exact microphone source/lease, selected bundled profile cookie and negative expiry/replay contract");}
}