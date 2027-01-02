package games.friendlyfire.phara;

import android.content.Context;
import android.app.Instrumentation;
import android.webkit.CookieManager;
import android.webkit.WebView;
import androidx.webkit.CookieManagerCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;
import java.io.File;
import java.nio.file.Files;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.util.*;

/** Test-only helper copied into the separate signature-matching ephemeral instrumentation APK, called across an actual process restart.
 * No ordinary application registration, real origin, network or account; synthetic cookies use the actual isolated provider.
 */
final class MessengerDiscussionPageDeviceReview {
    private static final String ORIGIN="https://discussion.fixture.invalid:18443",TAB="11111111-1111-4111-8111-111111111111",PROFILE="phara-55555555-5555-4555-8555-555555555555",OTHER="phara-66666666-6666-4666-8666-666666666666",SERVER="33333333-3333-4333-8333-333333333333";
    private static final String TAG="\"phara-discussion-page-v1-"+"a".repeat(64)+"\"",COOKIE="__Host-phara_session="+"A".repeat(43),URL=ORIGIN+"/messenger/?nativeInstance="+TAB;
    private static final byte[] PAGE=("{\"rows\":[{\"channelId\":\""+TAB+"\",\"rootId\":\""+SERVER+"\",\"rootDeleted\":false,\"authorId\":7,\"rootAt\":\"2027-01-02T00:00:00Z\",\"text\":\"synthetic-private-preview\",\"replyCount\":1,\"lastAt\":\"2027-01-02T00:01:00Z\",\"participantIds\":[8],\"unread\":1,\"channelVersion\":1}],\"people\":[{\"accountId\":7,\"displayName\":\"fixture\",\"handle\":\"fixture\"}],\"more\":false}\n").getBytes(StandardCharsets.UTF_8);
    private static void need(boolean b){if(!b)throw new AssertionError("discussion-device-fixture");}
    private static final class Host implements MessengerDiscussionPageBroker.Host{
        final Instrumentation instrumentation;final WebView view,other;final CookieManager manager;boolean unread;long gen=1;
        Host(Instrumentation i,WebView a,WebView b){instrumentation=i;view=a;other=b;manager=WebViewCompat.getProfile(a).getCookieManager();}
        void provider(){
            String root=ORIGIN+"/",attrs="; Secure; HttpOnly; Path=/; SameSite=Strict";
            CookieManager second=WebViewCompat.getProfile(other).getCookieManager();
            need(WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO));
            need(PROFILE.equals(WebViewCompat.getProfile(view).getName())&&OTHER.equals(WebViewCompat.getProfile(other).getName())&&second!=manager);
            manager.setCookie(root,COOKIE+attrs);second.setCookie(root,"__Host-phara_session="+"B".repeat(43)+attrs);
            need(COOKIE.equals(TaskPageCookieProof.current(ORIGIN,manager.getCookie(root),CookieManagerCompat.getCookieInfo(manager,root))));
            need(TaskPageCookieProof.current(ORIGIN,manager.getCookie(root),CookieManagerCompat.getCookieInfo(second,root))==null);
            need(MessengerDiscussionPageCrypto.frame(ORIGIN,TAB,URL)&&!MessengerDiscussionPageCrypto.frame(ORIGIN,TAB,URL.replace("18443","18444")));
        }
        @Override public MessengerDiscussionPageBroker.Binding capture(){return new MessengerDiscussionPageBroker.Binding(ORIGIN,PROFILE,TAB,URL,7,gen,manager,unread);}
        @Override public String cookie(MessengerDiscussionPageBroker.Binding b){
            String[] proof={null};instrumentation.runOnMainSync(()->{
                need(b.same(capture())&&WebViewCompat.getProfile(view).getCookieManager()==manager);
                String root=ORIGIN+"/";proof[0]=TaskPageCookieProof.current(ORIGIN,manager.getCookie(root),CookieManagerCompat.getCookieInfo(manager,root));
            });return proof[0];
        }
    }
    private static MessengerDiscussionPageBroker.Reply session(boolean enabled){return new MessengerDiscussionPageBroker.Reply(200,null,"no-store",("{\"accountId\":7,\"serverScope\":\""+SERVER+"\",\"platformAdmin\":false,\"capabilities\":["+(enabled?"\"discussions-review-v1\"":"")+"]}").getBytes(StandardCharsets.UTF_8));}
    static void run(Instrumentation instrumentation,Context context,String phase)throws Exception{
        need("games.friendlyfire.phara.test".equals(instrumentation.getContext().getPackageName())&&"games.friendlyfire.phara".equals(context.getPackageName()));
        WebView[] views=new WebView[2];Host[] hosts=new Host[1];
        try{
            instrumentation.runOnMainSync(()->{
                views[0]=new WebView(context);views[1]=new WebView(context);
                WebViewCompat.setProfile(views[0],PROFILE);WebViewCompat.setProfile(views[1],OTHER);
                hosts[0]=new Host(instrumentation,views[0],views[1]);hosts[0].provider();
            });
            runStore(context,phase,hosts[0]);
        }finally{instrumentation.runOnMainSync(()->{for(WebView v:views)if(v!=null)v.destroy();});}
        android.util.Log.i("PharaCacheFixture","PASS Messenger discussion synthetic "+phase+" with actual raw profile cookie proof, AndroidKeyStore conditional 200/304 and scoped ciphertext/denial");
    }
    private static File file(Context c,MessengerDiscussionPageCrypto.Scope s){return new File(new File(c.getNoBackupFilesDir(),"messenger-discussion-page-v1"),s.id()+".dpc");}
    private static String alias(MessengerDiscussionPageCrypto.Scope s){return "phara-messenger-discussion-page-v1-"+s.id();}
    private static KeyStore keys()throws Exception{KeyStore k=KeyStore.getInstance("AndroidKeyStore");k.load(null);return k;}
    private static boolean contains(byte[] a,byte[] b){outer:for(int i=0;i<=a.length-b.length;i++){for(int j=0;j<b.length;j++)if(a[i+j]!=b[j])continue outer;return true;}return false;}
    private static void same(AndroidMessengerDiscussionPageStore store,MessengerDiscussionPageCrypto.Scope scope){MessengerDiscussionPageCrypto.Record r=store.read(scope);need(r!=null&&TAG.equals(r.tag)&&Arrays.equals(PAGE,r.raw));Arrays.fill(r.raw,(byte)0);}
    private static void runStore(Context context,String phase,Host host)throws Exception{
        // Current server Person projection omits nonempty avatar URLs. Never
        // retain an unreviewed URL (including its query or embedded token).
        org.json.JSONObject avatar=MessengerDiscussionPageBroker.page(PAGE,false);
        org.json.JSONObject person=avatar.getJSONArray("people").getJSONObject(0);
        person.put("avatarUrl","");need(MessengerDiscussionPageBroker.page(avatar.toString().getBytes(StandardCharsets.UTF_8),false)!=null);
        for(Object bad:new Object[]{"https://discussion.fixture.invalid:18443/avatar?token=synthetic",org.json.JSONObject.NULL}){
            person.put("avatarUrl",bad);
            try{MessengerDiscussionPageBroker.page(avatar.toString().getBytes(StandardCharsets.UTF_8),false);throw new AssertionError("nonempty avatar accepted");}catch(IllegalArgumentException expected){}
        }
        AndroidMessengerDiscussionPageStore store=new AndroidMessengerDiscussionPageStore(context);MessengerDiscussionPageCrypto.Scope scope=new MessengerDiscussionPageCrypto.Scope(ORIGIN,SERVER,PROFILE,7,false);
        List<String> calls=new ArrayList<>();
        MessengerDiscussionPageCrypto.Scope other=new MessengerDiscussionPageCrypto.Scope(ORIGIN,SERVER,OTHER,7,false);
        if("prepare".equals(phase)){
            need(store.read(scope)==null&&!keys().containsAlias(alias(scope))&&store.read(other)==null);MessengerDiscussionPageBroker.Result result=new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{calls.add(s?"session":"page");need(COOKIE.equals(c)&&(!s? a==7&&tag==null:a==0));return s?session(true):new MessengerDiscussionPageBroker.Reply(200,TAG,"no-store",PAGE.clone());},store).read();
            need(result!=null&&"live-200".equals(result.source)&&!result.unreadOnly&&calls.equals(Arrays.asList("session","page","session")));
            java.security.Key key=keys().getKey(alias(scope),null);need(key!=null&&key.getEncoded()==null&&"AES".equals(key.getAlgorithm()));
            same(store,scope);byte[] first=Files.readAllBytes(file(context,scope).toPath());
            need(!contains(first,PAGE)&&!contains(first,"synthetic-private-preview".getBytes(StandardCharsets.UTF_8))&&!contains(first,COOKIE.getBytes(StandardCharsets.UTF_8))&&!contains(first,TAG.getBytes(StandardCharsets.UTF_8)));
            need(store.write(scope,new MessengerDiscussionPageCrypto.Record(TAG,PAGE),()->{})&&store.write(other,new MessengerDiscussionPageCrypto.Record(TAG,PAGE),()->{}));
            byte[] second=Files.readAllBytes(file(context,scope).toPath());need(!Arrays.equals(Arrays.copyOfRange(first,4,16),Arrays.copyOfRange(second,4,16)));
            need(store.read(new MessengerDiscussionPageCrypto.Scope(ORIGIN,SERVER,PROFILE,8,false))==null);
            same(store,other);return;
        }
        need("restart".equals(phase));same(store,scope);same(store,other);
        // A fresh Android process must acquire a current session before the
        // retained validator can be used, then obtain live 304 and recheck.
        MessengerDiscussionPageBroker.Result result=new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{calls.add(s?"session":"page");need(c.equals(COOKIE));if(s)return session(true);need(a==7&&TAG.equals(tag));return new MessengerDiscussionPageBroker.Reply(304,TAG,"no-store",null);},store).read();
        need(result!=null&&"live-304".equals(result.source)&&calls.equals(Arrays.asList("session","page","session")));
        byte[] original=Files.readAllBytes(file(context,scope).toPath());
        Files.write(file(context,other).toPath(),original);need(store.read(other)==null&&!keys().containsAlias(alias(other)));same(store,scope);
        host.unread=true;need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{if(s)return session(true);need(tag==null);return new MessengerDiscussionPageBroker.Reply(304,TAG,"no-store",null);},store).read()==null);
        host.unread=false;need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{if(s)return session(true);host.gen++;return new MessengerDiscussionPageBroker.Reply(304,TAG,"no-store",null);},store).read()==null);
        need(store.read(scope)==null);need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->s?session(true):new MessengerDiscussionPageBroker.Reply(200,TAG,"no-store",PAGE.clone()),store).read()!=null);
        byte[] altered=Files.readAllBytes(file(context,scope).toPath());altered[altered.length-1]^=1;Files.write(file(context,scope).toPath(),altered);
        need(store.read(scope)==null&&!keys().containsAlias(alias(scope)));
        need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->s?session(true):new MessengerDiscussionPageBroker.Reply(200,TAG,"no-store",PAGE.clone()),store).read()!=null);
        need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->s?session(true):new MessengerDiscussionPageBroker.Reply(403,null,"no-store",null),store).read()==null&&store.read(scope)==null);
        need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->s?session(true):new MessengerDiscussionPageBroker.Reply(200,TAG,"no-store",PAGE.clone()),store).read()!=null);
        need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{need(s);return session(false);},store).read()==null&&store.read(scope)==null);
        need(store.invalidateAll()&&!keys().containsAlias(alias(scope))&&!keys().containsAlias(alias(other))&&!file(context,scope).exists()&&!file(context,other).exists());
    }
}
