package games.friendlyfire.phara;

import android.content.res.AssetManager;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import org.json.JSONArray;
import org.json.JSONObject;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.URI;
import java.security.MessageDigest;
import java.util.Collections;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;

/** Serve only authenticated installer resources; leave API HTTP and cookies with Chromium. */
final class NativeUIAssets {
    private static final String DIRECTORY="native-ui/";
    private static final int MAX_ASSET=32*1024*1024;
    private static final class Asset {
        final byte[] bytes;final String mime;
        Asset(byte[] bytes,String mime){this.bytes=bytes;this.mime=mime;}
    }
    private final Map<String,Asset> assets;
    NativeUIAssets(AssetManager source) throws Exception {
        JSONObject manifest=new JSONObject(new String(read(source,DIRECTORY+"manifest.json",65536),java.nio.charset.StandardCharsets.UTF_8));
        JSONArray rows=manifest.getJSONArray("assets");
        if(manifest.getInt("schema")!=1||rows.length()!=23)throw new SecurityException("native-ui-manifest");
        Map<String,Asset> loaded=new HashMap<>();
        for(int i=0;i<rows.length();i++){
            JSONObject row=rows.getJSONObject(i);
            String route=row.getString("route"),file=row.getString("file"),mime=row.getString("mime");int size=row.getInt("size");
            if(!route.matches("/(?:[A-Za-z0-9._/-]+)?")||route.contains("..")||route.contains("//")||apiPath(route)||
                !file.matches("(?:messenger/)?[a-z][a-z0-9.-]+")||file.contains("..")||!mime.matches("text/(?:html|javascript|css)|image/svg\\+xml|application/json|font/woff2")||
                size<1||size>MAX_ASSET||loaded.containsKey(route))throw new SecurityException("native-ui-manifest");
            byte[] bytes=read(source,DIRECTORY+file,size);StringBuilder digest=new StringBuilder();
            for(byte value:MessageDigest.getInstance("SHA-256").digest(bytes))digest.append(String.format(Locale.ROOT,"%02x",value&255));
            if(bytes.length!=size||!digest.toString().equals(row.getString("sha256")))throw new SecurityException("native-ui-integrity");
            loaded.put(route,new Asset(bytes,mime));
        }
        if(!loaded.containsKey("/")||!loaded.containsKey("/messenger/")||!"text/html".equals(loaded.get("/").mime)||!"text/html".equals(loaded.get("/messenger/").mime))throw new SecurityException("native-ui-pages");
        assets=Collections.unmodifiableMap(loaded);
    }
    private static byte[] read(AssetManager source,String file,int max) throws Exception {
        try(InputStream input=source.open(file);ByteArrayOutputStream output=new ByteArrayOutputStream()){
            byte[] chunk=new byte[8192];int count;
            while((count=input.read(chunk))!=-1){if(output.size()+count>max)throw new SecurityException("native-ui-size");output.write(chunk,0,count);}
            return output.toByteArray();
        }
    }
    static boolean apiPath(String path){return path!=null&&path.startsWith("/api/")&&!path.contains("//")&&!path.toLowerCase(Locale.ROOT).matches(".*%(?:2e|2f|5c|25).*");}
    static boolean canNavigate(String origin,String url){
        if(!ServerAddress.sameOrigin(origin,url))return false;
        try{String path=URI.create(url).getRawPath();return "/".equals(path)||"/messenger/".equals(path);}catch(Exception ignored){return false;}
    }
    private static String csp(String origin){return "default-src 'none'; script-src "+origin+"/app.js "+origin+"/messenger/app.js "+origin+"/messenger/voice-shell.js; style-src "+origin+"/app.css "+origin+"/messenger/messenger.css "+origin+"/messenger/message-actions.css "+origin+"/messenger/voice-panel.css "+origin+"/messenger/voice-social.css; connect-src "+origin+" wss://"+URI.create(origin).getRawAuthority()+"; img-src 'self' data: blob:; font-src 'self'; media-src 'self' blob: data:; worker-src 'none'; object-src 'none'; frame-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'";}
    private static WebResourceResponse blocked(){return new WebResourceResponse("text/plain","UTF-8",403,"Blocked",Collections.singletonMap("Cache-Control","no-store"),new ByteArrayInputStream(new byte[0]));}
    WebResourceResponse intercept(String origin,WebResourceRequest request){
        String url=request.getUrl().toString();
        if(request.isForMainFrame()&&!canNavigate(origin,url))return blocked();
        if(!ServerAddress.sameOrigin(origin,url))return !request.isForMainFrame()&&(url.startsWith("blob:")||url.startsWith("data:"))?null:blocked();
        String path;
        try{path=URI.create(url).getRawPath();}catch(Exception error){return blocked();}
        Asset asset=assets.get(path);
        if(asset==null)return !request.isForMainFrame()&&apiPath(path)?null:blocked();
        boolean head="HEAD".equals(request.getMethod());if(!head&&!"GET".equals(request.getMethod()))return blocked();
        Map<String,String> headers=new HashMap<>();headers.put("Cache-Control","no-store");headers.put("X-Content-Type-Options","nosniff");headers.put("Referrer-Policy","no-referrer");
        if("text/html".equals(asset.mime))headers.put("Content-Security-Policy",csp(origin));
        return new WebResourceResponse(asset.mime,asset.mime.startsWith("text/")||"application/json".equals(asset.mime)?"UTF-8":null,200,"OK",headers,new ByteArrayInputStream(head?new byte[0]:asset.bytes));
    }
}
