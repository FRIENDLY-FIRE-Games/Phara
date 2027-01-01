package games.friendlyfire.phara;
import android.app.Activity;
import android.app.Instrumentation;
import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.os.Build;
import android.os.Bundle;
import android.webkit.CookieManager;
import android.webkit.WebView;
import androidx.webkit.CookieManagerCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;
import java.util.List;

// Test APK only, never included in the release. All data is synthetic and
// no URL is loaded. Uses the exact target release app/provider process.
public final class Mode0ProviderProbe extends Instrumentation {
    @Override public void onCreate(Bundle args) { super.onCreate(args); start(); }
    @Override public void onStart() {
        Bundle result=new Bundle();
        try {
            runOnMainSync(()->probe(result));
            result.putString("stream", "\n"+result.getString("evidence")+"\n");
            finish(Activity.RESULT_OK,result);
        } catch(Throwable failure) {
            result.putString("stream","\nMODE0_PROVIDER_PROBE_FAILED:"+failure.getClass().getSimpleName()+"\n");
            finish(Activity.RESULT_CANCELED,result);
        }
    }
    private static void require(boolean ok) { if(!ok) throw new IllegalStateException(); }
    private void probe(Bundle result) {
        Context target=getTargetContext();
        require(target.getPackageName().equals("games.friendlyfire.phara") && Build.VERSION.SDK_INT==36 &&
                !BuildConfig.BUNDLED_UI && (target.getApplicationInfo().flags&ApplicationInfo.FLAG_DEBUGGABLE)==0);
        WebView first=new WebView(target);
        WebView second=null;
        try {
            PackageInfo provider=WebView.getCurrentWebViewPackage();
            require(provider!=null && provider.packageName.equals("com.google.android.webview"));
            boolean multi=WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE);
            boolean cookieInfo=WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO);
            String url="https://mode0-probe.invalid/";
            CookieManager manager;
            if(multi) {
                second=new WebView(target);
                WebViewCompat.setProfile(first,"phara-fixture-a");
                WebViewCompat.setProfile(second,"phara-fixture-b");
                require(WebViewCompat.getProfile(first).getName().equals("phara-fixture-a"));
                require(WebViewCompat.getProfile(second).getName().equals("phara-fixture-b"));
                manager=WebViewCompat.getProfile(first).getCookieManager();
                CookieManager other=WebViewCompat.getProfile(second).getCookieManager();
                manager.setCookie(url,"fixture_a=1; Secure; HttpOnly; Path=/");
                other.setCookie(url,"fixture_b=1; Secure; HttpOnly; Path=/");
                require("fixture_a=1".equals(manager.getCookie(url))&&"fixture_b=1".equals(other.getCookie(url)));
            } else {
                manager=CookieManager.getInstance();
                manager.setCookie(url,"fixture_a=1; Secure; HttpOnly; Path=/");
                require("fixture_a=1".equals(manager.getCookie(url)));
            }
            if(cookieInfo) {
                List<String> rows=CookieManagerCompat.getCookieInfo(manager,url);
                require(rows.size()==1&&rows.get(0).startsWith("fixture_a=1"));
                String attributes=rows.get(0).toLowerCase(java.util.Locale.ROOT);
                require(attributes.contains("secure")&&attributes.contains("httponly"));
            }
            result.putString("evidence","PASS actual API36 signed mode0 release process provider="+provider.packageName+
                " version="+provider.versionName+" MULTI_PROFILE="+multi+" GET_COOKIE_INFO="+cookieInfo+
                "\nMODE0_PROVIDER_LOCAL_ONLY no remote authentication, no TLS trust change, no microphone or persistent cache claim");
        } finally { if(second!=null)second.destroy();first.destroy(); }
    }
}
