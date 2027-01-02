package games.friendlyfire.phara;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.CookieHandler;
import java.net.URI;
import java.net.URL;
import java.nio.ByteBuffer;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.function.LongSupplier;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import javax.net.ssl.HttpsURLConnection;

/**
 * Fresh regular microphone-only native lease. No WebView permission or publisher
 * registration: the host must supply actual selected verified bundled frame
 * and its own per-profile cookie metadata on every capture.
 */
final class VoiceNativeAuthorization {
    private static final long TTL=5000,MAX_SAFE=9007199254740991L;
    interface Scope {
        String origin();String tab();long generation();long account();String room();String session();String client();
    }
    private static final class Identity {
        final String origin,tab,room,session,client;final long generation,account;
        Identity(Scope s){
            origin=s.origin();tab=s.tab();generation=s.generation();account=s.account();room=s.room();session=s.session();client=s.client();
            if(!ServerAddress.canonical(origin).equals(origin)||!ServerAddress.validId(tab)||generation<0||account<1||account>MAX_SAFE||
                !ServerAddress.validId(room)||!hex(session)||!hex(client))throw new SecurityException("voice-scope");
        }
        boolean same(Identity b){return b!=null&&origin.equals(b.origin)&&tab.equals(b.tab)&&generation==b.generation&&account==b.account&&room.equals(b.room)&&session.equals(b.session)&&client.equals(b.client);}
        private static boolean hex(String value){return value!=null&&value.matches("[a-f0-9]{32}");}
    }
    static final class Binding {
        private final Identity scope;private final String profile,frame,cookie;private final Object manager;
        /** All booleans and cookie info are native-observed, not WebMessage fields. */
        Binding(Scope scope,String profile,Object manager,String frame,boolean verifiedBundle,boolean mainFrame,boolean foreground,boolean selected,boolean validated,String cookieHeader,List<String> cookieInfo){
            this.scope=new Identity(scope);this.profile=profile;this.manager=manager;this.frame=frame;
            if(!verifiedBundle||!mainFrame||!foreground||!selected||!validated||manager==null||
                !NativeProtocol.profileSupported(true,this.scope.origin,profile)||"legacy".equals(profile)||
                !exactFrame(this.scope,frame))throw new SecurityException("voice-frame");
            cookie=TaskPageCookieProof.current(this.scope.origin,cookieHeader,cookieInfo);
            if(cookie==null)throw new SecurityException("voice-cookie");
        }
        private boolean same(Binding b){return b!=null&&scope.same(b.scope)&&profile.equals(b.profile)&&manager==b.manager&&frame.equals(b.frame)&&cookie.equals(b.cookie);}
        @Override public String toString(){return "VoiceBinding[redacted]";}
    }
    private static boolean exactFrame(Identity expected,String url){
        if(!NativeProtocol.messengerFrame(expected.origin,url,true))return false;
        try{
            URI uri=URI.create(url);
            if(!"/messenger/".equals(uri.getRawPath())||uri.getRawFragment()!=null||uri.getRawQuery()==null)return false;
            Set<String> seen=new HashSet<>();
            for(String part:uri.getRawQuery().split("&",-1)){
                String[] pair=part.split("=",2);
                if(pair.length!=2||!seen.add(pair[0]))return false;
                if("nativeInstance".equals(pair[0])){if(!expected.tab.equals(pair[1]))return false;}
                else if("channel".equals(pair[0])||"message".equals(pair[0])){if(!ServerAddress.validId(pair[1]))return false;}
                else return false;
            }
            return seen.contains("nativeInstance");
        }catch(Exception invalid){return false;}
    }
    interface Source {
        /** Obtain the actual current selected WebView/profile and cookie attributes on UI thread. */
        Binding capture(Scope scope) throws Exception;
    }
    static final class Request {
        final String endpoint,cookie,origin,account;final byte[] body;
        private Request(Identity identity,Binding binding){
            origin=identity.origin;account=Long.toString(identity.account);cookie=binding.cookie;
            endpoint=origin+"/api/messenger/v1/voice/"+identity.session+"/validate";
            body=("{\"clientId\":\""+identity.client+"\",\"source\":\"microphone\"}").getBytes(StandardCharsets.US_ASCII);
        }
        @Override public String toString(){return "VoiceRequest[redacted]";}
    }
    static final class Reply {
        final int status;final String contentType,cacheControl;final byte[] body;
        Reply(int status,String contentType,String cacheControl,byte[] body){this.status=status;this.contentType=contentType;this.cacheControl=cacheControl;this.body=body;}
    }
    interface Transport {Reply post(Request request,long deadline,LongSupplier time) throws Exception;}
    static final class Lease {
        private final Identity identity;private final String profile,frame;private final Object manager;private final byte[] cookieDigest;
        private final Source owner;private final LongSupplier time;private final long issued,expires;
        private boolean claimed,revoked;
        private Lease(Identity identity,Binding binding,Source owner,LongSupplier time,long issued) throws Exception {
            this.identity=identity;this.profile=binding.profile;this.frame=binding.frame;this.manager=binding.manager;
            cookieDigest=digest(binding.cookie);this.owner=owner;this.time=time;this.issued=issued;expires=issued+TTL;
        }
        /** One live lease does not authorize repeated capture or another profile/frame. */
        boolean claim(Scope expected,Source source){
            if(!valid(expected,source))return false;
            synchronized(this){long now=time.getAsLong();if(revoked||claimed)return false;if(now<issued||now>=expires){revoke();return false;}claimed=true;return true;}
        }
        boolean valid(Scope expected,Source source){
            if(source!=owner)return false;
            try{
                if(!identity.same(new Identity(expected)))return false;
                synchronized(this){long now=time.getAsLong();if(revoked)return false;if(now<issued||now>=expires){revoke();return false;}}
                // Never hold the lease monitor across a UI-thread capture. A
                // lifecycle revoke must be able to win while this call waits.
                Binding current=source.capture(expected);
                byte[] currentDigest=current==null?null:digest(current.cookie);
                try{
                    synchronized(this){
                        long now=time.getAsLong();if(revoked)return false;
                        if(current==null||!identity.same(current.scope)||!profile.equals(current.profile)||manager!=current.manager||
                            !frame.equals(current.frame)||!MessageDigest.isEqual(cookieDigest,currentDigest)||
                            now<issued||now>=expires||CookieHandler.getDefault()!=null){revoke();return false;}
                        return true;
                    }
                }finally{if(currentDigest!=null)java.util.Arrays.fill(currentDigest,(byte)0);}
            }catch(Exception denied){revoke();return false;}
        }
        /** Host must call on any lifecycle transition, not wait for the next poll. */
        synchronized void revoke(){revoked=true;java.util.Arrays.fill(cookieDigest,(byte)0);}
        @Override public String toString(){return "VoiceLease[redacted]";}
    }
    private static byte[] digest(String cookie) throws Exception {return MessageDigest.getInstance("SHA-256").digest(cookie.getBytes(StandardCharsets.US_ASCII));}
    // Exact current Go VoiceSessionView + regular policy/source JSON encoder
    // order. All field values are bounded ASCII IDs/numbers/booleans. A new
    // representation needs review, not a permissive old-policy fallback.
    private static final Pattern REGULAR=Pattern.compile("\\A\\{\"id\":\"([a-f0-9]{32})\",\"channelId\":\"([a-f0-9-]{36})\",\"accountId\":([1-9][0-9]{0,15}),\"participantId\":\"p-[a-f0-9]{32}\",\"muted\":(?:true|false),\"deafened\":(?:true|false),\"adminMuted\":false,\"connected\":true,\"mediaPolicy\":\"direct-audio-only\",\"source\":\"microphone\"\\}\\n\\z");
    private static boolean authorized(Identity identity,Reply reply) throws Exception {
        if(reply==null||reply.status!=200||!"application/json".equals(reply.contentType)||!"no-store".equals(reply.cacheControl)||reply.body==null||reply.body.length==0||reply.body.length>4096)return false;
        String text=StandardCharsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(reply.body)).toString();
        Matcher m=REGULAR.matcher(text);
        return m.matches()&&identity.session.equals(m.group(1))&&identity.room.equals(m.group(2))&&Long.toString(identity.account).equals(m.group(3));
    }
    static Lease check(Scope scope,Source source,LongSupplier time){return check(scope,source,time,VoiceNativeAuthorization::post);}
    static Lease check(Scope scope,Source source,LongSupplier time,Transport transport){
        try {
            long start=time.getAsLong();if(start<0||start>Long.MAX_VALUE-2*TTL||CookieHandler.getDefault()!=null)return null;
            long deadline=start+TTL;Identity identity=new Identity(scope);Binding before=source.capture(scope);
            long now=time.getAsLong();if(before==null||!identity.same(before.scope)||now<start||now>=deadline||CookieHandler.getDefault()!=null)return null;
            Reply reply=transport.post(new Request(identity,before),deadline,time);
            if(!authorized(identity,reply)||CookieHandler.getDefault()!=null)return null;
            Binding after=source.capture(scope);now=time.getAsLong();
            if(!before.same(after)||now<start||now>=deadline||CookieHandler.getDefault()!=null)return null;
            return new Lease(identity,before,source,time,now);
        }catch(Exception denied){return null;}
    }
    private static String single(HttpsURLConnection connection,String name){
        String found=null;for(Map.Entry<String,List<String>> h:connection.getHeaderFields().entrySet())if(h.getKey()!=null&&name.equalsIgnoreCase(h.getKey())){
            if(found!=null||h.getValue().size()!=1)return null;found=h.getValue().get(0);
        }return found;
    }
    private static int remaining(long deadline,LongSupplier time) throws Exception {
        long left=deadline-time.getAsLong();if(left<=0||left>TTL)throw new SecurityException("voice-deadline");return (int)left;
    }
    private static Reply post(Request request,long deadline,LongSupplier time) throws Exception {
        if(CookieHandler.getDefault()!=null||!request.cookie.equals(NativeProtocol.sessionCookie(request.cookie))||!ServerAddress.sameOrigin(request.origin,request.endpoint))throw new SecurityException("voice-transport");
        HttpsURLConnection c=(HttpsURLConnection)new URL(request.endpoint).openConnection();
        try{
            c.setInstanceFollowRedirects(false);c.setConnectTimeout(remaining(deadline,time));c.setReadTimeout(remaining(deadline,time));
            c.setUseCaches(false);c.setRequestMethod("POST");c.setDoOutput(true);
            c.setRequestProperty("Cookie",request.cookie);c.setRequestProperty("Origin",request.origin);c.setRequestProperty("X-Phara-Account",request.account);
            c.setRequestProperty("Content-Type","application/json");c.setRequestProperty("Cache-Control","no-store");c.setRequestProperty("Accept-Encoding","identity");
            c.setFixedLengthStreamingMode(request.body.length);try(OutputStream out=c.getOutputStream()){out.write(request.body);}
            int status=c.getResponseCode();remaining(deadline,time);byte[] bytes=null;
            if(status==200)try(InputStream input=c.getInputStream();ByteArrayOutputStream out=new ByteArrayOutputStream()){
                byte[] buffer=new byte[1024];int length;while((length=input.read(buffer))!=-1){remaining(deadline,time);if(out.size()+length>4096)throw new SecurityException("voice-response");out.write(buffer,0,length);}
                bytes=out.toByteArray();
            }
            if(CookieHandler.getDefault()!=null)throw new SecurityException("voice-transport");
            return new Reply(status,single(c,"Content-Type"),single(c,"Cache-Control"),bytes);
        }finally{c.disconnect();}
    }
}