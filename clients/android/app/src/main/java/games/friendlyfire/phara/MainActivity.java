package games.friendlyfire.phara;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.Bitmap;
import android.graphics.Rect;
import android.graphics.Canvas;
import android.graphics.BitmapFactory;
import android.graphics.drawable.BitmapDrawable;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.KeyEvent;
import android.view.ViewConfiguration;
import android.view.ViewGroup;
import android.view.accessibility.AccessibilityNodeInfo;
import android.widget.ImageView;
import android.widget.ImageButton;
import android.widget.PopupWindow;
import android.widget.ScrollView;
import android.view.View;
import android.webkit.CookieManager;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebChromeClient;
import android.webkit.ValueCallback;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebStorage;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.webkit.CookieManagerCompat;
import androidx.webkit.JavaScriptReplyProxy;
import androidx.webkit.Profile;
import androidx.webkit.ProfileStore;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;
import org.json.JSONObject;
import java.io.ByteArrayInputStream;
import java.io.File;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.Consumer;

/** Trusted native chrome. Every WebView belongs to one validated server profile for its lifetime. */
public final class MainActivity extends Activity {
    private static final int PICK_FILES=100,SAVE_ATTACHMENT=101,MAX_LIVE=12;
    private static final int BACKGROUND=Color.rgb(17,19,23),BAR=Color.rgb(23,25,29),EDGE=Color.rgb(58,62,69),TEXT=Color.rgb(244,241,237),ACCENT=Color.rgb(255,145,77);
    private final ExecutorService discovery=Executors.newSingleThreadExecutor();
    private final ExecutorService badgeExecutor=Executors.newSingleThreadExecutor();
    private String badgeScope="",badgeScopeCookie=""; private long badgeGeneration,badgeAccount;
    private final UnreadBadges.Cache badgeCache=new UnreadBadges.Cache();
    private long lastBadgeWake; private boolean badgeWakePending; private int badgeServices; private boolean badgePending,badgePaused;
    private final Runnable badgeExpiry=this::expireBadges;
    private final Runnable badgeTick=new Runnable(){public void run(){refreshBadges();handler.removeCallbacks(this);if(!disposed&&!badgePaused)handler.postDelayed(this,15000);}};
    private final Handler handler=new Handler(Looper.getMainLooper());
    private final HashMap<String,LiveTab> live=new HashMap<>();
    private final HashSet<String> validated=new HashSet<>(), checkingRegistered=new HashSet<>();
    private NativeRegistry registry;
    private NativeUpdater updater;
    private NativeUIAssets bundledUI;
    private boolean bundleFailed;
    private boolean multiProfile,preparing,probing,installGuard,legacyClearing,externalPrompt;
    private View installShield;
    private long selectionGeneration;
    private volatile boolean disposed;
    private FrameLayout content;
    private LinearLayout tabs,tabBar;
    private HorizontalScrollView tabScroll;
    private ImageButton appMenu;
    private Button plus;
    private PopupWindow contextPopup;
    private TopBarContextPolicy.Scope popupScope;
    private LiveTab popupLive;
    private NativeRegistry.Server popupServer;
    private boolean popupRestoreFocus;
    private NativeRegistry.Server renderedTabServer;
    private String widthScope="",widthCookie="",tabRevealKey="";private int preferredTabWidth=TopTabWidth.DEFAULT;
    private final HashMap<String,TabRow> tabRows=new HashMap<>();
    private TabDrag tabDrag,returningTabDrag;private boolean tabEscapeConsumed;
    private final int moveTabLeft=View.generateViewId(),moveTabRight=View.generateViewId();
    private LiveTab visible;
    private LiveTab pickerTab;
    private ValueCallback<Uri[]> chooseFiles;
    private long pickerGeneration;
    private final NativeProtocol.FilePickerGate pickerGate=new NativeProtocol.FilePickerGate();
    private final NativeProtocol.FilePickerGate saveGate=new NativeProtocol.FilePickerGate();
    private final ExecutorService saveExecutor=Executors.newSingleThreadExecutor();
    private PendingSave pendingSave; private boolean saveWriting;
    private final ExecutorService taskPageExecutor=(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)?Executors.newSingleThreadExecutor():null;
    private CalendarBridge calendar;
    private CalendarBridge calendarBridge(){if(calendar==null)calendar=new CalendarBridge(this);return calendar;}
    private PendingTaskPage pendingTaskPage;
    private PendingMessengerHistory pendingMessengerHistory;
    private PendingMessengerMemberList pendingMessengerMemberList;
    private PendingMessengerDiscussionPage pendingMessengerDiscussionPage;
    private PendingWorkspacePersonalPage pendingWorkspacePersonalPage;
    private volatile boolean taskPageCacheFailed;

