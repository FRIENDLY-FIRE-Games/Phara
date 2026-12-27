package games.friendlyfire.phara;

import android.app.AlertDialog;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.net.Uri;
import android.os.Build;
import android.provider.Settings;
import android.webkit.CookieManager;
import androidx.core.content.FileProvider;
import androidx.webkit.JavaScriptReplyProxy;
import org.json.JSONObject;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.Arrays;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** Single per-activity installer coordinator; each request holds its original server/profile. */
final class NativeUpdater {
    interface Source { String origin(); CookieManager cookies(); boolean live(); boolean active(); }
    private final MainActivity host;
    private final ExecutorService executor=Executors.newSingleThreadExecutor();
    private static final java.util.concurrent.atomic.AtomicReference<NativeUpdater> INSTALLER=new java.util.concurrent.atomic.AtomicReference<>();
    NativeUpdater(MainActivity host) {this.host=host;}
    void destroy(){INSTALLER.compareAndSet(this,null);executor.shutdownNow();}

    void handle(Source source,String data, JavaScriptReplyProxy reply) {
        if (!source.live() || data == null || data.length() > 4096) return;
        try {
            JSONObject request = new JSONObject(data);
            String id = request.getString("id"), action = request.getString("action");
            if (!ServerAddress.validId(id)) return;
            if ("info".equals(action)) {
                respond(reply,id,new JSONObject().put("platform","android").put("version",BuildConfig.VERSION_NAME)
                    .put("build",BuildConfig.VERSION_CODE),null);
            } else if ("install".equals(action)) {
                String expected = request.getString("version");
                if (!source.active() || !expected.matches("1[.]0[.][1-9][0-9]{0,9}") || INSTALLER.get()!=null) {
                    respond(reply,id,null,"invalid-version"); return;
                }
                final String session=sessionCookie(source);
                if(session==null){respond(reply,id,null,"session-expired");return;}
                if(!INSTALLER.compareAndSet(null,this)){respond(reply,id,null,"invalid-version");return;}
                UpdateReporter reporter = new UpdateReporter(source,id,reply,request.optBoolean("progress",false));
                executor.execute(() -> prepare(source,session,expected,id,reply,reporter));
            }
        } catch (Exception ignored) { /* Malformed messages cannot trigger installation. */ }
    }

    private final class UpdateReporter {
        private final Source source;
        private final String id;
        private final JavaScriptReplyProxy reply;
        private final boolean enabled;
        private long lastReport;
        UpdateReporter(Source source,String id,JavaScriptReplyProxy reply,boolean enabled) {
            this.source=source;this.id=id; this.reply=reply; this.enabled=enabled;
        }
        void stage(String stage) { report(stage,-1,-1); }
        void report(String stage,long received,long total) {
            if (!enabled) return; // Old web clients expect one terminal response only.
            long now=System.nanoTime();
            if ("downloading".equals(stage) && received!=0 && received!=total && now-lastReport<100_000_000L) return;
            lastReport=now;
            host.runOnUiThread(() -> {
                try {
                    if (!source.live() || host.isDestroyed() || host.isFinishing()) return;
                    JSONObject progress=new JSONObject().put("stage",stage);
                    if (total>0) progress.put("received",received).put("total",total);
                    reply.postMessage(new JSONObject().put("id",id).put("progress",progress).toString());
                } catch (Exception ignored) { /* Stale frame; verification continues. */ }
            });
        }
    }

