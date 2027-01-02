package games.friendlyfire.phara;

import java.io.*;
import java.net.CookieHandler;
import java.net.URL;
import javax.net.ssl.HttpsURLConnection;

/** Fixed host transport review, not registered. Never uses shared/default cookie jar. */
final class LibraryPageHttpsTransport implements LibraryPageLiveBroker.Transport {
    private static String single(HttpsURLConnection c,String name){String found=null;for(java.util.Map.Entry<String,java.util.List<String>> e:c.getHeaderFields().entrySet())if(e.getKey()!=null&&name.equalsIgnoreCase(e.getKey())){if(found!=null||e.getValue().size()!=1)return null;found=e.getValue().get(0);}return found;}
    @Override public LibraryPageLiveBroker.Reply get(LibraryPageLiveBroker.Binding binding,String cookie,boolean session,boolean optIn,String etag) throws Exception {
        if(CookieHandler.getDefault()!=null||!cookie.equals(NativeProtocol.sessionCookie(cookie))||session&&(optIn||etag!=null)||etag!=null&&(!optIn||!LibraryPageRepresentation.tag(etag)))throw new IOException("cache-transport");
        String route=session?"/api/auth/session":binding.selection.route();
        HttpsURLConnection c=(HttpsURLConnection)new URL(binding.origin+route).openConnection();try{c.setInstanceFollowRedirects(false);c.setUseCaches(false);c.setConnectTimeout(10000);c.setReadTimeout(10000);c.setRequestMethod("GET");c.setRequestProperty("Cookie",cookie);c.setRequestProperty("X-Phara-Account",Long.toString(binding.account));c.setRequestProperty("Cache-Control","no-store");c.setRequestProperty("Accept-Encoding","identity");if(optIn)c.setRequestProperty(binding.selection.header,"1");if(etag!=null)c.setRequestProperty("If-None-Match",etag);int status=c.getResponseCode();if(CookieHandler.getDefault()!=null)throw new IOException("cache-transport");byte[] bytes=null;if(status==200){int max=session?128*1024:LibraryPageRepresentation.MAX_BODY+1;try(InputStream in=c.getInputStream();ByteArrayOutputStream out=new ByteArrayOutputStream()){byte[] chunk=new byte[8192];int n;while((n=in.read(chunk))!=-1){if(out.size()+n>max)throw new IOException("cache-response");out.write(chunk,0,n);}bytes=out.toByteArray();}}return new LibraryPageLiveBroker.Reply(status,single(c,"ETag"),single(c,"Cache-Control"),bytes);}finally{c.disconnect();}
    }
}
