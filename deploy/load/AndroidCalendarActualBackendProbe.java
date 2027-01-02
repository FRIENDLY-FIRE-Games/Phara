package games.friendlyfire.phara;

import android.app.*;
import android.content.*;
import android.content.pm.ApplicationInfo;
import android.os.*;
import android.view.*;
import android.webkit.*;
import androidx.webkit.*;
import org.json.*;
import java.util.*;
import java.util.concurrent.*;
import java.net.URL;
import javax.net.ssl.HttpsURLConnection;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import javax.crypto.SecretKey;

/**
 * Test-only signature-matching instrumentation. Real installed bundled Activity,
 * default Android TLS, actual profile cookie, real fixed host WebMessage routes.
 * No application source instrumentation, no guest-supplied route/account/cookie.
 */
public final class AndroidActualBackendProbe extends Instrumentation {
    private static final String ORIGIN="https://localhost:19443",WRONG="https://localhost:19444";
    private static final String WTAB="11111111-1111-4111-8111-111111111111",MTAB="22222222-2222-4222-8222-222222222222";
    private Bundle args;private String stage="start",detail="none",portObservation="none",revokeProof="",discussionProof="",boardProof="",calendarProof="";private Activity activity;private WebView view;private String readerRegistry;
    private static void need(boolean b){if(!b)throw new IllegalStateException("actual-backend-fixture");}
    @Override public void onCreate(Bundle a){super.onCreate(a);args=a;start();}
    @Override public void onStart(){
        Bundle out=new Bundle();
        try{run();out.putString("stream","\nPASS actual installed Android bundled selected renderer backend phase="+args.getString("phase")+"\n"+revokeProof+discussionProof+boardProof+calendarProof);finish(Activity.RESULT_OK,out);}
        catch(Throwable e){out.putString("stream","\nANDROID_ACTUAL_BACKEND_FAILED phase="+args.getString("phase")+" stage="+stage+" detail="+detail+" class="+e.getClass().getSimpleName()+"\n");finish(Activity.RESULT_CANCELED,out);}
    }
    private static WebView search(View root){
        if(root instanceof WebView&&root.isShown())return (WebView)root;
        if(root instanceof ViewGroup){ViewGroup g=(ViewGroup)root;for(int i=0;i<g.getChildCount();i++){WebView w=search(g.getChildAt(i));if(w!=null)return w;}}
        return null;
    }
    private <T> T ui(Callable<T> action)throws Exception{
        FutureTask<T> call=new FutureTask<>(action);runOnMainSync(call);return call.get(10,TimeUnit.SECONDS);
    }
    private static void pause()throws InterruptedException{Thread.sleep(150);}
    private WebView visible()throws Exception{
        for(int i=0;i<200;i++){WebView w=ui(()->search(activity.getWindow().getDecorView()));if(w!=null)return w;pause();}throw new IllegalStateException("no selected webview");
    }
    private Object eval(String js)throws Exception{
        CompletableFuture<String> result=new CompletableFuture<>();ui(()->{view.evaluateJavascript(js,result::complete);return null;});
        String raw=result.get(8,TimeUnit.SECONDS);return new JSONTokener(raw).nextValue();
    }
    private void waitPage(String expected)throws Exception{
        for(int i=0;i<200;i++){Object result=eval("JSON.stringify({url:location.href,state:document.readyState,app:!!document.documentElement})");
            if(result instanceof String){JSONObject got=new JSONObject((String)result);if(expected.equals(got.optString("url"))&&"complete".equals(got.optString("state"))&&got.optBoolean("app"))return;}pause();
        }throw new IllegalStateException("page not loaded");
    }
    private JSONObject readPort(String port,String action)throws Exception{return readPort(port,action,null);}
    private JSONObject readPort(String port,String action,Boolean unreadOnly)throws Exception{
        need(("pharaMessengerDiscussionAndroid".equals(port))==(unreadOnly!=null));
        need("read".equals(action)||"pharaLibraryPageAndroid".equals(port)&&Arrays.asList("readTree","readEditable","readBoard").contains(action));
        need(Arrays.asList("pharaTaskPageAndroid","pharaLibraryPageAndroid","pharaWorkspaceNavigationAndroid","pharaWorkspaceInboxAndroid","pharaWorkspaceUnreadInboxAndroid","pharaMessengerHistoryAndroid","pharaMessengerMemberListAndroid","pharaMessengerDiscussionAndroid").contains(port));
        String id=UUID.randomUUID().toString();
        String boot="(()=>{const p=window["+JSONObject.quote(port)+"];if(!p||p.onmessage)return false;window.__pharaFixtureResult=null;"
            +"const id="+JSONObject.quote(id)+";const handler=e=>{try{const r=JSON.parse(e.data);if(r.id!==id)return;window.__pharaFixtureResult=JSON.stringify(r);if(p.onmessage===handler)p.onmessage=null;}catch{} };window.__pharaFixtureHandler=handler;p.onmessage=handler;p.postMessage(JSON.stringify({action:"+JSONObject.quote(action)+",id"+(unreadOnly==null?"":",unreadOnly:"+unreadOnly)+"}));return true;})()";
        if(!Boolean.TRUE.equals(eval(boot))){portObservation="absent-or-busy";return null;}
        for(int i=0;i<100;i++){
            Object v=eval("window.__pharaFixtureResult");if(v instanceof String){JSONObject o=new JSONObject((String)v);need(id.equals(o.getString("id")));portObservation="correlated";return o;}pause();
        }
        // Separate test driver callback only; do not touch the renderer's native app handler.
        eval("(()=>{const p=window["+JSONObject.quote(port)+"];if(p&&p.onmessage===window.__pharaFixtureHandler)p.onmessage=null;return true})()");portObservation="no-correlated-reply";return null;
    }
    private JSONObject waitPort(String port,boolean deny)throws Exception{return waitPort(port,"read",deny);}
    private JSONObject waitPort(String port,String action,boolean deny)throws Exception{
        for(int i=0;i<8;i++){JSONObject r=readPort(port,action);
            if(r!=null){Object page=r.opt("page");Object channels=r.opt("channels");boolean actual=(page instanceof JSONObject||channels instanceof JSONArray);if(deny&&!actual)return r;if(!deny&&actual)return r;portObservation=actual?"unexpected-page":"typed-null";}
            Thread.sleep(500);
        }detail="port-"+portObservation;throw new IllegalStateException("native result missing");
    }
    private void verifyTLS()throws Exception{
        HttpsURLConnection good=(HttpsURLConnection)new URL(ORIGIN+"/api/client-info").openConnection();good.setConnectTimeout(5000);good.setReadTimeout(5000);good.setInstanceFollowRedirects(false);
        try{need(good.getResponseCode()==200&&good.getServerCertificates().length>0);}finally{good.disconnect();}
        HttpsURLConnection bad=(HttpsURLConnection)new URL(WRONG+"/api/client-info").openConnection();bad.setConnectTimeout(3000);bad.setReadTimeout(3000);bad.setInstanceFollowRedirects(false);
        try{bad.getResponseCode();throw new IllegalStateException("unrelated CA unexpectedly trusted");}
        catch(javax.net.ssl.SSLHandshakeException expected){}finally{bad.disconnect();}
    }
    private NativeRegistry.Server registry(Context c,String phase,long space)throws Exception{
        SharedPreferences prefs=c.getSharedPreferences("native-servers",Context.MODE_PRIVATE),fixture=c.getSharedPreferences("backend-fixture-only",Context.MODE_PRIVATE);
        boolean editor=phase.startsWith("editor");
        if(editor){readerRegistry=prefs.getString("registry",null);need(readerRegistry!=null);
            String editorRegistry=fixture.getString("editor-registry",null);
            if("editor-initial".equals(phase)){need(editorRegistry==null&&prefs.edit().remove("registry").commit());}
            else need(editorRegistry!=null&&prefs.edit().putString("registry",editorRegistry).commit());
        }
        NativeRegistry nativeRegistry=new NativeRegistry(prefs,false);
        NativeRegistry.Server server=nativeRegistry.origin(ORIGIN);
        if("workspace-initial".equals(phase)||"editor-initial".equals(phase)){
            need(nativeRegistry.servers.isEmpty());server=nativeRegistry.add(ORIGIN,"Synthetic current backend",false);need(server!=null);server.tabs.clear();
            NativeRegistry.Tab workspace=new NativeRegistry.Tab(WTAB);workspace.spaceId=space;workspace.title="Synthetic workspace";server.tabs.add(workspace);
            NativeRegistry.Tab messenger=new NativeRegistry.Tab(MTAB);messenger.messenger=true;messenger.directory=true;server.tabs.add(messenger);
        }else need(server!=null);
        server.activeTab=phase.startsWith("messenger")?MTAB:WTAB;nativeRegistry.active=server.id;need(nativeRegistry.save());return server;
    }
    private void cookie(Context c,String profile,String token)throws Exception{
        CompletableFuture<Boolean> done=new CompletableFuture<>();
        ui(()->{WebView w=new WebView(c);need(WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO));WebViewCompat.setProfile(w,profile);
            CookieManager m=WebViewCompat.getProfile(w).getCookieManager();m.setAcceptCookie(true);
            m.setCookie(ORIGIN+"/","__Host-phara_session="+token+"; Secure; HttpOnly; Path=/; SameSite=Strict; Max-Age=3600",ok->{m.flush();w.destroy();done.complete(ok);});return null;});
        need(Boolean.TRUE.equals(done.get(10,TimeUnit.SECONDS)));
    }
    private void checkProfile(String profile,String token)throws Exception{
        need(ui(()->{Profile p=WebViewCompat.getProfile(view);CookieManager m=p.getCookieManager();return profile.equals(p.getName())&&("__Host-phara_session="+token).equals(TaskPageCookieProof.current(ORIGIN,m.getCookie(ORIGIN+"/"),CookieManagerCompat.getCookieInfo(m,ORIGIN+"/")));}));
    }
    private void navigate(String url)throws Exception{ui(()->{view.loadUrl(url);return null;});waitPage(url);}
    // Select through real exposed ordinary controls, never mutate history,
    // saved renderer state, registry or the current authorization to force a route.
    private void clickVisible(String selector)throws Exception{
        String js="(()=>{const b=document.querySelector("+JSONObject.quote(selector)+");if(!b||b.disabled||!b.getClientRects().length||getComputedStyle(b).visibility!=='visible')return false;b.click();return true;})()";
        for(int i=0;i<200;i++){if(Boolean.TRUE.equals(eval(js)))return;pause();}
        detail="ordinary-control-not-visible";throw new IllegalStateException("control not available");
    }
    private void library(String base,String suffix,String action,String route,String scope,boolean restart)throws Exception{
        stage="selected-library-"+action+"-"+suffix.length();detail="navigate";navigate(base+suffix);
        libraryCurrent(base+suffix,action,route,scope,restart);
    }
    private void libraryCurrent(String expected,String action,String route,String scope,boolean restart)throws Exception{
        detail="current-selected-frame";waitPage(expected);
        detail="port";portObservation="none";JSONObject r=waitPort("pharaLibraryPageAndroid",action,false);
        detail="server-scope";need(scope.equals(r.getString("serverScope")));
        detail="route";need(route.equals(r.getString("route")));need(r.getJSONObject("page")!=null);
        detail="restart-reuse";if(restart)need(r.getBoolean("reused"));
        detail="changed-content";if(args.getString("phase").endsWith("changed")){String text=r.getJSONObject("page").toString();if(route.endsWith("/library")||route.contains("/library?folder="))need(text.contains("Synthetic cached folder updated"));if(route.matches(".*/documents/[0-9]+"))need(text.contains("Synthetic cached document updated"));}
        detail="none";
    }
    private void denied(String route,String token,long account)throws Exception{
        // Independently verify an actual current backend denial using the fixture's real
        // authenticated session and normal TLS, never a constructed fake response.
        HttpsURLConnection r=(HttpsURLConnection)new URL(ORIGIN+route).openConnection();
        r.setConnectTimeout(5000);r.setReadTimeout(5000);r.setInstanceFollowRedirects(false);
        r.setRequestProperty("Cookie","__Host-phara_session="+token);r.setRequestProperty("X-Phara-Account",Long.toString(account));
        try{int status=r.getResponseCode();need(status==401||status==403||status==404);}finally{r.disconnect();}
    }
    // Read-only observation of the exact installed host. No private method is
    // invoked, no field is written, and no fabricated renderer message retires
    // the lease. Verify the same actual current signed-in native tab and the
    // same input predicate used by PendingTaskPage/PendingMessengerHistory.
    private static Object observed(Object target,String name)throws Exception{
        java.lang.reflect.Field field=target.getClass().getDeclaredField(name);field.setAccessible(true);return field.get(target);
    }
    private boolean oldLeaseRetired(boolean workspace,long account,long space,String channel)throws Exception{
        return ui(()->{
            Object item=observed(activity,"visible");if(item==null||observed(item,"view")!=view)return false;
            if(!Boolean.TRUE.equals(observed(item,"alive"))||!Boolean.TRUE.equals(observed(item,"knownContext"))||!Boolean.TRUE.equals(observed(item,"signedIn"))||!Long.valueOf(account).equals(observed(item,"badgeAccountId")))return false;
            NativeRegistry.Tab tab=(NativeRegistry.Tab)observed(item,"tab");NativeRegistry.Server server=(NativeRegistry.Server)observed(item,"server");
            String current=view.getUrl();if(!ORIGIN.equals(server.origin)||!tab.id.equals(server.activeTab)||!ServerAddress.sameOrigin(ORIGIN,current))return false;
            Profile currentProfile=WebViewCompat.getProfile(view);if(!server.profile.equals(currentProfile.getName())||currentProfile.getCookieManager()!=observed(item,"cookies"))return false;
            if(workspace)return WTAB.equals(tab.id)&&space>0&&tab.spaceId==0&&!TaskPageCookieProof.exactRoute(ORIGIN,tab.id,tab.spaceId,current)&&observed(activity,"pendingTaskPage")==null;
            return MTAB.equals(tab.id)&&tab.messenger&&!channel.equals(MessengerHistoryCrypto.channel(ORIGIN,tab.id,current))&&observed(activity,"pendingMessengerHistory")==null;
        });
    }
    private boolean oldRecordRemoved(Context c,boolean workspace,String id)throws Exception{
        need(id!=null&&id.matches("[a-f0-9]{64}"));
        String prefix=workspace?"phara-task-page-v1-":"phara-messenger-history-v2-";
        File root=new File(c.getNoBackupFilesDir(),workspace?"task-page-representation-v1":"messenger-history-v2");
        File record=new File(root,id+(workspace?".pcc":".mhc"));KeyStore ks=KeyStore.getInstance("AndroidKeyStore");ks.load(null);
        return !ks.containsAlias(prefix+id)&&!record.exists()&&!new File(record.getPath()+".new").exists()&&!new File(record.getPath()+".bak").exists();
    }
    private JSONObject revokeDOM()throws Exception{
        Object state=eval("JSON.stringify({url:location.href,text:/Synthetic (?:current cache|changed cache|new cache message|other tracked discussion|discussion initial reply|discussion changed reply|cached folder|cached document|own saved draft)/.test(document.body?.textContent||''),ready:document.readyState})");
        return state instanceof String?new JSONObject((String)state):null;
    }
    private void revokedPage(Context c,String expected,String port,String deniedRoute,String token,long account,long space,String channel,String oldId)throws Exception{
        detail="actual-backend-denial";denied(deniedRoute,token,account);
        boolean workspace=port.equals("pharaTaskPageAndroid"),checked=false,retired=false;int challenges=0;
        long deadline=SystemClock.elapsedRealtime()+60000;
        while(SystemClock.elapsedRealtime()<deadline){
            detail="revoked-dom";JSONObject got=revokeDOM();
            if(got!=null&&"complete".equals(got.optString("ready"))&&!got.optBoolean("text")){
                String live=got.getString("url");need(ServerAddress.sameOrigin(ORIGIN,live));
                detail="current-native-authority";boolean before=oldLeaseRetired(workspace,account,space,channel);
                // The old route may still be visible while the native space
                // authority has already become zero. Challenge the old port
                // once, then require real lease retirement before and after a
                // deliberately silent refusal. Never count silence by itself.
                boolean canChallenge=expected.equals(live)||before&&(workspace||MessengerHistoryCrypto.channel(ORIGIN,MTAB,live)==null);
                if(canChallenge&&challenges<2){
                    challenges++;detail="revoked-port-challenge";JSONObject r=readPort(port,"read");
                    if(r!=null){detail="revoked-port-content";need(r.length()==3&&(workspace?"taskPageResult":"messengerHistoryResult").equals(r.getString("action"))&&r.has("page")&&r.isNull("page"));}
                    detail="revoked-native-after";boolean after=oldLeaseRetired(workspace,account,space,channel);
                    if(before&&after&&r==null&&"no-correlated-reply".equals(portObservation)){retired=true;checked=true;break;}
                    if(r!=null&&(after||oldRecordRemoved(c,workspace,oldId))){retired=after;checked=true;break;}
                }else if(!canChallenge&&!expected.equals(live)&&before){retired=true;checked=true;break;}
            }pause();
        }
        detail="old-lease-or-record-not-retired";need(checked);
        detail="post-denial-dom";JSONObject finalDOM=revokeDOM();need(finalDOM!=null&&"complete".equals(finalDOM.optString("ready"))&&!finalDOM.optBoolean("text")&&ServerAddress.sameOrigin(ORIGIN,finalDOM.getString("url")));
        denied(deniedRoute,token,account);
        if(retired){detail="retired-native-authority";need(oldLeaseRetired(workspace,account,space,channel));}
        else{detail="revoked-record-removal";need(oldRecordRemoved(c,workspace,oldId));}
        revokeProof="PASS actual backend denial, revoked DOM and "+(retired?"old native authority retired":"typed refusal and exact record/key removed")+"; old ciphertext "+(oldRecordRemoved(c,workspace,oldId)?"removed":"retained but not admitted")+"\n";
        detail="none";
    }
    private JSONObject actualJSON(String route,String token,long account)throws Exception{
        HttpsURLConnection r=(HttpsURLConnection)new URL(ORIGIN+route).openConnection();r.setConnectTimeout(5000);r.setReadTimeout(5000);r.setInstanceFollowRedirects(false);
        r.setRequestProperty("Cookie","__Host-phara_session="+token);r.setRequestProperty("X-Phara-Account",Long.toString(account));
        try{need(r.getResponseCode()==200);ByteArrayOutputStream o=new ByteArrayOutputStream();try(InputStream in=r.getInputStream()){byte[] raw=new byte[4096];int n;while((n=in.read(raw))!=-1){need(o.size()+n<128*1024);o.write(raw,0,n);}}return new JSONObject(o.toString("UTF-8"));}finally{r.disconnect();}
    }
    private void nonexportable(String alias)throws Exception{
        KeyStore ks=KeyStore.getInstance("AndroidKeyStore");ks.load(null);java.security.Key key=ks.getKey(alias,null);need(key instanceof SecretKey&&"AES".equals(key.getAlgorithm())&&key.getEncoded()==null);
    }
    private void cachedTask(Context c,String profile,String scope,long account,long space,boolean present)throws Exception{
        TaskPageRepresentation.Scope s=new TaskPageRepresentation.Scope(ORIGIN,scope,profile,account,space);TaskPageRepresentation.Record r=new AndroidTaskPageStore(c).read(s);
        need((r!=null)==present);if(r!=null){try{need(TaskPageRepresentation.exact(s,r,new AndroidTaskPageValidator()));nonexportable("phara-task-page-v1-"+s.id());}finally{r.clear();}}
    }
    private void cachedPersonal(Context c,String profile,String scope,long account,boolean present)throws Exception{
        AndroidWorkspacePersonalPageStore store=new AndroidWorkspacePersonalPageStore(c);
        for(WorkspacePersonalPageCrypto.Lane lane:WorkspacePersonalPageCrypto.Lane.values()){
            WorkspacePersonalPageCrypto.Scope s=new WorkspacePersonalPageCrypto.Scope(ORIGIN,scope,profile,account,lane);WorkspacePersonalPageCrypto.Record r=store.read(s);need((r!=null)==present);
            if(r!=null){try{need(WorkspacePersonalPageCrypto.exactTag(r.raw,lane,account).equals(r.tag));WorkspacePersonalPageBroker.page(r.raw,lane);nonexportable("phara-workspace-personal-page-v1-"+s.id());}finally{Arrays.fill(r.raw,(byte)0);}}
        }
    }
    private static void discussionRows(JSONObject page,boolean unread,String channel,String root,String other,int replies,boolean revoked)throws Exception{
        JSONArray rows=page.getJSONArray("rows"),people=page.getJSONArray("people");need(!page.getBoolean("more"));
        if(revoked){need(rows.length()==0&&people.length()==0);return;}
        need(rows.length()==(unread?1:2)&&people.length()>0);boolean rootFound=false,otherFound=false;
        for(int i=0;i<rows.length();i++){JSONObject row=rows.getJSONObject(i);need(channel.equals(row.getString("channelId"))&&!row.getBoolean("rootDeleted"));String id=row.getString("rootId");
            if(root.equals(id)){need(!rootFound&&row.getLong("replyCount")==replies&&row.getLong("unread")==replies&&"Synthetic current cache message".equals(row.getString("text")));rootFound=true;}
            else if(other.equals(id)){need(!unread&&!otherFound&&row.getLong("replyCount")==0&&row.getLong("unread")==0&&"Synthetic other tracked discussion".equals(row.getString("text")));otherFound=true;}
            else need(false);
        }need(rootFound&&(unread?!otherFound:otherFound));
    }
    private String discussionRecord(Context c,String profile,String scope,long account,boolean unread,String channel,String root,String other,int replies,boolean revoked,boolean present)throws Exception{
        MessengerDiscussionPageCrypto.Scope bound=new MessengerDiscussionPageCrypto.Scope(ORIGIN,scope,profile,account,unread);
        AndroidMessengerDiscussionPageStore store=new AndroidMessengerDiscussionPageStore(c);MessengerDiscussionPageCrypto.Record record=store.read(bound);
        need((record!=null)==present);if(record==null)return null;
        try{need(MessengerDiscussionPageCrypto.tag(record.tag));discussionRows(MessengerDiscussionPageBroker.page(record.raw,unread),unread,channel,root,other,replies,revoked);
            nonexportable("phara-messenger-discussion-page-v1-"+bound.id());File file=new File(new File(c.getNoBackupFilesDir(),"messenger-discussion-page-v1"),bound.id()+".dpc");
            byte[] encrypted=java.nio.file.Files.readAllBytes(file.toPath());need(encrypted.length>34&&encrypted.length<=MessengerDiscussionPageCrypto.MAXFILE&&encrypted[0]=='P'&&encrypted[1]=='D'&&encrypted[2]=='P'&&encrypted[3]=='1');
            String raw=new String(encrypted,StandardCharsets.ISO_8859_1);need(!raw.contains("Synthetic current cache message")&&!raw.contains("Synthetic other tracked discussion")&&!raw.contains(record.tag)&&!raw.contains(args.getString("token")));
            return record.tag;
        }finally{Arrays.fill(record.raw,(byte)0);}
    }
    private JSONObject discussionPort(boolean unread)throws Exception{
        String port="pharaMessengerDiscussionAndroid";for(int i=0;i<4;i++){JSONObject r=readPort(port,"read",unread);if(r!=null&&r.opt("page") instanceof JSONObject)return r;pause();}
        detail="discussion-port-"+portObservation;throw new IllegalStateException("discussion result missing");
    }
    private void selectedDiscussions(Context c,String phase,String profile,String scope,long account,String channel,String root,String other,String[] prior)throws Exception{
        boolean initial=phase.endsWith("initial"),restart=phase.endsWith("restart"),changed=phase.endsWith("changed"),revoked=phase.endsWith("revoked");need(initial||restart||changed||revoked);
        int replies=changed||revoked?2:1;String[] tags=new String[2];
        for(int filter=0;filter<2;filter++){boolean unread=filter==1;stage="selected-discussion-filter-"+filter;detail="native-current-result";
            JSONObject r=discussionPort(unread);need("messengerDiscussionResult".equals(r.getString("action"))&&r.getLong("accountId")==account&&scope.equals(r.getString("serverScope"))&&r.getBoolean("unreadOnly")==unread);
            detail="native-source";need((restart?"live-304":"live-200").equals(r.getString("source")));
            detail="native-current-projection";discussionRows(r.getJSONObject("page"),unread,channel,root,other,replies,revoked);
            detail="actual-keystore-record";tags[filter]=discussionRecord(c,profile,scope,account,unread,channel,root,other,replies,revoked,true);
            detail="opaque-validator-change";need(initial?prior[filter]==null:prior[filter]!=null&&(restart?prior[filter].equals(tags[filter]):!prior[filter].equals(tags[filter])));
        }
        need(!tags[0].equals(tags[1]));
        // Ordinary actual UI list, not a substituted renderer response. Do not
        // open a thread or advance its receipt; both filter variants stay exact.
        stage="selected-discussion-ordinary-ui";detail="open-discussion-list";
        if(!Boolean.TRUE.equals(eval("(()=>{const b=document.querySelector('#messenger-discussions-nav');return !!b&&!!b.getClientRects().length&&getComputedStyle(b).visibility==='visible'})()")))clickVisible("#messenger-back");
        clickVisible("#messenger-discussions-nav");waitDiscussionRows(root,other,false,revoked);
        clickVisible(".messenger-discussions-tabs button:nth-of-type(2)");waitDiscussionRows(root,other,true,revoked);
        discussionProof="PASS actual installed Android discussion filters phase="+phase+"; distinct encrypted validators, "+(restart?"live-304":revoked?"live-200 authoritative empty replacements":"live-200 current projection")+" and ordinary UI\n";detail="none";
    }
    private void waitDiscussionRows(String root,String other,boolean unread,boolean revoked)throws Exception{
        // ASCII-only exact Russian UI copy; the installed Java compiler reads UTF-8.
        // Match the complete current filter-specific empty status, not an error/loading prefix.
        String script="(()=>{const host=document.querySelector('#messenger-discussions-list');if(!host||host.hidden)return false;const rows=[...host.querySelectorAll('.messenger-discussion-preview')];const status=host.querySelector('.messenger-discussions-status');"
                +"if(!status||!host.querySelector('.messenger-discussions-tabs button:nth-of-type("+(unread?2:1)+")')?.matches('[aria-pressed=true]'))return false;"
                +(revoked?"return rows.length===0&&status.textContent==="+(unread?"String.fromCodePoint(1053,1077,1090,32,1085,1077,1087,1088,1086,1095,1080,1090,1072,1085,1085,1099,1093,32,1086,1073,1089,1091,1078,1076,1077,1085,1080,1081,46)":"String.fromCodePoint(1053,1077,1090,32,1086,1090,1089,1083,1077,1078,1080,1074,1072,1077,1084,1099,1093,32,1086,1073,1089,1091,1078,1076,1077,1085,1080,1081,46,32,1053,1072,1078,1084,1080,1090,1077,32,171,1054,1090,1089,1083,1077,1078,1080,1074,1072,1090,1100,187,32,1087,1086,1076,32,1089,1086,1086,1073,1097,1077,1085,1080,1077,1084,32,1080,1083,1080,32,1086,1090,1074,1077,1090,1100,1090,1077,32,1074,32,1086,1073,1089,1091,1078,1076,1077,1085,1080,1080,46)")+"&&!host.textContent.includes('Synthetic current cache message')&&!host.textContent.includes('Synthetic other tracked discussion');":"return rows.length==="+(unread?1:2)+"&&rows.some(r=>r.dataset.rootId==="+JSONObject.quote(root)+"&&r.textContent.includes('Synthetic current cache message'))&&"+(unread?"!":"")+"rows.some(r=>r.dataset.rootId==="+JSONObject.quote(other)+");")+"})()";
        for(int i=0;i<200;i++){if(Boolean.TRUE.equals(eval(script)))return;pause();}detail="ordinary-discussion-list-not-current";throw new IllegalStateException("discussion ui not current");
    }
    private void cachedMessenger(Context c,String profile,String scope,long account,String channel,String token,boolean present)throws Exception{
        JSONObject grant=actualJSON("/api/messenger/v1/channels/"+channel+"/cache-access",token,account);
        need(scope.equals(grant.getString("serverScope"))&&account==grant.getLong("accountId")&&channel.equals(grant.getString("channelId")));
        MessengerHistoryCrypto.Scope h=new MessengerHistoryCrypto.Scope(ORIGIN,scope,profile,account,channel,grant.getString("membershipProof"));
        byte[] raw=new AndroidMessengerHistoryStore(c).read(h);need((raw!=null)==present);
        if(raw!=null){try{String text=new String(raw,StandardCharsets.UTF_8);JSONObject record=MessengerHistoryBroker.record(new JSONObject(text),channel);need(record.getJSONArray("messages").length()>0&&!text.contains("receiptToken")&&!text.contains("receiptSummary")&&!text.contains(token));nonexportable("phara-messenger-history-v2-"+h.id());need(c.getSharedPreferences("backend-fixture-only",Context.MODE_PRIVATE).edit().putString("history-scope-id",h.id()).commit());}finally{Arrays.fill(raw,(byte)0);}}
        MessengerMemberListCrypto.Scope l=new MessengerMemberListCrypto.Scope(ORIGIN,scope,profile,account);MessengerMemberListCrypto.Record list=new AndroidMessengerMemberListStore(c).read(l);need((list!=null)==present);
        if(list!=null){try{MessengerMemberListBroker.channels(list.raw);nonexportable("phara-messenger-member-list-v1-"+l.id());}finally{Arrays.fill(list.raw,(byte)0);}}
    }
    private void cachedLibrary(Context c,String profile,String scope,long account,long space,long folder,long document,long version,boolean editor,boolean present)throws Exception{
        String base=ORIGIN+"/?space="+space+"&nativeInstance="+WTAB;String[] suffix=editor?new String[]{"&document="+document}:new String[]{"","","&folder="+folder,"&document="+document,"&document="+document+"&version="+version};
        AndroidLibraryPageStore store=new AndroidLibraryPageStore(c);for(int i=0;i<suffix.length;i++){LibraryPageRepresentation.Lane lane=editor?LibraryPageRepresentation.Lane.EDITABLE:i==1?LibraryPageRepresentation.Lane.TREE:LibraryPageRepresentation.Lane.SELECTION;
            LibraryPageRepresentation.Scope s=new LibraryPageRepresentation.Scope(ORIGIN,scope,profile,account,space,LibraryPageRepresentation.selection(ORIGIN,WTAB,space,base+suffix[i],lane));LibraryPageRepresentation.Record r=store.read(s);need((r!=null)==present);
            if(r!=null){try{need(LibraryPageRepresentation.exact(s,r,new AndroidLibraryPageValidator()));nonexportable("phara-library-page-v1-"+s.id());}finally{r.clear();}}
        }
    }
    private LibraryPageRepresentation.Scope boardScope(String profile,String scope,long account,long space){
        String frame=ORIGIN+"/?space="+space+"&nativeInstance="+WTAB;
        return new LibraryPageRepresentation.Scope(ORIGIN,scope,profile,account,space,LibraryPageRepresentation.selection(ORIGIN,WTAB,space,frame,LibraryPageRepresentation.Lane.BOARD));
    }
    private void boardPage(JSONObject p,long space,boolean changed)throws Exception{
        JSONObject snapshot=p.getJSONObject("snapshot"),board=snapshot.getJSONObject("board");
        need(board.getLong("spaceId")==space&&board.getLong("generation")==1&&board.getLong("revision")==(changed?2:1)&&!snapshot.getJSONObject("access").getBoolean("canEdit"));
        JSONArray objects=snapshot.getJSONArray("objects"),labels=p.getJSONObject("labels").getJSONArray("labels");
        need(objects.length()==1&&labels.length()==1&&p.getJSONObject("lines").getJSONArray("lines").length()==0);
        need(objects.getJSONObject(0).getJSONObject("geometry").getDouble("x")== (changed?25:0));
        need((changed?"Synthetic Board changed label":"Synthetic Board initial label").equals(labels.getJSONObject(0).getString("label")));
    }
    private String boardRecord(Context c,LibraryPageRepresentation.Scope scope,long space,boolean changed,boolean present)throws Exception{
        LibraryPageRepresentation.Record r=new AndroidLibraryPageStore(c).read(scope);need((r!=null)==present);if(r==null)return null;
        try{need(LibraryPageRepresentation.exact(scope,r,new AndroidLibraryPageValidator()));boardPage(new JSONObject(new String(r.body,StandardCharsets.UTF_8)),space,changed);nonexportable("phara-library-page-v1-"+scope.id());
            File file=new File(new File(c.getNoBackupFilesDir(),"library-page-representation-v1"),scope.id()+".pcc");byte[] encrypted=java.nio.file.Files.readAllBytes(file.toPath());
            need(encrypted.length>34&&encrypted.length<=LibraryPageRepresentation.MAX_FILE&&encrypted[0]=='P'&&encrypted[1]=='L'&&encrypted[2]=='A'&&encrypted[3]=='1');
            String raw=new String(encrypted,StandardCharsets.ISO_8859_1);need(!raw.contains(args.getString("token"))&&!raw.contains(r.etag)&&!raw.contains("Synthetic Board initial label")&&!raw.contains("Synthetic Board changed label"));return r.etag;
        }finally{r.clear();}
    }
    private void selectedBoard(Context c,String phase,String profile,String scope,long account,long space,String prior)throws Exception{
        stage="selected-board-native";detail="current-exact-tab";clickVisible("button[data-view=board]");detail="current-exact-port";boolean changed=phase.endsWith("changed"),restart=phase.endsWith("restart");
        JSONObject r=waitPort("pharaLibraryPageAndroid","readBoard",false);
        need("libraryPageResult".equals(r.getString("action"))&&scope.equals(r.getString("serverScope"))&&("/api/spaces/"+space+"/board/cache-snapshot").equals(r.getString("route"))&&r.getBoolean("reused")==restart);
        boardPage(r.getJSONObject("page"),space,changed);LibraryPageRepresentation.Scope bound=boardScope(profile,scope,account,space);String tag=boardRecord(c,bound,space,changed,true);
        need(restart?tag.equals(prior):prior==null||!tag.equals(prior));
        stage="selected-board-ordinary-ui";detail="open-read-only-view";clickVisible("#board-view-content>button");clickVisible(".visual-board-object-panel summary");
        String label=changed?"Synthetic Board changed label":"Synthetic Board initial label";
        Object search=eval("(()=>{const input=document.querySelector('.visual-board-search input');if(!input||!input.getClientRects().length)return false;input.value="+JSONObject.quote(label)+";input.dispatchEvent(new Event('input',{bubbles:true}));return true})()");need(Boolean.TRUE.equals(search));
        boolean found=false;for(int i=0;i<60;i++){if(Boolean.TRUE.equals(eval("(()=>{const root=document.querySelector('.visual-board-prototype');return !!root&&!!root.getClientRects().length&&!!root.querySelector('[data-board-search-object]')&&root.textContent.includes("+JSONObject.quote(label)+")})()"))){found=true;break;}pause();}need(found);
        clickVisible("button[data-view=overview]");need(Boolean.TRUE.equals(eval("!document.querySelector('.visual-board-prototype')")));
        boardProof="PASS actual installed Android Board phase="+phase+"; exact native current "+(restart?"304":"200")+", encrypted record and ordinary read-only UI\n";detail="none";
    }
    private void boardDenied(String token,long account,long space)throws Exception{
        HttpsURLConnection r=(HttpsURLConnection)new URL(ORIGIN+"/api/spaces/"+space+"/board/cache-snapshot").openConnection();r.setConnectTimeout(5000);r.setReadTimeout(5000);r.setInstanceFollowRedirects(false);r.setRequestProperty("Cookie","__Host-phara_session="+token);r.setRequestProperty("X-Phara-Account",Long.toString(account));r.setRequestProperty("X-Phara-Board-Page-Cache","1");
        try{need(r.getResponseCode()==404&&r.getHeaderField("ETag")==null);}finally{r.disconnect();}
    }
    private void revokedBoard(Context c,String profile,String scope,long account,long space,String token)throws Exception{
        stage="revoked-board";detail="actual-backend-denial";boardDenied(token,account,space);
        LibraryPageRepresentation.Scope bound=boardScope(profile,scope,account,space);String id=bound.id();
        detail="old-frame-authority";boolean before=oldLeaseRetired(true,account,space,"");need(ui(()->observed(activity,"pendingLibraryPage")==null));
        detail="old-board-port-challenge";JSONObject reply=readPort("pharaLibraryPageAndroid","readBoard");
        if(reply!=null)need("libraryPageResult".equals(reply.getString("action"))&&reply.isNull("page")&&reply.length()==3);
        detail="old-frame-after";boolean retired=oldLeaseRetired(true,account,space,"");need(ui(()->observed(activity,"pendingLibraryPage")==null));
        File file=new File(new File(c.getNoBackupFilesDir(),"library-page-representation-v1"),id+".pcc");KeyStore ks=KeyStore.getInstance("AndroidKeyStore");ks.load(null);boolean removed=!file.exists()&&!new File(file.getPath()+".new").exists()&&!new File(file.getPath()+".bak").exists()&&!ks.containsAlias("phara-library-page-v1-"+id);
        if(reply==null)need(before&&retired&&("no-correlated-reply".equals(portObservation)||"absent-or-busy".equals(portObservation)));else need(retired||removed);
        need(Boolean.TRUE.equals(eval("(()=>!document.querySelector('.visual-board-prototype')&&!/Synthetic Board (?:initial|changed) label/.test(document.body?.textContent||''))()")));
        boardDenied(token,account,space);
        boardProof="PASS actual installed Android Board phase=workspace-revoked; actual backend denial, no stale scene, "+(retired?"retired native authority":"typed denial and exact namespace purge")+"; ciphertext "+(removed?"removed":"retained but not admitted")+"\n";detail="none";
    }
    // Actual selected immutable renderer uses the ordinary live Calendar route.
    // No new WebMessage listener or synthetic renderer state; only actual page reads.
    private void calendarCurrent(Context c,String phase,String profile,String token,boolean editor)throws Exception{
        stage="selected-calendar-"+phase;detail="ordinary-online";
        String calendarURL=ORIGIN+"/?service=calendar&nativeInstance="+WTAB;
        navigate(calendarURL);checkProfile(profile,token);
        String own=editor?"Synthetic Calendar editor private":"Synthetic Calendar reader private",foreign=editor?"Synthetic Calendar reader private":"Synthetic Calendar editor private";
        boolean ready=false;for(int i=0;i<200;i++){Object ok=eval("(()=>{const v=document.querySelector('#calendar-view:not([hidden])');return !!v&&v.getClientRects().length>0&&Array.from(v.querySelectorAll('.calendar-entry-title')).some(b=>b.getClientRects().length&&b.textContent==="+JSONObject.quote(own)+")&&!v.textContent.includes("+JSONObject.quote(foreign)+")&&typeof window.pharaCalendarAndroid==='undefined'&&typeof window.pharaCalendar==='undefined'})()");if(Boolean.TRUE.equals(ok)){ready=true;break;}pause();}need(ready);
        need(!new File(c.getNoBackupFilesDir(),"calendar-v1").exists());
        calendarProof="PASS actual installed Android Calendar online phase="+phase+"; exact account projection, foreign hidden, no offline bridge\n";
    }
    // Calendar emits no selected-space context. A ready document at the return URL
    // is not enough: the ordinary authenticated space selection must reach the native
    // registry before the next process start. Observe only, never restore it ourselves.
    private boolean savedWorkspaceRoot(Context c,String profile,long space)throws Exception{
        String raw=c.getSharedPreferences("native-servers",Context.MODE_PRIVATE).getString("registry",null);
        if(raw==null)return false;
        JSONObject root=new JSONObject(raw);if(root.optInt("schemaVersion")!=1)return false;
        JSONArray servers=root.getJSONArray("servers");
        for(int i=0;i<servers.length();i++){
            JSONObject row=servers.getJSONObject(i);
            if(!ORIGIN.equals(row.optString("origin"))||!profile.equals(row.optString("profile"))||!row.getString("id").equals(root.optString("active"))||!WTAB.equals(row.optString("activeTab")))continue;
            JSONArray tabs=row.getJSONArray("tabs");
            for(int j=0;j<tabs.length();j++){
                JSONObject tab=tabs.getJSONObject(j);
                if(WTAB.equals(tab.optString("id")))return space==tab.optLong("spaceId")&&"workspace".equals(tab.optString("service"))&&!tab.optBoolean("directory");
            }
        }
        return false;
    }
    private void returnWorkspaceRoot(Context c,String profile,String token,long space)throws Exception{
        stage="calendar-return-workspace-root";detail="ordinary-navigation";
        String url=ORIGIN+"/?space="+space+"&nativeInstance="+WTAB;
        ui(()->{view.loadUrl(url);return null;});
        String js="(()=>{const a=document.querySelector('#account:not([hidden])'),s=document.querySelector('#space-select'),v=document.querySelector('#calendar-view');return location.href==="+JSONObject.quote(url)+"&&document.readyState==='complete'&&!!a&&a.getClientRects().length>0&&!!s&&s.value==="+JSONObject.quote(Long.toString(space))+"&&!!v&&v.hidden})()";
        boolean page=false,saved=false;
        for(int i=0;i<200;i++){
            page=Boolean.TRUE.equals(eval(js));saved=savedWorkspaceRoot(c,profile,space);
            if(page&&saved){detail="current-profile";checkProfile(profile,token);need(ui(()->search(activity.getWindow().getDecorView())==view));detail="none";return;}
            detail=!page&&!saved?"page-and-registry-pending":!page?"page-pending":"registry-pending";pause();
        }
        need(page&&saved);
    }
    private void calendarRevoked(Context c,String token)throws Exception{
        stage="selected-calendar-session-revoked";detail="actual-backend-denial";
        HttpsURLConnection cn=(HttpsURLConnection)new URL(ORIGIN+"/api/calendar/categories").openConnection();cn.setConnectTimeout(5000);cn.setReadTimeout(5000);cn.setInstanceFollowRedirects(false);cn.setRequestProperty("Cookie","__Host-phara_session="+token);try{need(cn.getResponseCode()==401);}finally{cn.disconnect();}
        ui(()->{view.loadUrl(ORIGIN+"/?service=calendar&nativeInstance="+WTAB);return null;});boolean ready=false;
        for(int i=0;i<200;i++){Object ok=eval("(()=>{const v=document.querySelector('#calendar-view');return !!v&&!!document.querySelector('#auth-layout:not([hidden])')&&!!document.querySelector('#login:not([hidden])')&&!!document.querySelector('#account[hidden]')&&!v.textContent.includes('Synthetic Calendar reader private')&&!v.textContent.includes('Synthetic Calendar editor private')&&typeof window.pharaCalendarAndroid==='undefined'&&typeof window.pharaCalendar==='undefined'})()");if(Boolean.TRUE.equals(ok)){ready=true;break;}pause();}need(ready);
        need(!new File(c.getNoBackupFilesDir(),"calendar-v1").exists());calendarProof="PASS actual installed Android Calendar session-revoked; backend 401, no stale private projection or offline bridge\n";
    }
    private void run()throws Exception{
        Context c=getTargetContext();need(c.getPackageName().equals("games.friendlyfire.phara")&&Build.VERSION.SDK_INT==36&&BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED&&(c.getApplicationInfo().flags&ApplicationInfo.FLAG_DEBUGGABLE)==0);
        new NativeUIAssets(c.getAssets());stage="default-tls";verifyTLS();
        String phase=args.getString("phase"),token=args.getString("token"),serverScope=args.getString("scope"),channel=args.getString("channel"),discussionRoot=args.getString("discussionRoot"),discussionOther=args.getString("discussionOther");
        need(TaskPageRepresentation.uuid(discussionRoot)&&TaskPageRepresentation.uuid(discussionOther)&&!discussionRoot.equals(discussionOther));
        long space=Long.parseLong(args.getString("space")),account=Long.parseLong(args.getString("account")),folder=Long.parseLong(args.getString("folder")),document=Long.parseLong(args.getString("document")),version=Long.parseLong(args.getString("version"));
        need(TaskPageRepresentation.positive(folder)&&TaskPageRepresentation.positive(document)&&TaskPageRepresentation.positive(version));
        need(token!=null&&token.matches("[A-Za-z0-9_-]{43}")&&TaskPageRepresentation.uuid(serverScope)&&TaskPageRepresentation.uuid(channel)&&TaskPageRepresentation.positive(space)&&TaskPageRepresentation.positive(account));
        stage="registry";NativeRegistry.Server server=registry(c,phase,space);
        if("workspace-initial".equals(phase)||"editor-initial".equals(phase)){stage="profile-seed";cookie(c,server.profile,token);}
        if(phase.endsWith("initial")||phase.endsWith("restart")){stage="preexisting-encrypted-scope";boolean prior=phase.endsWith("restart");
            if(phase.startsWith("workspace")){cachedTask(c,server.profile,serverScope,account,space,prior);cachedPersonal(c,server.profile,serverScope,account,prior);cachedLibrary(c,server.profile,serverScope,account,space,folder,document,version,false,prior);}
            else if(phase.startsWith("messenger"))cachedMessenger(c,server.profile,serverScope,account,channel,token,prior);
            else cachedLibrary(c,server.profile,serverScope,account,space,folder,document,version,true,prior);
        }
        String boardPrior=null;if(phase.startsWith("workspace")){stage="preexisting-board-scope";boardPrior=boardRecord(c,boardScope(server.profile,serverScope,account,space),space,phase.endsWith("revoked"),!phase.endsWith("initial"));}
        String[] discussionPrior=new String[2];
        if(phase.startsWith("messenger")){
            stage="preexisting-discussion-scope";boolean prior=!phase.endsWith("initial");int priorReplies=phase.endsWith("revoked")?2:1;
            for(int f=0;f<2;f++)discussionPrior[f]=discussionRecord(c,server.profile,serverScope,account,f==1,channel,discussionRoot,discussionOther,priorReplies,false,prior);
        }
        stage="ordinary-activity";Intent intent=new Intent(Intent.ACTION_MAIN).setClass(c,MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);activity=startActivitySync(intent);view=visible();
        if("calendar-session-revoked".equals(phase)){calendarRevoked(c,token);ui(()->{activity.finish();return null;});for(int i=0;i<60&&!ui(()->activity.isDestroyed());i++)pause();need(ui(()->activity.isDestroyed()));return;}
        String expected=ORIGIN+"/?space="+space+"&nativeInstance="+WTAB;
        if(phase.startsWith("messenger")){expected=ORIGIN+"/messenger/?nativeInstance="+MTAB+"&channel="+channel;final String url=expected;ui(()->{view.loadUrl(url);return null;});}
        stage="selected-page";boolean revoked=phase.endsWith("revoked");
        if(revoked){
            checkProfile(server.profile,token);
            if(phase.startsWith("workspace")){
                TaskPageRepresentation.Scope old=new TaskPageRepresentation.Scope(ORIGIN,serverScope,server.profile,account,space);
                revokedPage(c,expected,"pharaTaskPageAndroid","/api/spaces/"+space+"/tasks?board=1",token,account,space,channel,old.id());
                revokedBoard(c,server.profile,serverScope,account,space,token);
                stage="revoked-personal-current";JSONObject currentNav=waitPort("pharaWorkspaceNavigationAndroid",false);need(account==currentNav.getLong("accountId")&&serverScope.equals(currentNav.getString("serverScope")));JSONArray recent=currentNav.getJSONObject("page").getJSONArray("recentSpaces");for(int i=0;i<recent.length();i++)need(recent.getLong(i)!=space);
                JSONObject currentInbox=waitPort("pharaWorkspaceInboxAndroid",false);need(account==currentInbox.getLong("accountId")&&serverScope.equals(currentInbox.getString("serverScope")));need(!currentInbox.getJSONObject("page").toString().contains("Synthetic changed cache task")&&!currentInbox.getJSONObject("page").toString().contains("Synthetic current cache task"));
            }else{
                String oldId=c.getSharedPreferences("backend-fixture-only",Context.MODE_PRIVATE).getString("history-scope-id",null);
                revokedPage(c,expected,"pharaMessengerHistoryAndroid","/api/messenger/v1/channels/"+channel+"/cache-access",token,account,space,channel,oldId);
                stage="revoked-joined-list";JSONObject currentList=waitPort("pharaMessengerMemberListAndroid",false);need(account==currentList.getLong("accountId")&&serverScope.equals(currentList.getString("serverScope")));
                JSONArray channels=currentList.getJSONArray("channels");for(int i=0;i<channels.length();i++)need(!channel.equals(channels.getJSONObject(i).getString("id")));
                selectedDiscussions(c,phase,server.profile,serverScope,account,channel,discussionRoot,discussionOther,discussionPrior);
            }
        }else{
            detail="selected-url";waitPage(expected);detail="current-profile";checkProfile(server.profile,token);detail="none";
            boolean restart=phase.endsWith("restart"),changed=phase.endsWith("changed");
            if(phase.startsWith("editor")){
                String base=ORIGIN+"/?space="+space+"&nativeInstance="+WTAB,route="/api/spaces/"+space;
                library(base,"&document="+document,"readEditable",route+"/documents/"+document,serverScope,restart);
            }else if(phase.startsWith("workspace")){
                stage="task-selected-port";JSONObject task=waitPort("pharaTaskPageAndroid",false);
                need(serverScope.equals(task.getString("serverScope")));JSONObject page=task.getJSONObject("page");
                need(page.toString().contains(changed?"Synthetic changed cache task":"Synthetic current cache task"));if(restart)need(task.getBoolean("reused"));
                for(String p:new String[]{"pharaWorkspaceNavigationAndroid","pharaWorkspaceInboxAndroid","pharaWorkspaceUnreadInboxAndroid"}){
                    stage=p;JSONObject r=waitPort(p,false);need(r.getLong("accountId")==account&&serverScope.equals(r.getString("serverScope")));if(restart)need("live-304".equals(r.getString("source")));
                    JSONObject personal=r.getJSONObject("page");if(p.equals("pharaWorkspaceNavigationAndroid")){JSONArray tabs=personal.getJSONArray("visibleTabs");need(tabs.toString().contains("tasks")&&tabs.toString().contains("documents")!=changed);}
                    if(p.equals("pharaWorkspaceUnreadInboxAndroid"))need(personal.getLong("unread")==(changed?0:1));
                }
                String base=ORIGIN+"/?space="+space+"&nativeInstance="+WTAB,route="/api/spaces/"+space;
                library(base,"","read",route+"/library",serverScope,restart);
                library(base,"","readTree",route+"/library/tree?kind=root",serverScope,restart);
                // The ordinary boot parser accepts a document deep link, not
                // a folder-only link. Follow the actual document (which also
                // loads its parent folder) and close it using the ordinary UI.
                library(base,"&document="+document,"read",route+"/documents/"+document,serverScope,restart);
                stage="selected-library-parent-folder";detail="ordinary-close-document";clickVisible("#close-document");
                libraryCurrent(base+"&folder="+folder,"read",route+"/library?folder="+folder,serverScope,restart);
                library(base,"&document="+document+"&version="+version,"read",route+"/documents/"+document+"/versions/"+version,serverScope,restart);
                // Leave the reader's current ordinary tab at the unambiguous
                // space root before the next process start; encrypted records
                // remain intact. This is normal UI navigation, not a reset.
                stage="selected-library-return-root";detail="ordinary-close-document";clickVisible("#close-document");
                detail="parent-selected";waitPage(base+"&folder="+folder);
                detail="ordinary-folder-up";clickVisible("#workspace-folder-up");
                detail="root-selected";waitPage(base);detail="none";
                selectedBoard(c,phase,server.profile,serverScope,account,space,boardPrior);
            }else{
                stage="selected-messenger-history";JSONObject history=waitPort("pharaMessengerHistoryAndroid",false);
                need(history.getLong("accountId")==account&&serverScope.equals(history.getString("serverScope"))&&channel.equals(history.getString("channelId")));
                String page=history.getJSONObject("page").toString();need(page.contains("Synthetic"));
                if(restart||changed)need("replay".equals(history.getString("source")));
                if(changed)need(page.contains("Synthetic new cache message"));
                stage="selected-member-list";JSONObject list=waitPort("pharaMessengerMemberListAndroid",false);need(list.getLong("accountId")==account&&serverScope.equals(list.getString("serverScope")));if(restart)need("live-304".equals(list.getString("source")));
                selectedDiscussions(c,phase,server.profile,serverScope,account,channel,discussionRoot,discussionOther,discussionPrior);
            }
        }
        if(!revoked){stage="verified-encrypted-scope";if(phase.startsWith("workspace")){cachedTask(c,server.profile,serverScope,account,space,true);cachedPersonal(c,server.profile,serverScope,account,true);cachedLibrary(c,server.profile,serverScope,account,space,folder,document,version,false,true);}
            else if(phase.startsWith("messenger"))cachedMessenger(c,server.profile,serverScope,account,channel,token,true);
            else cachedLibrary(c,server.profile,serverScope,account,space,folder,document,version,true,true);
        }
        if((phase.startsWith("workspace")&&!revoked)||phase.startsWith("editor")){
            calendarCurrent(c,phase,server.profile,token,phase.startsWith("editor"));
            // Return to the ordinary workspace root; subsequent existing phases
            // retain the same prior selected route and encrypted cache proof.
            returnWorkspaceRoot(c,server.profile,token,space);
        }
        stage="finish";ui(()->{activity.finish();return null;});
        for(int i=0;i<60&&!ui(()->activity.isDestroyed());i++)pause();need(ui(()->activity.isDestroyed()));
        if(phase.startsWith("editor")){
            SharedPreferences prefs=c.getSharedPreferences("native-servers",Context.MODE_PRIVATE),fixture=c.getSharedPreferences("backend-fixture-only",Context.MODE_PRIVATE);
            need(fixture.edit().putString("editor-registry",prefs.getString("registry",null)).commit()&&prefs.edit().putString("registry",readerRegistry).commit());
        }
    }
}
