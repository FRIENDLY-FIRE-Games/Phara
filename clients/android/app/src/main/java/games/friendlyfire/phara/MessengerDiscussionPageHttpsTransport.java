package games.friendlyfire.phara;
import java.io.*;
import java.net.*;
import javax.net.ssl.HttpsURLConnection;
import java.util.*;
final class MessengerDiscussionPageHttpsTransport implements MessengerDiscussionPageBroker.Transport{
    private static String single(HttpsURLConnection c,String name){String found=null;for(Map.Entry<String,List<String>> h:c.getHeaderFields().entrySet())if(h.getKey()!=null&&name.equalsIgnoreCase(h.getKey())){if(found!=null||h.getValue().size()!=1)return null;found=h.getValue().get(0);}return found;}
    @Override public MessengerDiscussionPageBroker.Reply get(MessengerDiscussionPageBroker.Binding b,String cookie,boolean session,long account,String tag)throws Exception{
        if(CookieHandler.getDefault()!=null||cookie==null||!cookie.equals(NativeProtocol.sessionCookie(cookie))||session&&(account!=0||tag!=null)||!session&&!TaskPageRepresentation.positive(account)||tag!=null&&!MessengerDiscussionPageCrypto.tag(tag))throw new IOException("discussion-page-transport");
        HttpsURLConnection c=(HttpsURLConnection)new URL(b.origin+"/api/messenger/v1"+(session?"/session":"/discussions?unread="+(b.unreadOnly?"1":"0")+"&offset=0")).openConnection();
        try{c.setInstanceFollowRedirects(false);c.setUseCaches(false);c.setConnectTimeout(5000);c.setReadTimeout(5000);c.setRequestMethod("GET");c.setRequestProperty("Cookie",cookie);if(account>0)c.setRequestProperty("X-Phara-Account",Long.toString(account));if(!session)c.setRequestProperty("X-Phara-Discussion-Page-Cache","1");if(tag!=null)c.setRequestProperty("If-None-Match",tag);c.setRequestProperty("Accept","application/json");c.setRequestProperty("Cache-Control","no-store");c.setRequestProperty("Accept-Encoding","identity");
            int status=c.getResponseCode();if(CookieHandler.getDefault()!=null)throw new IOException();byte[] body=null;
            if(status==200){String ct=single(c,"Content-Type");if(ct==null||!ct.split(";",2)[0].trim().equalsIgnoreCase("application/json"))throw new IOException();int max=session?128*1024:MessengerDiscussionPageCrypto.MAX;try(InputStream in=c.getInputStream();ByteArrayOutputStream o=new ByteArrayOutputStream()){byte[] chunk=new byte[8192];int n;while((n=in.read(chunk))!=-1){if(o.size()+n>max)throw new IOException();o.write(chunk,0,n);}body=o.toByteArray();}}
            if(status==304)try(InputStream in=c.getInputStream()){if(in!=null&&in.read()!=-1)throw new IOException("unexpected 304 body");}
            return new MessengerDiscussionPageBroker.Reply(status,single(c,"ETag"),single(c,"Cache-Control"),body);
        }finally{c.disconnect();}
    }
}