    /** Only an already validated visible native tab may request this one fixed representation. */
    private final class PendingTaskPage implements TaskPageLiveBroker.Host {
        final LiveTab item;
        final CookieManager manager;
        final TaskPageLiveBroker.Binding initial;
        final String initialCookie;
        final long taskId;
        final JavaScriptReplyProxy reply; final String requestId;
        volatile boolean cancelled;
        PendingTaskPage(LiveTab item,JavaScriptReplyProxy reply,String requestId,long taskId) throws Exception {
            this.item=item;this.reply=reply;this.requestId=requestId;this.taskId=taskId;
            manager=WebViewCompat.getProfile(item.view).getCookieManager();
            initial=captureUI();
            initialCookie=currentCookieUI();
            if(initialCookie==null)throw new SecurityException("cache-cookie");
        }
        private TaskPageLiveBroker.Binding captureUI() {
            if(Looper.myLooper()!=Looper.getMainLooper()||cancelled||disposed||bundleFailed||bundledUI==null||badgePaused||preparing||installGuard||
               !item.alive||item.failed||visible!=item||!item.signedIn||!item.knownContext||item.badgeAccountId<=0||
               live.get(item.tab.id)!=item||registry.server(registry.active)!=item.server||item.server.tab(item.tab.id)!=item.tab||
               !item.tab.id.equals(item.server.activeTab)||!validated.contains(item.server.id)||!multiProfile||
               !WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)||!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO)||NativeRegistry.LEGACY.equals(item.server.profile)||
               item.tab.directory||item.tab.launcher||item.tab.messenger||item.tab.console)throw new SecurityException("cache-frame");
            Profile current=WebViewCompat.getProfile(item.view);
            if(!item.server.profile.equals(current.getName())||current.getCookieManager()!=manager||manager!=item.cookies)
                throw new SecurityException("cache-profile");
            String url=item.view.getUrl();
            if(!TaskPageCookieProof.exactRoute(item.server.origin,item.tab.id,item.tab.spaceId,url))
                throw new SecurityException("cache-route");
            return new TaskPageLiveBroker.Binding(item.server.origin,item.server.profile,item.tab.id,url,item.badgeAccountId,
                item.tab.spaceId,item.generation,manager,taskId);
        }
        private String currentCookieUI(){
            if(!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))return null;
            if(WebViewCompat.getProfile(item.view).getCookieManager()!=manager||manager!=item.cookies)return null;
            String root=item.server.origin+"/";
            return TaskPageCookieProof.current(item.server.origin,manager.getCookie(root),CookieManagerCompat.getCookieInfo(manager,root));
        }
        private <T> T ui(java.util.concurrent.Callable<T> action) throws Exception {
            if(Looper.myLooper()==Looper.getMainLooper())return action.call();
            java.util.concurrent.FutureTask<T> call=new java.util.concurrent.FutureTask<>(action);
            if(cancelled||!handler.post(call))throw new SecurityException("cache-cancelled");
            try{return call.get(2,java.util.concurrent.TimeUnit.SECONDS);}
            finally{call.cancel(false);}
        }
        @Override public TaskPageLiveBroker.Binding capture() throws Exception {
            return ui(()->{if(pendingTaskPage!=this)throw new SecurityException("cache-stale");return captureUI();});
        }
        @Override public String cookie(TaskPageLiveBroker.Binding binding) throws Exception {
            return ui(()->{if(pendingTaskPage!=this||!binding.same(captureUI()))throw new SecurityException("cache-stale");
                String cookie=currentCookieUI();
                if(!initialCookie.equals(cookie))throw new SecurityException("cache-cookie");return cookie;});
        }
        void finish(TaskPageLiveBroker.Result result) {
            try {
                if(pendingTaskPage!=this||!initial.same(captureUI())||!initialCookie.equals(cookie(initial)))return;
                JSONObject message=newMessage("taskPageResult").put("id",requestId);
                if(result!=null)message.put("page",new JSONObject(new String(result.body,java.nio.charset.StandardCharsets.UTF_8))).put("reused",result.reused).put("serverScope",result.serverScope).put("taskId",result.taskId).put("admittedRole",result.admittedRole);
                else message.put("page",JSONObject.NULL);
                reply.postMessage(message.toString());
            }catch(Exception denied){/* fail closed */}
            finally{if(pendingTaskPage==this)pendingTaskPage=null;if(result!=null)java.util.Arrays.fill(result.body,(byte)0);}
        }
    }
    /** Only an already validated visible native tab may request this one fixed selected Messenger history. */
    private final class PendingMessengerHistory implements MessengerHistoryBroker.Host {
        final LiveTab item;
        final CookieManager manager;
        final MessengerHistoryBroker.Binding initial;
        final String initialCookie;
        final long before;
        final JavaScriptReplyProxy reply; final String requestId;
        volatile boolean cancelled;
        PendingMessengerHistory(LiveTab item,JavaScriptReplyProxy reply,String requestId,long before) throws Exception {
            this.item=item;this.reply=reply;this.requestId=requestId;this.before=before;
            manager=WebViewCompat.getProfile(item.view).getCookieManager();
            initial=captureUI();
            initialCookie=currentCookieUI();
            if(initialCookie==null)throw new SecurityException("cache-cookie");
        }
        private MessengerHistoryBroker.Binding captureUI() {
            if(Looper.myLooper()!=Looper.getMainLooper()||cancelled||disposed||bundleFailed||bundledUI==null||badgePaused||preparing||installGuard||
               !item.alive||item.failed||visible!=item||!item.signedIn||!item.knownContext||item.badgeAccountId<=0||
               live.get(item.tab.id)!=item||registry.server(registry.active)!=item.server||item.server.tab(item.tab.id)!=item.tab||
               !item.tab.id.equals(item.server.activeTab)||!validated.contains(item.server.id)||!multiProfile||
               !WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)||!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO)||NativeRegistry.LEGACY.equals(item.server.profile)||
               !item.tab.messenger||item.tab.launcher||item.tab.console)throw new SecurityException("cache-frame");
            Profile current=WebViewCompat.getProfile(item.view);
            if(!item.server.profile.equals(current.getName())||current.getCookieManager()!=manager||manager!=item.cookies)
                throw new SecurityException("cache-profile");
            String url=item.view.getUrl();
            if(MessengerHistoryCrypto.channel(item.server.origin,item.tab.id,url)==null)
                throw new SecurityException("cache-route");
            return new MessengerHistoryBroker.Binding(item.server.origin,item.server.profile,item.tab.id,url,item.badgeAccountId,
                item.generation,manager,before);
        }
        private String currentCookieUI(){
            if(!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))return null;
            if(WebViewCompat.getProfile(item.view).getCookieManager()!=manager||manager!=item.cookies)return null;
            String root=item.server.origin+"/";
            return TaskPageCookieProof.current(item.server.origin,manager.getCookie(root),CookieManagerCompat.getCookieInfo(manager,root));
        }
        private <T> T ui(java.util.concurrent.Callable<T> action) throws Exception {
            if(Looper.myLooper()==Looper.getMainLooper())return action.call();
            java.util.concurrent.FutureTask<T> call=new java.util.concurrent.FutureTask<>(action);
            if(cancelled||!handler.post(call))throw new SecurityException("cache-cancelled");
            try{return call.get(2,java.util.concurrent.TimeUnit.SECONDS);}
            finally{call.cancel(false);}
        }
        @Override public MessengerHistoryBroker.Binding capture() throws Exception {
            return ui(()->{if(pendingMessengerHistory!=this)throw new SecurityException("cache-stale");return captureUI();});
        }
        @Override public String cookie(MessengerHistoryBroker.Binding binding) throws Exception {
            return ui(()->{if(pendingMessengerHistory!=this||!binding.same(captureUI()))throw new SecurityException("cache-stale");
                String cookie=currentCookieUI();
                if(!initialCookie.equals(cookie))throw new SecurityException("cache-cookie");return cookie;});
        }
        void finish(MessengerHistoryBroker.Result result) {
            try {
                if(pendingMessengerHistory!=this||!initial.same(captureUI())||!initialCookie.equals(cookie(initial)))return;
                JSONObject message=newMessage("messengerHistoryResult").put("id",requestId);
                if(result!=null)message.put("page",result.page).put("source",result.source).put("serverScope",result.serverScope).put("accountId",result.accountId).put("channelId",result.channelId).put("before",result.before);
                else message.put("page",JSONObject.NULL);
                reply.postMessage(message.toString());
            }catch(Exception denied){/* fail closed */}
            finally{if(pendingMessengerHistory==this)pendingMessengerHistory=null;}
        }
    }
    /** Only an already validated visible native tab may request this joined Messenger list. */
    private final class PendingMessengerMemberList implements MessengerMemberListBroker.Host {
        final LiveTab item;
        final CookieManager manager;
        final MessengerMemberListBroker.Binding initial;
        final String initialCookie;
        final JavaScriptReplyProxy reply; final String requestId;
        volatile boolean cancelled;
        PendingMessengerMemberList(LiveTab item,JavaScriptReplyProxy reply,String requestId) throws Exception {
            this.item=item;this.reply=reply;this.requestId=requestId;
            manager=WebViewCompat.getProfile(item.view).getCookieManager();
            initial=captureUI();
            initialCookie=currentCookieUI();
            if(initialCookie==null)throw new SecurityException("cache-cookie");
        }
        private MessengerMemberListBroker.Binding captureUI() {
            if(Looper.myLooper()!=Looper.getMainLooper()||cancelled||disposed||bundleFailed||bundledUI==null||badgePaused||preparing||installGuard||
               !item.alive||item.failed||visible!=item||
               live.get(item.tab.id)!=item||registry.server(registry.active)!=item.server||item.server.tab(item.tab.id)!=item.tab||
               !item.tab.id.equals(item.server.activeTab)||!validated.contains(item.server.id)||!multiProfile||
               !WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)||!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO)||NativeRegistry.LEGACY.equals(item.server.profile)||
               !item.tab.messenger||item.tab.launcher||item.tab.console)throw new SecurityException("cache-frame");
            Profile current=WebViewCompat.getProfile(item.view);
            if(!item.server.profile.equals(current.getName())||current.getCookieManager()!=manager||manager!=item.cookies)
                throw new SecurityException("cache-profile");
            String url=item.view.getUrl();
            if(!MessengerMemberListCrypto.frame(item.server.origin,item.tab.id,url))
                throw new SecurityException("cache-route");
            return new MessengerMemberListBroker.Binding(item.server.origin,item.server.profile,item.tab.id,url,item.signedIn?item.badgeAccountId:0,
                item.generation,manager);
        }
        private String currentCookieUI(){
            if(!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))return null;
            if(WebViewCompat.getProfile(item.view).getCookieManager()!=manager||manager!=item.cookies)return null;
            String root=item.server.origin+"/";
            return TaskPageCookieProof.current(item.server.origin,manager.getCookie(root),CookieManagerCompat.getCookieInfo(manager,root));
        }
        private <T> T ui(java.util.concurrent.Callable<T> action) throws Exception {
            if(Looper.myLooper()==Looper.getMainLooper())return action.call();
            java.util.concurrent.FutureTask<T> call=new java.util.concurrent.FutureTask<>(action);
            if(cancelled||!handler.post(call))throw new SecurityException("cache-cancelled");
            try{return call.get(2,java.util.concurrent.TimeUnit.SECONDS);}
            finally{call.cancel(false);}
        }
        @Override public MessengerMemberListBroker.Binding capture() throws Exception {
            return ui(()->{if(pendingMessengerMemberList!=this)throw new SecurityException("cache-stale");return captureUI();});
        }
        @Override public String cookie(MessengerMemberListBroker.Binding binding) throws Exception {
            return ui(()->{if(pendingMessengerMemberList!=this||!binding.same(captureUI()))throw new SecurityException("cache-stale");
                String cookie=currentCookieUI();
                if(!initialCookie.equals(cookie))throw new SecurityException("cache-cookie");return cookie;});
        }
        void finish(MessengerMemberListBroker.Result result) {
            try {
                if(pendingMessengerMemberList!=this||!initial.same(captureUI())||!initialCookie.equals(cookie(initial)))return;
                JSONObject message=newMessage("messengerMemberListResult").put("id",requestId);
                if(result!=null)message.put("channels",result.channels).put("source",result.source).put("serverScope",result.serverScope).put("accountId",result.accountId);
                else message.put("channels",JSONObject.NULL);
                reply.postMessage(message.toString());
            }catch(Exception denied){/* fail closed */}
            finally{if(pendingMessengerMemberList==this)pendingMessengerMemberList=null;}
        }
    }
    /** Only an already validated visible native tab may request this fixed Messenger discussion first page. */
    private final class PendingMessengerDiscussionPage implements MessengerDiscussionPageBroker.Host {
        final LiveTab item;
        final CookieManager manager;
        final MessengerDiscussionPageBroker.Binding initial;
        final String initialCookie;
        final JavaScriptReplyProxy reply; final String requestId; final boolean unreadOnly;
        volatile boolean cancelled;
        PendingMessengerDiscussionPage(LiveTab item,JavaScriptReplyProxy reply,String requestId,boolean unreadOnly) throws Exception {
            this.item=item;this.reply=reply;this.requestId=requestId;this.unreadOnly=unreadOnly;
            manager=WebViewCompat.getProfile(item.view).getCookieManager();
            initial=captureUI();
            initialCookie=currentCookieUI();
            if(initialCookie==null)throw new SecurityException("cache-cookie");
        }
        private MessengerDiscussionPageBroker.Binding captureUI() {
            if(Looper.myLooper()!=Looper.getMainLooper()||cancelled||disposed||bundleFailed||bundledUI==null||badgePaused||preparing||installGuard||
               !item.alive||item.failed||visible!=item||!item.signedIn||!item.knownContext||item.badgeAccountId<=0||
               live.get(item.tab.id)!=item||registry.server(registry.active)!=item.server||item.server.tab(item.tab.id)!=item.tab||
               !item.tab.id.equals(item.server.activeTab)||!validated.contains(item.server.id)||!multiProfile||
               !WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)||!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO)||NativeRegistry.LEGACY.equals(item.server.profile)||
               !item.tab.messenger||item.tab.launcher||item.tab.console)throw new SecurityException("cache-frame");
            Profile current=WebViewCompat.getProfile(item.view);
            if(!item.server.profile.equals(current.getName())||current.getCookieManager()!=manager||manager!=item.cookies)
                throw new SecurityException("cache-profile");
            String url=item.view.getUrl();
            if(!MessengerDiscussionPageCrypto.frame(item.server.origin,item.tab.id,url))
                throw new SecurityException("cache-route");
            return new MessengerDiscussionPageBroker.Binding(item.server.origin,item.server.profile,item.tab.id,url,item.badgeAccountId,
                item.generation,manager,unreadOnly);
        }
        private String currentCookieUI(){
            if(!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))return null;
            if(WebViewCompat.getProfile(item.view).getCookieManager()!=manager||manager!=item.cookies)return null;
            String root=item.server.origin+"/";
            return TaskPageCookieProof.current(item.server.origin,manager.getCookie(root),CookieManagerCompat.getCookieInfo(manager,root));
        }
        private <T> T ui(java.util.concurrent.Callable<T> action) throws Exception {
            if(Looper.myLooper()==Looper.getMainLooper())return action.call();
            java.util.concurrent.FutureTask<T> call=new java.util.concurrent.FutureTask<>(action);
            if(cancelled||!handler.post(call))throw new SecurityException("cache-cancelled");
            try{return call.get(2,java.util.concurrent.TimeUnit.SECONDS);}
            finally{call.cancel(false);}
        }
        @Override public MessengerDiscussionPageBroker.Binding capture() throws Exception {
            return ui(()->{if(pendingMessengerDiscussionPage!=this)throw new SecurityException("cache-stale");return captureUI();});
        }
        @Override public String cookie(MessengerDiscussionPageBroker.Binding binding) throws Exception {
            return ui(()->{if(pendingMessengerDiscussionPage!=this||!binding.same(captureUI()))throw new SecurityException("cache-stale");
                String cookie=currentCookieUI();
                if(!initialCookie.equals(cookie))throw new SecurityException("cache-cookie");return cookie;});
        }
        void finish(MessengerDiscussionPageBroker.Result result) {
            try {
                if(pendingMessengerDiscussionPage!=this||!initial.same(captureUI())||!initialCookie.equals(cookie(initial)))return;
                JSONObject message=newMessage("messengerDiscussionResult").put("id",requestId);
                if(result!=null)message.put("page",result.page).put("source",result.source).put("serverScope",result.serverScope).put("accountId",result.accountId).put("unreadOnly",result.unreadOnly);
                else message.put("page",JSONObject.NULL);
                reply.postMessage(message.toString());
            }catch(Exception denied){/* fail closed */}
            finally{if(pendingMessengerDiscussionPage==this)pendingMessengerDiscussionPage=null;}
        }
    }
    /** Only an already validated visible native tab may request this fixed personal Workspace representation. */
    private final class PendingWorkspacePersonalPage implements WorkspacePersonalPageBroker.Host {
        final LiveTab item;
        final CookieManager manager;
        final WorkspacePersonalPageBroker.Binding initial;
        final String initialCookie;
        final JavaScriptReplyProxy reply; final String requestId;final WorkspacePersonalPageCrypto.Lane lane;
        volatile boolean cancelled;
        PendingWorkspacePersonalPage(LiveTab item,JavaScriptReplyProxy reply,String requestId,WorkspacePersonalPageCrypto.Lane lane) throws Exception {
            this.item=item;this.reply=reply;this.requestId=requestId;this.lane=lane;
            manager=WebViewCompat.getProfile(item.view).getCookieManager();
            initial=captureUI();
            initialCookie=currentCookieUI();
            if(initialCookie==null)throw new SecurityException("cache-cookie");
        }
        private WorkspacePersonalPageBroker.Binding captureUI() {
            if(Looper.myLooper()!=Looper.getMainLooper()||cancelled||disposed||bundleFailed||bundledUI==null||badgePaused||preparing||installGuard||
               !item.alive||item.failed||visible!=item||
               live.get(item.tab.id)!=item||registry.server(registry.active)!=item.server||item.server.tab(item.tab.id)!=item.tab||
               !item.tab.id.equals(item.server.activeTab)||!validated.contains(item.server.id)||!multiProfile||
               !WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)||!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO)||NativeRegistry.LEGACY.equals(item.server.profile)||
               item.tab.messenger||item.tab.launcher||item.tab.console)throw new SecurityException("cache-frame");
            Profile current=WebViewCompat.getProfile(item.view);
            if(!item.server.profile.equals(current.getName())||current.getCookieManager()!=manager||manager!=item.cookies)
                throw new SecurityException("cache-profile");
            String url=item.view.getUrl();
            if(!WorkspacePersonalPageCrypto.frame(item.server.origin,item.tab.id,url))
                throw new SecurityException("cache-route");
            return new WorkspacePersonalPageBroker.Binding(item.server.origin,item.server.profile,item.tab.id,url,item.signedIn?item.badgeAccountId:0,
                item.generation,manager,lane);
        }
        private String currentCookieUI(){
            if(!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))return null;
            if(WebViewCompat.getProfile(item.view).getCookieManager()!=manager||manager!=item.cookies)return null;
            String root=item.server.origin+"/";
            return TaskPageCookieProof.current(item.server.origin,manager.getCookie(root),CookieManagerCompat.getCookieInfo(manager,root));
        }
        private <T> T ui(java.util.concurrent.Callable<T> action) throws Exception {
            if(Looper.myLooper()==Looper.getMainLooper())return action.call();
            java.util.concurrent.FutureTask<T> call=new java.util.concurrent.FutureTask<>(action);
            if(cancelled||!handler.post(call))throw new SecurityException("cache-cancelled");
            try{return call.get(2,java.util.concurrent.TimeUnit.SECONDS);}
            finally{call.cancel(false);}
        }
        @Override public WorkspacePersonalPageBroker.Binding capture() throws Exception {
            return ui(()->{if(pendingWorkspacePersonalPage!=this)throw new SecurityException("cache-stale");return captureUI();});
        }
        @Override public String cookie(WorkspacePersonalPageBroker.Binding binding) throws Exception {
            return ui(()->{if(pendingWorkspacePersonalPage!=this||!binding.same(captureUI()))throw new SecurityException("cache-stale");
                String cookie=currentCookieUI();
                if(!initialCookie.equals(cookie))throw new SecurityException("cache-cookie");return cookie;});
        }
        void finish(WorkspacePersonalPageBroker.Result result) {
            try {
                if(pendingWorkspacePersonalPage!=this||!initial.same(captureUI())||!initialCookie.equals(cookie(initial)))return;
                JSONObject message=newMessage("workspacePersonalPageResult").put("id",requestId);
                if(result!=null)message.put("page",result.page).put("route",result.route).put("source",result.source).put("serverScope",result.serverScope).put("accountId",result.accountId);
                else message.put("page",JSONObject.NULL);
                reply.postMessage(message.toString());
            }catch(Exception denied){/* fail closed */}
            finally{if(pendingWorkspacePersonalPage==this)pendingWorkspacePersonalPage=null;}
        }
    }
    private void cancelTaskPage(LiveTab item){
        cancelLibraryPage(item);
        if(pendingTaskPage!=null&&(item==null||pendingTaskPage.item==item))pendingTaskPage.cancelled=true;
        if(pendingMessengerHistory!=null&&(item==null||pendingMessengerHistory.item==item))pendingMessengerHistory.cancelled=true;
        if(pendingMessengerMemberList!=null&&(item==null||pendingMessengerMemberList.item==item))pendingMessengerMemberList.cancelled=true;
        if(pendingMessengerDiscussionPage!=null&&(item==null||pendingMessengerDiscussionPage.item==item))pendingMessengerDiscussionPage.cancelled=true;
        if(pendingWorkspacePersonalPage!=null&&(item==null||pendingWorkspacePersonalPage.item==item))pendingWorkspacePersonalPage.cancelled=true;
    }
    private void invalidateTaskPageCache(){
        invalidateLibraryPageCache();
        cancelTaskPage(null);if(taskPageExecutor==null)return;
        try{taskPageExecutor.execute(()->{boolean tasks=false,history=false,olderHistory=false,list=false,personal=false,discussions=false;try{tasks=new AndroidTaskPageStore(getApplicationContext()).invalidateAll();}catch(Exception ignored){}try{history=new AndroidMessengerHistoryStore(getApplicationContext()).invalidateAll();}catch(Exception ignored){}try{olderHistory=new AndroidMessengerOlderHistoryStore(getApplicationContext()).invalidateAll();}catch(Exception ignored){}try{list=new AndroidMessengerMemberListStore(getApplicationContext()).invalidateAll();}catch(Exception ignored){}try{personal=new AndroidWorkspacePersonalPageStore(getApplicationContext()).invalidateAll();}catch(Exception ignored){}try{discussions=new AndroidMessengerDiscussionPageStore(getApplicationContext()).invalidateAll();}catch(Exception ignored){}if(!tasks||!history||!olderHistory||!list||!personal||!discussions)taskPageCacheFailed=true;});}catch(Exception denied){taskPageCacheFailed=true;}
    }
    private void handleTaskPage(LiveTab item,String data,JavaScriptReplyProxy reply){
        if(!(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)||taskPageExecutor==null||taskPageCacheFailed||data==null||data.length()>128||pendingTaskPage!=null||pendingMessengerHistory!=null||pendingMessengerMemberList!=null||pendingMessengerDiscussionPage!=null||pendingWorkspacePersonalPage!=null)return;
        try{
            JSONObject request=new JSONObject(data);String id=request.optString("id");
            if(!TaskPageRepresentation.uuid(id))return;
            String action=request.optString("action");long taskId=0;
            if("readDetail".equals(action)){Object raw=request.opt("taskId");if(request.length()!=3||!(raw instanceof Integer||raw instanceof Long)||!TaskPageRepresentation.positive(((Number)raw).longValue()))return;taskId=((Number)raw).longValue();}else if(!"read".equals(action)||request.length()!=2)return;
            PendingTaskPage pending=new PendingTaskPage(item,reply,id,taskId);pendingTaskPage=pending;
            taskPageExecutor.execute(()->{
                TaskPageLiveBroker.Result result=null;
                try{if(!pending.cancelled&&!taskPageCacheFailed)result=new TaskPageLiveBroker(pending,new AndroidTaskPageValidator(),
                    new TaskPageHttpsTransport(),new AndroidTaskPageStore(getApplicationContext())).read();}
                catch(Exception denied){/* fail closed */}
                TaskPageLiveBroker.Result completed=result;
                if(!handler.post(()->pending.finish(completed))&&completed!=null)java.util.Arrays.fill(completed.body,(byte)0);
            });
        }catch(Exception denied){if(pendingTaskPage!=null&&pendingTaskPage.item==item)pendingTaskPage=null;}
    }

    private void handleMessengerHistory(LiveTab item,String data,JavaScriptReplyProxy reply){
        if(!(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)||taskPageExecutor==null||taskPageCacheFailed||data==null||data.length()>128||pendingTaskPage!=null||pendingMessengerHistory!=null||pendingMessengerMemberList!=null||pendingMessengerDiscussionPage!=null||pendingWorkspacePersonalPage!=null)return;
        try{
            JSONObject request=new JSONObject(data);String id=request.optString("id");
            if(!TaskPageRepresentation.uuid(id))return;
            String action=request.optString("action");long before=0;if("readOlder".equals(action)){Object raw=request.opt("before");if(request.length()!=3||!(raw instanceof Integer||raw instanceof Long)||!TaskPageRepresentation.positive(((Number)raw).longValue()))return;before=((Number)raw).longValue();}else if(!"read".equals(action)||request.length()!=2)return;
            PendingMessengerHistory pending=new PendingMessengerHistory(item,reply,id,before);pendingMessengerHistory=pending;
            taskPageExecutor.execute(()->{
                MessengerHistoryBroker.Result result=null;
                try{if(!pending.cancelled&&!taskPageCacheFailed)result=new MessengerHistoryBroker(pending,new MessengerHistoryHttpsTransport(),(pending.before>0?new AndroidMessengerOlderHistoryStore(getApplicationContext()):new AndroidMessengerHistoryStore(getApplicationContext()))).read();}catch(Exception denied){}
                MessengerHistoryBroker.Result completed=result;handler.post(()->pending.finish(completed));
            });
        }catch(Exception denied){if(pendingMessengerHistory!=null&&pendingMessengerHistory.item==item)pendingMessengerHistory=null;}
    }

    private void handleMessengerMemberList(LiveTab item,String data,JavaScriptReplyProxy reply){
        if(!(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)||taskPageExecutor==null||taskPageCacheFailed||data==null||data.length()>128||pendingTaskPage!=null||pendingMessengerHistory!=null||pendingMessengerMemberList!=null||pendingMessengerDiscussionPage!=null||pendingWorkspacePersonalPage!=null)return;
        try{
            JSONObject request=new JSONObject(data);String id=request.optString("id");
            if(request.length()!=2||!"read".equals(request.optString("action"))||!TaskPageRepresentation.uuid(id))return;
            PendingMessengerMemberList pending=new PendingMessengerMemberList(item,reply,id);pendingMessengerMemberList=pending;
            taskPageExecutor.execute(()->{
                MessengerMemberListBroker.Result result=null;
                try{if(!pending.cancelled&&!taskPageCacheFailed)result=new MessengerMemberListBroker(pending,new MessengerMemberListHttpsTransport(),new AndroidMessengerMemberListStore(getApplicationContext())).read();}catch(Exception denied){}
                MessengerMemberListBroker.Result completed=result;handler.post(()->pending.finish(completed));
            });
        }catch(Exception denied){if(pendingMessengerMemberList!=null&&pendingMessengerMemberList.item==item)pendingMessengerMemberList=null;}
    }

    private void handleMessengerDiscussionPage(LiveTab item,String data,JavaScriptReplyProxy reply){
        if(data==null||data.length()>128)return;
        try{
            JSONObject request=new JSONObject(data);String id=request.optString("id");
            if(request.length()!=3||!"read".equals(request.optString("action"))||!TaskPageRepresentation.uuid(id)||!(request.opt("unreadOnly") instanceof Boolean))return;
            if(!(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)||taskPageExecutor==null||taskPageCacheFailed||pendingTaskPage!=null||pendingMessengerHistory!=null||pendingMessengerMemberList!=null||pendingMessengerDiscussionPage!=null||pendingWorkspacePersonalPage!=null){reply.postMessage(newMessage("messengerDiscussionResult").put("id",id).put("page",JSONObject.NULL).toString());return;}
            PendingMessengerDiscussionPage pending=new PendingMessengerDiscussionPage(item,reply,id,request.getBoolean("unreadOnly"));pendingMessengerDiscussionPage=pending;
            taskPageExecutor.execute(()->{
                MessengerDiscussionPageBroker.Result result=null;
                try{if(!pending.cancelled&&!taskPageCacheFailed)result=new MessengerDiscussionPageBroker(pending,new MessengerDiscussionPageHttpsTransport(),new AndroidMessengerDiscussionPageStore(getApplicationContext())).read();}catch(Exception denied){}
                MessengerDiscussionPageBroker.Result completed=result;handler.post(()->pending.finish(completed));
            });
        }catch(Exception denied){if(pendingMessengerDiscussionPage!=null&&pendingMessengerDiscussionPage.item==item)pendingMessengerDiscussionPage=null;}
    }

    private final ExecutorService libraryPageExecutor=(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)?Executors.newSingleThreadExecutor():null;
    private PendingLibraryPage pendingLibraryPage;
    private volatile boolean libraryPageCacheFailed;

    /** Only the validated visible native Workspace tab and a closed lane may request this representation. */
    private final class PendingLibraryPage implements LibraryPageLiveBroker.Host {
        final LiveTab item;
        final CookieManager manager;
        final LibraryPageLiveBroker.Binding initial;
        final String initialCookie;
        final LibraryPageRepresentation.Lane lane;
        final JavaScriptReplyProxy reply; final String requestId;
        volatile boolean cancelled;
        PendingLibraryPage(LiveTab item,JavaScriptReplyProxy reply,String requestId,LibraryPageRepresentation.Lane lane) throws Exception {
            this.item=item;this.reply=reply;this.requestId=requestId;this.lane=lane;
            manager=WebViewCompat.getProfile(item.view).getCookieManager();
            initial=captureUI();
            initialCookie=currentCookieUI();
            if(initialCookie==null)throw new SecurityException("cache-cookie");
        }
        private LibraryPageLiveBroker.Binding captureUI() {
            if(Looper.myLooper()!=Looper.getMainLooper()||cancelled||disposed||bundleFailed||bundledUI==null||badgePaused||preparing||installGuard||
               !item.alive||item.failed||visible!=item||!item.signedIn||!item.knownContext||item.badgeAccountId<=0||
               live.get(item.tab.id)!=item||registry.server(registry.active)!=item.server||item.server.tab(item.tab.id)!=item.tab||
               !item.tab.id.equals(item.server.activeTab)||!validated.contains(item.server.id)||!multiProfile||
               !WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)||!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO)||NativeRegistry.LEGACY.equals(item.server.profile)||
               item.tab.directory||item.tab.launcher||item.tab.messenger||item.tab.console)throw new SecurityException("cache-frame");
            Profile current=WebViewCompat.getProfile(item.view);
            if(!item.server.profile.equals(current.getName())||current.getCookieManager()!=manager||manager!=item.cookies)
                throw new SecurityException("cache-profile");
            String url=item.view.getUrl();

            return new LibraryPageLiveBroker.Binding(item.server.origin,item.server.profile,item.tab.id,url,item.badgeAccountId,
                item.tab.spaceId,item.generation,manager,lane);
        }
        private String currentCookieUI(){
            if(!WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))return null;
            if(WebViewCompat.getProfile(item.view).getCookieManager()!=manager||manager!=item.cookies)return null;
            String root=item.server.origin+"/";
            return TaskPageCookieProof.current(item.server.origin,manager.getCookie(root),CookieManagerCompat.getCookieInfo(manager,root));
        }
        private <T> T ui(java.util.concurrent.Callable<T> action) throws Exception {
            if(Looper.myLooper()==Looper.getMainLooper())return action.call();
            java.util.concurrent.FutureTask<T> call=new java.util.concurrent.FutureTask<>(action);
            if(cancelled||!handler.post(call))throw new SecurityException("cache-cancelled");
            try{return call.get(2,java.util.concurrent.TimeUnit.SECONDS);}
            finally{call.cancel(false);}
        }
        @Override public LibraryPageLiveBroker.Binding capture() throws Exception {
            return ui(()->{if(pendingLibraryPage!=this)throw new SecurityException("cache-stale");return captureUI();});
        }
        @Override public String cookie(LibraryPageLiveBroker.Binding binding) throws Exception {
            return ui(()->{if(pendingLibraryPage!=this||!binding.same(captureUI()))throw new SecurityException("cache-stale");
                String cookie=currentCookieUI();
                if(!initialCookie.equals(cookie))throw new SecurityException("cache-cookie");return cookie;});
        }
        void finish(LibraryPageLiveBroker.Result result) {
            try {
                if(pendingLibraryPage!=this||!initial.same(captureUI())||!initialCookie.equals(cookie(initial)))return;
                JSONObject message=newMessage("libraryPageResult").put("id",requestId);
                if(result!=null)message.put("page",new JSONObject(new String(result.body,java.nio.charset.StandardCharsets.UTF_8))).put("reused",result.reused).put("serverScope",result.serverScope).put("route",result.route);
                else message.put("page",JSONObject.NULL);
                reply.postMessage(message.toString());
            }catch(Exception denied){/* fail closed */}
            finally{if(pendingLibraryPage==this)pendingLibraryPage=null;if(result!=null)java.util.Arrays.fill(result.body,(byte)0);}
        }
    }
    private void cancelLibraryPage(LiveTab item){
        if(pendingLibraryPage!=null&&(item==null||pendingLibraryPage.item==item))pendingLibraryPage.cancelled=true;
    }
    private void invalidateLibraryPageCache(){
        cancelLibraryPage(null);if(libraryPageExecutor==null)return;
        try{libraryPageExecutor.execute(()->{try{if(!new AndroidLibraryPageStore(getApplicationContext()).invalidateAll())libraryPageCacheFailed=true;}catch(Exception denied){libraryPageCacheFailed=true;}});}catch(Exception denied){libraryPageCacheFailed=true;}
    }
    private void handleLibraryPage(LiveTab item,String data,JavaScriptReplyProxy reply){
        if(!(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)||libraryPageExecutor==null||libraryPageCacheFailed||data==null||data.length()>128||pendingLibraryPage!=null)return;
        try{
            JSONObject request=new JSONObject(data);String id=request.optString("id");
            if(request.length()!=2||!LibraryPageRepresentation.uuid(id))return;
            String action=request.optString("action");LibraryPageRepresentation.Lane lane="read".equals(action)?LibraryPageRepresentation.Lane.SELECTION:"readTree".equals(action)?LibraryPageRepresentation.Lane.TREE:"readEditable".equals(action)?LibraryPageRepresentation.Lane.EDITABLE:"readBoard".equals(action)?LibraryPageRepresentation.Lane.BOARD:null;if(lane==null)return;
            PendingLibraryPage pending=new PendingLibraryPage(item,reply,id,lane);pendingLibraryPage=pending;
            libraryPageExecutor.execute(()->{
                LibraryPageLiveBroker.Result result=null;
                try{if(!pending.cancelled&&!libraryPageCacheFailed)result=new LibraryPageLiveBroker(pending,new AndroidLibraryPageValidator(),
                    new LibraryPageHttpsTransport(),new AndroidLibraryPageStore(getApplicationContext())).read();}
                catch(Exception denied){/* fail closed */}
                LibraryPageLiveBroker.Result completed=result;
                if(!handler.post(()->pending.finish(completed))&&completed!=null)java.util.Arrays.fill(completed.body,(byte)0);
            });
        }catch(Exception denied){if(pendingLibraryPage!=null&&pendingLibraryPage.item==item)pendingLibraryPage=null;}
    }

    private void handleWorkspacePersonalPage(LiveTab item,String data,JavaScriptReplyProxy reply,WorkspacePersonalPageCrypto.Lane lane){
        if(data==null||data.length()>128)return;
        String id=null;
        try{
            JSONObject request=new JSONObject(data);id=request.optString("id");
            if(request.length()!=2||!"read".equals(request.optString("action"))||!TaskPageRepresentation.uuid(id))return;
            if(!(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)||taskPageExecutor==null||taskPageCacheFailed||pendingTaskPage!=null||pendingMessengerHistory!=null||pendingMessengerMemberList!=null||pendingMessengerDiscussionPage!=null||pendingWorkspacePersonalPage!=null){
                reply.postMessage(newMessage("workspacePersonalPageResult").put("id",id).put("page",JSONObject.NULL).toString());return;
            }
            PendingWorkspacePersonalPage pending=new PendingWorkspacePersonalPage(item,reply,id,lane);pendingWorkspacePersonalPage=pending;
            taskPageExecutor.execute(()->{
                WorkspacePersonalPageBroker.Result result=null;
                try{if(!pending.cancelled&&!taskPageCacheFailed)result=new WorkspacePersonalPageBroker(pending,new WorkspacePersonalPageHttpsTransport(),new AndroidWorkspacePersonalPageStore(getApplicationContext())).read();}catch(Exception denied){}
                WorkspacePersonalPageBroker.Result completed=result;handler.post(()->pending.finish(completed));
            });
        }catch(Exception denied){if(pendingWorkspacePersonalPage!=null&&pendingWorkspacePersonalPage.item==item)pendingWorkspacePersonalPage=null;
            if(TaskPageRepresentation.uuid(id))try{reply.postMessage(newMessage("workspacePersonalPageResult").put("id",id).put("page",JSONObject.NULL).toString());}catch(Exception ignored){}
        }
    }

    private final class LiveTab {
        final NativeRegistry.Server server;
        final NativeRegistry.Tab tab;
        final WebView view;
        final CookieManager cookies;
        volatile boolean alive=true;
        volatile long generation;
        volatile boolean signedIn;
        long badgeAccountId;
        boolean started,failed,knownContext;
        String emojiPNG="";Bitmap emojiBitmap;
        JavaScriptReplyProxy shell,voiceReply;
        String pending;
        Consumer<Boolean> leave;
        LiveTab(NativeRegistry.Server server,NativeRegistry.Tab tab,WebView view,CookieManager cookies){this.server=server;this.tab=tab;this.view=view;this.cookies=cookies;}
        NativeUpdater.Source updateSource() {
            long frame=generation;
            return new NativeUpdater.Source() {
                public String origin(){return server.origin;}
                public CookieManager cookies(){return cookies;}
                public boolean live(){return alive&&!disposed&&generation==frame;}
                public boolean active(){return live()&&signedIn&&visible==LiveTab.this&&!preparing&&validated.contains(server.id)&&ServerAddress.sameOrigin(server.origin,view.getUrl());}
            };
        }
        void invalidate() {
            cancelSave(this);revokeVoice(this);generation++;signedIn=false;badgeAccountId=0;knownContext=false;shell=null;clearEmoji();
            completeLeave(false);
        }
        void clearEmoji(){emojiPNG="";emojiBitmap=null;}
        void completeLeave(boolean result) {
            Consumer<Boolean> callback=leave;leave=null;pending=null;
            if(callback!=null)callback.accept(result);
        }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        if(BuildConfig.BUNDLED_UI)try{bundledUI=new NativeUIAssets(getAssets());}catch(Exception error){bundleFailed=true;TextView message=new TextView(this);message.setText("Не удалось проверить ресурсы приложения. Переустановите Phara.");setContentView(message);return;}
        // Observe the existing installation before querying any WebView feature or creating a view.
        boolean previous=new File(getApplicationInfo().dataDir,"app_webview").isDirectory();
        registry=new NativeRegistry(getSharedPreferences("native-servers",MODE_PRIVATE),previous);
        updater=new NativeUpdater(this);
        multiProfile=WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE);
        retryProfileDeletion();
        if(registry.legacyClearPending)clearLegacy();
        WebView.setWebContentsDebuggingEnabled(false);
        LinearLayout root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);root.setBackgroundColor(BACKGROUND);
        ViewCompat.setOnApplyWindowInsetsListener(root,(view,insets)-> {
            androidx.core.graphics.Insets bars=insets.getInsets(WindowInsetsCompat.Type.systemBars()|WindowInsetsCompat.Type.ime());
            if(view.getPaddingLeft()!=bars.left||view.getPaddingTop()!=bars.top||view.getPaddingRight()!=bars.right||view.getPaddingBottom()!=bars.bottom)dismissContextPopup(false);view.setPadding(bars.left,bars.top,bars.right,bars.bottom);return insets;
        });
        appMenu=new ImageButton(this);appMenu.setImageDrawable(new TopBarIcon(TopBarIcon.MENU,TEXT,dp(24)));appMenu.setScaleType(ImageView.ScaleType.CENTER);appMenu.setPadding(0,0,0,0);appMenu.setBackgroundColor(Color.TRANSPARENT);appMenu.setContentDescription("Меню приложения");appMenu.setTooltipText("Меню приложения");appMenu.setFocusableInTouchMode(true);
        plus=button("+","Новая вкладка");
        tabs=new LinearLayout(this);tabs.setGravity(Gravity.CENTER_VERTICAL);tabs.setPadding(dp(4),0,dp(4),0);
        tabScroll=new HorizontalScrollView(this);tabScroll.setHorizontalScrollBarEnabled(false);tabScroll.setHorizontalFadingEdgeEnabled(true);tabScroll.setFadingEdgeLength(dp(10));tabScroll.setBackgroundColor(BAR);tabScroll.addView(tabs,new FrameLayout.LayoutParams(-2,-2));
        tabBar=new LinearLayout(this);tabBar.setGravity(Gravity.CENTER_VERTICAL);tabBar.setBackgroundColor(BAR);tabBar.addView(appMenu,new LinearLayout.LayoutParams(dp(44),dp(44)));tabBar.addView(tabScroll,new LinearLayout.LayoutParams(0,dp(44)));tabBar.addView(plus,new LinearLayout.LayoutParams(dp(44),dp(44)));
        root.addView(tabBar,new LinearLayout.LayoutParams(-1,dp(44)));tabBar.addOnLayoutChangeListener((v,l,t,r,b,oldL,oldT,oldR,oldB)->{if(l!=oldL||t!=oldT||r!=oldR||b!=oldB)dismissContextPopup(false);if(r-l!=oldR-oldL)layoutTopTabs();});
        View divider=new View(this);divider.setBackgroundColor(EDGE);root.addView(divider,new LinearLayout.LayoutParams(-1,dp(1)));
        content=new FrameLayout(this);root.addView(content,new LinearLayout.LayoutParams(-1,0,1));setContentView(root);
        // Taking touch-mode focus on ACTION_UP can consume the first Button click.
        // Take it on DOWN instead; keep standard press/cancel/click and Back/keyboard anchor focus.
        appMenu.setOnTouchListener((v,event)->{if(event.getActionMasked()==MotionEvent.ACTION_DOWN&&!v.hasFocus())v.requestFocus();return false;});
        appMenu.setOnClickListener(v->showApplicationMenu());plus.setOnClickListener(v->newTab());
        NativeRegistry.Server selected=registry.server(registry.active);
        if(selected==null)chooser();else selectServer(selected);
    }
    private int dp(int value){return Math.round(value*getResources().getDisplayMetrics().density);}
    private Button button(String text,String description){Button b=new Button(this);b.setText(text);b.setContentDescription(description);b.setAllCaps(false);b.setTextColor(TEXT);b.setBackgroundColor(Color.TRANSPARENT);b.setPadding(dp(7),0,dp(7),0);b.setMinWidth(0);b.setMinimumWidth(0);return b;}
    private void toast(String message){if(!disposed)Toast.makeText(this,message,Toast.LENGTH_LONG).show();}
    private void save(){if(!registry.save())toast("Не удалось записать список серверов.");}
    private boolean supported(NativeRegistry.Server server){return NativeProtocol.profileSupported(multiProfile,server.origin,server.profile);}
    private void detachVisible(){dismissContextPopup(false);if(visible!=null){cancelSave(visible);revokeVoice(visible);content.removeView(visible.view);visible.view.onPause();visible=null;}content.removeAllViews();}
    private void screen(String message,String label,Runnable retry){
        detachVisible();LinearLayout box=new LinearLayout(this);box.setOrientation(LinearLayout.VERTICAL);box.setGravity(Gravity.CENTER);box.setPadding(dp(24),dp(24),dp(24),dp(24));
        TextView text=new TextView(this);text.setTextColor(TEXT);text.setTextSize(18);text.setGravity(Gravity.CENTER);text.setText(message);box.addView(text,new LinearLayout.LayoutParams(-1,-2));
        if(retry!=null){Button b=button(label,label);b.setTextColor(ACCENT);b.setOnClickListener(v->retry.run());box.addView(b,new LinearLayout.LayoutParams(-1,dp(50)));}
        content.addView(box,new FrameLayout.LayoutParams(-1,-1));renderToolbar();
    }
    private void chooser(){registry.active=null;screen("Выберите или добавьте сервер Phara","Добавить сервер",this::promptServer);save();}
    private String badgeCookie(LiveTab item){try{return item.alive?NativeProtocol.sessionCookie(item.cookies.getCookie(item.server.origin)):null;}catch(Exception ignored){return null;}}
    private void clearBadges(){badgeGeneration++;badgeScope="";badgeScopeCookie="";badgeAccount=0;badgeServices=0;badgeCache.clear();handler.removeCallbacks(badgeExpiry);}
    private boolean syncBadgeScope(){
        NativeRegistry.Server server=registry==null?null:registry.server(registry.active);LiveTab active=visible;
        long account=active==null?0:active.badgeAccountId;int services=0;String cookie=active==null?null:badgeCookie(active);
        if(!badgePaused&&!disposed&&server!=null&&validated.contains(server.id)&&active!=null&&active.server==server&&active.alive&&active.signedIn&&!active.failed&&account>0&&cookie!=null){
            for(LiveTab item:live.values())if(item.server==server&&item.alive&&item.signedIn&&!item.failed&&item.badgeAccountId==account&&!item.tab.launcher&&!item.tab.console)services|=item.tab.messenger?UnreadBadges.MESSENGER:UnreadBadges.WORKSPACE;
        }
        String scope=services==0?"":server.id+":"+server.origin+":"+server.profile+":"+account;
        boolean same=scope.equals(badgeScope)&&(scope.isEmpty()||badgeScopeCookie.equals(cookie));
        if(same&&services==badgeServices)return false;
        if(!same)clearBadges();else badgeGeneration++;
        badgeScope=scope;badgeScopeCookie=scope.isEmpty()?"":cookie;badgeAccount=account;badgeServices=services;badgeCache.services(services);scheduleBadgeExpiry();
        if(services!=0){handler.removeCallbacks(badgeTick);handler.post(badgeTick);}
        return true;
    }
    private void expireBadges(){if(!disposed&&!badgePaused){if(badgeCache.expire(android.os.SystemClock.elapsedRealtime()))renderToolbar();scheduleBadgeExpiry();}}
    private void scheduleBadgeExpiry(){handler.removeCallbacks(badgeExpiry);long delay=badgeCache.nextExpiry(android.os.SystemClock.elapsedRealtime());if(delay!=Long.MAX_VALUE&&!disposed&&!badgePaused)handler.postDelayed(badgeExpiry,delay);}
    private void wakeBadges(){if(badgeWakePending||badgePaused||disposed)return;badgeWakePending=true;handler.postDelayed(()->{badgeWakePending=false;lastBadgeWake=android.os.SystemClock.elapsedRealtime();refreshBadges();},Math.max(0,2000-(android.os.SystemClock.elapsedRealtime()-lastBadgeWake)));}
    private void refreshBadges(){
        boolean scopeChanged=syncBadgeScope();
        boolean expired=badgeCache.expire(android.os.SystemClock.elapsedRealtime());
        if(scopeChanged||expired)renderToolbar();
        if(badgePending||badgeScope.isEmpty()||visible==null)return;
        LiveTab source=visible;String origin=source.server.origin,cookie=badgeCookie(source);if(cookie==null)return;
        long generation=badgeGeneration,account=badgeAccount;int services=badgeServices;badgePending=true;
        badgeExecutor.execute(()->{
            long workspace=(services&UnreadBadges.WORKSPACE)!=0?UnreadBadges.fetch(origin,cookie,account,UnreadBadges.WORKSPACE):UnreadBadges.TEMPORARY;
            long messenger=workspace!=UnreadBadges.DENIED&&(services&UnreadBadges.MESSENGER)!=0?UnreadBadges.fetch(origin,cookie,account,UnreadBadges.MESSENGER):UnreadBadges.TEMPORARY;
            handler.post(()->{badgePending=false;if(disposed||badgePaused)return;syncBadgeScope();
                if(generation!=badgeGeneration||visible==null||!cookie.equals(badgeCookie(visible))){renderToolbar();wakeBadges();return;}
                long now=android.os.SystemClock.elapsedRealtime();
                if(workspace==UnreadBadges.DENIED||messenger==UnreadBadges.DENIED){badgeCache.clear();badgeCache.services(badgeServices);scheduleBadgeExpiry();renderToolbar();return;}
                boolean changed=badgeCache.expire(now);changed|=badgeCache.apply(UnreadBadges.WORKSPACE,workspace,now);changed|=badgeCache.apply(UnreadBadges.MESSENGER,messenger,now);scheduleBadgeExpiry();if(changed)renderToolbar();
            });
        });
    }
    private long tabUnread(LiveTab item){
        if(item==null||visible==null||item.server!=visible.server||badgeScope.isEmpty()||!item.alive||!item.signedIn||item.failed||item.badgeAccountId!=badgeAccount||item.tab.launcher||item.tab.console)return 0;
        return badgeCache.count(item.tab.messenger?UnreadBadges.MESSENGER:UnreadBadges.WORKSPACE,android.os.SystemClock.elapsedRealtime());
    }
    /** Reuse the native row and fixed-size blank badge slot on active/count changes. */
    private final class TabRow {
        final NativeRegistry.Tab tab;final LinearLayout row;final Button label,close;final TextView badge;
        Bitmap icon;String title="",description="",badgeText="",closeDescription="";boolean selected;
        TabRow(NativeRegistry.Server server,NativeRegistry.Tab tab){
            this.tab=tab;row=new LinearLayout(MainActivity.this);row.setGravity(Gravity.CENTER_VERTICAL);row.setBackgroundColor(BAR);
            label=new TopTabTitle(MainActivity.this,dp(9));label.setContentDescription("");label.setAllCaps(false);label.setTextColor(TEXT);label.setBackgroundColor(Color.TRANSPARENT);label.setPadding(dp(7),0,dp(7),0);label.setMinWidth(0);label.setMinimumWidth(0);label.setTextSize(13);label.setSingleLine(true);label.setGravity(Gravity.START|Gravity.CENTER_VERTICAL);label.setEllipsize(null);
            label.setOnClickListener(v->activate(server,tab));label.setOnTouchListener((v,event)->tabDragTouch(server,this,event));
            label.setAccessibilityDelegate(new View.AccessibilityDelegate(){@Override public void onInitializeAccessibilityNodeInfo(View host,AccessibilityNodeInfo info){super.onInitializeAccessibilityNodeInfo(host,info);if(!tabOrderAllowed(server))return;int index=server.tabs.indexOf(tab);if(index>0)info.addAction(new AccessibilityNodeInfo.AccessibilityAction(moveTabLeft,"Переместить вкладку влево"));if(index>=0&&index+1<server.tabs.size())info.addAction(new AccessibilityNodeInfo.AccessibilityAction(moveTabRight,"Переместить вкладку вправо"));}
                @Override public boolean performAccessibilityAction(View host,int action,Bundle args){if(action!=moveTabLeft&&action!=moveTabRight)return super.performAccessibilityAction(host,action,args);if(!tabOrderAllowed(server)||tabDrag!=null||returningTabDrag!=null)return false;List<String> order=tabOrder(server);int index=order.indexOf(tab.id);if(index<0||action==moveTabLeft&&index==0||action==moveTabRight&&index+1>=order.size())return false;String before=action==moveTabLeft?order.get(index-1):index+2<order.size()?order.get(index+2):null;return commitTabOrder(server,order,tab.id,before);}});
            row.addView(label,new LinearLayout.LayoutParams(0,dp(44),1));
            badge=new TextView(MainActivity.this);badge.setTextSize(10);badge.setTextColor(Color.WHITE);badge.setGravity(Gravity.CENTER);badge.setPadding(dp(4),0,dp(4),0);badge.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            android.graphics.drawable.GradientDrawable pill=new android.graphics.drawable.GradientDrawable();pill.setCornerRadius(dp(9));pill.setColor(Color.rgb(177,37,66));badge.setBackground(pill);badge.setVisibility(View.GONE);
            row.addView(badge,new LinearLayout.LayoutParams(Math.max(dp(29),(int)Math.ceil(badge.getPaint().measureText("99+"))+dp(8)),dp(18)));
            close=button("×","");close.setTextSize(17);close.setOnClickListener(v->closeTab(server,tab));row.addView(close,new LinearLayout.LayoutParams(dp(44),dp(44)));
        }
        void update(NativeRegistry.Server server){
            boolean active=tab.id.equals(server.activeTab),allowed=!preparing&&!probing&&!installGuard;
            if(selected!=active){selected=active;row.setSelected(active);row.setBackgroundColor(active?Color.rgb(48,34,29):BAR);label.setTextColor(active?Color.rgb(255,176,128):TEXT);}
            if(label.isEnabled()!=allowed)label.setEnabled(allowed);if(close.isEnabled()!=allowed)close.setEnabled(allowed);
            LiveTab item=live.get(tab.id);Bitmap nextIcon=item!=null&&item.signedIn?item.emojiBitmap:null;
            String nextTitle=nextIcon!=null||tab.emoji.isEmpty()?tab.title:tab.emoji+" "+tab.title;
            if(!title.equals(nextTitle)){title=nextTitle;label.setText(title);}
            if(icon!=nextIcon){icon=nextIcon;BitmapDrawable drawable=null;if(icon!=null){drawable=new BitmapDrawable(getResources(),icon);drawable.setBounds(0,0,dp(17),dp(17));}label.setCompoundDrawablesRelative(drawable,null,null,null);label.setCompoundDrawablePadding(icon==null?0:dp(5));}
            long unread=tabUnread(item);String nextBadge=UnreadBadges.caption(unread),nextDescription="Открыть "+tab.title+(unread>0?" · "+unread+" непрочитанных":""),nextClose="Закрыть "+tab.title;
            if(!badgeText.equals(nextBadge)){badgeText=nextBadge;badge.setText(badgeText);badge.setVisibility(unread>0?View.VISIBLE:View.GONE);}
            if(!description.equals(nextDescription)){description=nextDescription;label.setContentDescription(description);}
            if(!closeDescription.equals(nextClose)){closeDescription=nextClose;close.setContentDescription(closeDescription);}
        }
    }
    private List<String> tabOrder(NativeRegistry.Server server){ArrayList<String> ids=new ArrayList<>();for(NativeRegistry.Tab t:server.tabs)ids.add(t.id);return ids;}
    private boolean tabOrderAllowed(NativeRegistry.Server server){return !disposed&&!preparing&&!probing&&!installGuard&&registry!=null&&registry.server(registry.active)==server&&renderedTabServer==server&&supported(server)&&server.tabs.size()>1;}
    private boolean commitTabOrder(NativeRegistry.Server server,List<String> expected,String source,String before){
        if(!tabOrderAllowed(server))return false;List<String> next=TopTabDragOrder.move(expected,tabOrder(server),source,before);if(next==null)return false;
        ArrayList<NativeRegistry.Tab> previous=new ArrayList<>(server.tabs),ordered=new ArrayList<>();for(String id:next){NativeRegistry.Tab tab=server.tab(id);if(tab==null)return false;ordered.add(tab);}
        server.tabs.clear();server.tabs.addAll(ordered);if(!registry.save()){server.tabs.clear();server.tabs.addAll(previous);registry.save();toast("Не удалось сохранить порядок вкладок.");return false;}
        tabRevealKey="";renderToolbar();return true;
    }
    private final class TabDrag {
        final NativeRegistry.Server server;final TabRow source;final List<String> expected;final String active;final int pointer;final long downTime;final float startX,startY,localX,localY;
        final Runnable hold=()->beginTabDrag(this),scroll=()->scrollTabDrag(this);
        float x,y,offsetX,offsetY;int width,height;boolean dragging;ViewGroup decor;ImageView ghost;View line;Bitmap bitmap;
        TabDrag(NativeRegistry.Server server,TabRow source,MotionEvent event){this.server=server;this.source=source;expected=tabOrder(server);active=server.activeTab;pointer=event.getPointerId(0);downTime=event.getDownTime();startX=x=event.getRawX();startY=y=event.getRawY();localX=event.getX();localY=event.getY();}
        boolean current(){return tabOrderAllowed(server)&&Objects.equals(active,server.activeTab)&&expected.equals(tabOrder(server))&&tabRows.get(source.tab.id)==source&&source.row.getParent()==tabs;}
    }
    private boolean tabDragTouch(NativeRegistry.Server server,TabRow source,MotionEvent event){
        int action=event.getActionMasked();if(action==MotionEvent.ACTION_DOWN){cancelTabDrag(false);finishReturningTabDrag();if(!tabOrderAllowed(server)||!source.label.isEnabled()||event.getPointerCount()!=1)return false;TabDrag g=new TabDrag(server,source,event);tabDrag=g;handler.postDelayed(g.hold,ViewConfiguration.getLongPressTimeout());return false;}
        TabDrag g=tabDrag;if(g==null||g.source!=source)return false;boolean active=g.dragging;
        if(!g.current()||event.getPointerCount()!=1||event.getPointerId(0)!=g.pointer||action==MotionEvent.ACTION_CANCEL||action==MotionEvent.ACTION_POINTER_DOWN){cancelTabDrag(active);return active;}
        g.x=event.getRawX();g.y=event.getRawY();if(!active){int slop=ViewConfiguration.get(this).getScaledTouchSlop();if(action==MotionEvent.ACTION_UP||action==MotionEvent.ACTION_MOVE&&Math.hypot(g.x-g.startX,g.y-g.startY)>slop)cancelTabDrag(false);return false;}
        if(action==MotionEvent.ACTION_MOVE){paintTabDrag(g);return true;}
        if(action==MotionEvent.ACTION_UP){TopTabDragOrder.Target target=tabDragTarget(g);if(target!=null&&g.current()){
            // Stop the gesture before rebuilding row order, but keep the original position until the synchronous registry receipt.
            tabDrag=null;handler.removeCallbacks(g.scroll);handler.removeCallbacks(g.hold);source.label.getParent().requestDisallowInterceptTouchEvent(false);if(commitTabOrder(g.server,g.expected,source.tab.id,target.before)){clearTabDragVisual(g);return true;}tabDrag=g;
        }cancelTabDrag(true);return true;}return true;
    }
    private void beginTabDrag(TabDrag g){
        if(tabDrag!=g||!g.current()||!g.source.label.isEnabled()||g.source.row.getWidth()<=0||g.source.row.getHeight()<=0){if(tabDrag==g)cancelTabDrag(false);return;}
        if(!(getWindow().getDecorView() instanceof ViewGroup)){cancelTabDrag(false);return;}g.decor=(ViewGroup)getWindow().getDecorView();g.width=g.source.row.getWidth();g.height=g.source.row.getHeight();int[] source=new int[2];g.source.row.getLocationOnScreen(source);g.offsetX=g.startX-source[0];g.offsetY=g.startY-source[1];
        // Only native tab chrome is drawn; no WebView, credentials or guest content are captured.
        try{g.bitmap=Bitmap.createBitmap(g.width,g.height,Bitmap.Config.ARGB_8888);g.source.row.draw(new Canvas(g.bitmap));g.ghost=new ImageView(this);g.ghost.setImageBitmap(g.bitmap);g.ghost.measure(View.MeasureSpec.makeMeasureSpec(g.width,View.MeasureSpec.EXACTLY),View.MeasureSpec.makeMeasureSpec(g.height,View.MeasureSpec.EXACTLY));g.ghost.setAlpha(.92f);g.line=new View(this);g.line.setBackgroundColor(ACCENT);g.decor.getOverlay().add(g.ghost);g.decor.getOverlay().add(g.line);}catch(RuntimeException error){cancelTabDrag(false);return;}
        g.dragging=true;g.source.row.setAlpha(0f);g.source.label.getParent().requestDisallowInterceptTouchEvent(true);g.source.label.cancelLongPress();MotionEvent cancel=MotionEvent.obtain(g.downTime,android.os.SystemClock.uptimeMillis(),MotionEvent.ACTION_CANCEL,g.localX,g.localY,0);g.source.label.onTouchEvent(cancel);cancel.recycle();g.source.label.setPressed(false);paintTabDrag(g);handler.postDelayed(g.scroll,16);
    }
    private TopTabDragOrder.Target tabDragTarget(TabDrag g){
        if(!g.current()||!g.dragging)return null;int[] clip=new int[2];tabScroll.getLocationOnScreen(clip);ArrayList<TopTabDragOrder.Slot> slots=new ArrayList<>();for(String id:g.expected){TabRow item=tabRows.get(id);if(item==null||item.row.getParent()!=tabs)return null;int[] position=new int[2];item.row.getLocationOnScreen(position);slots.add(new TopTabDragOrder.Slot(id,position[0],position[0]+item.row.getWidth()));}
        return TopTabDragOrder.target(g.expected,slots,g.source.tab.id,g.x,g.y,clip[0],clip[1],clip[0]+tabScroll.getWidth(),clip[1]+tabScroll.getHeight());
    }
    private void paintTabDrag(TabDrag g){
        if(tabDrag!=g||!g.current()){if(tabDrag==g)cancelTabDrag(false);return;}int[] origin=new int[2],clip=new int[2];g.decor.getLocationOnScreen(origin);tabScroll.getLocationOnScreen(clip);
        int x=Math.round(g.x-g.offsetX)-origin[0],y=Math.round(g.y-g.offsetY)-origin[1];g.ghost.layout(x,y,x+g.width,y+g.height);TopTabDragOrder.Target target=tabDragTarget(g);g.line.setVisibility(target==null?View.GONE:View.VISIBLE);
        if(target!=null){int left=Math.max(clip[0],Math.min(target.line-dp(1),clip[0]+tabScroll.getWidth()-dp(2)))-origin[0],top=clip[1]-origin[1]+dp(3);g.line.layout(left,top,left+dp(2),top+tabScroll.getHeight()-dp(6));}
    }
    private void scrollTabDrag(TabDrag g){
        if(tabDrag!=g||!g.dragging)return;if(!g.current()){cancelTabDrag(false);return;}int[] clip=new int[2];tabScroll.getLocationOnScreen(clip);int right=clip[0]+tabScroll.getWidth();if(g.y>=clip[1]&&g.y<clip[1]+tabScroll.getHeight()&&g.x>=clip[0]&&g.x<right){int step=g.x<clip[0]+dp(24)?-dp(6):g.x>right-dp(24)?dp(6):0;if(step!=0){tabScroll.scrollBy(step,0);paintTabDrag(g);}}handler.postDelayed(g.scroll,16);
    }
    private void clearTabDragVisual(TabDrag g){
        g.source.row.setAlpha(1f);if(g.decor!=null){if(g.ghost!=null)g.decor.getOverlay().remove(g.ghost);if(g.line!=null)g.decor.getOverlay().remove(g.line);}if(g.ghost!=null)g.ghost.setImageDrawable(null);g.bitmap=null;if(returningTabDrag==g)returningTabDrag=null;
    }
    private void finishReturningTabDrag(){TabDrag g=returningTabDrag;if(g==null)return;returningTabDrag=null;g.ghost.animate().withEndAction(null).cancel();clearTabDragVisual(g);}
    private void cancelTabDrag(boolean animate){
        TabDrag g=tabDrag;if(g==null)return;tabDrag=null;handler.removeCallbacks(g.hold);handler.removeCallbacks(g.scroll);if(g.source.label.getParent()!=null)g.source.label.getParent().requestDisallowInterceptTouchEvent(false);
        if(animate&&g.dragging&&g.current()&&g.ghost!=null&&android.animation.ValueAnimator.areAnimatorsEnabled()){
            finishReturningTabDrag();returningTabDrag=g;g.line.setVisibility(View.GONE);int[] source=new int[2],origin=new int[2];g.source.row.getLocationOnScreen(source);g.decor.getLocationOnScreen(origin);g.ghost.animate().translationX(source[0]-origin[0]-g.ghost.getLeft()).translationY(source[1]-origin[1]-g.ghost.getTop()).setDuration(180).withEndAction(()->clearTabDragVisual(g)).start();
        }else clearTabDragVisual(g);
    }
    @Override public boolean dispatchKeyEvent(KeyEvent event){if(event.getKeyCode()==KeyEvent.KEYCODE_ESCAPE){if(event.getAction()==KeyEvent.ACTION_DOWN&&tabDrag!=null&&tabDrag.dragging){tabEscapeConsumed=true;cancelTabDrag(true);return true;}if(tabEscapeConsumed){if(event.getAction()==KeyEvent.ACTION_UP)tabEscapeConsumed=false;return true;}}return super.dispatchKeyEvent(event);}
    @Override public void onWindowFocusChanged(boolean focused){if(!focused){cancelTabDrag(false);finishReturningTabDrag();tabEscapeConsumed=false;}super.onWindowFocusChanged(focused);}
    private void renderToolbar(){
        syncBadgeScope();
        NativeRegistry.Server server=registry.server(registry.active);
        if(tabDrag!=null&&!tabDrag.current())cancelTabDrag(false);if(returningTabDrag!=null&&!returningTabDrag.current())finishReturningTabDrag();
        if(contextPopup!=null&&!popupCurrent())dismissContextPopup(false);
        plus.setEnabled(!preparing&&!probing&&!installGuard&&server!=null&&supported(server)&&server.tabs.size()<NativeRegistry.MAX_TABS);
        appMenu.setEnabled(!preparing&&!probing&&!installGuard);appMenu.setAlpha(appMenu.isEnabled()?1f:.45f);plus.setAlpha(plus.isEnabled()?1f:.45f);
        if(renderedTabServer!=server){tabs.removeAllViews();tabRows.clear();renderedTabServer=server;tabRevealKey="";}
        tabScroll.setVisibility(server==null?View.GONE:View.VISIBLE);
        plus.setVisibility(server==null?View.GONE:View.VISIBLE);
        if(server==null)return;
        HashSet<String> ids=new HashSet<>();int index=0;
        for(NativeRegistry.Tab tab:server.tabs){
            ids.add(tab.id);TabRow item=tabRows.get(tab.id);
            if(item==null||item.tab!=tab){if(item!=null)tabs.removeView(item.row);item=new TabRow(server,tab);tabRows.put(tab.id,item);}
            item.update(server);
            if(tabs.getChildAt(index)!=item.row){if(item.row.getParent()==tabs)tabs.removeView(item.row);tabs.addView(item.row,index,new LinearLayout.LayoutParams(dp(TopTabWidth.DEFAULT),dp(44)));}index++;
        }
        for(String id:new ArrayList<>(tabRows.keySet()))if(!ids.contains(id)){tabs.removeView(tabRows.remove(id).row);}
        layoutTopTabs();
    }
    private String verifiedWidthScope(LiveTab item){return item!=null&&item.alive&&!item.failed&&item.signedIn&&item.badgeAccountId>0&&item.server.id.equals(registry.active)&&validated.contains(item.server.id)?item.server.id+":"+item.server.origin+":"+item.server.profile+":"+item.badgeAccountId:"";}
    private void syncPreferredTabWidth(){String scope=verifiedWidthScope(visible),cookie=scope.isEmpty()?null:badgeCookie(visible);if(cookie==null)scope="";if(!scope.equals(widthScope)||(!scope.isEmpty()&&!cookie.equals(widthCookie))){widthScope=scope;widthCookie=scope.isEmpty()?"":cookie;preferredTabWidth=TopTabWidth.DEFAULT;}}
    private void layoutTopTabs(){
        if(tabBar==null||registry==null)return;syncPreferredTabWidth();NativeRegistry.Server server=registry.server(registry.active);if(server==null||tabBar.getWidth()<=0)return;
        int minimum=dp(110);for(TabRow item:tabRows.values())minimum=Math.max(minimum,TopBarContextPolicy.minimumTabWidth(item.badge.getLayoutParams().width,dp(44),dp(44)));
        TopTabWidth.Layout layout=TopTabWidth.layout(server.tabs.size(),dp(preferredTabWidth),minimum,TopBarContextPolicy.available(tabBar.getWidth(),dp(44),dp(44)),tabs.getPaddingLeft()+tabs.getPaddingRight());
        boolean changed=tabScroll.getLayoutParams().width!=layout.strip;for(TabRow item:tabRows.values())changed|=item.row.getLayoutParams().width!=layout.width;if(changed){cancelTabDrag(false);finishReturningTabDrag();}else if((tabDrag!=null&&tabDrag.dragging)||returningTabDrag!=null)return;
        if(tabScroll.getLayoutParams().width!=layout.strip){tabScroll.getLayoutParams().width=layout.strip;tabScroll.requestLayout();}
        for(TabRow item:tabRows.values())if(item.row.getLayoutParams().width!=layout.width){item.row.getLayoutParams().width=layout.width;item.row.requestLayout();}
        String key=server.id+":"+server.activeTab+":"+layout.width+":"+layout.strip+":"+server.tabs.size();if(key.equals(tabRevealKey))return;tabRevealKey=key;
        Runnable reveal=()->{if(!key.equals(tabRevealKey)||renderedTabServer!=server)return;TabRow active=tabRows.get(server.activeTab);if(active==null)return;int left=tabScroll.getScrollX(),right=left+tabScroll.getWidth();if(active.row.getLeft()<left)tabScroll.scrollTo(active.row.getLeft(),0);else if(active.row.getRight()>right)tabScroll.scrollTo(active.row.getRight()-tabScroll.getWidth(),0);};
        if(tabs.isLayoutRequested()||tabScroll.isLayoutRequested()){android.view.ViewTreeObserver observer=tabScroll.getViewTreeObserver();observer.addOnGlobalLayoutListener(new android.view.ViewTreeObserver.OnGlobalLayoutListener(){public void onGlobalLayout(){if(observer.isAlive())observer.removeOnGlobalLayoutListener(this);reveal.run();}});}else tabScroll.post(reveal);
    }
    private TopBarContextPolicy.Scope currentPopupScope(){
        NativeRegistry.Server server=registry==null?null:registry.server(registry.active);
        return new TopBarContextPolicy.Scope(server==null?null:server.id,visible==null?null:visible.tab.id,visible==null?0:visible.generation,selectionGeneration);
    }
    private boolean popupCurrent(){
        return contextPopup!=null&&popupLive==visible&&popupServer==registry.server(registry.active)&&
            TopBarContextPolicy.current(popupScope,currentPopupScope(),!disposed&&!preparing&&!probing&&!installGuard);
    }
    private void dismissContextPopup(boolean restore){
        PopupWindow popup=contextPopup;if(popup==null)return;popupRestoreFocus=restore;popup.dismiss();
    }
    private Button contextButton(String text,String description){
        Button b=button(text,description);b.setGravity(Gravity.START|Gravity.CENTER_VERTICAL);b.setTextSize(15);b.setPadding(dp(12),0,dp(12),0);b.setMinHeight(dp(44));b.setMinimumHeight(dp(44));
        android.graphics.drawable.GradientDrawable shape=new android.graphics.drawable.GradientDrawable();shape.setColor(Color.TRANSPARENT);shape.setCornerRadius(dp(5));
        b.setBackground(new android.graphics.drawable.RippleDrawable(android.content.res.ColorStateList.valueOf(Color.argb(42,255,255,255)),null,shape));return b;
    }
    private void serverHeaderIcon(Button header,boolean expanded){
        TopBarIcon stack=new TopBarIcon(TopBarIcon.SERVER,TEXT,dp(22));stack.setBounds(0,0,dp(22),dp(22));TopBarIcon chevron=new TopBarIcon(expanded?TopBarIcon.UP:TopBarIcon.DOWN,TEXT,dp(22));chevron.setBounds(0,0,dp(22),dp(22));header.setCompoundDrawablesRelative(stack,null,chevron,null);header.setCompoundDrawablePadding(dp(10));
    }
    private void addContextAction(LinearLayout list,String text,Runnable action,boolean enabled){
        Button b=contextButton(text,text);b.setEnabled(enabled);b.setAlpha(enabled?1f:.45f);b.setOnClickListener(v->{if(!popupCurrent())return;dismissContextPopup(false);action.run();});list.addView(b,new LinearLayout.LayoutParams(-1,dp(44)));
    }
    private void showApplicationMenu(){
        if(contextPopup!=null){dismissContextPopup(true);return;}if(disposed||preparing||probing||installGuard||!appMenu.isAttachedToWindow())return;
        cancelTabDrag(false);finishReturningTabDrag();
        Rect frame=new Rect();appMenu.getWindowVisibleDisplayFrame(frame);int[] location=new int[2];appMenu.getLocationOnScreen(location);
        int width=TopBarContextPolicy.popupWidth(frame.width(),dp(8),dp(360)),heightLimit=TopBarContextPolicy.popupHeight(frame.bottom,location[1]+appMenu.getHeight(),dp(8),dp(480));
        if(width<dp(44)||heightLimit<dp(44))return;
        NativeRegistry.Server active=registry.server(registry.active);ArrayList<NativeRegistry.Server> entries=new ArrayList<>(registry.servers);
        ScrollView scroll=new ScrollView(this);scroll.setFillViewport(false);scroll.setVerticalScrollBarEnabled(false);ViewCompat.setAccessibilityPaneTitle(scroll,"Меню Phara");
        LinearLayout menu=new LinearLayout(this);menu.setOrientation(LinearLayout.VERTICAL);menu.setPadding(dp(6),dp(6),dp(6),dp(6));scroll.addView(menu,new ScrollView.LayoutParams(-1,-2));
        android.graphics.drawable.GradientDrawable background=new android.graphics.drawable.GradientDrawable();background.setColor(BAR);background.setCornerRadius(dp(9));background.setStroke(dp(1),EDGE);
        PopupWindow popup=new PopupWindow(scroll,width,dp(44),true);popup.setBackgroundDrawable(background);popup.setElevation(dp(8));popup.setOutsideTouchable(true);popup.setTouchable(true);popup.setInputMethodMode(PopupWindow.INPUT_METHOD_NOT_NEEDED);if(android.os.Build.VERSION.SDK_INT>=29)popup.setTouchModal(true);
        contextPopup=popup;popupServer=active;popupLive=visible;popupScope=currentPopupScope();popupRestoreFocus=true;
        popup.setOnDismissListener(()->{if(contextPopup!=popup)return;boolean restore=popupRestoreFocus;contextPopup=null;popupServer=null;popupLive=null;popupScope=null;if(restore&&!disposed&&appMenu.isAttachedToWindow()&&appMenu.isEnabled())appMenu.requestFocus();});
        String serverName=active==null?"Серверы":active.label;
        Button serverHeader=contextButton(serverName,"Серверы: "+serverName+(active==null?"":" "+active.origin));serverHeader.setSingleLine(true);serverHeader.setEllipsize(android.text.TextUtils.TruncateAt.END);serverHeader.setTooltipText(serverName+(active==null?"":" — "+active.origin));
        serverHeaderIcon(serverHeader,active==null);
        menu.addView(serverHeader,new LinearLayout.LayoutParams(-1,dp(44)));
        LinearLayout servers=new LinearLayout(this);servers.setOrientation(LinearLayout.VERTICAL);servers.setVisibility(active==null?View.VISIBLE:View.GONE);menu.addView(servers,new LinearLayout.LayoutParams(-1,-2));
        for(NativeRegistry.Server server:entries){
            boolean selected=server==active;Button item=contextButton((selected?"✓  ":"")+server.label+"\n"+server.origin,server.label+" "+server.origin+(selected?", выбран":""));item.setMaxLines(2);item.setEllipsize(android.text.TextUtils.TruncateAt.END);item.setSelected(selected);item.setTooltipText(server.label+" — "+server.origin);if(selected)item.setTextColor(ACCENT);
            item.setOnClickListener(v->{if(!popupCurrent()||registry.server(server.id)!=server)return;dismissContextPopup(false);requestServerSwitch(server);});servers.addView(item,new LinearLayout.LayoutParams(-1,dp(64)));
        }
        addContextAction(servers,"+ Добавить сервер",this::promptServer,registry.servers.size()<NativeRegistry.MAX_SERVERS);
        if(active!=null)addContextAction(servers,"Удалить активный сервер",()->{if(registry.server(active.id)==active)removeServer(active);},true);
        View divider=new View(this);divider.setBackgroundColor(EDGE);menu.addView(divider,new LinearLayout.LayoutParams(-1,dp(1)));
        addContextAction(menu,"Перезагрузить активную вкладку",()->{LiveTab tab=visible;if(tab==null)return;prepareTabs(Collections.singletonList(tab),allowed->{if(allowed&&tab.alive){tab.failed=false;tab.view.reload();}else toast("Вкладка не готова к перезагрузке.");});},visible!=null);
        addContextAction(menu,"Проверить обновления приложения",()->{if(visible==null||!send(visible,newMessage("checkUpdates")))toast("Дождитесь загрузки страницы.");},visible!=null);
        TextView version=new TextView(this);version.setText("Phara  "+BuildConfig.VERSION_NAME);version.setTextColor(TEXT);version.setTextSize(13);version.setGravity(Gravity.START|Gravity.CENTER_VERTICAL);version.setPadding(dp(12),0,dp(12),0);menu.addView(version,new LinearLayout.LayoutParams(-1,dp(44)));
        Runnable resize=()->{if(contextPopup!=popup)return;menu.measure(View.MeasureSpec.makeMeasureSpec(width,View.MeasureSpec.EXACTLY),View.MeasureSpec.makeMeasureSpec(0,View.MeasureSpec.UNSPECIFIED));int height=Math.max(dp(44),Math.min(heightLimit,menu.getMeasuredHeight()));if(popup.isShowing())popup.update(width,height);else popup.setHeight(height);};
        serverHeader.setOnClickListener(v->{if(!popupCurrent())return;boolean expanded=servers.getVisibility()==View.VISIBLE;servers.setVisibility(expanded?View.GONE:View.VISIBLE);serverHeaderIcon(serverHeader,!expanded);serverHeader.setContentDescription("Серверы: "+serverName+(active==null?"":" "+active.origin)+(expanded?", раскрыть":", свернуть"));resize.run();});
        resize.run();
        try{popup.showAsDropDown(appMenu,0,dp(2),Gravity.START);}catch(RuntimeException error){dismissContextPopup(false);contextPopup=null;popupScope=null;popupLive=null;popupServer=null;}
    }
    private void requestServerSwitch(NativeRegistry.Server server){
        if(server==null||disposed||preparing||probing||installGuard||registry.server(server.id)!=server)return;
        if(registry.server(registry.active)==server){if(visible==null)selectServer(server);return;}
        LiveTab original=visible;if(original==null){selectServer(server);return;}
        prepareTabs(Collections.singletonList(original),allowed->{if(allowed&&!disposed&&registry.server(server.id)==server)selectServer(server);else if(!disposed)toast("Смена сервера отменена.");});
    }
    private void promptServer(){
        if(preparing||probing||installGuard)return;
        if(registry.servers.size()>=NativeRegistry.MAX_SERVERS){toast("Достигнут предел списка серверов.");return;}
        EditText input=new EditText(this);input.setSingleLine(true);input.setHint("https://phara.example.com");input.setInputType(android.text.InputType.TYPE_CLASS_TEXT|android.text.InputType.TYPE_TEXT_VARIATION_URI);
        LinearLayout holder=new LinearLayout(this);holder.setPadding(dp(24),0,dp(24),0);holder.addView(input,new LinearLayout.LayoutParams(-1,-2));
        AlertDialog dialog=new AlertDialog.Builder(this).setTitle("Добавить сервер").setMessage("Введите HTTPS-адрес. Почту и пароль вы введёте только после проверки сервера.").setView(holder).setPositiveButton("Проверить",null).setNegativeButton("Отмена",null).create();
        dialog.setOnShowListener(ignored->dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v->{
            final String origin;
            try{origin=ServerAddress.canonical(input.getText().toString());}catch(Exception error){input.setError("Нужен корректный HTTPS-адрес без пути");return;}
            NativeRegistry.Server existing=registry.origin(origin);if(existing!=null){dialog.dismiss();requestServerSwitch(existing);return;}
            if(!multiProfile&&registry.legacyClearPending){input.setError("Подождите завершения очистки старой сессии");return;}
            if(!multiProfile&&!ServerAddress.OFFICIAL.equals(origin)){input.setError("Обновите Android System WebView: изолированные профили не поддерживаются");return;}
            dialog.dismiss();probeNew(origin);
        }));dialog.show();

    }
    private void probeNew(String origin){
        if(probing)return;probing=true;long request=++selectionGeneration;renderToolbar();toast("Проверяем сервер…");
        discovery.execute(()->{
            try{String label=ServerProbe.check(origin);runOnUiThread(()->{
                if(disposed||request!=selectionGeneration)return;probing=false;renderToolbar();
                new AlertDialog.Builder(this).setTitle("Подключиться к серверу?").setMessage(label+"\n"+origin+"\n\nПроверьте адрес перед вводом учётных данных.")
                    .setPositiveButton("Подключиться", (d,w)->{if(disposed||request!=selectionGeneration||preparing||probing||installGuard)return;LiveTab original=visible;Consumer<Boolean> add=allowed->{if(!allowed||disposed||request!=selectionGeneration)return;NativeRegistry.Server server=registry.add(origin,label,!multiProfile);if(server==null){toast("Сервер уже добавлен или достигнут предел.");return;}validated.add(server.id);save();selectServer(server);};if(original==null)add.accept(true);else prepareTabs(Collections.singletonList(original),add);})
                     .setNegativeButton("Отмена",null).show();
            });}catch(Exception error){runOnUiThread(()->{if(!disposed&&request==selectionGeneration){probing=false;renderToolbar();toast("Не удалось подтвердить HTTPS-сервер Phara. Проверьте адрес и сеть.");}});}
        });
    }
    private void selectServer(NativeRegistry.Server server){
        if(preparing||installGuard||disposed)return;registry.active=server.id;save();
        if(!supported(server)){probing=false;++selectionGeneration;screen("Для этого сервера нужны изолированные профили. Обновите Android System WebView.",null,null);return;}
        probing=false;++selectionGeneration;activate(server,server.selected());
        if(!validated.contains(server.id))recheckRegistered(server);
    }
    private void recheckRegistered(NativeRegistry.Server server){
        // New addresses still require a successful probe before registration.
        // Only a previously approved HTTPS server can restore a guest early.
        if(!checkingRegistered.add(server.id))return;
        discovery.execute(()->{
            try{String label=ServerProbe.check(server.origin);runOnUiThread(()->{
                checkingRegistered.remove(server.id);
                if(disposed||registry.server(server.id)!=server)return;
                validated.add(server.id);server.label=label;save();renderToolbar();
            });}catch(Exception error){runOnUiThread(()->{
                checkingRegistered.remove(server.id);
                if(disposed||registry.server(server.id)!=server)return;
                if(error instanceof ServerProbe.LegacyNotFound&&NativeRegistry.LEGACY.equals(server.profile)&&ServerAddress.OFFICIAL.equals(server.origin)&&NativeProtocol.sessionCookie(CookieManager.getInstance().getCookie(server.origin))!=null){validated.add(server.id);renderToolbar();return;}
                validated.remove(server.id);for(LiveTab item:live.values())if(item.server==server){cancelSave(item);revokeVoice(item);item.generation++;}
                if(error instanceof java.io.IOException)return; // Offline; the guest may show its cached public shell.
                for(LiveTab item:new ArrayList<>(live.values()))if(item.server==server)destroyView(item);
                if(server.id.equals(registry.active))screen("Сервер несовместим.\n"+server.origin,"Повторить",()->selectServer(server));
            });}
        });
    }
    private void activate(NativeRegistry.Server server,NativeRegistry.Tab tab){
        if(tab==null||disposed||installGuard||!supported(server)||registry.server(server.id)!=server)return;
        registry.active=server.id;server.activeTab=tab.id;save();
        LiveTab item=live.get(tab.id);
        if(item==null){
            if(live.size()>=MAX_LIVE){screen("Слишком много открытых страниц. Закройте несколько вкладок и повторите.","Повторить",()->activate(server,tab));return;}
            try{item=createView(server,tab);}catch(Exception error){screen("Не удалось открыть изолированный профиль сервера.","Повторить",()->activate(server,tab));return;}
        }
        if(item.failed){failedTab(item,"Сервер недоступен. Проверьте подключение.");return;}
        showLive(item);renderToolbar();
    }
    private void failedTab(LiveTab item,String message){
        screen(message+"\n"+item.server.origin,"Повторить",()->{
            if(!item.alive){activate(item.server,item.tab);return;}
            item.failed=false;activate(item.server,item.tab);item.view.loadUrl(item.server.origin+item.tab.route());
        });
    }
    private void showLive(LiveTab item){
        if(visible==item)return;detachVisible();visible=item;content.addView(item.view,new FrameLayout.LayoutParams(-1,-1));item.view.onResume();
    }
    private void newTab(){NativeRegistry.Server s=registry.server(registry.active);if(s==null||preparing||probing||installGuard)return;if(live.size()>=MAX_LIVE){toast("Закройте несколько открытых вкладок.");return;}NativeRegistry.Tab tab=s.addTab(true);if(tab!=null)activate(s,tab);}
    private LiveTab createView(NativeRegistry.Server server,NativeRegistry.Tab tab) throws Exception {
        WebView view=new WebView(this);
        try {
            boolean legacy=NativeRegistry.LEGACY.equals(server.profile);
            if(legacy&&registry.legacyClearPending)throw new SecurityException("legacy cleanup pending");
            if(!legacy){if(!multiProfile)throw new SecurityException("profile unsupported");WebViewCompat.setProfile(view,server.profile);}
            CookieManager cookies=multiProfile?WebViewCompat.getProfile(view).getCookieManager():CookieManager.getInstance();
            LiveTab item=new LiveTab(server,tab,view,cookies);
            cookies.setAcceptCookie(true);cookies.setAcceptThirdPartyCookies(view,false);
            view.setBackgroundColor(BACKGROUND);WebSettings settings=view.getSettings();
            settings.setJavaScriptEnabled(true);settings.setDomStorageEnabled(true);settings.setAllowFileAccess(false);settings.setAllowContentAccess(false);settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
            settings.setJavaScriptCanOpenWindowsAutomatically(false);settings.setSupportMultipleWindows(false);settings.setSafeBrowsingEnabled(true);
            view.setWebChromeClient(new WebChromeClient(){
                // PermissionRequest carries only origin/resources, not exact frame or user gesture. Never grant guest media.
                @Override public void onPermissionRequest(android.webkit.PermissionRequest request){request.deny();}
                @Override public boolean onShowFileChooser(WebView sender,ValueCallback<Uri[]> callback,FileChooserParams params){
                    if(!item.alive||!item.signedIn||visible!=item||!validated.contains(server.id)||!ServerAddress.sameOrigin(server.origin,sender.getUrl())||pendingSave!=null||!pickerGate.begin()){callback.onReceiveValue(null);return true;}
                    chooseFiles=callback;pickerTab=item;pickerGeneration=item.generation;
                    try{startActivityForResult(params.createIntent(),PICK_FILES);}catch(Exception error){pickerGate.complete();chooseFiles=null;pickerTab=null;callback.onReceiveValue(null);}return true;
                }
            });
            view.setWebViewClient(new WebViewClient(){
                @Override public boolean shouldOverrideUrlLoading(WebView sender,WebResourceRequest request){return bundledUI!=null?!NativeUIAssets.canNavigate(server.origin,request.getUrl().toString()):!ServerAddress.sameOrigin(server.origin,request.getUrl().toString());}
                @Override public WebResourceResponse shouldInterceptRequest(WebView sender,WebResourceRequest request){
                    if(bundledUI!=null)return bundledUI.intercept(server.origin,request);
                    String url=request.getUrl().toString();
                    // Allow only local transient blob/data, never an HTTP request to another origin.
                    if(!ServerAddress.sameOrigin(server.origin,url)&&!url.startsWith("blob:")&&!url.startsWith("data:"))
                        return new WebResourceResponse("text/plain","UTF-8",403,"Blocked",Collections.emptyMap(),new ByteArrayInputStream(new byte[0]));
                    return null;
                }
                @Override public void doUpdateVisitedHistory(WebView sender,String url,boolean reload){cancelTaskPage(item);}
                @Override public void onPageStarted(WebView sender,String url,android.graphics.Bitmap icon){
                    item.invalidate();item.started=true;item.failed=false;renderToolbar();
                    if(bundledUI!=null?!NativeUIAssets.canNavigate(server.origin,url):!ServerAddress.sameOrigin(server.origin,url)){sender.stopLoading();item.failed=true;if(visible==item)failedTab(item,"Переход за пределы сервера заблокирован.");}
                }
                @Override public void onReceivedError(WebView sender,WebResourceRequest request,WebResourceError error){if(request.isForMainFrame()){item.failed=true;item.invalidate();if(visible==item)failedTab(item,"Сервер недоступен. Проверьте подключение.");}}
                @Override public boolean onRenderProcessGone(WebView sender,RenderProcessGoneDetail detail){
                    boolean wasVisible=visible==item;destroyView(item);
                    if(wasVisible)screen("Страница остановлена. Остальные вкладки сохранены.","Восстановить",()->activate(server,tab));return true;
                }
            });
            if(WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)){
                WebViewCompat.addWebMessageListener(view,"pharaAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))updater.handle(item.updateSource(),message.getData(),reply);
                });
                WebViewCompat.addWebMessageListener(view,"pharaVoiceAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main)&&visible==item&&item.signedIn&&item.tab.messenger&&validated.contains(item.server.id)&&!disposed&&!preparing&&VoiceMediaAdmission.messengerFrame(item.server.origin,sender.getUrl(),main))handleVoiceAvailability(item,message.getData(),reply);
                });
                WebViewCompat.addWebMessageListener(view,"pharaAttachmentAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))handleAttachmentSave(item,message.getData(),reply);
                });
                if((BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)&&bundledUI!=null&&!legacy&&multiProfile&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))WebViewCompat.addWebMessageListener(view,"pharaTaskPageAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))handleTaskPage(item,message.getData(),reply);
                });
                if((BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)&&bundledUI!=null&&!legacy&&multiProfile&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))WebViewCompat.addWebMessageListener(view,"pharaMessengerHistoryAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))handleMessengerHistory(item,message.getData(),reply);
                });
                if((BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)&&bundledUI!=null&&!legacy&&multiProfile&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))WebViewCompat.addWebMessageListener(view,"pharaMessengerMemberListAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))handleMessengerMemberList(item,message.getData(),reply);
                });
                if((BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)&&bundledUI!=null&&!legacy&&multiProfile&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))WebViewCompat.addWebMessageListener(view,"pharaMessengerDiscussionAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))handleMessengerDiscussionPage(item,message.getData(),reply);
                });
                if((BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)&&bundledUI!=null&&!legacy&&multiProfile&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO))WebViewCompat.addWebMessageListener(view,"pharaLibraryPageAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))handleLibraryPage(item,message.getData(),reply);
                });
                if((BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED)&&bundledUI!=null&&!legacy&&multiProfile&&WebViewFeature.isFeatureSupported(WebViewFeature.GET_COOKIE_INFO)){
                    WebViewCompat.addWebMessageListener(view,"pharaWorkspaceNavigationAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{if(validFrame(item,sender,origin,main))handleWorkspacePersonalPage(item,message.getData(),reply,WorkspacePersonalPageCrypto.Lane.NAVIGATION);});
                    WebViewCompat.addWebMessageListener(view,"pharaWorkspaceInboxAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{if(validFrame(item,sender,origin,main))handleWorkspacePersonalPage(item,message.getData(),reply,WorkspacePersonalPageCrypto.Lane.INBOX);});
                    WebViewCompat.addWebMessageListener(view,"pharaWorkspaceUnreadInboxAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{if(validFrame(item,sender,origin,main))handleWorkspacePersonalPage(item,message.getData(),reply,WorkspacePersonalPageCrypto.Lane.UNREAD);});
                }
                if(BuildConfig.BUNDLED_UI&&BuildConfig.TASK_CACHE_APPROVED&&bundledUI!=null&&!legacy&&multiProfile)WebViewCompat.addWebMessageListener(view,"pharaCalendarAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))calendarBridge().handle(server.origin,server.profile,item.cookies,()->item.alive&&!disposed,message.getData(),reply);
                });
                WebViewCompat.addWebMessageListener(view,"pharaShellAndroid",Collections.singleton(server.origin),(sender,message,origin,main,reply)->{
                    if(validFrame(item,sender,origin,main))handleShell(item,message.getData(),reply);
                });
            }else toast("Обновите Android System WebView для вкладок и обновлений.");
            live.put(tab.id,item);view.loadUrl(server.origin+tab.route());return item;
        }catch(Exception error){view.destroy();throw error;}
    }
    private boolean validFrame(LiveTab item,WebView view,Uri source,boolean main){return item.alive&&view==item.view&&source!=null&&(bundledUI==null||NativeUIAssets.canNavigate(item.server.origin,view.getUrl()))&&NativeProtocol.validFrame(item.server.origin,source.toString(),view.getUrl(),main);}
    private static JSONObject newMessage(String action){try{return new JSONObject().put("action",action);}catch(Exception ignored){return new JSONObject();}}
    private boolean send(LiveTab tab,JSONObject message){try{if(!tab.alive||tab.shell==null)return false;tab.shell.postMessage(message.toString());return true;}catch(Exception ignored){return false;}}
    private void handleVoiceAvailability(LiveTab item,String data,JavaScriptReplyProxy reply){
        if(data==null||data.length()>180)return;
        try{JSONObject request=new JSONObject(data);String id=request.optString("id");if(request.length()!=2||!"availability".equals(request.optString("action"))||!ServerAddress.validId(id))return;
            item.voiceReply=reply;reply.postMessage(newMessage("availability").put("id",id).put("microphone",false).put("camera",false).put("screen",false).put("background",false).toString());
        }catch(Exception ignored){}
    }
    private void revokeVoice(LiveTab item){
        if(item==null)return;cancelTaskPage(item);JavaScriptReplyProxy reply=item.voiceReply;item.voiceReply=null;
        if(reply!=null)try{reply.postMessage(newMessage("revoked").toString());}catch(Exception ignored){}
        VoiceProjectionService.invalidate(this,item.server.origin,item.tab.id);
    }
    private void handleShell(LiveTab item,String data,JavaScriptReplyProxy reply){
        if(data==null||data.length()>12000)return;
        try {
            JSONObject request=new JSONObject(data);String action=request.optString("action");if(data.length()>4096&&!"context".equals(action))return;
            if("context".equals(action)){
                JSONObject context=request.getJSONObject("context");if(!(context.opt("signedIn") instanceof Boolean))return;
                boolean now=context.getBoolean("signedIn");String service=context.optString("service");if(!NativeProtocol.messengerContext(item.server.origin,item.view.getUrl(),true,now,service))return;
                long nextAccount=now?UnreadBadges.integer(context.opt("accountId")):0;if(now&&"system-console".equals(service)&&nextAccount<=0)return;
                boolean newLogin=item.knownContext&&now&&(!item.signedIn||item.badgeAccountId>0&&nextAccount>0&&item.badgeAccountId!=nextAccount);
                if(item.badgeAccountId!=nextAccount){cancelSave(item);cancelTaskPage(item);}
                if(item.knownContext&&item.signedIn&&(!now||newLogin)){invalidateTaskPageCache();cancelSave(item);revokeVoice(item);item.generation++;}
                item.shell=reply;item.signedIn=now;item.badgeAccountId=nextAccount;item.knownContext=true;
                if(newLogin){item.server.clearDisplay(item.tab);for(LiveTab other:live.values())if(other!=item&&other.server==item.server){cancelSave(other);revokeVoice(other);other.signedIn=false;other.badgeAccountId=0;other.generation++;other.clearEmoji();send(other,newMessage("sessionInvalidated"));}}
                item.tab.title=item.signedIn?ServerProbe.label(context.optString("title"),"Новая вкладка"):"Вход";
                if(item.signedIn){item.tab.launcher="launcher".equals(service);item.tab.messenger="messenger".equals(service);item.tab.console="system-console".equals(service);item.tab.spaceId=item.tab.launcher||item.tab.messenger||item.tab.console?0:Math.max(0,context.optLong("spaceId",0));if(item.tab.console){item.tab.title="Системная консоль";item.tab.directory=true;}if(item.tab.messenger){item.tab.title="Мессенджер";item.tab.directory=true;}if(item.tab.launcher){item.tab.title="Приложения";item.tab.directory=true;}}
                item.tab.emoji=item.signedIn&&!item.tab.launcher&&!item.tab.messenger&&!item.tab.console?NativeRegistry.boundedEmoji(context.optString("emoji")):"";
                String png=item.signedIn&&item.tab.spaceId>0?context.optString("emojiPNG"):"";
                if(!png.equals(item.emojiPNG)){item.clearEmoji();byte[] valid=NativeProtocol.emojiPNG(png);if(valid!=null){Bitmap decoded=BitmapFactory.decodeByteArray(valid,0,valid.length);if(decoded!=null&&decoded.getWidth()==32&&decoded.getHeight()==32){item.emojiPNG=png;item.emojiBitmap=decoded;}}}
                if(item.tab.spaceId>0)item.tab.directory=false;save();if(item.server.id.equals(registry.active))renderToolbar();
            }else if("tabWidthCapability".equals(action)){
                if(request.length()==1)reply.postMessage(newMessage("tabWidthCapability").put("supported",true).toString());
            }else if("tabWidth".equals(action)){
                int width=TopTabWidth.parse(request.opt("width"));long account=UnreadBadges.integer(request.opt("accountId"));
                if(request.length()!=3||width==0||item!=visible||account!=item.badgeAccountId||verifiedWidthScope(item).isEmpty())return;
                syncPreferredTabWidth();if(widthScope.isEmpty())return;if(preferredTabWidth!=width){preferredTabWidth=width;layoutTopTabs();}
            }else if("refreshUnread".equals(action)){
                if(item.alive&&item.signedIn&&item.badgeAccountId>0&&visible!=null&&item.server==visible.server&&item.badgeAccountId==visible.badgeAccountId&&!item.tab.launcher&&!item.tab.console)wakeBadges();
            }else if("prepareLeaveResult".equals(action)){
                if(item.shell!=null&&item.pending!=null&&item.pending.equals(request.optString("id"))&&request.opt("allowed") instanceof Boolean)item.completeLeave(request.getBoolean("allowed"));
            }else if("prepareSessionEnd".equals(action)){
                String id=request.optString("id");if(!ServerAddress.validId(id)||item.shell==null)return;long generation=item.generation;
                ArrayList<LiveTab> other=new ArrayList<>();for(LiveTab tab:live.values())if(tab!=item&&tab.server==item.server)other.add(tab);
                prepareTabs(other,allowed->{if(item.alive&&item.generation==generation)try{reply.postMessage(new JSONObject().put("action","prepareSessionEndResult").put("id",id).put("allowed",allowed).toString());}catch(Exception ignored){}});
            }else if("openExternal".equals(action)){
                openExternal(item,request.optString("url"));
            }else if("sessionEnded".equals(action)&&item.shell!=null){
                item.server.clearDisplay(null);invalidateTaskPageCache();calendarBridge().purge(item.server.origin,item.server.profile);cancelSave(item);revokeVoice(item);item.signedIn=false;item.badgeAccountId=0;item.generation++;item.clearEmoji();
                for(LiveTab other:live.values())if(other!=item&&other.server==item.server){cancelSave(other);revokeVoice(other);other.signedIn=false;other.badgeAccountId=0;other.generation++;other.clearEmoji();send(other,newMessage("sessionInvalidated"));}
                save();if(item.server.id.equals(registry.active))renderToolbar();
            }
        }catch(Exception ignored){/* Reject unexpected guest inputs. */}
    }
    private final class PendingSave {
        final LiveTab item;final long generation,account;final String cookie,id,filename;final int size;final JavaScriptReplyProxy reply;
        final AttachmentSaveBuffer buffer;volatile boolean cancelled;boolean picking,writing;Uri uri;AlertDialog confirmation;Runnable timeout;
        PendingSave(LiveTab item,String id,String filename,int size,JavaScriptReplyProxy reply,String cookie){this.item=item;this.id=id;this.filename=filename;this.size=size;this.reply=reply;this.cookie=cookie;generation=item.generation;account=item.badgeAccountId;buffer=new AttachmentSaveBuffer(size);}
        boolean active(){return !cancelled&&pendingSave==this&&externalSource(item,generation,cookie)&&item.badgeAccountId==account&&account>0&&item.tab.messenger&&NativeProtocol.messengerFrame(item.server.origin,item.view.getUrl(),true);}
        void respond(String action,int offset){try{reply.postMessage(newMessage(action).put("id",id).put("offset",offset).toString());}catch(Exception ignored){}}
    }
    private void cancelSave(LiveTab item){PendingSave save=pendingSave;if(save==null||item!=null&&save.item!=item)return;pendingSave=null;save.cancelled=true;if(save.timeout!=null)handler.removeCallbacks(save.timeout);save.buffer.clear();save.uri=null;if(save.confirmation!=null)save.confirmation.dismiss();save.respond("cancelled",0);}
    private static int attachmentInteger(Object value){if(!(value instanceof Number))return -1;double n=((Number)value).doubleValue();return n>=0&&n<=AttachmentSaveBuffer.MAX_BYTES&&n==Math.floor(n)?(int)n:-1;}
    private void handleAttachmentSave(LiveTab item,String raw,JavaScriptReplyProxy reply){
        if(raw==null||raw.length()>45000)return;
        try{
            JSONObject req=new JSONObject(raw);String action=req.optString("action"),id=req.optString("id");if(!ServerAddress.validId(id))return;
            if("begin".equals(action)){
                String name=req.optString("filename");int size=attachmentInteger(req.opt("size"));long account=UnreadBadges.integer(req.opt("accountId"));String cookie=NativeProtocol.sessionCookie(item.cookies.getCookie(item.server.origin));
                if(req.length()!=5||pendingSave!=null||saveWriting||account!=item.badgeAccountId||account<=0||size<=0||size>AttachmentSaveBuffer.MAX_BYTES||!AttachmentSaveBuffer.filename(name)||!item.tab.messenger||!NativeProtocol.messengerFrame(item.server.origin,item.view.getUrl(),true)||!externalSource(item,item.generation,cookie)||!saveGate.begin()){
                    reply.postMessage(newMessage("rejected").put("id",id).toString());return;
                }
                // A failed/cancelled native confirmation must not reserve an activity request code.
                saveGate.complete();PendingSave save=new PendingSave(item,id,name,size,reply,cookie);pendingSave=save;
                save.confirmation=new AlertDialog.Builder(this).setTitle("\u0421\u043e\u0445\u0440\u0430\u043d\u0438\u0442\u044c \u0444\u0430\u0439\u043b?").setMessage(name+" ("+size+" bytes)").setPositiveButton(android.R.string.ok,(dialog,which)->{
                    save.confirmation=null;if(!save.active()||!pickerGate.begin()){cancelSave(item);return;}if(!saveGate.begin()){pickerGate.complete();cancelSave(item);return;}save.picking=true;
                    Intent intent=new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("application/octet-stream").putExtra(Intent.EXTRA_TITLE,save.filename);
                    try{startActivityForResult(intent,SAVE_ATTACHMENT);}catch(Exception e){saveGate.complete();pickerGate.complete();cancelSave(item);}
                }).setNegativeButton(android.R.string.cancel,(dialog,which)->cancelSave(item)).setOnCancelListener(dialog->cancelSave(item)).create();save.confirmation.show();
                save.timeout=()->{if(pendingSave==save)cancelSave(item);};handler.postDelayed(save.timeout,180000);return;
            }
            PendingSave save=pendingSave;if(save==null||save.item!=item||!save.id.equals(id))return;
            if(!save.active()||"cancel".equals(action)){cancelSave(item);return;}
            if(save.uri==null||save.picking||save.writing){cancelSave(item);return;}
            if("chunk".equals(action)&&req.length()==4){int offset=attachmentInteger(req.opt("offset"));if(!save.buffer.append(offset,req.optString("data"))){cancelSave(item);return;}save.respond("ack",Math.min(save.size,offset+AttachmentSaveBuffer.CHUNK));return;}
            if("finish".equals(action)&&req.length()==2){byte[] bytes=save.buffer.finish();if(bytes==null){cancelSave(item);return;}Uri target=save.uri;save.uri=null;save.writing=true;saveWriting=true;
                saveExecutor.execute(()->{boolean success=false;try{if(!save.cancelled){try(java.io.OutputStream out=getContentResolver().openOutputStream(target,"w")){if(out!=null){for(int offset=0;offset<bytes.length&&!save.cancelled;offset+=AttachmentSaveBuffer.CHUNK)out.write(bytes,offset,Math.min(AttachmentSaveBuffer.CHUNK,bytes.length-offset));out.flush();success=!save.cancelled;}}}}catch(Exception ignored){}finally{java.util.Arrays.fill(bytes,(byte)0);}final boolean written=success;
                    handler.post(()->{saveWriting=false;if(pendingSave==save){if(written&&save.active()){pendingSave=null;handler.removeCallbacks(save.timeout);save.respond("saved",save.size);}else cancelSave(item);}});
                });return;
            }cancelSave(item);
        }catch(Exception ignored){if(pendingSave!=null&&pendingSave.item==item)cancelSave(item);}
    }
    private void attachmentResult(int result,Intent data){
        if(!saveGate.complete())return;pickerGate.complete();PendingSave save=pendingSave;
        if(save==null||!save.picking)return;save.picking=false;Uri uri=data==null?null:data.getData();
        try{if(result!=RESULT_OK||!save.active()||uri==null||!android.provider.DocumentsContract.isDocumentUri(this,uri)||(data.getFlags()&Intent.FLAG_GRANT_WRITE_URI_PERMISSION)==0||!NativeProtocol.pickerURI(uri.toString(),getPackageName()+".updates")||checkUriPermission(uri,android.os.Process.myPid(),android.os.Process.myUid(),Intent.FLAG_GRANT_WRITE_URI_PERMISSION)!=android.content.pm.PackageManager.PERMISSION_GRANTED){cancelSave(save.item);return;}
        save.uri=uri;save.respond("ready",0);}catch(RuntimeException invalid){cancelSave(save.item);}
    }
    private boolean externalSource(LiveTab item,long generation,String cookie){
        return !disposed&&item.alive&&visible==item&&item.signedIn&&item.generation==generation&&
            !preparing&&!probing&&!installGuard&&validated.contains(item.server.id)&&
            ServerAddress.sameOrigin(item.server.origin,item.view.getUrl())&&cookie!=null&&
            cookie.equals(NativeProtocol.sessionCookie(item.cookies.getCookie(item.server.origin)));
    }
    private void openExternal(LiveTab item,String raw){
        String url=NativeProtocol.externalHttpURL(raw);
        if(url==null||externalPrompt)return;
        long generation=item.generation;
        String cookie=NativeProtocol.sessionCookie(item.cookies.getCookie(item.server.origin));
        if(!externalSource(item,generation,cookie))return;
        // The WebMessage source is already checked by the exact-origin main-frame listener.
        // Confirm in trusted native UI: a web page cannot initiate browser launch silently.
        externalPrompt=true;
        AlertDialog confirm=new AlertDialog.Builder(this).setTitle("Открыть внешнюю ссылку?")
            .setMessage(url)
            .setPositiveButton("Открыть",(dialog,which)->{
                if(!externalSource(item,generation,cookie))return;
                try{
                    Intent intent=new Intent(Intent.ACTION_VIEW,Uri.parse(url));
                    intent.addCategory(Intent.CATEGORY_BROWSABLE);
                    startActivity(intent);
                }catch(Exception error){toast("Не удалось открыть ссылку в браузере.");}
            }).setNegativeButton("Отмена",null).create();
        confirm.setOnDismissListener(dialog->externalPrompt=false);
        confirm.show();
    }
    private void prepareOne(LiveTab tab,Consumer<Boolean> result){
        if(!tab.alive||!tab.started||tab.failed){result.accept(true);return;}
        if(tab.shell==null){result.accept(false);return;}
        if(tab.leave!=null){result.accept(false);return;}
        String id=UUID.randomUUID().toString();tab.pending=id;tab.leave=result;
        try{
            if(!send(tab,new JSONObject().put("action","prepareLeave").put("id",id))){tab.completeLeave(false);return;}
            handler.postDelayed(()->{if(id.equals(tab.pending))tab.completeLeave(false);},30000);
        }catch(Exception error){tab.completeLeave(false);}
    }
    private void prepareTabs(java.util.List<LiveTab> targets,Consumer<Boolean> result){
        if(preparing||installGuard||disposed){result.accept(false);return;}preparing=true;renderToolbar();
        LiveTab original=visible;
        Consumer<Boolean> complete=allowed->{preparing=false;if(!disposed){if(original!=null&&original.alive)showLive(original);renderToolbar();}result.accept(allowed&&!disposed);};
        prepareNext(targets,0,complete);
    }
    private void prepareNext(java.util.List<LiveTab> targets,int index,Consumer<Boolean> result){
        if(index==targets.size()){result.accept(true);return;}LiveTab tab=targets.get(index);
        if(tab.alive)showLive(tab);
        prepareOne(tab,allowed->{if(allowed)prepareNext(targets,index+1,result);else result.accept(false);});
    }
    void prepareAllForInstall(Consumer<Boolean> result){prepareTabs(new ArrayList<>(live.values()),allowed->{
        if(allowed&&!disposed){
            installGuard=true;installShield=new View(this);installShield.setClickable(true);installShield.setFocusable(true);
            content.addView(installShield,new FrameLayout.LayoutParams(-1,-1));renderToolbar();
        }
        result.accept(allowed&&!disposed);
    });}
    void releaseInstallGuard(){if(!installGuard)return;installGuard=false;if(installShield!=null){content.removeView(installShield);installShield=null;}if(!disposed)renderToolbar();}
    private void closeTab(NativeRegistry.Server server,NativeRegistry.Tab tab){
        LiveTab item=live.get(tab.id);prepareTabs(item==null?Collections.emptyList():Collections.singletonList(item),allowed->{
            if(!allowed){toast("Сначала сохраните изменения вкладки.");return;}boolean selected=tab.id.equals(server.activeTab);
            if(item!=null)destroyView(item);server.tabs.remove(tab);save();if(selected)activate(server,server.selected());else renderToolbar();
        });
    }
    private void removeServer(NativeRegistry.Server server){
        if(server==null)return;
        new AlertDialog.Builder(this).setTitle("Удалить сервер?").setMessage(server.label+"\n"+server.origin+"\nЛокальные вкладки и сессия сервера будут удалены. Данные на сервере останутся.")
            .setPositiveButton("Удалить",(d,w)->{
                ArrayList<LiveTab> targets=new ArrayList<>();for(LiveTab item:live.values())if(item.server==server)targets.add(item);
                prepareTabs(targets,allowed->{if(!allowed){toast("Сначала сохраните изменения.");return;}
                    boolean legacy=NativeRegistry.LEGACY.equals(server.profile);
                    if(legacy){registry.legacyClearPending=true;save();for(LiveTab target:targets)target.view.clearCache(true);}
                    invalidateTaskPageCache();calendarBridge().purge(server.origin,server.profile);for(LiveTab target:targets)destroyView(target);registry.servers.remove(server);validated.remove(server.id);
                    if(!legacy)registry.deletePending.add(server.profile);registry.active=registry.servers.isEmpty()?null:registry.servers.get(0).id;save();retryProfileDeletion();if(legacy)clearLegacy();
                    NativeRegistry.Server next=registry.server(registry.active);if(next==null)chooser();else selectServer(next);
                });
            }).setNegativeButton("Отмена",null).show();
    }
    private void clearLegacy(){
        if(legacyClearing||!registry.legacyClearPending)return;
        legacyClearing=true;
        try {
            // Default profile was exclusively reserved for the official server; it is never used for another origin.
            WebStorage.getInstance().deleteAllData();WebView cleanup=new WebView(this);cleanup.clearCache(true);cleanup.destroy();
            CookieManager manager=CookieManager.getInstance();manager.removeAllCookies(ignored->{
                try{manager.flush();registry.legacyClearPending=false;save();}catch(Exception error){toast("Очистка старого профиля будет продолжена после перезапуска.");}finally{legacyClearing=false;}
            });
        }catch(Exception error){legacyClearing=false;toast("Очистка старого профиля будет продолжена после перезапуска.");}
    }
    private void retryProfileDeletion(){
        if(!multiProfile)return;
        for(String profile:new ArrayList<>(registry.deletePending))try{
            if(ProfileStore.getInstance().deleteProfile(profile)||!ProfileStore.getInstance().getAllProfileNames().contains(profile))registry.deletePending.remove(profile);
        }catch(Exception ignored){/* Profile may still be loaded until the next process start; never reuse this ID. */}
        save();if(!registry.deletePending.isEmpty())toast("Удалённые профили недоступны; очистка продолжится после перезапуска приложения.");
    }
    private void destroyView(LiveTab item){
        revokeVoice(item);item.alive=false;item.invalidate();if(pickerTab==item&&chooseFiles!=null){chooseFiles.onReceiveValue(null);chooseFiles=null;pickerTab=null;}
        if(visible==item)detachVisible();live.remove(item.tab.id);try{item.cookies.flush();}catch(Exception ignored){}item.view.destroy();
    }
    void flushProfiles(){HashSet<CookieManager> managers=new HashSet<>();for(LiveTab item:live.values())if(managers.add(item.cookies))try{item.cookies.flush();}catch(Exception ignored){}}
    @Override protected void onActivityResult(int requestCode,int resultCode,Intent data){super.onActivityResult(requestCode,resultCode,data);if(requestCode==SAVE_ATTACHMENT){attachmentResult(resultCode,data);return;}if(requestCode==PICK_FILES&&pickerGate.complete()){
        ValueCallback<Uri[]> callback=chooseFiles;boolean valid=pickerTab!=null&&pickerTab.alive&&pickerTab.signedIn&&visible==pickerTab&&validated.contains(pickerTab.server.id)&&pickerGeneration==pickerTab.generation&&ServerAddress.sameOrigin(pickerTab.server.origin,pickerTab.view.getUrl());chooseFiles=null;pickerTab=null;
        if(callback!=null){Uri[] selected=null;try{if(valid){selected=WebChromeClient.FileChooserParams.parseResult(resultCode,data);if(selected!=null){if(selected.length>32)selected=null;else for(Uri uri:selected)if(uri==null||!NativeProtocol.pickerURI(uri.toString(),getPackageName()+".updates")||checkUriPermission(uri,android.os.Process.myPid(),android.os.Process.myUid(),Intent.FLAG_GRANT_READ_URI_PERMISSION)!=android.content.pm.PackageManager.PERMISSION_GRANTED){selected=null;break;}}}}catch(RuntimeException ignored){selected=null;}callback.onReceiveValue(selected);}
    }}
    @Override protected void onPause(){cancelTaskPage(null);dismissContextPopup(false);cancelTabDrag(false);finishReturningTabDrag();if(bundleFailed){super.onPause();return;}if(pendingSave!=null&&!pendingSave.picking)cancelSave(null);badgePaused=true;handler.removeCallbacks(badgeTick);clearBadges();if(registry!=null&&tabs!=null)renderToolbar();flushProfiles();save();if(visible!=null){revokeVoice(visible);visible.view.onPause();}super.onPause();}
    @Override protected void onResume(){super.onResume();badgePaused=false;if(visible!=null)visible.view.onResume();if(registry!=null)renderToolbar();}
    @Override public void onBackPressed(){if(contextPopup!=null){dismissContextPopup(true);return;}if(tabDrag!=null&&tabDrag.dragging){cancelTabDrag(true);return;}if(bundleFailed){finish();return;}if(preparing||probing||installGuard)return;LiveTab active=visible;if(active!=null&&active.view.canGoBack()){prepareTabs(Collections.singletonList(active),allowed->{if(allowed&&active.alive)active.view.goBack();});}else prepareTabs(new ArrayList<>(live.values()),allowed->{if(allowed)finish();else toast("Сначала сохраните изменения вкладок.");});}
    @Override protected void onDestroy(){if(calendar!=null)calendar.close();cancelTaskPage(null);if(taskPageExecutor!=null)taskPageExecutor.shutdownNow();if(libraryPageExecutor!=null)libraryPageExecutor.shutdownNow();dismissContextPopup(false);cancelTabDrag(false);finishReturningTabDrag();if(bundleFailed){saveExecutor.shutdownNow();disposed=true;discovery.shutdownNow();badgeExecutor.shutdownNow();super.onDestroy();return;}cancelSave(null);saveExecutor.shutdown();disposed=true;selectionGeneration++;handler.removeCallbacksAndMessages(null);save();discovery.shutdownNow();badgeExecutor.shutdownNow();updater.destroy();for(LiveTab tab:new ArrayList<>(live.values()))destroyView(tab);releaseInstallGuard();super.onDestroy();}
}
