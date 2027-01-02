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
import java.util.Enumeration;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;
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
            stage="calendar-disabled-before-"+phase;calendarDisabled(c);
            if("prepare".equals(phase)){stage="provider";runOnMainSync(()->provider(c));stage="store-prepare";prepare(c);stage="task-detail-prepare";taskDetailPrepare(c);stage="library-prepare";libraryPrepare(c);}
            else if("restart".equals(phase)){stage="store-restart";restart(c);stage="task-detail-restart";taskDetailRestart(c);stage="library-restart";libraryRestart(c);}
            else throw new IllegalArgumentException("phase");
            MessengerHistoryBrokerFixture.run(c,phase);
            MessengerMemberListBrokerFixture.run(c,phase);
            WorkspacePersonalPageBrokerFixture.run(c,phase);
            stage="discussion-"+phase;MessengerDiscussionPageDeviceReview.run(this,c,phase);
            stage="calendar-disabled-after-"+phase;calendarDisabled(c);
            result.putString("stream","\nPASS actual installed APK Calendar offline bridge/KeyStore absence phase="+phase+"\nPASS actual Android cache fixture phase="+phase+" bundled-assets local-only\n");
            finish(Activity.RESULT_OK,result);
        }catch(Throwable failure){
            result.putString("stream","\nANDROID_CACHE_FIXTURE_FAILED stage="+stage+" class="+failure.getClass().getSimpleName()+"\n");
            finish(Activity.RESULT_CANCELED,result);
        }
    }
    private static void require(boolean ok){if(!ok)throw new IllegalStateException("fixture");}
    // Installed package proof only. Actual selected renderer is independently
    // tested against the reviewed ordinary 75/13 backend in a different lane.
    private static void calendarDisabled(Context c)throws Exception{
        require(c.getApplicationInfo().splitSourceDirs==null||c.getApplicationInfo().splitSourceDirs.length==0);
        File apk=new File(c.getApplicationInfo().sourceDir);require(apk.isFile());
        byte[] forbidden="pharaCalendarAndroid".getBytes(StandardCharsets.US_ASCII);int dex=0;
        try(ZipFile zip=new ZipFile(apk)){
            Enumeration<? extends ZipEntry> entries=zip.entries();
            while(entries.hasMoreElements()){
                ZipEntry entry=entries.nextElement();
                if(!entry.getName().matches("classes(?:[2-9]|[1-9][0-9]+)?\\.dex"))continue;
                require(++dex<=16&&entry.getSize()>0&&entry.getSize()<=64*1024*1024);
                try(java.io.InputStream in=zip.getInputStream(entry)){
                    byte[] data=in.readNBytes((int)entry.getSize()+1);
                    require(data.length==entry.getSize()&&!contains(data,forbidden));
                }
            }
        }
        require(dex>0);
        require(!new File(c.getNoBackupFilesDir(),"calendar-v1").exists());
        Enumeration<String> aliases=keys().aliases();while(aliases.hasMoreElements())require(!aliases.nextElement().startsWith("phara-calendar-v1-"));
    }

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
    private static LibraryPageRepresentation.Scope libraryScope(String origin,String profile,int lane){
        LibraryPageRepresentation.Lane mode=lane==4?LibraryPageRepresentation.Lane.TREE:lane==5?LibraryPageRepresentation.Lane.EDITABLE:lane==6?LibraryPageRepresentation.Lane.BOARD:LibraryPageRepresentation.Lane.SELECTION;
        String suffix=new String[]{"","&folder=2","&document=3","&document=3&version=2","&document=3","&document=3",""}[lane];
        return new LibraryPageRepresentation.Scope(origin,SCOPE,profile,7,7,LibraryPageRepresentation.selection(origin,TAB,7,origin+"/?space=7&nativeInstance="+TAB+suffix,mode));
    }
    private static byte[] libraryBody(int lane){
        if(lane==6){String b="{\"id\":\""+SCOPE+"\",\"spaceId\":7,\"schema\":1,\"generation\":1,\"revision\":2}";
            return ("{\"snapshot\":{\"board\":"+b+",\"access\":{\"canComment\":true,\"canEdit\":false},\"objects\":[{\"id\":\""+TAB+"\",\"boardId\":\""+SCOPE+"\",\"kind\":\"sticky\",\"revision\":1,\"geometry\":{\"x\":0,\"y\":0,\"width\":100,\"height\":50,\"rotation\":0}}]},\"labels\":{\"board\":"+b+",\"kind\":\"labels\",\"labels\":[{\"objectId\":\""+TAB+"\",\"label\":\"Synthetic private board\",\"color\":\"sand\"}],\"lines\":[]},\"lines\":{\"board\":"+b+",\"kind\":\"lines\",\"labels\":[],\"lines\":[]}}").getBytes(StandardCharsets.UTF_8);}
        String[] bodies={
            "{\"folder\":null,\"folders\":[{\"id\":2,\"parentId\":null,\"name\":\"Synthetic folder\"}],\"documents\":[]}",
            "{\"folder\":{\"id\":2,\"parentId\":null,\"name\":\"Synthetic folder\"},\"folders\":[],\"documents\":[{\"id\":3,\"title\":\"Synthetic private document\",\"published\":true}]}",
            "{\"id\":3,\"folderId\":2,\"version\":2,\"generation\":1,\"canEdit\":false,\"mode\":\"manual\",\"published\":{\"title\":\"Synthetic private document\",\"body\":{\"type\":\"doc\"}},\"draft\":null}",
            "{\"version\":2,\"title\":\"Synthetic saved version\",\"author\":\"Fixture\",\"publishedAt\":\"2026-01-01T10:00:00Z\",\"body\":{\"type\":\"doc\"}}",
            "{\"nodes\":[{\"kind\":\"folder\",\"id\":2,\"title\":\"Synthetic folder\",\"published\":true,\"parentKind\":\"root\",\"parentId\":0,\"hasChildren\":true}],\"next\":null}",
            "{\"id\":3,\"folderId\":2,\"version\":2,\"generation\":1,\"canEdit\":true,\"mode\":\"manual\",\"published\":{\"title\":\"Synthetic private document\",\"body\":{\"type\":\"doc\"}},\"draft\":{\"title\":\"Synthetic own saved draft\",\"body\":{\"type\":\"doc\"},\"baseVersion\":2,\"revision\":1}}"};
        return bodies[lane].getBytes(StandardCharsets.UTF_8);
    }
    private static LibraryPageRepresentation.Record libraryRecord(LibraryPageRepresentation.Scope s,int lane)throws Exception{
        byte[] raw=libraryBody(lane);return new LibraryPageRepresentation.Record(LibraryPageRepresentation.exactTag(s,lane==5?"editor":"reader",raw),raw);
    }
    private static File libraryFile(Context c,LibraryPageRepresentation.Scope s){return new File(new File(c.getNoBackupFilesDir(),"library-page-representation-v1"),s.id()+".pcc");}
    private static String libraryAlias(LibraryPageRepresentation.Scope s){return "phara-library-page-v1-"+s.id();}
    private static void librarySame(AndroidLibraryPageStore store,LibraryPageRepresentation.Scope s,int lane)throws Exception{LibraryPageRepresentation.Record r=store.read(s);require(r!=null&&Arrays.equals(r.body,libraryBody(lane))&&LibraryPageRepresentation.exact(s,r,new AndroidLibraryPageValidator()));r.clear();}
    private void libraryPrepare(Context c)throws Exception{
        AndroidLibraryPageStore store=new AndroidLibraryPageStore(c);AndroidLibraryPageValidator validator=new AndroidLibraryPageValidator();
        for(int i=0;i<7;i++){
            LibraryPageRepresentation.Scope s=libraryScope(ORIGIN,P1,i);require(store.read(s)==null&&!keys().containsAlias(libraryAlias(s)));LibraryPageRepresentation.Record r=libraryRecord(s,i);
            require(LibraryPageRepresentation.exact(s,r,validator)&&store.write(s,r,()->{}));
            byte[] raw=Files.readAllBytes(libraryFile(c,s).toPath());require(!contains(raw,r.body)&&!contains(raw,"Synthetic".getBytes(StandardCharsets.UTF_8)));
            SecretKey key=(SecretKey)keys().getKey(libraryAlias(s),null);require(key!=null&&key.getEncoded()==null&&"AES".equals(key.getAlgorithm()));librarySame(store,s,i);r.clear();
        }
        LibraryPageRepresentation.Scope a=libraryScope(ORIGIN,P1,5),b=libraryScope(ORIGIN,P2,5);require(store.write(b,libraryRecord(b,5),()->{}));librarySame(store,b,5);
        byte[] first=Files.readAllBytes(libraryFile(c,a).toPath());require(store.write(a,libraryRecord(a,5),()->{}));byte[] second=Files.readAllBytes(libraryFile(c,a).toPath());require(!Arrays.equals(Arrays.copyOfRange(first,4,16),Arrays.copyOfRange(second,4,16)));
        require(store.read(libraryScope(ORIGIN.replace("18443","18444"),P1,5))==null);
        require(!validator.valid(new String(libraryBody(5),StandardCharsets.UTF_8).replace("\"baseVersion\":2","\"baseVersion\":1").getBytes(StandardCharsets.UTF_8),a.selection));
        require(!validator.valid(new String(libraryBody(5),StandardCharsets.UTF_8).replace("\"manual\"","\"collaborative\"").getBytes(StandardCharsets.UTF_8),a.selection));
        android.util.Log.i("PharaCacheFixture","PASS actual library AndroidKeyStore six fixed DTOs/namespace, saved manual draft checks, profile isolation, opaque encryption and fresh nonce");
        LibraryPageRepresentation.Scope br=libraryScope(ORIGIN,P1,6);
        require(!validator.valid(new String(libraryBody(6),StandardCharsets.UTF_8).replace("\"kind\":\"labels\"","\"kind\":\"labels\",\"nextAfter\":\""+TAB+"\"").getBytes(StandardCharsets.UTF_8),br.selection));
        android.util.Log.i("PharaCacheFixture","PASS actual bounded Board complete DTO encrypted record, no partial scene");
    }
    private void libraryRestart(Context c)throws Exception{
        AndroidLibraryPageStore store=new AndroidLibraryPageStore(c);for(int i=0;i<7;i++)librarySame(store,libraryScope(ORIGIN,P1,i),i);
        LibraryPageRepresentation.Scope a=libraryScope(ORIGIN,P1,5),b=libraryScope(ORIGIN,P2,5);librarySame(store,b,5);
        byte[] original=Files.readAllBytes(libraryFile(c,a).toPath()),altered=original.clone();altered[altered.length-1]^=1;Files.write(libraryFile(c,a).toPath(),altered);require(store.read(a)==null);librarySame(store,b,5);Files.write(libraryFile(c,a).toPath(),original);librarySame(store,a,5);
        byte[] bOriginal=Files.readAllBytes(libraryFile(c,b).toPath());Files.write(libraryFile(c,b).toPath(),original);require(store.read(b)==null);Files.write(libraryFile(c,b).toPath(),bOriginal);librarySame(store,b,5);
        store.remove(a);require(!keys().containsAlias(libraryAlias(a))&&store.read(a)==null&&!libraryFile(c,a).exists());librarySame(store,b,5);
        require(store.invalidateAll());for(int i=0;i<7;i++){LibraryPageRepresentation.Scope v=libraryScope(ORIGIN,P1,i);require(!keys().containsAlias(libraryAlias(v))&&store.read(v)==null&&!libraryFile(c,v).exists());}require(!keys().containsAlias(libraryAlias(b))&&store.read(b)==null&&!libraryFile(c,b).exists());
        android.util.Log.i("PharaCacheFixture","PASS actual library process-restart DTOs, tamper/cross-profile denial, exact namespace key/file removal and purge");
        android.util.Log.i("PharaCacheFixture","PASS actual bounded Board process-restart DTO and exact namespace purge");
    }
    private static byte[] detailBody(){return ("{\"id\":3,\"number\":\"FIX-3\",\"title\":\"Synthetic detached detail\",\"statusId\":1,\"status\":\"Open\",\"completed\":false,\"version\":1,\"assigneeId\":null,\"assigneeEmail\":null,\"archived\":false,\"kind\":\"task\",\"parentId\":null,\"assignedToMe\":false,\"createdByMe\":true,\"watching\":false,\"watchingManually\":false,\"dueDate\":null,\"overdue\":false,\"assigneePerson\":null,"+
        "\"description\":\"Synthetic scalar description\",\"documents\":[{\"documentId\":2,\"title\":\"Synthetic linked document\"}],\"parent\":null,\"children\":[],\"blockers\":[],\"dependents\":[],\"notificationsMuted\":false,\"dateValues\":[],\"textValues\":[],\"numberValues\":[],\"checkboxValues\":[],\"listValues\":[],\"employeeValues\":[],\"descriptionMentions\":[],\"statuses\":[{\"id\":1,\"name\":\"Open\",\"start\":true,\"completed\":false}],\"history\":[{\"version\":1,\"title\":\"Fixture\",\"statusId\":1,\"status\":\"Open\",\"author\":\"Fixture\",\"authorPerson\":null,\"createdAt\":\"2027-01-02T00:00:00Z\",\"assigneeEmail\":null,\"descriptionChange\":{\"from\":\"\",\"to\":\"Synthetic scalar description\"}}],\"assignees\":[],\"attachments\":[{\"id\":1,\"name\":\"test.txt\",\"size\":10,\"preview\":false}],\"attachmentMaxBytes\":1048576}").getBytes(StandardCharsets.UTF_8);}
    private static TaskPageRepresentation.Scope detailScope(String profile,long task){return new TaskPageRepresentation.Scope(ORIGIN,SCOPE,profile,7,7,task);}
    private static TaskPageRepresentation.Record detailRecord(TaskPageRepresentation.Scope s)throws Exception{byte[] raw=detailBody();return new TaskPageRepresentation.Record(TaskPageRepresentation.exactTag(s,"editor",raw),raw);}
    private static void detailSame(AndroidTaskPageStore store,TaskPageRepresentation.Scope s)throws Exception{TaskPageRepresentation.Record r=store.read(s);require(r!=null&&Arrays.equals(r.body,detailBody())&&"editor".equals(TaskPageRepresentation.admittedRole(s,r,new AndroidTaskPageValidator())));r.clear();}
    private void taskDetailPrepare(Context c)throws Exception{
        AndroidTaskPageStore store=new AndroidTaskPageStore(c);AndroidTaskPageValidator validator=new AndroidTaskPageValidator();TaskPageRepresentation.Scope a=detailScope(P1,3),b=detailScope(P2,3);TaskPageRepresentation.Record r=detailRecord(a);
        require("editor".equals(TaskPageRepresentation.admittedRole(a,r,validator))&&!TaskPageRepresentation.exact(detailScope(P1,4),r,validator));
        require(!validator.validDetail(new String(detailBody(),StandardCharsets.UTF_8).replace("\"descriptionMentions\":[]","\"descriptionMentions\":[{}]").getBytes(StandardCharsets.UTF_8),3));
        require(store.write(a,r,()->{})&&store.write(b,detailRecord(b),()->{}));byte[] first=Files.readAllBytes(file(c,a).toPath());require(!contains(first,detailBody())&&store.write(a,r,()->{}));byte[] second=Files.readAllBytes(file(c,a).toPath());require(!Arrays.equals(Arrays.copyOfRange(first,4,16),Arrays.copyOfRange(second,4,16)));
        SecretKey key=(SecretKey)keys().getKey(alias(a),null);require(key!=null&&key.getEncoded()==null&&"AES".equals(key.getAlgorithm()));detailSame(store,a);detailSame(store,b);require(store.read(detailScope(P1,4))==null);same(store.read(scope(ORIGIN,P1,7,7)),scope(ORIGIN,P1,7,7));
        byte[] old="{\"tasks\":[{\"id\":1}],\"board\":{\"cards\":[{\"id\":1,\"text\":\"old\"}]}}".getBytes(StandardCharsets.UTF_8),wire="{\"version\":1,\"parts\":[\"{\\\"tasks\\\":[\",\"],\\\"board\\\":{\\\"cards\\\":[\",\"]}}\"],\"tasks\":[{\"id\":\"1\"}],\"cards\":[{\"id\":\"1\",\"body\":\"{\\\"id\\\":1,\\\"text\\\":\\\"new\\\"}\"}]}".getBytes(StandardCharsets.UTF_8);
        require(TaskPageDelta.hints(old)!=null&&Arrays.equals(TaskPageDelta.reconstruct(old,wire),"{\"tasks\":[{\"id\":1}],\"board\":{\"cards\":[{\"id\":1,\"text\":\"new\"}]}}".getBytes(StandardCharsets.UTF_8)));
        android.util.Log.i("PharaCacheFixture","PASS actual task detail DTO/role and nonexportable encrypted selected record plus raw changed-row delta reconstruction");
    }
    private void taskDetailRestart(Context c)throws Exception{
        AndroidTaskPageStore store=new AndroidTaskPageStore(c);TaskPageRepresentation.Scope a=detailScope(P1,3),b=detailScope(P2,3);detailSame(store,a);detailSame(store,b);
        byte[] orig=Files.readAllBytes(file(c,a).toPath()),other=Files.readAllBytes(file(c,b).toPath());Files.write(file(c,b).toPath(),orig);require(store.read(b)==null);Files.write(file(c,b).toPath(),other);detailSame(store,b);store.remove(a);require(!keys().containsAlias(alias(a))&&store.read(a)==null&&!file(c,a).exists());detailSame(store,b);store.remove(b);require(!keys().containsAlias(alias(b))&&store.read(b)==null&&!file(c,b).exists());
        android.util.Log.i("PharaCacheFixture","PASS actual task detail process restart, profile isolation, and exact task record removal");
    }
}
