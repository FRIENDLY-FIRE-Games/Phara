package games.friendlyfire.phara;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.provider.Settings;
import android.webkit.CookieManager;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebResourceRequest;
import android.webkit.WebChromeClient;
import android.webkit.ValueCallback;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import androidx.core.content.FileProvider;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.webkit.JavaScriptReplyProxy;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;
import org.json.JSONObject;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.Arrays;
import java.util.Collections;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class MainActivity extends Activity {
    private static final String ORIGIN = "https://phara.friendlyfire.games";
    private final ExecutorService executor = Executors.newSingleThreadExecutor();
    private WebView web;
    private boolean installing;
    private ValueCallback<Uri[]> chooseFiles;
    private static final int PICK_FILES=100;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.rgb(17,19,23));
        ViewCompat.setOnApplyWindowInsetsListener(root, (view, insets) -> {
            androidx.core.graphics.Insets bars = insets.getInsets(WindowInsetsCompat.Type.systemBars() | WindowInsetsCompat.Type.ime());
            view.setPadding(bars.left,bars.top,bars.right,bars.bottom);
            return insets;
        });
        web = new WebView(this);
        web.setBackgroundColor(Color.rgb(17,19,23));
        root.addView(web, new FrameLayout.LayoutParams(-1,-1));
        setContentView(root);
        WebSettings settings = web.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setJavaScriptCanOpenWindowsAutomatically(false);
        settings.setSupportMultipleWindows(false);
        settings.setSafeBrowsingEnabled(true);
        WebView.setWebContentsDebuggingEnabled(false);
        CookieManager.getInstance().setAcceptCookie(true);
        CookieManager.getInstance().setAcceptThirdPartyCookies(web,false);
        web.setWebChromeClient(new WebChromeClient() {
            @Override public boolean onShowFileChooser(WebView view, ValueCallback<Uri[]> callback, FileChooserParams params) {
                if (chooseFiles != null) chooseFiles.onReceiveValue(null);
                chooseFiles=callback;
                try { startActivityForResult(params.createIntent(),PICK_FILES); }
                catch(Exception error) { chooseFiles=null; callback.onReceiveValue(null); }
                return true;
            }
        });
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return !allowed(request.getUrl());
            }
            @Override public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
                root.removeView(view); view.destroy(); finish(); return true;
            }
        });
        if (WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            WebViewCompat.addWebMessageListener(web,"pharaAndroid", Collections.singleton(ORIGIN),
                (view,message,source,isMainFrame,reply) -> {
                    if (!isMainFrame || !allowed(source) || view != web) return;
                    handle(message.getData(),reply);
                });
        } else {
            new AlertDialog.Builder(this).setTitle("Phara").setMessage("Обновите Android System WebView для поддержки обновлений приложения.")
                    .setPositiveButton("OK",null).show();
        }
        web.loadUrl(ORIGIN + "/");
    }

    private static boolean allowed(Uri uri) {
        return uri != null && "https".equals(uri.getScheme()) && "phara.friendlyfire.games".equals(uri.getHost()) &&
                (uri.getPort() == -1 || uri.getPort() == 443) && uri.getUserInfo() == null;
    }

    private void handle(String data, JavaScriptReplyProxy reply) {
        if (data == null || data.length() > 4096) return;
        try {
            JSONObject request = new JSONObject(data);
            String id = request.getString("id"), action = request.getString("action");
            if (!id.matches("[0-9a-f-]{36}")) return;
            if ("info".equals(action)) {
                respond(reply,id,new JSONObject().put("platform","android").put("version",BuildConfig.VERSION_NAME)
                    .put("build",BuildConfig.VERSION_CODE),null);
            } else if ("install".equals(action)) {
                String expected = request.getString("version");
                if (!expected.matches("1[.]0[.][1-9][0-9]{0,9}") || installing) {
                    respond(reply,id,null,"invalid-version"); return;
                }
                installing = true;
                UpdateReporter reporter = new UpdateReporter(id,reply,request.optBoolean("progress",false));
                executor.execute(() -> prepare(expected,id,reply,reporter));
            }
        } catch (Exception ignored) { /* Malformed messages cannot trigger installation. */ }
    }

    private final class UpdateReporter {
        private final String id;
        private final JavaScriptReplyProxy reply;
        private final boolean enabled;
        private long lastReport;
        UpdateReporter(String id,JavaScriptReplyProxy reply,boolean enabled) {
            this.id=id; this.reply=reply; this.enabled=enabled;
        }
        void stage(String stage) { report(stage,-1,-1); }
        void report(String stage,long received,long total) {
            if (!enabled) return; // Old web clients expect one terminal response only.
            long now=System.nanoTime();
            if ("downloading".equals(stage) && received!=0 && received!=total && now-lastReport<100_000_000L) return;
            lastReport=now;
            runOnUiThread(() -> {
                try {
                    if (isFinishing() || isDestroyed()) return;
                    JSONObject progress=new JSONObject().put("stage",stage);
                    if (total>0) progress.put("received",received).put("total",total);
                    reply.postMessage(new JSONObject().put("id",id).put("progress",progress).toString());
                } catch (Exception ignored) { /* Stale frame; verification continues. */ }
            });
        }
    }

    private void prepare(String expected,String id,JavaScriptReplyProxy reply,UpdateReporter reporter) {
        try {
            reporter.stage("checking");
            JSONObject meta = new JSONObject(readBounded("/api/client-releases/android"));
            ReleaseVerifier release = new ReleaseVerifier(meta.getString("platform"),meta.getString("version"),meta.getInt("build"),
                meta.getLong("size"),meta.getString("sha256"),meta.getString("signature"),meta.getString("downloadPath"));
            release.validate(expected,BuildConfig.VERSION_CODE,BuildConfig.RELEASE_PUBLIC_KEY);
            reporter.stage("confirming");
            runOnUiThread(() -> {
                if (isFinishing() || isDestroyed()) { installing=false; return; }
                new AlertDialog.Builder(this).setTitle("Обновление Phara")
                    .setMessage("Установить Phara " + release.version + "? Текущая версия: " + BuildConfig.VERSION_NAME + ".")
                    .setPositiveButton("Установить",(dialog,which) -> {
                        if (!getPackageManager().canRequestPackageInstalls()) {
                            try {
                                startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,Uri.parse("package:"+getPackageName())));
                                finishUpdate(reply,id,"permission",null);
                            } catch (Exception error) { finishUpdate(reply,id,null,"permission"); }
                        } else executor.execute(() -> download(release,id,reply,reporter));
                    })
                    .setNegativeButton("Позже",(dialog,which) -> finishUpdate(reply,id,"cancelled",null))
                    .setOnCancelListener(dialog -> finishUpdate(reply,id,"cancelled",null)).show();
            });
        } catch (Exception error) { runOnUiThread(() -> finishUpdate(reply,id,null,sessionError(error,"release-unavailable"))); }
    }

    private HttpURLConnection request(String path) throws Exception {
        if (!path.startsWith("/api/")) throw new SecurityException("invalid path");
        URL url = new URL(ORIGIN+path);
        if (!allowed(Uri.parse(url.toString()))) throw new SecurityException("invalid origin");
        String raw = CookieManager.getInstance().getCookie(ORIGIN);
        String session = null;
        if (raw != null) for (String cookie : raw.split(";")) {
            String value = cookie.trim();
            if (value.matches("__Host-phara_session=[A-Za-z0-9_-]{43}")) { session=value; break; }
        }
        if (session == null) throw new SecurityException("session-expired");
        HttpURLConnection conn = (HttpURLConnection) url.openConnection();
        conn.setInstanceFollowRedirects(false);
        conn.setConnectTimeout(15000); conn.setReadTimeout(60000);
        conn.setRequestProperty("Cookie",session);
        conn.setRequestProperty("Cache-Control","no-store");
        conn.setRequestProperty("Accept-Encoding","identity");
        int status=conn.getResponseCode();
        if (status != 200) {
            conn.disconnect();
            throw new SecurityException(status == 401 || status == 403 ? "session-expired" : "release unavailable");
        }
        return conn;
    }
    private String readBounded(String path) throws Exception {
        HttpURLConnection conn = request(path);
        try (InputStream input=conn.getInputStream(); ByteArrayOutputStream output=new ByteArrayOutputStream()) {
            byte[] buffer=new byte[4096]; int n;
            while((n=input.read(buffer))!=-1) {
                if(output.size()+n>16384) throw new SecurityException("metadata too large");
                output.write(buffer,0,n);
            }
            return output.toString("UTF-8");
        } finally { conn.disconnect(); }
    }

    private void download(ReleaseVerifier release,String id,JavaScriptReplyProxy reply,UpdateReporter reporter) {
        File apk=null;
        try {
            File dir=new File(getCacheDir(),"updates");
            if (!dir.exists() && !dir.mkdirs()) throw new IllegalStateException("cache unavailable");
            apk=File.createTempFile("phara-",".apk",dir);
            reporter.report("downloading",0,release.size);
            HttpURLConnection conn=request(release.downloadPath);
            try {
                long length=conn.getContentLengthLong();
                if(length!=-1 && length!=release.size) throw new SecurityException("invalid size");
                try(InputStream input=conn.getInputStream(); FileOutputStream output=new FileOutputStream(apk)) {
                    release.copyVerified(input,output,received -> reporter.report("downloading",received,release.size),() -> reporter.stage("verifying"));
                }
            } finally { conn.disconnect(); }
            verifyPackage(apk,release.build);
            readBounded("/api/auth/session");
            reporter.stage("ready");
            final File downloaded=apk;
            runOnUiThread(() -> {
                try {
                    if (isFinishing() || isDestroyed() || !allowed(Uri.parse(web.getUrl()))) throw new SecurityException("view closed");
                    CookieManager.getInstance().flush();
                    Uri uri=FileProvider.getUriForFile(this,getPackageName()+".updates",downloaded);
                    Intent install=new Intent(Intent.ACTION_VIEW).setDataAndType(uri,"application/vnd.android.package-archive")
                        .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
                    reporter.stage("installing");
                    startActivity(install);
                    finishUpdate(reply,id,"started",null);
                } catch(Exception error) { downloaded.delete(); finishUpdate(reply,id,null,"install-failed"); }
            });
        } catch(Exception error) {
            if(apk!=null) apk.delete();
            runOnUiThread(() -> finishUpdate(reply,id,null,sessionError(error,"download-failed")));
        }
    }

    @SuppressWarnings("deprecation") private void verifyPackage(File apk,int build) throws Exception {
        PackageManager manager=getPackageManager();
        int flags=Build.VERSION.SDK_INT>=28 ? PackageManager.GET_SIGNING_CERTIFICATES : PackageManager.GET_SIGNATURES;
        PackageInfo archive=manager.getPackageArchiveInfo(apk.getAbsolutePath(),flags);
        PackageInfo current=manager.getPackageInfo(getPackageName(),flags);
        if (archive==null || !getPackageName().equals(archive.packageName) ||
            (Build.VERSION.SDK_INT>=28 ? archive.getLongVersionCode() : archive.versionCode)!=build) throw new SecurityException("invalid package");
        Signature[] a=Build.VERSION.SDK_INT>=28 ? archive.signingInfo.getApkContentsSigners() : archive.signatures;
        Signature[] b=Build.VERSION.SDK_INT>=28 ? current.signingInfo.getApkContentsSigners() : current.signatures;
        if(a==null || b==null || !Arrays.equals(a,b)) throw new SecurityException("signer mismatch");
    }

    private static String sessionError(Exception error,String fallback) {
        return "session-expired".equals(error.getMessage()) ? "session-expired" : fallback;
    }
    private void finishUpdate(JavaScriptReplyProxy reply,String id,String status,String error) {
        installing=false;
        try { respond(reply,id,status==null?null:new JSONObject().put("status",status),error); }
        catch(Exception ignored) { }
    }
    private void respond(JavaScriptReplyProxy reply,String id,JSONObject result,String error) {
        try {
            JSONObject out=new JSONObject().put("id",id);
            if(error!=null) out.put("error",error); else out.put("result",result);
            reply.postMessage(out.toString());
        } catch(Exception ignored) { /* The original frame may have navigated. */ }
    }

    @Override protected void onActivityResult(int requestCode,int resultCode,Intent data) {
        super.onActivityResult(requestCode,resultCode,data);
        if(requestCode==PICK_FILES && chooseFiles!=null) {
            ValueCallback<Uri[]> callback=chooseFiles; chooseFiles=null;
            callback.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(resultCode,data));
        }
    }

    @Override protected void onPause() { CookieManager.getInstance().flush(); super.onPause(); }
    @Override public void onBackPressed() {
        if (web!=null && web.canGoBack()) web.goBack(); else super.onBackPressed();
    }
    @Override protected void onDestroy() {
        if(chooseFiles!=null) { chooseFiles.onReceiveValue(null); chooseFiles=null; }
        executor.shutdownNow(); super.onDestroy();
    }
}
