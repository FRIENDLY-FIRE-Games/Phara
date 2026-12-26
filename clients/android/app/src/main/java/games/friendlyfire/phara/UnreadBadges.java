package games.friendlyfire.phara;

import org.json.JSONObject;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;

/** Numeric read-only shell summary; no credentials or private content are persisted. */
final class UnreadBadges {
    static final int WORKSPACE=1,MESSENGER=2;
    static long integer(Object value){if(!(value instanceof Integer)&&!(value instanceof Long))return 0;long n=((Number)value).longValue();return n>0&&n<=9007199254740991L?n:0;}
    static String path(int service){return service==WORKSPACE?"/api/content-notifications?summary=1":service==MESSENGER?"/api/messenger/v1/unread/summary":null;}
    static String caption(long count){return count<=0?"":count>99?"99+":Long.toString(count);}
    static long count(JSONObject data,int service,long account){
        if(service==MESSENGER&&(integer(data.opt("accountId"))!=account||!"messenger".equals(data.opt("serviceId"))||(!ServerAddress.validId(data.optString("serverScope"))||"00000000-0000-0000-0000-000000000000".equals(data.optString("serverScope")))))return 0;
        return integer(data.opt("unread"));
    }
    static long fetch(String origin,String cookie,long account,int service){
        HttpURLConnection conn=null;
        try{
            String route=path(service);if(route==null||account<=0||cookie==null||!origin.startsWith("https://"))return 0;
            URL url=new URL(origin+route);if(!ServerAddress.sameOrigin(origin,url.toString()))return 0;
            long deadline=System.nanoTime()+10_000_000_000L;
            conn=(HttpURLConnection)url.openConnection();conn.setInstanceFollowRedirects(false);conn.setUseCaches(false);conn.setConnectTimeout(5000);conn.setReadTimeout(5000);
            conn.setRequestProperty("Cookie",cookie);conn.setRequestProperty("X-Phara-Account",Long.toString(account));conn.setRequestProperty("Cache-Control","no-store");conn.setRequestProperty("Accept-Encoding","identity");
            if(conn.getResponseCode()!=200)return 0;
            try(InputStream input=conn.getInputStream();ByteArrayOutputStream bytes=new ByteArrayOutputStream()){
                byte[] buffer=new byte[4096];int n;while((n=input.read(buffer))!=-1){if(bytes.size()+n>16384||System.nanoTime()>deadline)return 0;bytes.write(buffer,0,n);}
                return count(new JSONObject(new String(bytes.toByteArray(),StandardCharsets.UTF_8)),service,account);
            }
        }catch(Exception ignored){return 0;}finally{if(conn!=null)conn.disconnect();}
    }
}
