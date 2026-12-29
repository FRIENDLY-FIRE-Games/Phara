package games.friendlyfire.phara;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.URI;
import java.net.Proxy;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.time.Instant;
import java.util.Locale;
import java.util.function.LongSupplier;
import javax.net.ssl.HttpsURLConnection;
import org.json.JSONObject;

/** Trusted native control-plane client. No JavaScript access, no arbitrary route or persisted token. */
public final class VoiceSdkCallControl {
    private static final String BASE="/api/messenger/v1",EMPTY_SESSION="00000000000000000000000000000000";
    public record Target(String origin,String tab,long generation,long account,String room,String client) {
        public Target { new VoiceMediaAdmission.Scope(origin,tab,generation,account,room,EMPTY_SESSION,client);String host=URI.create(origin).getHost().toLowerCase(Locale.ROOT);if(host.endsWith(".livekit.cloud")||host.endsWith(".livekit.run")||host.equals("livekit.cloud")||host.equals("livekit.run"))throw new IllegalArgumentException("self-hosted required"); }
        static Target create(String origin,String tab,long generation,long account,String room){byte[] random=new byte[16];new SecureRandom().nextBytes(random);StringBuilder id=new StringBuilder(32);for(byte b:random)id.append(String.format(Locale.ROOT,"%02x",b&255));return new Target(origin,tab,generation,account,room,id.toString());}
        VoiceMediaAdmission.Scope scope(String session){return new VoiceMediaAdmission.Scope(origin,tab,generation,account,room,session,client);}
        @Override public String toString(){return "VoiceSdkTarget[redacted]";}
    }
    public interface Source {
        /** Thread-safe native snapshot; same verified tab/generation/account/channel, including approved active projection only. */
        boolean current(Target target);
        /** Foreground trusted native UI, including its exact pending OS consent dialog only. */
        boolean foreground(Target target);
        String cookieHeader(Target target);
    }
    record View(String id,String channel,long account,String participant,boolean muted,boolean deafened,boolean adminMuted,boolean connected) { @Override public String toString(){return "VoiceSdkView[redacted]";} }
    record JoinPayload(View view,String signalUrl,String token,Instant expires) { @Override public String toString(){return "VoiceJoinPayload[redacted]";} }
    public static final class Join {
        final Target target;final VoiceMediaAdmission.Scope scope;final String participant,signalUrl,token,cookie;final Instant expires;final boolean adminMuted;
        private Join(Target target,JoinPayload payload,String cookie){this.target=target;scope=target.scope(payload.view.id());participant=payload.view.participant();signalUrl=payload.signalUrl;token=payload.token;expires=payload.expires;adminMuted=payload.view.adminMuted();this.cookie=cookie;}
        @Override public String toString(){return "VoiceSdkJoin[redacted]";}
    }
    record Observation(View view,VoiceNativeAuthorization.Lease lease) { @Override public String toString(){return "VoiceSdkObservation[redacted]";} }
    static Join validateJoin(Target target,JoinPayload payload,String cookie,Instant now){
        if(target==null||payload==null||payload.view==null||cookie==null||!cookie.equals(NativeProtocol.sessionCookie(cookie))||payload.expires==null||!payload.expires.isAfter(now)||payload.expires.isAfter(now.plusSeconds(90)))return null;
        View view=payload.view();String expected="wss:"+target.origin().substring("https:".length())+BASE+"/voice/signal";
        if(!matches(target,view)||view.connected()||!view.muted()||view.deafened()||!expected.equals(payload.signalUrl)||!validToken(payload.token))return null;
        return new Join(target,payload,cookie);
    }
    static boolean matches(Target target,View view){return view!=null&&view.account()==target.account()&&target.room().equals(view.channel())&&view.id()!=null&&view.id().matches("[a-f0-9]{32}")&&view.participant()!=null&&view.participant().matches("p-[a-f0-9]{32}");}
    private static boolean validToken(String token){return token!=null&&token.length()<=4096&&token.matches("[A-Za-z0-9_-]+[.][A-Za-z0-9_-]+[.][A-Za-z0-9_-]+");}
    static boolean current(Join joined,Source source){try{return joined!=null&&source.current(joined.target)&&joined.cookie.equals(NativeProtocol.sessionCookie(source.cookieHeader(joined.target)));}catch(RuntimeException e){return false;}}
    /** Native explicit user join; call off main thread. Source must be current exact verified foreground tab/account. */
    static Join join(Target target,Source source,boolean explicitNativeAction){
        if(!explicitNativeAction||target==null||source==null)return null;
        try{if(!source.current(target)||!source.foreground(target))return null;String cookie=NativeProtocol.sessionCookie(source.cookieHeader(target));if(cookie==null)return null;
            String raw=send(target,source,cookie,"POST",BASE+"/channels/"+target.room()+"/voice/join",clientBody(target),200);if(raw==null)return null;
            JSONObject json=new JSONObject(raw);JoinPayload payload=new JoinPayload(view(json.getJSONObject("session")),text(json,"signalUrl"),text(json,"token"),Instant.parse(text(json,"tokenExpiresAt")));
            Join joined=validateJoin(target,payload,cookie,Instant.now());if(joined==null)return null;return current(joined,source)?joined:null;
        }catch(Exception e){return null;}
    }
    static Observation refresh(Join joined,Source source,boolean muted,boolean deafened,LongSupplier monotonic){
        if(!current(joined,source))return null;
        try{String body="{\"clientId\":\""+joined.target.client()+"\",\"muted\":"+muted+",\"deafened\":"+deafened+"}";String raw=send(joined.target,source,joined.cookie,"PUT",BASE+"/voice/"+joined.scope.session()+"/state",body,200);if(raw==null)return null;
            View view=view(new JSONObject(raw));if(!matches(joined.target,view)||!joined.scope.session().equals(view.id())||!joined.participant.equals(view.participant())||view.deafened()!=deafened||view.muted()!=(muted||deafened||view.adminMuted()))return null;
            VoiceNativeAuthorization.Lease lease=VoiceNativeAuthorization.check(joined.scope,leaseSource(joined,source),monotonic);if(lease==null||!current(joined,source))return null;return new Observation(view,lease);
        }catch(Exception e){return null;}
    }
    static VoiceNativeAuthorization.Source leaseSource(Join joined,Source source){return new VoiceNativeAuthorization.Source(){public boolean current(VoiceMediaAdmission.Scope scope){return joined.scope.equals(scope)&&VoiceSdkCallControl.current(joined,source);}public String cookieHeader(VoiceMediaAdmission.Scope scope){return current(scope)?joined.cookie:null;}};}
    static void leave(Join joined,Source source){if(!current(joined,source))return;try{send(joined.target,source,joined.cookie,"POST",BASE+"/voice/"+joined.scope.session()+"/leave",clientBody(joined.target),204);}catch(Exception ignored){}}
    private static String clientBody(Target target){return "{\"clientId\":\""+target.client()+"\"}";}
    private static View view(JSONObject value)throws Exception {Object account=value.opt("accountId");if(!(account instanceof Integer||account instanceof Long))throw new IllegalArgumentException("invalid account");return new View(text(value,"id"),text(value,"channelId"),((Number)account).longValue(),text(value,"participantId"),flag(value,"muted"),flag(value,"deafened"),flag(value,"adminMuted"),flag(value,"connected"));}
    private static String text(JSONObject value,String name){Object result=value.opt(name);if(!(result instanceof String))throw new IllegalArgumentException("invalid string");return (String)result;}
    private static boolean flag(JSONObject value,String name){Object result=value.opt(name);if(!(result instanceof Boolean))throw new IllegalArgumentException("invalid flag");return (Boolean)result;}
    private static String send(Target target,Source source,String cookie,String method,String path,String body,int status)throws Exception {
        if(!source.current(target)||!cookie.equals(NativeProtocol.sessionCookie(source.cookieHeader(target))))return null;
        boolean join=(BASE+"/channels/"+target.room()+"/voice/join").equals(path)&&"POST".equals(method)&&status==200;
        boolean session=path.matches(BASE+"/voice/[a-f0-9]{32}/state")&&"PUT".equals(method)&&status==200||path.matches(BASE+"/voice/[a-f0-9]{32}/leave")&&"POST".equals(method)&&status==204;
        if(!join&&!session)return null;
        URL url=new URL(target.origin()+path);if(!ServerAddress.sameOrigin(target.origin(),url.toString()))return null;
        HttpsURLConnection conn=(HttpsURLConnection)url.openConnection(Proxy.NO_PROXY);long deadline=System.nanoTime()+7_000_000_000L;
        try{conn.setInstanceFollowRedirects(false);conn.setConnectTimeout(5000);conn.setReadTimeout(5000);conn.setUseCaches(false);conn.setRequestMethod(method);conn.setDoOutput(true);conn.setRequestProperty("Cookie",cookie);conn.setRequestProperty("Origin",target.origin());conn.setRequestProperty("X-Phara-Account",Long.toString(target.account()));conn.setRequestProperty("Content-Type","application/json");conn.setRequestProperty("Cache-Control","no-store");conn.setRequestProperty("Accept-Encoding","identity");byte[] bytes=body.getBytes(StandardCharsets.UTF_8);conn.setFixedLengthStreamingMode(bytes.length);try(OutputStream out=conn.getOutputStream()){out.write(bytes);}if(conn.getResponseCode()!=status)return null;ByteArrayOutputStream data=new ByteArrayOutputStream();if(status!=204)try(InputStream in=conn.getInputStream()){byte[] buffer=new byte[1024];int n;while((n=in.read(buffer))!=-1){if(data.size()+n>8192||System.nanoTime()>=deadline)return null;data.write(buffer,0,n);}}if(System.nanoTime()>=deadline||!source.current(target)||!cookie.equals(NativeProtocol.sessionCookie(source.cookieHeader(target))))return null;return data.toString("UTF-8");}finally{conn.disconnect();}
    }
}
