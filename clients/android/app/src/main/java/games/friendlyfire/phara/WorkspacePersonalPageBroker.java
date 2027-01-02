package games.friendlyfire.phara;
import org.json.*;
import java.util.*;
import java.nio.*;
import java.nio.charset.*;
import static games.friendlyfire.phara.WorkspacePersonalPageCrypto.need;

final class WorkspacePersonalPageBroker {
    static final class Binding{
        final String origin,profile,tab,url;final WorkspacePersonalPageCrypto.Lane lane;final long accountHint,generation;final Object profileIdentity;
        Binding(String origin,String profile,String tab,String url,long account,long generation,Object manager,WorkspacePersonalPageCrypto.Lane lane){
            need(lane!=null&&origin!=null&&origin.equals(ServerAddress.canonical(origin))&&NativeProtocol.profileSupported(true,origin,profile)&&!"legacy".equals(profile)&&WorkspacePersonalPageCrypto.frame(origin,tab,url)&&account>=0&&account<=TaskPageRepresentation.MAX_SAFE&&generation>=0&&manager!=null);
            this.lane=lane;this.origin=origin;this.profile=profile;this.tab=tab;this.url=url;accountHint=account;this.generation=generation;profileIdentity=manager;
        }
        boolean same(Binding b){return b!=null&&profileIdentity==b.profileIdentity&&lane==b.lane&&accountHint==b.accountHint&&generation==b.generation&&origin.equals(b.origin)&&profile.equals(b.profile)&&tab.equals(b.tab)&&url.equals(b.url);}
    }
    interface Host{Binding capture()throws Exception;String cookie(Binding b)throws Exception;}
    interface Transport{Reply get(Binding b,String cookie,boolean session,long account,String tag)throws Exception;}
    interface Store{WorkspacePersonalPageCrypto.Record read(WorkspacePersonalPageCrypto.Scope s);boolean write(WorkspacePersonalPageCrypto.Scope s,WorkspacePersonalPageCrypto.Record r,Runnable current);void remove(WorkspacePersonalPageCrypto.Scope s);boolean invalidateAll();}
    static final class Reply{final int status;final String tag,cacheControl;final byte[] body;Reply(int s,String t,String c,byte[] b){status=s;tag=t;cacheControl=c;body=b;}}
    static final class Result{final JSONObject page;final String source,serverScope,route;final long accountId;Result(JSONObject p,String s,String server,long a,String route){page=p;source=s;serverScope=server;accountId=a;this.route=route;}}
    private final Host host;private final Transport transport;private final Store store;
    WorkspacePersonalPageBroker(Host h,Transport t,Store s){host=h;transport=t;store=s;}
    private static JSONObject parse(byte[] raw,int max)throws Exception{need(raw!=null&&raw.length>0&&raw.length<=max);String s=StandardCharsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(raw)).toString();JSONTokener t=new JSONTokener(s);Object o=t.nextValue();need(o instanceof JSONObject&&t.nextClean()==0);return (JSONObject)o;}
    private static boolean num(Object x,long min){return (x instanceof Integer||x instanceof Long)&&((Number)x).longValue()>=min&&((Number)x).longValue()<=TaskPageRepresentation.MAX_SAFE;}
    private static boolean uuid(Object x){return x instanceof String&&TaskPageRepresentation.uuid((String)x);}
    private static boolean text(Object x,int max){return x instanceof String&&((String)x).length()<=max;}
    private static boolean one(String v,String... choices){return Arrays.asList(choices).contains(v);}
    private static void shape(JSONObject o,String required,String optional)throws Exception{Set<String> requiredKeys=new HashSet<>(Arrays.asList(required.split(" ")));Set<String> allowed=new HashSet<>(requiredKeys);allowed.addAll(Arrays.asList(optional.split(" ")));Iterator<String> it=o.keys();while(it.hasNext()){String k=it.next();need(allowed.contains(k));requiredKeys.remove(k);}need(requiredKeys.isEmpty());}
    private static boolean date(Object v){try{return text(v,64)&&java.time.Instant.parse((String)v)!=null;}catch(Exception e){return false;}}
    static JSONObject page(byte[] raw,WorkspacePersonalPageCrypto.Lane lane)throws Exception{
        JSONObject v=parse(raw,WorkspacePersonalPageCrypto.MAX);
        if(lane==WorkspacePersonalPageCrypto.Lane.NAVIGATION){
            shape(v,"visibleTabs recentSpaces","");JSONArray tabs=v.getJSONArray("visibleTabs"),recent=v.getJSONArray("recentSpaces");need(tabs.length()<=3&&recent.length()<=5);
            Set<Object> seen=new HashSet<>();for(int i=0;i<tabs.length();i++){Object t=tabs.get(i);need(t instanceof String&&one((String)t,"overview","documents","tasks")&&seen.add(t));}
            seen.clear();for(int i=0;i<recent.length();i++){Object x=recent.get(i);need(num(x,1)&&seen.add(((Number)x).longValue()));}return v;
        }
        shape(v,"unread next","notifications");need(num(v.get("unread"),0));Object next=v.get("next");need(next==JSONObject.NULL||next instanceof String&&((String)next).matches("[A-Za-z0-9_-]{1,128}"));
        if(!v.has("notifications")){need(next==JSONObject.NULL);return v;}
        JSONArray notices=v.getJSONArray("notifications");need(notices.length()<=30);Set<String> seen=new HashSet<>();
        for(int i=0;i<notices.length();i++){JSONObject n=notices.getJSONObject(i);shape(n,"source id spaceId title kind createdAt readAt","taskId documentId commentId number deadlineDate");need(num(n.get("id"),1)&&num(n.get("spaceId"),1)&&text(n.get("title"),8192)&&date(n.get("createdAt"))&&(n.isNull("readAt")||date(n.get("readAt")))&&(lane!=WorkspacePersonalPageCrypto.Lane.UNREAD||n.isNull("readAt")));
            String source=n.getString("source"),kind=n.getString("kind");
            need("task".equals(source)?num(n.get("taskId"),1)&&!n.has("documentId")&&one(kind,"assigned","status","comment","mention","deadline-soon","deadline-overdue","description-mention"):"document".equals(source)&&num(n.get("documentId"),1)&&!n.has("taskId")&&"document-mention".equals(kind));
            need(!n.has("commentId")||num(n.get("commentId"),1));need(!n.has("number")||text(n.get("number"),128));need(!n.has("deadlineDate")||n.get("deadlineDate") instanceof String&&n.getString("deadlineDate").matches("[0-9]{4}-[0-9]{2}-[0-9]{2}"));need(seen.add(source+":"+n.getLong("id")));
        }return v;
    }
    private void current(Binding b,String cookie){try{need(b.same(host.capture())&&cookie.equals(NativeProtocol.sessionCookie(host.cookie(b)))&&b.same(host.capture()));}catch(Exception e){throw new IllegalStateException("personal-page-stale");}}
    private Reply call(Binding b,String cookie,boolean session,long account,String tag)throws Exception{current(b,cookie);Reply r=transport.get(b,cookie,session,account,tag);current(b,cookie);need(r!=null);return r;}
    private static final class Identity{final long account;final String server;final boolean admin,tasks;Identity(long a,String s,boolean admin,boolean tasks){account=a;server=s;this.admin=admin;this.tasks=tasks;}boolean same(Identity i){return account==i.account&&server.equals(i.server)&&admin==i.admin&&tasks==i.tasks;}}
    private Identity session(Binding b,String cookie)throws Exception{
        Reply r=call(b,cookie,true,0,null);if(r.status==401||r.status==403){store.invalidateAll();throw new IllegalStateException("personal-page-session");}
        need(r.status==200&&"no-store".equals(r.cacheControl));JSONObject s=parse(r.body,128*1024);need(num(s.get("accountId"),1)&&uuid(s.get("serverScope"))&&s.get("admin") instanceof Boolean&&s.get("tasksEnabled") instanceof Boolean);long account=s.getLong("accountId");need(b.accountHint==0||b.accountHint==account);
        return new Identity(account,s.getString("serverScope"),s.getBoolean("admin"),s.getBoolean("tasksEnabled"));
    }
    Result read(){WorkspacePersonalPageCrypto.Record prior=null,next=null;WorkspacePersonalPageCrypto.Scope scope=null;
        try{Binding b=host.capture();String cookie=NativeProtocol.sessionCookie(host.cookie(b));need(cookie!=null);Identity identity=session(b,cookie);current(b,cookie);scope=new WorkspacePersonalPageCrypto.Scope(b.origin,identity.server,b.profile,identity.account,b.lane);
            prior=store.read(scope);if(prior!=null)try{page(prior.raw,b.lane);need(WorkspacePersonalPageCrypto.exactTag(prior.raw,b.lane,identity.account).equals(prior.tag));}catch(Exception e){store.remove(scope);Arrays.fill(prior.raw,(byte)0);prior=null;}
            Reply r=call(b,cookie,false,identity.account,prior==null?null:prior.tag);
            byte[] raw;String source;
            if(r.status==304){if(prior==null||!prior.tag.equals(r.tag)||!"no-store".equals(r.cacheControl)||r.body!=null&&r.body.length!=0){store.remove(scope);return null;}raw=prior.raw;source="live-304";}
            else if(r.status==200){if(r.body==null||r.body.length<2||r.body[r.body.length-1]!=10){store.remove(scope);return null;}raw=Arrays.copyOf(r.body,r.body.length-1);if(!WorkspacePersonalPageCrypto.tag(r.tag)||!"no-store".equals(r.cacheControl)||!WorkspacePersonalPageCrypto.exactTag(raw,b.lane,identity.account).equals(r.tag)){store.remove(scope);return null;}source="live-200";}
            else{if(one(Integer.toString(r.status),"401","403","404"))store.remove(scope);return null;}
            JSONObject result=page(raw,b.lane);
            if(!identity.same(session(b,cookie))){store.remove(scope);return null;}current(b,cookie);
            if("live-200".equals(source)){if(WorkspacePersonalPageCrypto.tag(r.tag)&&"no-store".equals(r.cacheControl)){next=new WorkspacePersonalPageCrypto.Record(r.tag,raw);store.write(scope,next,()->current(b,cookie));}else store.remove(scope);}
            current(b,cookie);return new Result(result,source,identity.server,identity.account,b.lane.route);
        }catch(Exception e){return null;}finally{if(prior!=null)Arrays.fill(prior.raw,(byte)0);if(next!=null)Arrays.fill(next.raw,(byte)0);}
    }
}
