package games.friendlyfire.phara;
import android.app.Activity;
import android.app.Instrumentation;
import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.os.Build;
import android.os.Bundle;
import android.os.Process;
import android.webkit.CookieManager;
import android.webkit.WebView;
import androidx.webkit.CookieManagerCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;
import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.KeyStore;
import java.util.Arrays;
import java.util.List;
import javax.crypto.SecretKey;

// Separate signature-matching test APK; verifies exact bundled asset loading,
// real provider and process-restart store only. No live backend compatibility claim.
public final class TaskPageProviderStoreProbe extends Instrumentation {
    private static final String ORIGIN="https://cache.fixture.invalid:18443", ROOT=ORIGIN+"/";
    private static final String P1="phara-22222222-2222-4222-8222-222222222222", P2="phara-44444444-4444-4444-8444-444444444444";
    private static final String SCOPE="11111111-1111-4111-8111-111111111111", TAB="33333333-3333-4333-8333-333333333333";
    private static final String A="__Host-phara_session="+"A".repeat(43), B="__Host-phara_session="+"B".repeat(43);
    private static final byte[] BODY="{\"role\":\"reader\",\"tasks\":[{\"title\":\"Synthetic isolated task\"}]}".getBytes(StandardCharsets.UTF_8);
    private String phase,stage="start";
    @Override public void onCreate(Bundle args){super.onCreate(args);phase=args.getString("phase");start();}
    @Override public void onStart(){
        Bundle result=new Bundle();
        try {
            Context c=getTargetContext();
            require(c.getPackageName().equals("games.friendlyfire.phara")&&Build.VERSION.SDK_INT==36&&BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED&&
                    (c.getApplicationInfo().flags&ApplicationInfo.FLAG_DEBUGGABLE)==0);
            new NativeUIAssets(c.getAssets());
            if("prepare".equals(phase)){stage="provider";runOnMainSync(()->provider(c));stage="store-prepare";prepare(c);}
            else if("restart".equals(phase)){stage="store-restart";restart(c);}
            else throw new IllegalArgumentException("phase");
            MessengerHistoryBrokerFixture.run(c,phase);
            MessengerMemberListBrokerFixture.run(c,phase);
            result.putString("stream","\nPASS actual Android cache fixture phase="+phase+" bundled-assets local-only\n");
            finish(Activity.RESULT_OK,result);
        }catch(Throwable failure){
            result.putString("stream","\nANDROID_CACHE_FIXTURE_FAILED stage="+stage+" class="+failure.getClass().getSimpleName()+"\n");
            finish(Activity.RESULT_CANCELED,result);
        }
    }
    private static void require(boolean ok){if(!ok)throw new IllegalStateException("fixture");}
    private void provider(Context c){
        WebView a=new WebView(c),b=new WebView(c);
        try{
            require(WebView.getCurrentWebViewPackage()!=null&&"com.google.android.webview".equals(WebView.getCurrentWebViewPackage().packageName));
            require(WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO));
            WebViewCompat.setProfile(a,P1);WebViewCompat.setProfile(b,P2);
            require(P1.equals(WebViewCompat.getProfile(a).getName())&&P2.equals(WebViewCompat.getProfile(b).getName()));
            CookieManager m=WebViewCompat.getProfile(a).getCookieManager(),n=WebViewCompat.getProfile(b).getCookieManager();
            require(m!=n&&m==WebViewCompat.getProfile(a).getCookieManager()&&n==WebViewCompat.getProfile(b).getCookieManager());
            String attrs="; Secure; HttpOnly; Path=/; SameSite=Strict";
            stage="provider-valid";
            m.setCookie(ROOT,A+attrs);n.setCookie(ROOT,B+attrs);
            List<String> info=CookieManagerCompat.getCookieInfo(m,ROOT),otherInfo=CookieManagerCompat.getCookieInfo(n,ROOT);
            require(A.equals(TaskPageCookieProof.current(ORIGIN,m.getCookie(ROOT),info)));
            require(B.equals(TaskPageCookieProof.current(ORIGIN,n.getCookie(ROOT),otherInfo)));
            require(TaskPageCookieProof.current(ORIGIN,m.getCookie(ROOT),otherInfo)==null);
            require(TaskPageCookieProof.current(ORIGIN,n.getCookie(ROOT),info)==null);
            // Cookie metadata is host-scoped, not port-scoped. The exact native
            // profile+route binds the origin port independently.
            require(TaskPageCookieProof.exactRoute(ORIGIN,TAB,7,ORIGIN+"/?space=7&nativeInstance="+TAB));
            require(!TaskPageCookieProof.exactRoute(ORIGIN,TAB,7,ORIGIN.replace("18443","18444")+"/?space=7&nativeInstance="+TAB));
            stage="provider-lax";
            n.setCookie(ROOT,B+"; Secure; HttpOnly; Path=/; SameSite=Lax");
            require(TaskPageCookieProof.current(ORIGIN,n.getCookie(ROOT),CookieManagerCompat.getCookieInfo(n,ROOT))==null);
            stage="provider-non-http-only";
            n.setCookie(ROOT,B+"; Secure; Path=/; SameSite=Strict");
            require(TaskPageCookieProof.current(ORIGIN,n.getCookie(ROOT),CookieManagerCompat.getCookieInfo(n,ROOT))==null);
            stage="provider-domain";
            String invalid="https://domain.fixture.invalid/";
            n.setCookie(invalid,B+attrs+"; Domain=fixture.invalid");
            require(TaskPageCookieProof.current("https://domain.fixture.invalid",n.getCookie(invalid),CookieManagerCompat.getCookieInfo(n,invalid))==null);
            require(A.equals(TaskPageCookieProof.current(ORIGIN,m.getCookie(ROOT),CookieManagerCompat.getCookieInfo(m,ROOT))));
            android.util.Log.i("PharaCacheFixture","PASS actual host-only Strict Secure HttpOnly provider cookie proof and cross-profile/lax/non-HttpOnly/domain/wrong-port route denial (no cookie values)");
        } finally {b.destroy();a.destroy();}
    }
    private static TaskPageRepresentation.Scope scope(String origin,String profile,long account,long space){return new TaskPageRepresentation.Scope(origin,SCOPE,profile,account,space);}
    private static TaskPageRepresentation.Record record(TaskPageRepresentation.Scope s)throws Exception{return new TaskPageRepresentation.Record(TaskPageRepresentation.exactTag(s,"reader",BODY),BODY);}
    private static File file(Context c,TaskPageRepresentation.Scope s){return new File(new File(c.getNoBackupFilesDir(),"task-page-representation-v1"),s.id()+".pcc");}
    private static KeyStore keys()throws Exception{KeyStore k=KeyStore.getInstance("AndroidKeyStore");k.load(null);return k;}
    private static String alias(TaskPageRepresentation.Scope s){return "phara-task-page-v1-"+s.id();}
    private static boolean contains(byte[] a,byte[] b){outer:for(int i=0;i<=a.length-b.length;i++){for(int j=0;j<b.length;j++)if(a[i+j]!=b[j])continue outer;return true;}return false;}
    private static void same(TaskPageRepresentation.Record r,TaskPageRepresentation.Scope s)throws Exception{require(r!=null&&Arrays.equals(r.body,BODY)&&r.etag.equals(TaskPageRepresentation.exactTag(s,"reader",BODY)));r.clear();}
    private void prepare(Context c)throws Exception{
        AndroidTaskPageStore store=new AndroidTaskPageStore(c);
        TaskPageRepresentation.Scope a=scope(ORIGIN,P1,7,7),b=scope(ORIGIN,P2,7,7);
        File marker=new File(c.getNoBackupFilesDir(),"fixture-process");
        require(!marker.exists()&&store.read(a)==null&&store.read(b)==null&&!keys().containsAlias(alias(a)));
        require(store.write(a,record(a),()->{})&&store.write(b,record(b),()->{}));
        byte[] first=Files.readAllBytes(file(c,a).toPath());
        require(!contains(first,BODY)&&!contains(first,"Synthetic isolated task".getBytes(StandardCharsets.UTF_8)));
        require(store.write(a,record(a),()->{}));
        byte[] second=Files.readAllBytes(file(c,a).toPath());
        require(!Arrays.equals(Arrays.copyOfRange(first,4,16),Arrays.copyOfRange(second,4,16)));
        require(!contains(second,BODY));
        SecretKey key=(SecretKey)keys().getKey(alias(a),null);
        require(key!=null&&key.getEncoded()==null&&"AES".equals(key.getAlgorithm()));
        same(store.read(a),a);same(store.read(b),b);
        require(store.read(scope(ORIGIN.replace("18443","18444"),P1,7,7))==null);
        require(store.read(scope(ORIGIN,P1,8,7))==null&&store.read(scope(ORIGIN,P1,7,8))==null);
        Files.write(marker.toPath(),Integer.toString(Process.myPid()).getBytes(StandardCharsets.US_ASCII));
        android.util.Log.i("PharaCacheFixture","PASS actual AndroidKeyStore nonexportable AES-GCM, distinct nonce, opaque private noBackup record and profile/port/account/space scope");
    }
    private void restart(Context c)throws Exception{
        File marker=new File(c.getNoBackupFilesDir(),"fixture-process");
        require(marker.isFile()&&Integer.parseInt(new String(Files.readAllBytes(marker.toPath()),StandardCharsets.US_ASCII).trim())!=Process.myPid());
        TaskPageRepresentation.Scope a=scope(ORIGIN,P1,7,7),b=scope(ORIGIN,P2,7,7),stale=scope(ORIGIN,P1,7,9);
        AndroidTaskPageStore store=new AndroidTaskPageStore(c);
        same(store.read(a),a);same(store.read(b),b);
        byte[] original=Files.readAllBytes(file(c,a).toPath());
        byte[] altered=original.clone();altered[altered.length-1]^=1;Files.write(file(c,a).toPath(),altered);
        require(store.read(a)==null);same(store.read(b),b);
        Files.write(file(c,a).toPath(),original);
        same(store.read(a),a);
        byte[] bOriginal=Files.readAllBytes(file(c,b).toPath());
        Files.write(file(c,b).toPath(),original);
        require(store.read(b)==null);
        Files.write(file(c,b).toPath(),bOriginal);
        same(store.read(b),b);
        int[] checks={0};
        require(!store.write(stale,record(stale),()->{if(++checks[0]>=4)throw new IllegalStateException("stale");}));
        require(store.read(stale)==null);
        store.remove(a);require(!keys().containsAlias(alias(a))&&store.read(a)==null&&!file(c,a).exists());
        same(store.read(b),b);
        store.remove(b);require(!keys().containsAlias(alias(b))&&store.read(b)==null&&!file(c,b).exists());
        require(marker.delete());
        android.util.Log.i("PharaCacheFixture","PASS actual process restart encrypted records, tamper and cross-profile ciphertext denied, stale write and exact namespace key/file removal");
    }
}
