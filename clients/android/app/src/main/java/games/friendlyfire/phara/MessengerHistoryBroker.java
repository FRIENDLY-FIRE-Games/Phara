package games.friendlyfire.phara;

import org.json.*;
import java.util.*;
import java.nio.*;
import java.nio.charset.*;
import java.time.Instant;
import static games.friendlyfire.phara.MessengerHistoryCrypto.need;

/** Fixed recent-history native broker. It releases only fresh authenticated representations. */
final class MessengerHistoryBroker {
    static final class Binding {
        final String origin,profile,tab,url,channel;final long account,generation,before;final Object profileIdentity;
        Binding(String origin,String profile,String tab,String url,long account,long generation,Object manager){this(origin,profile,tab,url,account,generation,manager,0);}
        Binding(String origin,String profile,String tab,String url,long account,long generation,Object manager,long before){
            channel=MessengerHistoryCrypto.channel(origin,tab,url);
            need(origin!=null&&origin.equals(ServerAddress.canonical(origin))&&NativeProtocol.profileSupported(true,origin,profile)&&!"legacy".equals(profile)&&channel!=null&&TaskPageRepresentation.positive(account)&&generation>=0&&manager!=null&&(before==0||TaskPageRepresentation.positive(before)));
            this.origin=origin;this.profile=profile;this.tab=tab;this.url=url;this.account=account;this.generation=generation;this.profileIdentity=manager;this.before=before;
        }
        boolean same(Binding b){return b!=null&&profileIdentity==b.profileIdentity&&account==b.account&&generation==b.generation&&before==b.before&&origin.equals(b.origin)&&profile.equals(b.profile)&&tab.equals(b.tab)&&url.equals(b.url)&&channel.equals(b.channel);}
    }
    interface Host{Binding capture()throws Exception;String cookie(Binding b)throws Exception;}
    interface Transport{Reply get(Binding b,String cookie,String route)throws Exception;default Reply getConditional(Binding b,String cookie,String route,String etag)throws Exception{return get(b,cookie,route);} }
    interface Store{byte[] read(MessengerHistoryCrypto.Scope s);boolean write(MessengerHistoryCrypto.Scope s,byte[] body,Runnable current);void remove(MessengerHistoryCrypto.Scope s);boolean invalidateAll();default void touch(MessengerHistoryCrypto.Scope s,Runnable current){current.run();}}
    static final class Reply{final int status;final String cacheControl,etag,cursor;final byte[] body;Reply(int s,String c,byte[] b){this(s,c,b,null,null);}Reply(int s,String c,byte[] b,String tag){this(s,c,b,tag,null);}Reply(int s,String c,byte[] b,String tag,String cursor){status=s;cacheControl=c;body=b;etag=tag;this.cursor=cursor;}}
    static final class Result{final JSONObject page;final String source,serverScope,channelId;final long accountId,before;Result(JSONObject p,String s,String server,Binding b){page=p;source=s;serverScope=server;channelId=b.channel;accountId=b.account;before=b.before;}}
    private final Host host;private final Transport transport;private final Store store;
    MessengerHistoryBroker(Host h,Transport t,Store s){host=h;transport=t;store=s;}
    private static boolean uuid(Object v){return v instanceof String&&MessengerHistoryCrypto.uuid((String)v);}
    private static boolean integer(Object v,long min){return (v instanceof Integer||v instanceof Long)&&((Number)v).longValue()>=min&&((Number)v).longValue()<=TaskPageRepresentation.MAX_SAFE;}
    private static void shape(JSONObject o,String required,String optional)throws Exception{
        Set<String> keys=new HashSet<>(Arrays.asList(required.split(" ")));keys.remove("");Set<String> allowed=new HashSet<>(keys);allowed.addAll(Arrays.asList(optional.split(" ")));
        Iterator<String> i=o.keys();while(i.hasNext()){String k=i.next();need(allowed.contains(k));keys.remove(k);}need(keys.isEmpty());
    }
    private static JSONObject parse(byte[] raw)throws Exception{
        need(raw!=null&&raw.length>0&&raw.length<=MessengerHistoryCrypto.MAX);
        String s=StandardCharsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(raw)).toString();
        JSONTokener t=new JSONTokener(s);Object o=t.nextValue();need(o instanceof JSONObject&&t.nextClean()==0);return (JSONObject)o;
    }
    private static byte[] serial(JSONObject o){byte[] b=o.toString().getBytes(StandardCharsets.UTF_8);need(b.length>0&&b.length<=MessengerHistoryCrypto.MAX);return b;}
    private static JSONObject object(JSONObject o,String name)throws Exception{Object v=o.get(name);need(v instanceof JSONObject);return (JSONObject)v;}
    private static JSONArray array(JSONObject o,String name)throws Exception{Object v=o.get(name);need(v instanceof JSONArray);return (JSONArray)v;}
    private static String string(JSONObject o,String name)throws Exception{Object v=o.get(name);need(v instanceof String);return (String)v;}
    private static long number(JSONObject o,String name,long min)throws Exception{Object v=o.get(name);need(integer(v,min));return ((Number)v).longValue();}
    private static boolean bool(JSONObject o,String name)throws Exception{Object v=o.get(name);need(v instanceof Boolean);return (Boolean)v;}
    private static JSONObject clone(JSONObject o)throws Exception{return new JSONObject(o.toString());}
    private static boolean one(String v,String... choices){return Arrays.asList(choices).contains(v);}
    private static void tree(JSONObject n,int depth,int[] count)throws Exception{
        need(depth<=12&&++count[0]<=512);shape(n,"type","content text attrs marks");
        need(one(string(n,"type"),"doc","paragraph","text","hardBreak","codeBlock","blockquote","bulletList","orderedList","listItem","userMention","channelMention"));
        if(n.has("text"))need(string(n,"text").length()<=16000);
        if(n.has("attrs")){JSONObject a=object(n,"attrs");Iterator<String> it=a.keys();while(it.hasNext()){String k=it.next();Object v=a.get(k);need(one(k,"start","type","language","accountId","handleSnapshot","serverScope","kind")&&(v==JSONObject.NULL||v instanceof String||v instanceof Number));}}
        if(n.has("content")){JSONArray a=array(n,"content");for(int i=0;i<a.length();i++)tree(a.getJSONObject(i),depth+1,count);}
        if(n.has("marks")){JSONArray a=array(n,"marks");need(a.length()<=6);for(int i=0;i<a.length();i++){JSONObject m=a.getJSONObject(i);shape(m,"type","attrs");String k=string(m,"type");need(one(k,"bold","italic","strike","underline","code","link"));if(m.has("attrs")){need("link".equals(k));JSONObject attrs=object(m,"attrs");shape(attrs,"href","");need(string(attrs,"href").matches("(?is)^https?://.+"));}}}
    }
    private static JSONObject project(JSONObject m,String channel)throws Exception{
        need(uuid(m.get("id"))&&channel.equals(string(m,"channelId")));number(m,"messageSeq",1);number(m,"authorId",1);number(m,"version",1);need(number(m,"schemaVersion",1)==1);
        Instant.parse(string(m,"createdAt"));need(string(m,"plainText").length()<=16000);
        JSONObject body=object(m,"body");need("doc".equals(string(body,"type")));tree(body,0,new int[]{0});need(body.toString().getBytes(StandardCharsets.UTF_8).length<=32768);
        JSONObject row=new JSONObject();for(String k:"id channelId messageSeq authorId createdAt version schemaVersion body plainText".split(" "))row.put(k,m.get(k));
        if(m.has("clientMessageId")){need(uuid(m.get("clientMessageId")));row.put("clientMessageId",m.get("clientMessageId"));}
        if(m.has("threadRootId"))need(uuid(m.get("threadRootId")));
        if(m.has("attachments")){JSONArray a=array(m,"attachments"),out=new JSONArray();need(a.length()<=4);for(int i=0;i<a.length();i++){JSONObject x=a.getJSONObject(i);need(uuid(x.get("id")));need(string(x,"filename").length()<=512&&string(x,"contentType").length()<=256);need(number(x,"size",1)<=5*1024*1024);JSONObject y=new JSONObject();for(String k:"id filename size contentType".split(" "))y.put(k,x.get(k));if(x.has("presentation")){need("image".equals(string(x,"presentation")));y.put("presentation","image");}out.put(y);}row.put("attachments",out);}
        return row;
    }
    static JSONObject record(JSONObject raw,String channel)throws Exception{
        shape(raw,"schema cursor more messages","");need(number(raw,"schema",1)==1);number(raw,"cursor",0);boolean more=bool(raw,"more");JSONArray a=array(raw,"messages");need(a.length()<=50&&(!more||a.length()>0));
        long seq=0;Set<String> ids=new HashSet<>();JSONArray rows=new JSONArray();for(int i=0;i<a.length();i++){JSONObject m=a.getJSONObject(i);shape(m,"id channelId messageSeq authorId createdAt version schemaVersion body plainText","attachments clientMessageId");long n=number(m,"messageSeq",1);need(n>seq&&ids.add(string(m,"id")));seq=n;rows.put(project(m,channel));}
        JSONObject r=new JSONObject().put("schema",1).put("cursor",raw.get("cursor")).put("more",more).put("messages",rows);serial(r);return r;
    }
    static JSONObject snapshot(JSONObject raw,String channel)throws Exception{
        JSONArray a=array(raw,"messages"),rows=new JSONArray();need(a.length()<=50);for(int i=0;i<a.length();i++){JSONObject m=a.getJSONObject(i);need(!m.has("threadRootId"));rows.put(project(m,channel));}
        return record(new JSONObject().put("schema",1).put("cursor",raw.get("serverCursor")).put("more",raw.get("more")).put("messages",rows),channel);
    }
    static JSONObject replay(JSONObject initial,List<JSONObject> pages,String channel)throws Exception{
        initial=record(initial,channel);need(!pages.isEmpty()&&pages.size()<=4);
        long cursor=number(initial,"cursor",0);boolean more=bool(initial,"more");Map<String,JSONObject> rows=new HashMap<>();Set<String> removed=new HashSet<>();JSONArray a=array(initial,"messages");for(int i=0;i<a.length();i++){JSONObject m=a.getJSONObject(i);rows.put(string(m,"id"),m);}
        for(int i=0;i<pages.size();i++){JSONObject page=pages.get(i);long next=number(page,"cursor",cursor);boolean finalMore=bool(page,"more");need(finalMore==(i<pages.size()-1)&&(!finalMore||next>cursor));JSONArray events=array(page,"events");need(events.length()<=100);long prev=0;
            for(int j=0;j<events.length();j++){JSONObject e=events.getJSONObject(j);long seq=number(e,"eventSeq",1);need(seq>prev&&seq<=next);prev=seq;String type=string(e,"type");
                if("message.created".equals(type)){JSONObject m=object(e,"message"),r=project(m,channel);String id=string(r,"id");if(seq>cursor&&!m.has("threadRootId")&&!removed.contains(id)&&(!rows.containsKey(id)||number(rows.get(id),"version",1)<=number(r,"version",1)))rows.put(id,r);}
                else{need(one(type,"receipt.advanced","reaction.changed","pin.changed","message.hidden","message.deleted"));JSONArray ids=array(e,"messageIds");need(ids.length()<=100);for(int k=0;k<ids.length();k++){Object id=ids.get(k);need(uuid(id));if(seq>cursor&&one(type,"message.hidden","message.deleted")){removed.add((String)id);rows.remove(id);}}}
            }cursor=next;
        }
        List<JSONObject> sorted=new ArrayList<>(rows.values());sorted.sort(Comparator.comparingLong(x->x.optLong("messageSeq")));if(sorted.size()>50){more=true;sorted=sorted.subList(sorted.size()-50,sorted.size());}JSONArray list=new JSONArray();for(JSONObject m:sorted)list.put(m);
        return record(new JSONObject().put("schema",1).put("cursor",cursor).put("more",more).put("messages",list),channel);
    }
    private static JSONObject receiptSummary(JSONObject r)throws Exception{
        shape(r,"expectedRecipientCount deliveredCount readCount reactions","");long expected=number(r,"expectedRecipientCount",0),delivered=number(r,"deliveredCount",0),read=number(r,"readCount",0);need(read<=delivered&&delivered<=expected);
        JSONArray a=array(r,"reactions");need(a.length()<=50);Set<String> seen=new HashSet<>();for(int i=0;i<a.length();i++){JSONObject item=a.getJSONObject(i);shape(item,"emoji count reacted","");String emoji=string(item,"emoji");need(emoji.length()>0&&emoji.length()<=80&&seen.add(emoji));number(item,"count",1);bool(item,"reacted");}return clone(r);
    }
    private static final class Denied extends Exception{final int status;Denied(int s){status=s;}}
    private static boolean accessDenied(Exception e){return e instanceof Denied&&one(Integer.toString(((Denied)e).status),"401","403","404");}
    private void current(Binding b,String cookie){try{need(b.same(host.capture())&&cookie.equals(NativeProtocol.sessionCookie(host.cookie(b)))&&b.same(host.capture()));}catch(Exception e){throw new IllegalStateException("history-stale");}}
    private JSONObject get(Binding b,String cookie,String route)throws Exception{
        current(b,cookie);Reply r=transport.get(b,cookie,route);current(b,cookie);need(r!=null);if(r.status!=200)throw new Denied(r.status);need("no-store".equals(r.cacheControl));JSONObject result=parse(r.body);current(b,cookie);return result;
    }
    private String session(Binding b,String cookie)throws Exception{JSONObject s=get(b,cookie,"/session");need(number(s,"accountId",1)==b.account&&uuid(s.get("serverScope"))&&s.get("capabilities") instanceof JSONArray);return string(s,"serverScope");}
    private JSONObject access(Binding b,String cookie,String server,String ids)throws Exception{
        JSONObject a=get(b,cookie,"/channels/"+b.channel+"/cache-access"+(ids.isEmpty()?"":"?ids="+ids));shape(a,"accountId serverScope channelId membershipProof statuses","");
        need(number(a,"accountId",1)==b.account&&server.equals(string(a,"serverScope"))&&b.channel.equals(string(a,"channelId"))&&MessengerHistoryCrypto.proof(string(a,"membershipProof")));array(a,"statuses");return a;
    }
    static boolean historyTag(String tag){return tag!=null&&tag.matches("\"phara-history-(?:body-)?v1-[a-f0-9]{64}\"");}
    private static boolean bodyTag(String tag){return tag!=null&&tag.startsWith("\"phara-history-body-v1-");}
    private static Long cursorHeader(String value){try{if(value==null||!value.matches("0|[1-9][0-9]{0,15}"))return null;long n=Long.parseLong(value);return n<=TaskPageRepresentation.MAX_SAFE?n:null;}catch(Exception invalid){return null;}}
    private static JSONObject olderRecord(JSONObject raw,String channel,long before)throws Exception{
        need(TaskPageRepresentation.positive(before));JSONObject r=record(raw,channel);JSONArray rows=array(r,"messages");
        for(int i=0;i<rows.length();i++){JSONObject row=rows.getJSONObject(i);need(number(row,"messageSeq",1)<before);if(row.has("attachments")){JSONArray a=array(row,"attachments");for(int k=0;k<a.length();k++)shape(a.getJSONObject(k),"id filename size contentType","presentation");}}
        return r;
    }
    private static JSONObject olderSnapshot(JSONObject raw,String channel,long before)throws Exception{
        shape(raw,"messages serverCursor more","before");JSONArray rows=array(raw,"messages");boolean more=bool(raw,"more");
        need(rows.length()<=50&&(!more||rows.length()>0)&&raw.has("before")==more);
        if(more)need(number(raw,"before",1)==number(rows.getJSONObject(0),"messageSeq",1));
        for(int i=0;i<rows.length();i++){JSONObject row=rows.getJSONObject(i);shape(row,"id channelId messageSeq authorId createdAt version schemaVersion body plainText","attachments clientMessageId receiptToken receiptSummary");need(number(row,"messageSeq",1)<before);if(row.has("attachments")){JSONArray a=array(row,"attachments");for(int k=0;k<a.length();k++)shape(a.getJSONObject(k),"id filename size contentType","presentation");}if(row.has("receiptToken"))need(MessengerHistoryCrypto.proof(string(row,"receiptToken")));if(row.has("receiptSummary"))receiptSummary(object(row,"receiptSummary"));}
        return olderRecord(snapshot(raw,channel),channel,before);
    }
    private static JSONObject olderStored(JSONObject raw,String channel,long before)throws Exception{
        shape(raw,"schema before etag record","");need(number(raw,"schema",1)==1&&number(raw,"before",1)==before&&historyTag(string(raw,"etag")));return new JSONObject().put("etag",raw.get("etag")).put("record",olderRecord(object(raw,"record"),channel,before));
    }
    private Reply olderGet(Binding b,String cookie,String route,String tag)throws Exception{
        current(b,cookie);Reply r=transport.getConditional(b,cookie,route,tag);current(b,cookie);need(r!=null);if(r.status!=200&&r.status!=304)throw new Denied(r.status);return r;
    }
    private Result readOlder(Binding b){
        MessengerHistoryCrypto.Scope scope=null;byte[] priorBytes=null,serial=null;
        try{String cookie=NativeProtocol.sessionCookie(host.cookie(b));need(cookie!=null);current(b,cookie);String server=session(b,cookie);JSONObject grant=access(b,cookie,server,"");need(array(grant,"statuses").length()==0);
            scope=new MessengerHistoryCrypto.Scope(b.origin,server,b.profile,b.account,b.channel,string(grant,"membershipProof"),b.before);current(b,cookie);
            priorBytes=store.read(scope);JSONObject prior=null;String tag=null;
            if(priorBytes!=null)try{prior=olderStored(parse(priorBytes),b.channel,b.before);tag=string(prior,"etag");}catch(Exception invalid){current(b,cookie);store.remove(scope);}
            String route="/channels/"+b.channel+"/messages?before="+b.before+"&limit=50";Reply r=olderGet(b,cookie,route,tag);JSONObject next;String source;
            Long freshCursor=cursorHeader(r.cursor);boolean matched=r.status==304&&prior!=null&&tag!=null&&tag.equals(r.etag)&&"no-store".equals(r.cacheControl)&&(r.body==null||r.body.length==0)&&(bodyTag(tag)?freshCursor!=null:r.cursor==null);
            if(matched){next=object(prior,"record");if(bodyTag(tag))next.put("cursor",freshCursor);source="older-304";}else{
                if(r.status==304){store.remove(scope);r=olderGet(b,cookie,route,null);}
                if(r.status!=200||!"no-store".equals(r.cacheControl)||!historyTag(r.etag)){store.remove(scope);return null;}
                try{next=olderSnapshot(parse(r.body),b.channel,b.before);Long currentCursor=cursorHeader(r.cursor);if(bodyTag(r.etag)?currentCursor==null||currentCursor.longValue()!=number(next,"cursor",0):r.cursor!=null){store.remove(scope);return null;}}catch(Exception invalid){store.remove(scope);return null;}
                tag=r.etag;source="older-200";
            }
            // No persisted receipt capability: require current matching membership
            // plus one fresh status for every message, even after a valid 304.
            JSONArray messages=array(next,"messages");List<String> ids=new ArrayList<>();for(int i=0;i<messages.length();i++)ids.add(string(messages.getJSONObject(i),"id"));
            JSONObject end=access(b,cookie,server,String.join(",",ids));if(!scope.proof.equals(string(end,"membershipProof"))){store.remove(scope);return null;}
            JSONArray status=array(end,"statuses");if(status.length()!=messages.length()){store.remove(scope);return null;}Map<String,JSONObject> byId=new HashMap<>();
            for(int i=0;i<status.length();i++){JSONObject s=status.getJSONObject(i);shape(s,"messageId receiptSummary","receiptToken");String id=string(s,"messageId");need(uuid(id)&&byId.put(id,s)==null);receiptSummary(object(s,"receiptSummary"));if(s.has("receiptToken"))need(MessengerHistoryCrypto.proof(string(s,"receiptToken")));}
            JSONArray hydrated=new JSONArray();for(int i=0;i<messages.length();i++){JSONObject row=clone(messages.getJSONObject(i)),s=byId.get(string(row,"id"));if(s==null){store.remove(scope);return null;}boolean self=number(row,"authorId",1)==b.account;need(self!=s.has("receiptToken"));row.put("receiptSummary",receiptSummary(object(s,"receiptSummary")));if(!self)row.put("receiptToken",string(s,"receiptToken"));hydrated.put(row);}
            if(!server.equals(session(b,cookie))){store.remove(scope);return null;}current(b,cookie);serial=serial(new JSONObject().put("schema",1).put("before",b.before).put("etag",tag).put("record",next));if(matched)store.touch(scope,()->current(b,cookie));else store.write(scope,serial,()->current(b,cookie));current(b,cookie);
            JSONObject page=new JSONObject().put("messages",hydrated).put("serverCursor",next.get("cursor")).put("more",next.get("more"));if(bool(next,"more"))page.put("before",number(messages.getJSONObject(0),"messageSeq",1));return new Result(page,source,server,b);
        }catch(Exception e){if(accessDenied(e)){if(scope!=null)store.remove(scope);else store.invalidateAll();}return null;}
        finally{if(priorBytes!=null)Arrays.fill(priorBytes,(byte)0);if(serial!=null)Arrays.fill(serial,(byte)0);}
    }
    Result read(){
        MessengerHistoryCrypto.Scope scope=null;byte[] priorBytes=null,serial=null;
        try{Binding b=host.capture();if(b.before>0)return readOlder(b);String cookie=NativeProtocol.sessionCookie(host.cookie(b));need(cookie!=null);current(b,cookie);
            String server=session(b,cookie);JSONObject grant=access(b,cookie,server,"");need(array(grant,"statuses").length()==0);
            scope=new MessengerHistoryCrypto.Scope(b.origin,server,b.profile,b.account,b.channel,string(grant,"membershipProof"));
            current(b,cookie);priorBytes=store.read(scope);JSONObject next=null;String source="snapshot",ch="/channels/"+b.channel;
            if(priorBytes!=null){
                JSONObject initial=null;
                try{initial=record(parse(priorBytes),b.channel);}catch(Exception e){current(b,cookie);store.remove(scope);}
                if(initial!=null){
                    long cursor=number(initial,"cursor",0);List<JSONObject> pages=new ArrayList<>();boolean reset=false;
                    for(int i=0;i<4;i++){
                        JSONObject page;
                        try{page=get(b,cookie,ch+"/events?after="+cursor+"&limit=100");}
                        catch(Denied e){if(e.status!=409)throw e;reset=true;break;}
                        try{long n=number(page,"cursor",cursor);boolean more=bool(page,"more");need(!more||n>cursor);pages.add(page);cursor=n;if(!more)break;}
                        catch(Exception e){reset=true;break;}
                    }
                    if(!reset)try{next=replay(initial,pages,b.channel);source="replay";}catch(Exception e){reset=true;}
                    // Transient network failure or canceled binding only stops
                    // this read. No old rows are released, but the encrypted
                    // baseline remains for the next current authorized replay.
                    if(reset){current(b,cookie);store.remove(scope);}
                }
            }
            if(next==null)next=snapshot(get(b,cookie,ch+"/messages?limit=50"),b.channel);
            JSONArray messages=array(next,"messages");List<String> ids=new ArrayList<>();for(int i=0;i<messages.length();i++)ids.add(string(messages.getJSONObject(i),"id"));
            JSONObject end=access(b,cookie,server,String.join(",",ids));if(!scope.proof.equals(string(end,"membershipProof"))){store.remove(scope);return null;}
            JSONArray status=array(end,"statuses");need(status.length()==messages.length());Map<String,JSONObject> byId=new HashMap<>();
            for(int i=0;i<status.length();i++){JSONObject s=status.getJSONObject(i);shape(s,"messageId receiptSummary","receiptToken");String id=string(s,"messageId");need(uuid(id)&&byId.put(id,s)==null);receiptSummary(object(s,"receiptSummary"));if(s.has("receiptToken"))need(MessengerHistoryCrypto.proof(string(s,"receiptToken")));}
            JSONArray hydrated=new JSONArray();for(int i=0;i<messages.length();i++){JSONObject row=clone(messages.getJSONObject(i)),s=byId.get(string(row,"id"));need(s!=null);boolean self=number(row,"authorId",1)==b.account;need(self!=s.has("receiptToken"));row.put("receiptSummary",receiptSummary(object(s,"receiptSummary")));if(!self)row.put("receiptToken",string(s,"receiptToken"));hydrated.put(row);}
            if(!server.equals(session(b,cookie))){store.remove(scope);return null;}current(b,cookie);serial=serial(next);store.write(scope,serial,()->current(b,cookie));current(b,cookie);
            JSONObject page=new JSONObject().put("messages",hydrated).put("serverCursor",next.get("cursor")).put("more",next.get("more"));if(bool(next,"more"))page.put("before",number(messages.getJSONObject(0),"messageSeq",1));
            return new Result(page,source,server,b);
        }catch(Exception e){if(accessDenied(e)){if(scope!=null)store.remove(scope);else store.invalidateAll();}return null;}
        finally{if(priorBytes!=null)Arrays.fill(priorBytes,(byte)0);if(serial!=null)Arrays.fill(serial,(byte)0);}
    }
}
