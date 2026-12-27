package games.friendlyfire.phara;

import org.junit.Test;
import static org.junit.Assert.*;

public class NativeUIAssetsTest {
    @Test public void onlyExactSelectedServerPagesCanNavigate(){
        String origin="https://phara.example:8443";
        assertTrue(NativeUIAssets.canNavigate(origin,origin+"/?native=1"));
        assertTrue(NativeUIAssets.canNavigate(origin,origin+"/messenger/?channel=fixture"));
        for(String url:new String[]{"https://phara.example/",origin+"/api/auth/session",origin+"/remote.html",origin+"/%2e/", "https://different.example/", "http://phara.example:8443/"})assertFalse(url,NativeUIAssets.canNavigate(origin,url));
    }
    @Test public void onlyUnambiguousApiPathsCanPassThrough(){
        assertTrue(NativeUIAssets.apiPath("/api/auth/session"));
        assertTrue(NativeUIAssets.apiPath("/api/messenger/v1/ws"));
        for(String path:new String[]{null,"/app.js","/workspace-shell-worker.js","/api//auth","/api/%2e%2e/app.js","/api/a%2Fb","/api/a%5cb","/api/a%252F"})assertFalse(NativeUIAssets.apiPath(path));
    }
}
