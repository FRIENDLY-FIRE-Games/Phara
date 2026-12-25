package games.friendlyfire.phara;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import javax.net.ssl.HttpsURLConnection;
import org.json.JSONObject;

/** Fresh exact same-origin verification for a trusted native publisher. Invoke on background executor only. */
final class VoiceNativeAuthorization {
    interface Source {
        boolean current(VoiceMediaAdmission.Scope scope);
        /** Cookie header of the exact selected profile, never returned to guest code. */
        String cookieHeader(VoiceMediaAdmission.Scope scope);
    }
    record Lease(VoiceMediaAdmission.Scope scope,long expires) {
        boolean valid(VoiceMediaAdmission.Scope expected,long now,Source source){return scope.equals(expected)&&expires>now&&source.current(scope);}
    }
    static Lease check(VoiceMediaAdmission.Scope scope,Source source,java.util.function.LongSupplier monotonicTime){
        HttpsURLConnection connection=null;long deadline=monotonicTime.getAsLong()+5000L;
        try {
            if(!source.current(scope))return null;
            String cookie=NativeProtocol.sessionCookie(source.cookieHeader(scope));if(cookie==null)return null;
            URL endpoint=new URL(scope.origin()+"/api/messenger/v1/voice/"+scope.session()+"/validate");
            if(!ServerAddress.sameOrigin(scope.origin(),endpoint.toString()))return null;
            connection=(HttpsURLConnection)endpoint.openConnection();connection.setInstanceFollowRedirects(false);connection.setConnectTimeout(5000);connection.setReadTimeout(5000);connection.setUseCaches(false);connection.setRequestMethod("POST");connection.setDoOutput(true);
            connection.setRequestProperty("Cookie",cookie);connection.setRequestProperty("Origin",scope.origin());connection.setRequestProperty("X-Phara-Account",Long.toString(scope.account()));connection.setRequestProperty("Content-Type","application/json");connection.setRequestProperty("Cache-Control","no-store");connection.setRequestProperty("Accept-Encoding","identity");
            byte[] body=("{\"clientId\":\""+scope.client()+"\"}").getBytes(StandardCharsets.UTF_8);connection.setFixedLengthStreamingMode(body.length);try(OutputStream output=connection.getOutputStream()){output.write(body);}
            if(connection.getResponseCode()!=200)return null;
            ByteArrayOutputStream result=new ByteArrayOutputStream();try(InputStream input=connection.getInputStream()){byte[] buffer=new byte[1024];int length;while((length=input.read(buffer))!=-1){if(result.size()+length>4096||monotonicTime.getAsLong()>=deadline)return null;result.write(buffer,0,length);}}
            JSONObject value=new JSONObject(result.toString("UTF-8"));if(!scope.session().equals(value.optString("id"))||!scope.room().equals(value.optString("channelId"))||!(value.opt("accountId") instanceof Integer||value.opt("accountId") instanceof Long)||value.getLong("accountId")!=scope.account()||!Boolean.TRUE.equals(value.opt("connected")))return null;
            if(monotonicTime.getAsLong()>=deadline||!source.current(scope)||!cookie.equals(NativeProtocol.sessionCookie(source.cookieHeader(scope))))return null;
            return new Lease(scope,monotonicTime.getAsLong()+5000L);
        }catch(Exception e){return null;}finally{if(connection!=null)connection.disconnect();}
    }
}