    private void prepare(Source source,String session,String expected,String id,JavaScriptReplyProxy reply,UpdateReporter reporter) {
        try {
            reporter.stage("checking");
            JSONObject meta = new JSONObject(readBounded(source,session,"/api/client-releases/android"));
            ReleaseVerifier release = new ReleaseVerifier(meta.getString("platform"),meta.getString("version"),meta.getInt("build"),
                meta.getLong("size"),meta.getString("sha256"),meta.getString("signature"),meta.getString("downloadPath"));
            release.validate(expected,BuildConfig.VERSION_CODE,BuildConfig.RELEASE_PUBLIC_KEY);
            reporter.stage("confirming");
            host.runOnUiThread(() -> {
                if (!source.active() || !session.equals(sessionCookie(source)) || host.isFinishing() || host.isDestroyed()) { finishUpdate(reply,id,null,"session-expired"); return; }
                new AlertDialog.Builder(host).setTitle("Обновление Phara")
                    .setMessage("Установить Phara " + release.version + "? Текущая версия: " + BuildConfig.VERSION_NAME + ".")
                    .setPositiveButton("Установить",(dialog,which) -> {
                        if (!source.active() || !session.equals(sessionCookie(source))) {finishUpdate(reply,id,null,"session-expired");return;}
                        if (!host.getPackageManager().canRequestPackageInstalls()) {
                            try {
                                host.startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,Uri.parse("package:"+host.getPackageName())));
                                finishUpdate(reply,id,"permission",null);
                            } catch (Exception error) { finishUpdate(reply,id,null,"permission"); }
                        } else executor.execute(() -> download(source,session,release,id,reply,reporter));
                    })
                    .setNegativeButton("Позже",(dialog,which) -> finishUpdate(reply,id,"cancelled",null))
                    .setOnCancelListener(dialog -> finishUpdate(reply,id,"cancelled",null)).show();
            });
        } catch (Exception error) { host.runOnUiThread(() -> finishUpdate(reply,id,null,sessionError(error,"release-unavailable"))); }
    }

    private HttpURLConnection request(Source source,String expectedSession,String path) throws Exception {
        HttpURLConnection conn=openRequest(source,expectedSession,path,0);
        try {
            int status=conn.getResponseCode();
            if(status!=200)throw new SecurityException(status==401||status==403?"session-expired":"release-unavailable");
            return conn;
        }catch(Exception error){conn.disconnect();throw error;}
    }
    private HttpURLConnection openRequest(Source source,String expectedSession,String path,long offset) throws Exception {
        if (!path.matches("/api/(auth/session|client-releases/android(/1[.]0[.][1-9][0-9]{0,9}/download)?)") || offset<0 || offset>ReleaseVerifier.MAX_SIZE || (offset>0&&!path.endsWith("/download"))) throw new SecurityException("invalid path");
        if(!source.live()) throw new SecurityException("session-expired");
        URL url = new URL(source.origin()+path);
        if (!ServerAddress.sameOrigin(source.origin(),url.toString())) throw new SecurityException("invalid origin");
        String session=sessionCookie(source);
        if (session==null||!session.equals(expectedSession)) throw new SecurityException("session-expired");
        HttpURLConnection conn = (HttpURLConnection) url.openConnection();
        conn.setInstanceFollowRedirects(false);
        conn.setConnectTimeout(15000); conn.setReadTimeout(60000);
        conn.setRequestProperty("Cookie",session);
        conn.setRequestProperty("Cache-Control","no-store");
        conn.setRequestProperty("Accept-Encoding","identity");
        if(offset>0)conn.setRequestProperty("Range","bytes="+offset+"-");
        return conn;
    }
    private static String sessionCookie(Source source){
        if(!source.live())return null;
        return NativeProtocol.sessionCookie(source.cookies().getCookie(source.origin()));
    }
    private String readBounded(Source source,String session,String path) throws Exception {
        HttpURLConnection conn = request(source,session,path);
        try (InputStream input=conn.getInputStream(); ByteArrayOutputStream output=new ByteArrayOutputStream()) {
            byte[] buffer=new byte[4096]; int n;
            while((n=input.read(buffer))!=-1) {
                if(output.size()+n>16384) throw new SecurityException("metadata too large");
                output.write(buffer,0,n);
            }
            return output.toString("UTF-8");
        } finally { conn.disconnect(); }
    }

    private void requireSession(Source source,String session) throws Exception {
        JSONObject response=new JSONObject(readBounded(source,session,"/api/auth/session"));
        if(response.optString("email","").isEmpty() || !source.live())throw new SecurityException("session-expired");
    }

    private void download(Source source,String session,ReleaseVerifier release,String id,JavaScriptReplyProxy reply,UpdateReporter reporter) {
        File apk=null;
        try {
            File dir=new File(host.getCacheDir(),"updates");
            if (!dir.exists() && !dir.mkdirs()) throw new IllegalStateException("cache unavailable");
            apk=File.createTempFile("phara-",".apk",dir);
            ResumableDownload.copy(release,apk,offset -> openRequest(source,session,release.downloadPath,offset),
                () -> {if(!source.live())throw new SecurityException("session-expired");},
                received -> reporter.report("downloading",received,release.size),
                received -> reporter.report("retrying",received,release.size),() -> reporter.stage("verifying"));
            verifyPackage(apk,release.build);
            requireSession(source,session);
            reporter.stage("ready");
            final File downloaded=apk;
            host.runOnUiThread(() -> {
                if (INSTALLER.get()!=this || !source.live() || host.isFinishing() || host.isDestroyed()) {downloaded.delete();finishUpdate(reply,id,null,"session-expired");return;}
                host.prepareAllForInstall(allowed -> {
                    if(!allowed || !source.live()) {downloaded.delete();finishUpdate(reply,id,allowed?null:"cancelled",allowed?"session-expired":null);return;}
                    executor.execute(() -> {
                        try {
                            requireSession(source,session);
                            host.runOnUiThread(() -> {
                                try {
                                    if (INSTALLER.get()!=this || !source.live() || host.isFinishing() || host.isDestroyed()) throw new SecurityException("view closed");
                                    host.flushProfiles();
                                    if(!session.equals(sessionCookie(source)))throw new SecurityException("session-expired");
                                    Uri uri=FileProvider.getUriForFile(host,host.getPackageName()+".updates",downloaded);
                                    Intent install=new Intent(Intent.ACTION_VIEW).setDataAndType(uri,"application/vnd.android.package-archive").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
                                    reporter.stage("installing");host.startActivity(install);finishUpdate(reply,id,"started",null);
                                } catch(Exception error) {downloaded.delete();finishUpdate(reply,id,null,"install-failed");}
                            });
                        } catch(Exception error) {downloaded.delete();host.runOnUiThread(()->finishUpdate(reply,id,null,sessionError(error,"download-failed")));}
                    });
                });
            });
        } catch(Exception error) {
            if(apk!=null) apk.delete();
            host.runOnUiThread(() -> finishUpdate(reply,id,null,sessionError(error,"download-failed")));
        }
    }

    @SuppressWarnings("deprecation") private void verifyPackage(File apk,int build) throws Exception {
        PackageManager manager=host.getPackageManager();
        int flags=Build.VERSION.SDK_INT>=28 ? PackageManager.GET_SIGNING_CERTIFICATES : PackageManager.GET_SIGNATURES;
        PackageInfo archive=manager.getPackageArchiveInfo(apk.getAbsolutePath(),flags);
        PackageInfo current=manager.getPackageInfo(host.getPackageName(),flags);
        if (archive==null || !host.getPackageName().equals(archive.packageName) ||
            (Build.VERSION.SDK_INT>=28 ? archive.getLongVersionCode() : archive.versionCode)!=build) throw new SecurityException("invalid package");
        Signature[] a=Build.VERSION.SDK_INT>=28 ? archive.signingInfo.getApkContentsSigners() : archive.signatures;
        Signature[] b=Build.VERSION.SDK_INT>=28 ? current.signingInfo.getApkContentsSigners() : current.signatures;
        if(a==null || b==null || !Arrays.equals(a,b)) throw new SecurityException("signer mismatch");
    }

    private static String sessionError(Exception error,String fallback) {
        String code=error.getMessage();
        return code!=null&&Arrays.asList("session-expired","release-unavailable","download-retries-exhausted","download-timeout","invalid-package","invalid-download-range","invalid-download-encoding","invalid-size").contains(code) ? code : fallback;
    }
    private void finishUpdate(JavaScriptReplyProxy reply,String id,String status,String error) {
        INSTALLER.compareAndSet(this,null);host.releaseInstallGuard();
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

}
