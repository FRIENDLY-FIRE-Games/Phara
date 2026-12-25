package games.friendlyfire.phara;

import org.json.JSONObject;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import javax.net.ssl.HttpsURLConnection;

final class ServerProbe {
    static final class LegacyNotFound extends Exception {}
    static String check(String origin) throws Exception {
        if(!origin.equals(ServerAddress.canonical(origin))) throw new SecurityException("invalid origin");
        HttpsURLConnection conn=(HttpsURLConnection)new URL(origin+"/api/client-info").openConnection();
        conn.setInstanceFollowRedirects(false);
        conn.setConnectTimeout(8000);conn.setReadTimeout(8000);
        conn.setRequestProperty("Accept","application/json");conn.setRequestProperty("Cache-Control","no-store");
        conn.setRequestProperty("Accept-Encoding","identity");
        try {
            int status=conn.getResponseCode();if(status==404)throw new LegacyNotFound();
            if(status>=500||status==429)throw new java.io.IOException("server unavailable");
            if(status!=HttpURLConnection.HTTP_OK) throw new SecurityException("incompatible server");
            String type=conn.getContentType();
            if(type==null || !type.toLowerCase(java.util.Locale.ROOT).startsWith("application/json")) throw new SecurityException("incompatible server");
            ByteArrayOutputStream output=new ByteArrayOutputStream();
            try(InputStream input=conn.getInputStream()) {
                byte[] buffer=new byte[4096];int n;
                while((n=input.read(buffer))!=-1) {
                    if(output.size()+n>16384) throw new SecurityException("metadata too large");
                    output.write(buffer,0,n);
                }
            }
            JSONObject data=new JSONObject(output.toString("UTF-8"));
            Object protocol=data.opt("protocolVersion");
            if(!"phara".equals(data.opt("product")) || !(protocol instanceof Number) || ((Number)protocol).doubleValue()!=1) throw new SecurityException("incompatible server");
            org.json.JSONArray capabilities=data.optJSONArray("capabilities");java.util.HashSet<String> features=new java.util.HashSet<>();
            if(capabilities!=null)for(int i=0;i<capabilities.length();i++)features.add(capabilities.optString(i));
            if(!features.containsAll(java.util.Arrays.asList("native-tabs-v1","native-prepare-leave-v1","native-session-v1")))throw new SecurityException("missing native protocol");
            return label(data.optString("serverName"),ServerAddress.hostLabel(origin));
        } finally {conn.disconnect();}
    }
    static String label(String label,String fallback) {
        if(label==null)return fallback;
        String sanitized=label.replaceAll("[\\p{Cntrl}\\p{Cf}]", "").trim();
        return sanitized.isEmpty()||sanitized.length()>100 ? fallback : sanitized;
    }
}
