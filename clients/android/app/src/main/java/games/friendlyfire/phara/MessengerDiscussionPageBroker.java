package games.friendlyfire.phara;
import org.json.*;
import java.util.*;
import java.nio.*;
import java.nio.charset.*;
import static games.friendlyfire.phara.MessengerDiscussionPageCrypto.need;

final class MessengerDiscussionPageBroker {
    static final class Binding{
        final String origin,profile,tab,url;final long accountHint,generation;final boolean unreadOnly;final Object profileIdentity;
        Binding(String origin,String profile,String tab,String url,long account,long generation,Object manager,boolean unreadOnly){
            need(origin!=null&&origin.equals(ServerAddress.canonical(origin))&&NativeProtocol.profileSupported(true,origin,profile)&&!"legacy".equals(profile)&&MessengerDiscussionPageCrypto.frame(origin,tab,url)&&TaskPageRepresentation.positive(account)&&generation>=0&&manager!=null);
            this.origin=origin;this.profile=profile;this.tab=tab;this.url=url;accountHint=account;this.generation=generation;profileIdentity=manager;this.unreadOnly=unreadOnly;
        }
        boolean same(Binding b){return b!=null&&profileIdentity==b.profileIdentity&&unreadOnly==b.unreadOnly&&accountHint==b.accountHint&&generation==b.generation&&origin.equals(b.origin)&&profile.equals(b.profile)&&tab.equals(b.tab)&&url.equals(b.url);}
    }
    interface Host{Binding capture()throws Exception;String cookie(Binding b)throws Exception;}
    interface Transport{Reply get(Binding b,String cookie,boolean session,long account,String tag)throws Exception;}
    interface Store{MessengerDiscussionPageCrypto.Record read(MessengerDiscussionPageCrypto.Scope s);boolean write(MessengerDiscussionPageCrypto.Scope s,MessengerDiscussionPageCrypto.Record r,Runnable current);void remove(MessengerDiscussionPageCrypto.Scope s);boolean invalidateAll();}
    static final class Reply{final int status;final String tag,cacheControl;final byte[] body;Reply(int s,String t,String c,byte[] b){status=s;tag=t;cacheControl=c;body=b;}}
    static final class Result{final JSONObject page;final String source,serverScope;final long accountId;final boolean unreadOnly;Result(JSONObject p,String s,String server,long a,boolean unread){page=p;source=s;serverScope=server;accountId=a;unreadOnly=unread;}}
    private final Host host;private final Transport transport;private final Store store;
    MessengerDiscussionPageBroker(Host h,Transport t,Store s){host=h;transport=t;store=s;}
    private static JSONObject parse(byte[] raw,int max)throws Exception{need(raw!=null&&raw.length>0&&raw.length<=max);String s=StandardCharsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(raw)).toString();JSONTokener t=new JSONTokener(s);Object o=t.nextValue();need(o instanceof JSONObject&&t.nextClean()==0);return (JSONObject)o;}
    private static boolean num(Object x,long min){return (x instanceof Integer||x instanceof Long)&&((Number)x).longValue()>=min&&((Number)x).longValue()<=TaskPageRepresentation.MAX_SAFE;}
    private static boolean uuid(Object x){return x instanceof String&&TaskPageRepresentation.uuid((String)x);}
    private static boolean text(Object x,int max){return x instanceof String&&((String)x).length()<=max;}
    private static boolean one(String v,String... choices){return Arrays.asList(choices).contains(v);}
    private static void shape(JSONObject o,String required,String optional)throws Exception{Set<String> requiredKeys=new HashSet<>(Arrays.asList(required.split(" ")));Set<String> allowed=new HashSet<>(requiredKeys);allowed.addAll(Arrays.asList(optional.split(" ")));Iterator<String> it=o.keys();while(it.hasNext()){String k=it.next();need(allowed.contains(k));requiredKeys.remove(k);}need(requiredKeys.isEmpty());}
    private static boolean date(Object x){if(!(x instanceof String)||((String)x).length()>64)return false;try{java.time.Instant.parse((String)x);return true;}catch(Exception invalid){return false;}}
    private static boolean points(Object x,int max){return x instanceof String&&((String)x).codePointCount(0,((String)x).length())<=max;}
    static JSONObject page(byte[] raw,boolean unreadOnly)throws Exception{
        JSONObject v=parse(raw,MessengerDiscussionPageCrypto.MAX);shape(v,"rows people more","");need(v.get("more") instanceof Boolean);
        JSONArray rows=v.getJSONArray("rows"),people=v.getJSONArray("people");need(rows.length()<=50&&people.length()<=200);
        Set<String> seen=new HashSet<>();Set<Long> allowed=new HashSet<>(),seenPeople=new HashSet<>();
        for(int i=0;i<rows.length();i++){
            JSONObject row=rows.getJSONObject(i);shape(row,"channelId rootId rootDeleted replyCount unread channelVersion","authorId rootAt text lastAt participantIds");
            need(uuid(row.get("channelId"))&&uuid(row.get("rootId"))&&seen.add(row.getString("rootId"))&&row.get("rootDeleted") instanceof Boolean&&num(row.get("replyCount"),0)&&num(row.get("unread"),0)&&num(row.get("channelVersion"),1));
            long replies=row.getLong("replyCount"),unread=row.getLong("unread");need(unread<=replies&&(!unreadOnly||unread>0));
            if(row.getBoolean("rootDeleted"))need(!row.has("authorId")&&!row.has("rootAt")&&!row.has("text"));
            else{need(num(row.get("authorId"),1)&&date(row.get("rootAt"))&&(!row.has("text")||points(row.get("text"),240)));allowed.add(row.getLong("authorId"));}
            need(replies>0?row.has("lastAt")&&date(row.get("lastAt")):!row.has("lastAt"));
            if(row.has("participantIds")){JSONArray participants=row.getJSONArray("participantIds");need(participants.length()<=Math.min(replies,3));Set<Long> unique=new HashSet<>();for(int j=0;j<participants.length();j++){Object x=participants.get(j);need(num(x,1)&&unique.add(((Number)x).longValue()));allowed.add(((Number)x).longValue());}}
        }
        for(int i=0;i<people.length();i++){JSONObject p=people.getJSONObject(i);shape(p,"accountId displayName handle","avatarUrl");need(num(p.get("accountId"),1)&&allowed.contains(p.getLong("accountId"))&&seenPeople.add(p.getLong("accountId"))&&points(p.get("displayName"),200)&&points(p.get("handle"),100)&&(!p.has("avatarUrl")||points(p.get("avatarUrl"),250)));}
        return v;
    }
    private void current(Binding b,String cookie){try{need(b.same(host.capture())&&cookie.equals(NativeProtocol.sessionCookie(host.cookie(b)))&&b.same(host.capture()));}catch(Exception e){throw new IllegalStateException("discussion-page-stale");}}
    private Reply call(Binding b,String cookie,boolean session,long account,String tag)throws Exception{current(b,cookie);Reply r=transport.get(b,cookie,session,account,tag);current(b,cookie);need(r!=null);return r;}
    private static final class Identity{final long account;final String server;final boolean admin;final Set<String> caps;Identity(long a,String s,boolean admin,Set<String> c){account=a;server=s;this.admin=admin;caps=c;}boolean same(Identity i){return account==i.account&&server.equals(i.server)&&admin==i.admin&&caps.equals(i.caps);}}
    private Identity session(Binding b,String cookie)throws Exception{
        Reply r=call(b,cookie,true,0,null);if(r.status==401||r.status==403||r.status==404){store.invalidateAll();throw new IllegalStateException("discussion-page-session");}
        need(r.status==200&&"no-store".equals(r.cacheControl));JSONObject s=parse(r.body,128*1024);need(num(s.get("accountId"),1)&&uuid(s.get("serverScope"))&&s.get("platformAdmin") instanceof Boolean);long account=s.getLong("accountId");if(b.accountHint!=account){store.invalidateAll();throw new IllegalStateException("discussion-account");}
        JSONArray a=s.getJSONArray("capabilities");need(a.length()<=256);Set<String> caps=new HashSet<>();for(int i=0;i<a.length();i++){Object v=a.get(i);need(text(v,128)&&caps.add((String)v));}if(!caps.contains("discussions-review-v1")){store.invalidateAll();throw new IllegalStateException("discussion-capability");}return new Identity(account,s.getString("serverScope"),s.getBoolean("platformAdmin"),caps);
    }
    Result read(){MessengerDiscussionPageCrypto.Record prior=null,next=null;MessengerDiscussionPageCrypto.Scope scope=null;
        try{Binding b=host.capture();String cookie=NativeProtocol.sessionCookie(host.cookie(b));need(cookie!=null);Identity identity=session(b,cookie);current(b,cookie);scope=new MessengerDiscussionPageCrypto.Scope(b.origin,identity.server,b.profile,identity.account,b.unreadOnly);
            prior=store.read(scope);if(prior!=null)try{page(prior.raw,b.unreadOnly);}catch(Exception e){store.remove(scope);Arrays.fill(prior.raw,(byte)0);prior=null;}
            Reply r=call(b,cookie,false,identity.account,prior==null?null:prior.tag);
            byte[] raw;String source;
            if(r.status==304){if(prior==null||!prior.tag.equals(r.tag)||!"no-store".equals(r.cacheControl)||r.body!=null&&r.body.length!=0){store.remove(scope);return null;}raw=prior.raw;source="live-304";}
            else if(r.status==200){if(!MessengerDiscussionPageCrypto.tag(r.tag)||!"no-store".equals(r.cacheControl)||r.body==null||r.body.length<2||r.body[r.body.length-1]!='\n'){store.remove(scope);return null;}raw=r.body;source="live-200";}
            else{if(one(Integer.toString(r.status),"401","403","404"))store.invalidateAll();else store.remove(scope);return null;}
            JSONObject result=page(raw,b.unreadOnly);
            if(!identity.same(session(b,cookie))){store.remove(scope);return null;}current(b,cookie);
            if("live-200".equals(source)){if(MessengerDiscussionPageCrypto.tag(r.tag)&&"no-store".equals(r.cacheControl)){next=new MessengerDiscussionPageCrypto.Record(r.tag,raw);store.write(scope,next,()->current(b,cookie));}else store.remove(scope);}
            current(b,cookie);return new Result(result,source,identity.server,identity.account,b.unreadOnly);
        }catch(Exception e){if(scope!=null)store.remove(scope);return null;}finally{if(prior!=null)Arrays.fill(prior.raw,(byte)0);if(next!=null)Arrays.fill(next.raw,(byte)0);}
    }
}
