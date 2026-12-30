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
    static final long TEMPORARY=-1,DENIED=-2,TTL=35000;
    static long integer(Object value){if(!(value instanceof Integer)&&!(value instanceof Long))return 0;long n=((Number)value).longValue();return n>0&&n<=9007199254740991L?n:0;}
    static String path(int service){return service==WORKSPACE?"/api/content-notifications?summary=1":service==MESSENGER?"/api/messenger/v1/unread/summary":null;}
    static String caption(long count){return count<=0?"":count>99?"99+":Long.toString(count);}
    static long count(JSONObject data,int service,long account){
        if(service==MESSENGER&&(integer(data.opt("accountId"))!=account||!"messenger".equals(data.opt("serviceId"))||(!ServerAddress.validId(data.optString("serverScope"))||"00000000-0000-0000-0000-000000000000".equals(data.optString("serverScope")))))return DENIED;
        Object raw=data.opt("unread");if(!(raw instanceof Integer)&&!(raw instanceof Long))return DENIED;
        long n=((Number)raw).longValue();return n>=0&&n<=9007199254740991L?n:DENIED;
    }
    static long fetch(String origin,String cookie,long account,int service){
        HttpURLConnection conn=null;
        try{
            String route=path(service);if(route==null||account<=0||cookie==null||!origin.startsWith("https://"))return DENIED;
            URL url=new URL(origin+route);if(!ServerAddress.sameOrigin(origin,url.toString()))return DENIED;
            long deadline=System.nanoTime()+10_000_000_000L;
            conn=(HttpURLConnection)url.openConnection();conn.setInstanceFollowRedirects(false);conn.setUseCaches(false);conn.setConnectTimeout(5000);conn.setReadTimeout(5000);
            conn.setRequestProperty("Cookie",cookie);conn.setRequestProperty("X-Phara-Account",Long.toString(account));conn.setRequestProperty("Cache-Control","no-store");conn.setRequestProperty("Accept-Encoding","identity");
            int status=conn.getResponseCode();if(status==401||status==403)return DENIED;if(status!=200)return TEMPORARY;
            try(InputStream input=conn.getInputStream();ByteArrayOutputStream bytes=new ByteArrayOutputStream()){
                byte[] buffer=new byte[4096];int n;while((n=input.read(buffer))!=-1){if(bytes.size()+n>16384||System.nanoTime()>deadline)return TEMPORARY;bytes.write(buffer,0,n);}
                return count(new JSONObject(new String(bytes.toByteArray(),StandardCharsets.UTF_8)),service,account);
            }
        }catch(Exception ignored){return TEMPORARY;}finally{if(conn!=null)conn.disconnect();}
    }
    /** Independent service timestamps; never refresh stale data on a failed read. */
    static final class Cache {
        private int services;
        private final long[] values=new long[3],at={-1,-1,-1};
        void clear(){services=0;for(int service=1;service<=2;service++){values[service]=0;at[service]=-1;}}
        void services(int next){for(int service=1;service<=2;service++)if((next&service)==0){values[service]=0;at[service]=-1;}services=next;}
        long count(int service,long now){return (services&service)!=0&&at[service]>=0&&now-at[service]<=TTL?values[service]:0;}
        long nextExpiry(long now){long delay=Long.MAX_VALUE;for(int service=1;service<=2;service++)if(at[service]>=0&&values[service]>0)delay=Math.min(delay,Math.max(1,at[service]+TTL+1-now));return delay;}
        boolean expire(long now){boolean changed=false;for(int service=1;service<=2;service++)if(at[service]>=0&&now-at[service]>TTL){changed|=values[service]>0;at[service]=-1;values[service]=0;}return changed;}
        boolean apply(int service,long result,long now){if((services&service)==0||result<0)return false;long before=count(service,now);values[service]=result;at[service]=now;return before!=result;}
    }
}
