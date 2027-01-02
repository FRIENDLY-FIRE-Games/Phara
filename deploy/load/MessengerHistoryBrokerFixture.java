package games.friendlyfire.phara;
import android.content.Context;
import org.json.*;
import java.util.*;
import java.nio.charset.StandardCharsets;

/** Separate signature-matching test APK; fake HTTP responses, actual Android KeyStore/private files. */
final class MessengerHistoryBrokerFixture {
    static final String ORIGIN="https://cache.fixture.invalid:18443",TAB="11111111-1111-4111-8111-111111111111",CHANNEL="22222222-2222-4222-8222-222222222222",PROFILE="phara-33333333-3333-4333-8333-333333333333",SERVER="44444444-4444-4444-8444-444444444444",MID="55555555-5555-4555-8555-555555555555",PROOF="A".repeat(43),TOKEN="B".repeat(43),COOKIE="__Host-phara_session="+"C".repeat(43);
    static void need(boolean b){if(!b)throw new AssertionError("messenger-history-fixture");}
    static byte[] bytes(JSONObject x){return x.toString().getBytes(StandardCharsets.UTF_8);}
    static JSONObject message(long seq,String title)throws Exception{return new JSONObject().put("id",MID).put("channelId",CHANNEL).put("messageSeq",1).put("authorId",8).put("createdAt","2027-01-02T00:00:00Z").put("version",seq).put("schemaVersion",1).put("body",new JSONObject().put("type","doc").put("content",new JSONArray().put(new JSONObject().put("type","paragraph").put("content",new JSONArray().put(new JSONObject().put("type","text").put("text",title)))))).put("plainText",title).put("receiptToken",TOKEN);}
    static JSONObject access(boolean ids,String proof)throws Exception{
        JSONArray statuses=new JSONArray();if(ids)statuses.put(new JSONObject().put("messageId",MID).put("receiptToken",TOKEN).put("receiptSummary",new JSONObject().put("expectedRecipientCount",1).put("deliveredCount",1).put("readCount",0).put("reactions",new JSONArray())));
        return new JSONObject().put("accountId",7).put("serverScope",SERVER).put("channelId",CHANNEL).put("membershipProof",proof).put("statuses",statuses);
    }
    static final class Host implements MessengerHistoryBroker.Host{
        final Object manager=new Object();long generation;String cookie=COOKIE;
        public MessengerHistoryBroker.Binding capture(){return new MessengerHistoryBroker.Binding(ORIGIN,PROFILE,TAB,ORIGIN+"/messenger/?nativeInstance="+TAB+"&channel="+CHANNEL,7,generation,manager);}
        public String cookie(MessengerHistoryBroker.Binding b){return cookie;}
    }
    static final class Fixture implements MessengerHistoryBroker.Transport{
        final Host h;int full,delta;boolean deny,stale,changeProof,transientFailure,cursorReset;
        Fixture(Host h){this.h=h;}
        public MessengerHistoryBroker.Reply get(MessengerHistoryBroker.Binding binding,String cookie,String route)throws Exception{
            need(COOKIE.equals(cookie)&&MessengerHistoryHttpsTransport.allowed(CHANNEL,route));JSONObject response;
            if(deny)return new MessengerHistoryBroker.Reply(404,"no-store",null);if(route.contains("events?")&&transientFailure)return new MessengerHistoryBroker.Reply(503,"no-store",null);if(route.contains("events?")&&cursorReset)return new MessengerHistoryBroker.Reply(409,"no-store",null);
            if("/session".equals(route))response=new JSONObject().put("accountId",7).put("serverScope",SERVER).put("capabilities",new JSONArray());
            else if(route.endsWith("/cache-access"))response=access(false,PROOF);
            else if(route.contains("/cache-access?ids=")){need(route.endsWith(MID));response=access(true,changeProof?"D".repeat(43):PROOF);}
            else if(route.endsWith("messages?limit=50")){full++;response=new JSONObject().put("serverCursor",1).put("more",false).put("messages",new JSONArray().put(message(1,"initial")));}
            else if(route.endsWith("events?after=1&limit=100")){delta++;response=new JSONObject().put("cursor",2).put("more",false).put("events",new JSONArray().put(new JSONObject().put("eventSeq",2).put("type","message.created").put("message",message(2,"updated"))));}
            else if(route.endsWith("events?after=2&limit=100"))response=new JSONObject().put("cursor",2).put("more",false).put("events",new JSONArray());
            else throw new AssertionError("unexpected-route");
            if(stale&&route.contains("events?"))h.generation++;
            return new MessengerHistoryBroker.Reply(200,"no-store",bytes(response));
        }
    }
    static void run(Context c,String phase)throws Exception{
        AndroidMessengerHistoryStore store=new AndroidMessengerHistoryStore(c);MessengerHistoryCrypto.Scope scope=new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,PROOF);
        Host host=new Host();Fixture fixture=new Fixture(host);MessengerHistoryBroker broker=new MessengerHistoryBroker(host,fixture,store);
        if("prepare".equals(phase)){
            need(store.invalidateAll());MessengerHistoryBroker.Result result=broker.read();need(result!=null&&"snapshot".equals(result.source)&&fixture.full==1&&fixture.delta==0);
            need(result.page.getJSONArray("messages").getJSONObject(0).getString("receiptToken").equals(TOKEN));
            String disk=new String(store.read(scope),StandardCharsets.UTF_8);need(disk.contains("initial")&&!disk.contains("receiptToken")&&!disk.contains("receiptSummary")&&!disk.contains(TOKEN));
        }else if("restart".equals(phase)){
            String before=new String(store.read(scope),StandardCharsets.UTF_8);need(before.contains("initial")&&!before.contains(TOKEN));
            MessengerHistoryBroker.Result changed=broker.read();need(changed!=null&&"replay".equals(changed.source)&&fixture.full==0&&fixture.delta==1&&changed.page.getJSONArray("messages").getJSONObject(0).getString("plainText").equals("updated"));
            String disk=new String(store.read(scope),StandardCharsets.UTF_8);need(disk.contains("updated")&&!disk.contains(TOKEN));
            fixture.transientFailure=true;need(broker.read()==null&&Arrays.equals(disk.getBytes(StandardCharsets.UTF_8),store.read(scope))&&fixture.full==0);fixture.transientFailure=false;
            need("replay".equals(broker.read().source)&&fixture.full==0);
            fixture.stale=true;need(broker.read()==null);fixture.stale=false;
            fixture.cursorReset=true;need("snapshot".equals(broker.read().source)&&fixture.full==1);fixture.cursorReset=false;
            fixture.changeProof=true;need(broker.read()==null&&store.read(scope)==null);fixture.changeProof=false;
            need(broker.read()!=null);fixture.deny=true;need(broker.read()==null&&store.read(scope)==null);need(store.invalidateAll());
        }else throw new AssertionError();
        android.util.Log.i("PharaCacheFixture","PASS Messenger durable broker synthetic "+phase+" with real AndroidKeyStore and no persisted receipt token");
        runOlder(c,phase);
    }
    private static final String NEW_TOKEN="E".repeat(43);
    private static final class OlderHost implements MessengerHistoryBroker.Host{
        final Object manager=new Object();long generation,before=5;String cookie=COOKIE;
        public MessengerHistoryBroker.Binding capture(){return new MessengerHistoryBroker.Binding(ORIGIN,PROFILE,TAB,ORIGIN+"/messenger/?nativeInstance="+TAB+"&channel="+CHANNEL,7,generation,manager,before);}
        public String cookie(MessengerHistoryBroker.Binding b){return cookie;}
    }
    private static final class OlderFixture implements MessengerHistoryBroker.Transport{
        final OlderHost host;int full,matched;long cursor=3;String token=TOKEN;boolean oldServer,malformedCursor,stale,deny,changeProof,missing;
        OlderFixture(OlderHost h){host=h;}
        String tag(){return "\"phara-history-"+(oldServer?"":"body-")+"v1-"+(host.before==5?"a":"b").repeat(64)+"\"";}
        public MessengerHistoryBroker.Reply get(MessengerHistoryBroker.Binding b,String cookie,String route)throws Exception{return getConditional(b,cookie,route,null);}
        public MessengerHistoryBroker.Reply getConditional(MessengerHistoryBroker.Binding b,String cookie,String route,String etag)throws Exception{
            need(COOKIE.equals(cookie)&&b.before==host.before&&MessengerHistoryHttpsTransport.allowed(CHANNEL,route));if(deny)return new MessengerHistoryBroker.Reply(403,"no-store",null);JSONObject response;
            if("/session".equals(route))response=new JSONObject().put("accountId",7).put("serverScope",SERVER).put("capabilities",new JSONArray());
            else if(route.endsWith("/cache-access"))response=access(false,PROOF);
            else if(route.contains("/cache-access?ids=")){need(route.endsWith(MID));response=access(!missing,changeProof?"D".repeat(43):PROOF);if(!missing)response.getJSONArray("statuses").getJSONObject(0).put("receiptToken",token);}
            else if(route.endsWith("messages?before="+b.before+"&limit=50")){
                if(stale)host.generation++;if(tag().equals(etag)){matched++;return new MessengerHistoryBroker.Reply(304,"no-store",null,tag(),oldServer?null:malformedCursor?"bad":Long.toString(cursor));}
                full++;response=new JSONObject().put("serverCursor",cursor).put("more",true).put("before",1).put("messages",new JSONArray().put(message(1,"older body")));
                return new MessengerHistoryBroker.Reply(200,"no-store",bytes(response),tag(),oldServer?null:Long.toString(cursor));
            }else throw new AssertionError("older unexpected route");return new MessengerHistoryBroker.Reply(200,"no-store",bytes(response));
        }
    }
    private static MessengerHistoryCrypto.Scope olderScope(long before){return new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,PROOF,before);}
    private static void runOlder(Context c,String phase)throws Exception{
        AndroidMessengerOlderHistoryStore store=new AndroidMessengerOlderHistoryStore(c);OlderHost host=new OlderHost();OlderFixture f=new OlderFixture(host);MessengerHistoryBroker broker=new MessengerHistoryBroker(host,f,store);
        MessengerHistoryCrypto.Scope a=olderScope(5),b=olderScope(10),recent=new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,PROOF);
        need(!a.id().equals(b.id())&&!a.id().equals(recent.id())&&MessengerHistoryHttpsTransport.allowed(CHANNEL,"/channels/"+CHANNEL+"/messages?before=5&limit=50")&&!MessengerHistoryHttpsTransport.allowed(CHANNEL,"/channels/"+CHANNEL+"/messages?before=0&limit=50")&&!MessengerHistoryHttpsTransport.allowed(CHANNEL,"/channels/"+CHANNEL+"/messages?before=9999999999999999&limit=50"));
        if("prepare".equals(phase)){
            need(store.invalidateAll());MessengerHistoryBroker.Result first=broker.read();need(first!=null&&"older-200".equals(first.source)&&first.before==5&&first.page.getLong("serverCursor")==3);host.before=10;need("older-200".equals(broker.read().source)&&f.full==2&&store.read(a)!=null&&store.read(b)!=null);
            String persisted=new String(store.read(a),StandardCharsets.UTF_8);need(persisted.contains("older body")&&!persisted.contains("receiptToken")&&!persisted.contains("receiptSummary")&&!persisted.contains(TOKEN)&&persisted.contains("phara-history-body-v1"));
            need(new AndroidMessengerHistoryStore(c).read(recent)!=null); // older purge never touches recent replay
        }else if("restart".equals(phase)){
            need(store.read(a)!=null&&store.read(b)!=null);f.cursor=9;f.token=NEW_TOKEN;
            MessengerHistoryBroker.Result first=broker.read();need(first!=null&&"older-304".equals(first.source)&&first.before==5&&first.page.getLong("serverCursor")==9&&first.page.getJSONArray("messages").getJSONObject(0).getString("receiptToken").equals(NEW_TOKEN)&&f.full==0&&f.matched==1);
            String persisted=new String(store.read(a),StandardCharsets.UTF_8);need(!persisted.contains(NEW_TOKEN)&&!persisted.contains("receiptToken")&&!persisted.contains("receiptSummary"));
            f.malformedCursor=true;need("older-200".equals(broker.read().source)&&f.full==1);f.malformedCursor=false;
            f.oldServer=true;need("older-200".equals(broker.read().source)&&"older-304".equals(broker.read().source));f.oldServer=false;
            f.stale=true;need(broker.read()==null);f.stale=false;
            f.changeProof=true;need(broker.read()==null&&store.read(a)==null&&store.read(b)!=null);f.changeProof=false;
            need(broker.read()!=null);f.missing=true;need(broker.read()==null&&store.read(a)==null);f.missing=false;
            need(broker.read()!=null);f.deny=true;need(broker.read()==null&&store.read(a)==null&&store.read(b)==null);need(store.invalidateAll());
        }else throw new AssertionError();
        android.util.Log.i("PharaCacheFixture","PASS Messenger older bounded body-only 200/304 "+phase+" with real AndroidKeyStore, fresh cursor/receipts and no persisted capability");
    }
}
