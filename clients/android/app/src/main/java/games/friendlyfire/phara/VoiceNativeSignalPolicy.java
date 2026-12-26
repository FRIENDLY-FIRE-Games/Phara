package games.friendlyfire.phara;

import java.net.URI;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.util.HashSet;
import java.util.Arrays;
import java.util.Collections;
import java.util.Set;

/** Policy for a future LiveKitOverrides OkHttp transport. No network or SDK dependency in the ordinary APK. */
final class VoiceNativeSignalPolicy {
    private static final String BASE="/api/messenger/v1/voice/signal";
    private static final Set<String> PATHS=Collections.unmodifiableSet(new HashSet<>(Arrays.asList(BASE+"/rtc",BASE+"/rtc/v1",BASE+"/rtc/validate",BASE+"/rtc/v1/validate")));
    // Exact current gateway allowlist. New SDK params need explicit gateway review, never silently widen.
    private static final Set<String> QUERY=Collections.unmodifiableSet(new HashSet<>(Arrays.asList("protocol","auto_subscribe","adaptive_stream","sdk","version","reconnect","sid","os","os_version","device_model","browser","browser_version","network","reconnect_reason","client_protocol","disable_ice_lite","subscriber_allow_pause","last_pong_timestamp","join_request")));
    static final class Plan {
        final String url,cookie,origin,account;
        private Plan(String url,String cookie,String origin,long account){this.url=url;this.cookie=cookie;this.origin=origin;this.account=Long.toString(account);}
        @Override public String toString(){return "VoiceNativeSignalPlan[redacted]";}
    }
    /** Convert the pinned Android SDK's Bearer to the existing protected gateway query; caller strips Authorization and never logs Plan. */
    static Plan plan(VoiceMediaAdmission.Scope scope,String requestURL,String method,String authorization,String expectedToken,String selectedCookie,boolean current){
        if(!current||scope==null||!"GET".equals(method)||expectedToken==null||expectedToken.length()>4096||!expectedToken.matches("[A-Za-z0-9_-]+[.][A-Za-z0-9_-]+[.][A-Za-z0-9_-]+")||!("Bearer "+expectedToken).equals(authorization)||requestURL==null||requestURL.length()>16_384)return null;
        String cookie=NativeProtocol.sessionCookie(selectedCookie);if(cookie==null)return null;
        try{
            URI uri=URI.create(requestURL);String scheme=uri.getScheme();if(!"wss".equals(scheme)&&!"https".equals(scheme)||uri.getRawUserInfo()!=null||uri.getRawFragment()!=null||!PATHS.contains(uri.getRawPath())||!ServerAddress.sameOrigin(scope.origin(),"https://"+uri.getRawAuthority()))return null;
            if(uri.getRawPath().endsWith("/validate")&&!"https".equals(scheme))return null;
            String raw=uri.getRawQuery();if(raw==null)raw="";Set<String> seen=new HashSet<>();
            if(!raw.isEmpty())for(String pair:raw.split("&",-1)){
                int sep=pair.indexOf('=');if(sep<1)return null;String key=pair.substring(0,sep);if(!QUERY.contains(key)||!seen.add(key))return null;
                String value=URLDecoder.decode(pair.substring(sep+1),"UTF-8");int limit="join_request".equals(key)?12000:256;
                if(value.getBytes(StandardCharsets.UTF_8).length>limit||value.codePoints().anyMatch(Character::isISOControl)||"sdk".equals(key)&&!"android".equals(value))return null;
            }
            String query=(raw.isEmpty()?"":raw+"&")+"access_token="+expectedToken+"&phara_client_id="+scope.client();if(query.length()>16384)return null;
            return new Plan(scheme+"://"+uri.getRawAuthority()+uri.getRawPath()+"?"+query,cookie,scope.origin(),scope.account());
        }catch(Exception e){return null;}
    }
}
