package games.friendlyfire.phara;

import android.content.Context;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.util.*;

/** Test-only helper for a dedicated ephemeral fixture APK, called in two independent instrumentations.
 * No ordinary application registration, real origin, network, cookie or account.
 */
public final class MessengerDiscussionPageDeviceReview {
    private static final String ORIGIN="https://fixture.invalid",TAB="11111111-1111-4111-8111-111111111111",PROFILE="phara-22222222-2222-4222-8222-222222222222",SERVER="33333333-3333-4333-8333-333333333333";
    private static final String TAG="\"phara-discussion-page-v1-"+"a".repeat(64)+"\"",COOKIE="__Host-phara_session="+"A".repeat(43),URL=ORIGIN+"/messenger/?nativeInstance="+TAB;
    private static final byte[] PAGE=("{\"rows\":[{\"channelId\":\""+TAB+"\",\"rootId\":\""+SERVER+"\",\"rootDeleted\":false,\"authorId\":7,\"rootAt\":\"2027-01-02T00:00:00Z\",\"text\":\"synthetic-private-preview\",\"replyCount\":1,\"lastAt\":\"2027-01-02T00:01:00Z\",\"participantIds\":[8],\"unread\":1,\"channelVersion\":1}],\"people\":[{\"accountId\":7,\"displayName\":\"fixture\",\"handle\":\"fixture\"}],\"more\":false}\n").getBytes(StandardCharsets.UTF_8);
    private static void need(boolean b){if(!b)throw new AssertionError("discussion-device-fixture");}
    private static final class Host implements MessengerDiscussionPageBroker.Host{
        final Object manager=new Object();boolean unread;long gen=1;
        @Override public MessengerDiscussionPageBroker.Binding capture(){return new MessengerDiscussionPageBroker.Binding(ORIGIN,PROFILE,TAB,URL,7,gen,manager,unread);}
        @Override public String cookie(MessengerDiscussionPageBroker.Binding b){return COOKIE;}
    }
    private static MessengerDiscussionPageBroker.Reply session(boolean enabled){return new MessengerDiscussionPageBroker.Reply(200,null,"no-store",("{\"accountId\":7,\"serverScope\":\""+SERVER+"\",\"platformAdmin\":false,\"capabilities\":["+(enabled?"\"discussions-review-v1\"":"")+"]}").getBytes(StandardCharsets.UTF_8));}
    public static void run(Context context,String phase)throws Exception{
        need("games.friendlyfire.phara.discussion.cache.fixture".equals(context.getPackageName()));
        // Current server Person projection omits nonempty avatar URLs. Never
        // retain an unreviewed URL (including its query or embedded token).
        org.json.JSONObject avatar=MessengerDiscussionPageBroker.page(PAGE,false);
        org.json.JSONObject person=avatar.getJSONArray("people").getJSONObject(0);
        person.put("avatarUrl","");need(MessengerDiscussionPageBroker.page(avatar.toString().getBytes(StandardCharsets.UTF_8),false)!=null);
        for(Object bad:new Object[]{"https://fixture.invalid/avatar?token=synthetic",org.json.JSONObject.NULL}){
            person.put("avatarUrl",bad);
            try{MessengerDiscussionPageBroker.page(avatar.toString().getBytes(StandardCharsets.UTF_8),false);throw new AssertionError("nonempty avatar accepted");}catch(IllegalArgumentException expected){}
        }
        AndroidMessengerDiscussionPageStore store=new AndroidMessengerDiscussionPageStore(context);Host host=new Host();MessengerDiscussionPageCrypto.Scope scope=new MessengerDiscussionPageCrypto.Scope(ORIGIN,SERVER,PROFILE,7,false);
        List<String> calls=new ArrayList<>();
        if("seed".equals(phase)){
            need(store.invalidateAll());MessengerDiscussionPageBroker.Result result=new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{calls.add(s?"session":"page");need(COOKIE.equals(c)&&(!s? a==7&&tag==null:a==0));return s?session(true):new MessengerDiscussionPageBroker.Reply(200,TAG,"no-store",PAGE.clone());},store).read();
            need(result!=null&&"live-200".equals(result.source)&&!result.unreadOnly&&calls.equals(Arrays.asList("session","page","session")));
            KeyStore keys=KeyStore.getInstance("AndroidKeyStore");keys.load(null);java.security.Key key=keys.getKey("phara-messenger-discussion-page-v1-"+scope.id(),null);need(key!=null&&key.getEncoded()==null);return;
        }
        need("restore".equals(phase));
        // A fresh Android process must acquire a current session before the
        // retained validator can be used, then obtain live 304 and recheck.
        MessengerDiscussionPageBroker.Result result=new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{calls.add(s?"session":"page");need(c.equals(COOKIE));if(s)return session(true);need(a==7&&TAG.equals(tag));return new MessengerDiscussionPageBroker.Reply(304,TAG,"no-store",null);},store).read();
        need(result!=null&&"live-304".equals(result.source)&&calls.equals(Arrays.asList("session","page","session")));
        host.unread=true;need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{if(s)return session(true);need(tag==null);return new MessengerDiscussionPageBroker.Reply(304,TAG,"no-store",null);},store).read()==null);
        host.unread=false;need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{if(s)return session(true);host.gen++;return new MessengerDiscussionPageBroker.Reply(304,TAG,"no-store",null);},store).read()==null);
        need(store.read(scope)==null);need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->s?session(true):new MessengerDiscussionPageBroker.Reply(200,TAG,"no-store",PAGE.clone()),store).read()!=null);
        need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->s?session(true):new MessengerDiscussionPageBroker.Reply(403,null,"no-store",null),store).read()==null&&store.read(scope)==null);
        need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->s?session(true):new MessengerDiscussionPageBroker.Reply(200,TAG,"no-store",PAGE.clone()),store).read()!=null);
        need(new MessengerDiscussionPageBroker(host,(b,c,s,a,tag)->{need(s);return session(false);},store).read()==null&&store.read(scope)==null);
        need(store.invalidateAll());
    }
}
