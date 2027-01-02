package games.friendlyfire.phara;
import android.content.Context;
import org.json.*;
import java.nio.charset.StandardCharsets;

final class MessengerMemberListBrokerFixture {
    static final String ORIGIN="https://list.fixture.invalid:18443",TAB="11111111-1111-4111-8111-111111111111",PROFILE="phara-22222222-2222-4222-8222-222222222222",SERVER="33333333-3333-4333-8333-333333333333",CHANNEL="44444444-4444-4444-8444-444444444444",TAG="\"phara-member-list-v1-"+"a".repeat(64)+"\"",COOKIE="__Host-phara_session="+"C".repeat(43);
    static void need(boolean b){if(!b)throw new AssertionError();}
    static byte[] bytes(JSONObject o){return o.toString().getBytes(StandardCharsets.UTF_8);}
    static final class Host implements MessengerMemberListBroker.Host{
        final Object manager=new Object();long generation;public MessengerMemberListBroker.Binding capture(){return new MessengerMemberListBroker.Binding(ORIGIN,PROFILE,TAB,ORIGIN+"/messenger/?nativeInstance="+TAB,0,generation,manager);}public String cookie(MessengerMemberListBroker.Binding b){return COOKIE;}
    }
    static final class Transport implements MessengerMemberListBroker.Transport{
        final Host h;int full,matched;boolean mismatch,deny,stale,nonmember;Transport(Host h){this.h=h;}
        public MessengerMemberListBroker.Reply get(MessengerMemberListBroker.Binding b,String cookie,boolean session,long account,String tag)throws Exception{
            need(COOKIE.equals(cookie));if(session){need(account==0&&tag==null);return new MessengerMemberListBroker.Reply(200,null,"no-store",bytes(new JSONObject().put("accountId",7).put("serverScope",SERVER).put("platformAdmin",false).put("capabilities",new JSONArray().put("receipts-v1"))));}
            need(account==7);if(deny)return new MessengerMemberListBroker.Reply(403,null,"no-store",null);if(stale)h.generation++;
            if(TAG.equals(tag)&&!nonmember){matched++;return new MessengerMemberListBroker.Reply(304,mismatch?"\"phara-member-list-v1-"+"b".repeat(64)+"\"":TAG,"no-store",null);}
            full++;JSONObject c=new JSONObject().put("id",CHANNEL).put("kind","text").put("visibility","private").put("name","Synthetic joined channel").put("description","Synthetic").put("emoji","").put("creatorId",8).put("version",1).put("canManage",false).put("member",!nonmember).put("unread",0);
            return new MessengerMemberListBroker.Reply(200,TAG,"no-store",bytes(new JSONObject().put("channels",new JSONArray().put(c))));
        }
    }
    static void run(Context c,String phase)throws Exception{
        AndroidMessengerMemberListStore store=new AndroidMessengerMemberListStore(c);MessengerMemberListCrypto.Scope scope=new MessengerMemberListCrypto.Scope(ORIGIN,SERVER,PROFILE,7);
        Host h=new Host();Transport transport=new Transport(h);MessengerMemberListBroker broker=new MessengerMemberListBroker(h,transport,store);
        if("prepare".equals(phase)){need(store.invalidateAll());MessengerMemberListBroker.Result r=broker.read();need(r!=null&&"live-200".equals(r.source)&&transport.full==1&&store.read(scope)!=null);}
        else if("restart".equals(phase)){need(store.read(scope)!=null);MessengerMemberListBroker.Result r=broker.read();need(r!=null&&"live-304".equals(r.source)&&transport.matched==1&&transport.full==0);transport.stale=true;need(broker.read()==null);transport.stale=false;transport.mismatch=true;need(broker.read()==null&&store.read(scope)==null);transport.mismatch=false;need(broker.read()!=null);transport.deny=true;need(broker.read()==null&&store.read(scope)==null);transport.deny=false;transport.nonmember=true;need(broker.read()==null&&store.read(scope)==null);need(store.invalidateAll());}
        else throw new AssertionError();
        android.util.Log.i("PharaCacheFixture","PASS Messenger joined-list synthetic "+phase+" with real AndroidKeyStore conditional 200/304 and denial");
    }
}
