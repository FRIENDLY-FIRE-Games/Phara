package games.friendlyfire.phara;
import org.json.*;
import java.util.*;
import java.nio.*;
import java.nio.charset.*;
import static games.friendlyfire.phara.MessengerMemberListCrypto.need;

final class MessengerMemberListBroker {
    static final class Binding{
        final String origin,profile,tab,url;final long accountHint,generation;final Object profileIdentity;
        Binding(String origin,String profile,String tab,String url,long account,long generation,Object manager){
            need(origin!=null&&origin.equals(ServerAddress.canonical(origin))&&NativeProtocol.profileSupported(true,origin,profile)&&!"legacy".equals(profile)&&MessengerMemberListCrypto.frame(origin,tab,url)&&account>=0&&account<=TaskPageRepresentation.MAX_SAFE&&generation>=0&&manager!=null);
            this.origin=origin;this.profile=profile;this.tab=tab;this.url=url;accountHint=account;this.generation=generation;profileIdentity=manager;
        }
        boolean same(Binding b){return b!=null&&profileIdentity==b.profileIdentity&&accountHint==b.accountHint&&generation==b.generation&&origin.equals(b.origin)&&profile.equals(b.profile)&&tab.equals(b.tab)&&url.equals(b.url);}
    }
    interface Host{Binding capture()throws Exception;String cookie(Binding b)throws Exception;}
    interface Transport{Reply get(Binding b,String cookie,boolean session,long account,String tag)throws Exception;}
    interface Store{MessengerMemberListCrypto.Record read(MessengerMemberListCrypto.Scope s);boolean write(MessengerMemberListCrypto.Scope s,MessengerMemberListCrypto.Record r,Runnable current);void remove(MessengerMemberListCrypto.Scope s);boolean invalidateAll();}
    static final class Reply{final int status;final String tag,cacheControl;final byte[] body;Reply(int s,String t,String c,byte[] b){status=s;tag=t;cacheControl=c;body=b;}}
    static final class Result{final JSONArray channels;final String source,serverScope;final long accountId;Result(JSONArray c,String s,String server,long a){channels=c;source=s;serverScope=server;accountId=a;}}
    private final Host host;private final Transport transport;private final Store store;
    MessengerMemberListBroker(Host h,Transport t,Store s){host=h;transport=t;store=s;}
    private static JSONObject parse(byte[] raw,int max)throws Exception{need(raw!=null&&raw.length>0&&raw.length<=max);String s=StandardCharsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(raw)).toString();JSONTokener t=new JSONTokener(s);Object o=t.nextValue();need(o instanceof JSONObject&&t.nextClean()==0);return (JSONObject)o;}
    private static boolean num(Object x,long min){return (x instanceof Integer||x instanceof Long)&&((Number)x).longValue()>=min&&((Number)x).longValue()<=TaskPageRepresentation.MAX_SAFE;}
    private static boolean uuid(Object x){return x instanceof String&&TaskPageRepresentation.uuid((String)x);}
    private static boolean text(Object x,int max){return x instanceof String&&((String)x).length()<=max;}
    private static boolean one(String v,String... choices){return Arrays.asList(choices).contains(v);}
    private static void shape(JSONObject o,String required,String optional)throws Exception{Set<String> requiredKeys=new HashSet<>(Arrays.asList(required.split(" ")));Set<String> allowed=new HashSet<>(requiredKeys);allowed.addAll(Arrays.asList(optional.split(" ")));Iterator<String> it=o.keys();while(it.hasNext()){String k=it.next();need(allowed.contains(k));requiredKeys.remove(k);}need(requiredKeys.isEmpty());}
    static JSONArray channels(byte[] raw)throws Exception{
        JSONObject v=parse(raw,MessengerMemberListCrypto.MAX);shape(v,"channels","");Object x=v.get("channels");need(x instanceof JSONArray);JSONArray a=(JSONArray)x;need(a.length()<=1000);
        Set<String> seen=new HashSet<>();for(int i=0;i<a.length();i++){JSONObject c=a.getJSONObject(i);shape(c,"id kind visibility name description emoji creatorId version canManage member","peer unread");need(uuid(c.get("id"))&&seen.add(c.getString("id"))&&Boolean.TRUE.equals(c.get("member"))&&c.get("canManage") instanceof Boolean&&num(c.get("creatorId"),1)&&num(c.get("version"),1)&&text(c.get("name"),512)&&text(c.get("description"),8192)&&text(c.get("emoji"),512));
            need(c.get("kind") instanceof String&&c.get("visibility") instanceof String);String kind=c.getString("kind"),visibility=c.getString("visibility");need("direct".equals(kind)?"direct".equals(visibility):one(kind,"text","voice")&&one(visibility,"public","private"));
            if(c.has("unread"))need(num(c.get("unread"),0));
            if(c.has("peer")){need("direct".equals(kind));JSONObject peer=c.getJSONObject("peer");shape(peer,"accountId displayName handle","avatarUrl");need(num(peer.get("accountId"),1)&&text(peer.get("displayName"),512)&&text(peer.get("handle"),128));if(peer.has("avatarUrl"))need(text(peer.get("avatarUrl"),2048));}
        }return a;
    }
    private void current(Binding b,String cookie){try{need(b.same(host.capture())&&cookie.equals(NativeProtocol.sessionCookie(host.cookie(b)))&&b.same(host.capture()));}catch(Exception e){throw new IllegalStateException("member-list-stale");}}
    private Reply call(Binding b,String cookie,boolean session,long account,String tag)throws Exception{current(b,cookie);Reply r=transport.get(b,cookie,session,account,tag);current(b,cookie);need(r!=null);return r;}
    private static final class Identity{final long account;final String server;final boolean admin;final Set<String> caps;Identity(long a,String s,boolean admin,Set<String> c){account=a;server=s;this.admin=admin;caps=c;}boolean same(Identity i){return account==i.account&&server.equals(i.server)&&admin==i.admin&&caps.equals(i.caps);}}
    private Identity session(Binding b,String cookie)throws Exception{
        Reply r=call(b,cookie,true,0,null);if(r.status==401||r.status==403){store.invalidateAll();throw new IllegalStateException("member-list-session");}
        need(r.status==200&&"no-store".equals(r.cacheControl));JSONObject s=parse(r.body,128*1024);need(num(s.get("accountId"),1)&&uuid(s.get("serverScope"))&&s.get("platformAdmin") instanceof Boolean);long account=s.getLong("accountId");need(b.accountHint==0||b.accountHint==account);
        JSONArray a=s.getJSONArray("capabilities");need(a.length()<=256);Set<String> caps=new HashSet<>();for(int i=0;i<a.length();i++){Object v=a.get(i);need(text(v,128)&&caps.add((String)v));}return new Identity(account,s.getString("serverScope"),s.getBoolean("platformAdmin"),caps);
    }
    Result read(){MessengerMemberListCrypto.Record prior=null,next=null;MessengerMemberListCrypto.Scope scope=null;
        try{Binding b=host.capture();String cookie=NativeProtocol.sessionCookie(host.cookie(b));need(cookie!=null);Identity identity=session(b,cookie);current(b,cookie);scope=new MessengerMemberListCrypto.Scope(b.origin,identity.server,b.profile,identity.account);
            prior=store.read(scope);if(prior!=null)try{channels(prior.raw);}catch(Exception e){store.remove(scope);Arrays.fill(prior.raw,(byte)0);prior=null;}
            Reply r=call(b,cookie,false,identity.account,prior==null?null:prior.tag);
            byte[] raw;String source;
            if(r.status==304){if(prior==null||!prior.tag.equals(r.tag)||!"no-store".equals(r.cacheControl)||r.body!=null&&r.body.length!=0){store.remove(scope);return null;}raw=prior.raw;source="live-304";}
            else if(r.status==200){raw=r.body;source="live-200";}
            else{if(one(Integer.toString(r.status),"401","403","404"))store.remove(scope);return null;}
            JSONArray result=channels(raw);
            if(!identity.same(session(b,cookie))){store.remove(scope);return null;}current(b,cookie);
            if("live-200".equals(source)){if(MessengerMemberListCrypto.tag(r.tag)&&"no-store".equals(r.cacheControl)){next=new MessengerMemberListCrypto.Record(r.tag,raw);store.write(scope,next,()->current(b,cookie));}else store.remove(scope);}
            current(b,cookie);return new Result(result,source,identity.server,identity.account);
        }catch(Exception e){return null;}finally{if(prior!=null)Arrays.fill(prior.raw,(byte)0);if(next!=null)Arrays.fill(next.raw,(byte)0);}
    }
}
