package games.friendlyfire.phara;
import android.content.Context;
import org.json.*;
import java.util.Arrays;
import java.nio.charset.StandardCharsets;

final class WorkspacePersonalPageBrokerFixture {
    static final String ORIGIN="https://personal.fixture.invalid:18443",TAB="11111111-1111-4111-8111-111111111111",PROFILE="phara-22222222-2222-4222-8222-222222222222",SERVER="33333333-3333-4333-8333-333333333333",COOKIE="__Host-phara_session="+"C".repeat(43);
    static void need(boolean b){if(!b)throw new AssertionError();}
    static byte[] bytes(JSONObject o){return o.toString().getBytes(StandardCharsets.UTF_8);}
    static final class Host implements WorkspacePersonalPageBroker.Host{
        final Object manager=new Object();final WorkspacePersonalPageCrypto.Lane lane;long generation;
        Host(WorkspacePersonalPageCrypto.Lane lane){this.lane=lane;}
        public WorkspacePersonalPageBroker.Binding capture(){return new WorkspacePersonalPageBroker.Binding(ORIGIN,PROFILE,TAB,ORIGIN+"/?nativeInstance="+TAB,7,generation,manager,lane);}
        public String cookie(WorkspacePersonalPageBroker.Binding b){return COOKIE;}
    }
    static final class Transport implements WorkspacePersonalPageBroker.Transport{
        final Host h;int full,matched;boolean mismatch,deny,stale,changedRole,wrongUnread,oldBackend;long roleReads;
        Transport(Host h){this.h=h;}
        byte[] raw()throws Exception{
            if(h.lane==WorkspacePersonalPageCrypto.Lane.NAVIGATION)return "{\"visibleTabs\":[\"tasks\"],\"recentSpaces\":[1]}".getBytes(StandardCharsets.UTF_8);
            JSONObject n=new JSONObject().put("source","task").put("id",1).put("spaceId",1).put("taskId",2).put("title","Synthetic inbox row").put("kind","assigned").put("createdAt","2027-01-02T00:00:00Z").put("readAt",wrongUnread?"2027-01-02T00:00:01Z":JSONObject.NULL);
            return bytes(new JSONObject().put("unread",1).put("next",JSONObject.NULL).put("notifications",new JSONArray().put(n)));
        }
        public WorkspacePersonalPageBroker.Reply get(WorkspacePersonalPageBroker.Binding b,String cookie,boolean session,long account,String tag)throws Exception{
            need(COOKIE.equals(cookie)&&b.lane==h.lane);if(session){need(account==0&&tag==null);return new WorkspacePersonalPageBroker.Reply(200,null,"no-store",bytes(new JSONObject().put("accountId",7).put("serverScope",SERVER).put("admin",changedRole&&++roleReads>1).put("tasksEnabled",true)));}
            need(account==7);if(deny)return new WorkspacePersonalPageBroker.Reply(403,null,"no-store",null);if(stale)h.generation++;
            byte[] raw=raw();String exact=WorkspacePersonalPageCrypto.exactTag(raw,h.lane,7);
            if(exact.equals(tag)&&!oldBackend){matched++;return new WorkspacePersonalPageBroker.Reply(304,mismatch?"\"phara-personal-page-v1-"+"b".repeat(64)+"\"":exact,"no-store",null);}
            full++;byte[] wire=Arrays.copyOf(raw,raw.length+1);wire[raw.length]=10;return new WorkspacePersonalPageBroker.Reply(200,oldBackend?null:exact,"no-store",wire);
        }
    }
    static void run(Context c,String phase)throws Exception{
        AndroidWorkspacePersonalPageStore store=new AndroidWorkspacePersonalPageStore(c);
        if("prepare".equals(phase))need(store.invalidateAll());
        for(WorkspacePersonalPageCrypto.Lane lane:WorkspacePersonalPageCrypto.Lane.values()){
            WorkspacePersonalPageCrypto.Scope scope=new WorkspacePersonalPageCrypto.Scope(ORIGIN,SERVER,PROFILE,7,lane);Host h=new Host(lane);Transport t=new Transport(h);WorkspacePersonalPageBroker b=new WorkspacePersonalPageBroker(h,t,store);
            if("prepare".equals(phase)){WorkspacePersonalPageBroker.Result result=b.read();need(result!=null&&"live-200".equals(result.source)&&result.route.equals(lane.route)&&t.full==1&&store.read(scope)!=null);}
            else if("restart".equals(phase)){
                need(store.read(scope)!=null);WorkspacePersonalPageBroker.Result result=b.read();need(result!=null&&"live-304".equals(result.source)&&t.matched==1&&t.full==0);
                t.stale=true;need(b.read()==null);t.stale=false;t.mismatch=true;need(b.read()==null&&store.read(scope)==null);t.mismatch=false;
                need(b.read()!=null);t.changedRole=true;need(b.read()==null&&store.read(scope)==null);t.changedRole=false;
                need(b.read()!=null);t.deny=true;need(b.read()==null&&store.read(scope)==null);t.deny=false;t.oldBackend=true;need(b.read()==null);t.oldBackend=false;
                if(lane==WorkspacePersonalPageCrypto.Lane.UNREAD){t.wrongUnread=true;need(b.read()==null&&store.read(scope)==null);}
            }else throw new AssertionError();
        }
        if("restart".equals(phase))need(store.invalidateAll());
        android.util.Log.i("PharaCacheFixture","PASS Workspace personal navigation/inbox/unread synthetic "+phase+" with real AndroidKeyStore conditional exact ETag and role/denial");
    }
}
