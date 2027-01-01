package games.friendlyfire.phara;

import android.app.Activity;
import android.os.Bundle;
import android.webkit.JavascriptInterface;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicInteger;

/** Fixture only. No path, token, or proof-bearing route to the native host. */
public final class ColdPackagedFixtureActivity extends Activity {
    public static final class Guest {\n        private final AtomicInteger calls; Guest(AtomicInteger calls){this.calls=calls;}\n        @JavascriptInterface public String restore(){calls.incrementAndGet();return "DENIED";}\n        @JavascriptInterface public String restoreWithArgs(String ignored){calls.incrementAndGet();return "DENIED";}\n    }\n    final CountDownLatch loaded = new CountDownLatch(1);
    final AtomicInteger guestCalls = new AtomicInteger();
    WebView view;
    @Override public void onCreate(Bundle b) {
        super.onCreate(b);
        view = new WebView(this);
        view.getSettings().setJavaScriptEnabled(true);
        view.getSettings().setAllowFileAccess(false);
        view.getSettings().setAllowContentAccess(false);
        view.getSettings().setAllowFileAccessFromFileURLs(false);
        view.getSettings().setAllowUniversalAccessFromFileURLs(false);
        view.getSettings().setBlockNetworkLoads(true);
        view.addJavascriptInterface(new Guest(guestCalls), "ColdFixture");\n
        view.setWebViewClient(new WebViewClient() {
            @Override public void onPageFinished(WebView web, String url) {
                if ("file:///android_asset/cold-fixture.html".equals(url)) loaded.countDown();
            }
            @Override public boolean shouldOverrideUrlLoading(WebView web, android.webkit.WebResourceRequest request) { return true; }
        });
        setContentView(view);
        view.loadUrl("file:///android_asset/cold-fixture.html");
    }
    @Override protected void onDestroy() { if (view != null) { view.removeJavascriptInterface("ColdFixture"); view.destroy(); } super.onDestroy(); }
}
