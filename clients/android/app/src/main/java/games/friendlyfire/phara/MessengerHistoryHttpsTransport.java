package games.friendlyfire.phara;
import java.io.*;
import java.net.*;
import javax.net.ssl.HttpsURLConnection;
import java.util.*;

final class MessengerHistoryHttpsTransport implements MessengerHistoryBroker.Transport {
    static boolean allowed(String channel,String route){
        if(!MessengerHistoryCrypto.uuid(channel)||route==null)return false;
        if("/session".equals(route))return true;
        String prefix="/channels/"+channel+"/";if(!route.startsWith(prefix))return false;
        String rest=route.substring(prefix.length());
        if("messages?limit=50".equals(rest)||"cache-access".equals(rest))return true;
        if(rest.startsWith("cache-access?ids=")){
            String[] ids=rest.substring("cache-access?ids=".length()).split(",",-1);if(ids.length>50)return false;
            Set<String> seen=new HashSet<>();for(String id:ids)if(!MessengerHistoryCrypto.uuid(id)||!seen.add(id))return false;return true;
        }
        if(rest.matches("messages\\?before=[1-9][0-9]{0,15}&limit=50")){try{return TaskPageRepresentation.positive(Long.parseLong(rest.substring("messages?before=".length(),rest.length()-"&limit=50".length())));}catch(Exception e){return false;}}
        if(!rest.matches("events\\?after=(0|[1-9][0-9]{0,15})&limit=100"))return false;
        try{return Long.parseLong(rest.substring("events?after=".length(),rest.length()-"&limit=100".length()))<=TaskPageRepresentation.MAX_SAFE;}catch(Exception e){return false;}
    }
    private static String single(HttpsURLConnection c,String name){String found=null;for(Map.Entry<String,List<String>> h:c.getHeaderFields().entrySet())if(h.getKey()!=null&&name.equalsIgnoreCase(h.getKey())){if(found!=null||h.getValue().size()!=1)return null;found=h.getValue().get(0);}return found;}
    @Override public MessengerHistoryBroker.Reply get(MessengerHistoryBroker.Binding b,String cookie,String route)throws Exception{return getConditional(b,cookie,route,null);}
    @Override public MessengerHistoryBroker.Reply getConditional(MessengerHistoryBroker.Binding b,String cookie,String route,String etag)throws Exception{
        if(CookieHandler.getDefault()!=null||cookie==null||!cookie.equals(NativeProtocol.sessionCookie(cookie))||!allowed(b.channel,route))throw new IOException("history-transport");
        String older="/channels/"+b.channel+"/messages?before="+b.before+"&limit=50";if(b.before>0&&(route.contains("/events?")||route.endsWith("/messages?limit=50"))||route.contains("/messages?before=")&&(b.before==0||!older.equals(route))||etag!=null&&(!older.equals(route)||b.before==0||!MessengerHistoryBroker.historyTag(etag)))throw new IOException("history-validator");
        HttpsURLConnection c=(HttpsURLConnection)new URL(b.origin+"/api/messenger/v1"+route).openConnection();
        try{
            c.setInstanceFollowRedirects(false);c.setUseCaches(false);c.setConnectTimeout(5000);c.setReadTimeout(5000);c.setRequestMethod("GET");
            c.setRequestProperty("Cookie",cookie);c.setRequestProperty("X-Phara-Account",Long.toString(b.account));c.setRequestProperty("Accept","application/json");c.setRequestProperty("Cache-Control","no-store");c.setRequestProperty("Accept-Encoding","identity");if(b.before>0&&older.equals(route))c.setRequestProperty("X-Phara-History-Body-Cache","1");if(etag!=null)c.setRequestProperty("If-None-Match",etag);
            int status=c.getResponseCode();if(CookieHandler.getDefault()!=null)throw new IOException("history-transport");byte[] bytes=null;
            if(status==200){String ct=single(c,"Content-Type");if(ct==null||!ct.toLowerCase(Locale.ROOT).startsWith("application/json"))throw new IOException("history-content");
                try(InputStream in=c.getInputStream();ByteArrayOutputStream o=new ByteArrayOutputStream()){byte[] chunk=new byte[8192];int n;while((n=in.read(chunk))!=-1){if(o.size()+n>MessengerHistoryCrypto.MAX)throw new IOException("history-response");o.write(chunk,0,n);}bytes=o.toByteArray();}
            }
            return new MessengerHistoryBroker.Reply(status,single(c,"Cache-Control"),bytes,single(c,"ETag"),single(c,"X-Phara-History-Cursor"));
        }finally{c.disconnect();}
    }
}
