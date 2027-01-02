package games.friendlyfire.phara;

import java.net.URI;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;

/** Review-only typed host broker. Activity registration stays gated OFF; no offline data. */
final class TaskPageLiveBroker {
    static final boolean APPROVED=false;
    static final class Binding {
        final String origin,profile,tab,frameURL;final long account,space,generation,taskId;final Object profileIdentity;
        Binding(String origin,String profile,String tab,String frameURL,long account,long space,long generation,Object profileIdentity){this(origin,profile,tab,frameURL,account,space,generation,profileIdentity,0);}
        Binding(String origin,String profile,String tab,String frameURL,long account,long space,long generation,Object profileIdentity,long taskId){
            if(origin==null||!origin.equals(ServerAddress.canonical(origin))||!NativeProtocol.profileSupported(true,origin,profile)||"legacy".equals(profile)||!TaskPageRepresentation.uuid(tab)||!TaskPageRepresentation.positive(account)||!TaskPageRepresentation.positive(space)||generation<0||taskId!=0&&!TaskPageRepresentation.positive(taskId)||profileIdentity==null||!NativeProtocol.validFrame(origin,origin,frameURL,true)||!taskFrame(frameURL,space))throw new IllegalArgumentException("cache-binding");
            this.origin=origin;this.profile=profile;this.tab=tab;this.frameURL=frameURL;this.account=account;this.space=space;this.generation=generation;this.profileIdentity=profileIdentity;this.taskId=taskId;
        }
        private static boolean taskFrame(String raw,long space){try{URI u=URI.create(raw);if(!"/".equals(u.getRawPath())||u.getRawFragment()!=null||u.getRawQuery()==null)return false;int count=0;for(String part:u.getRawQuery().split("&",-1)){String[] pair=part.split("=",2);String key=URLDecoder.decode(pair[0],"UTF-8");if("service".equals(key)||"document".equals(key))return false;if("space".equals(key)){count++;if(pair.length!=2||!Long.toString(space).equals(pair[1]))return false;}}return count==1;}catch(Exception invalid){return false;}}
        boolean same(Binding b){return b!=null&&profileIdentity==b.profileIdentity&&account==b.account&&space==b.space&&taskId==b.taskId&&generation==b.generation&&origin.equals(b.origin)&&profile.equals(b.profile)&&tab.equals(b.tab)&&frameURL.equals(b.frameURL);}
    }
    // Host implementation must obtain actual current WebView profile/cookie
    // via WebViewCompat.getProfile(view) (never CookieManager.getInstance),
    // exact current assigned frame and registry/visible generation on UI thread.
    // No guest-supplied values; real registration stays OFF pending provider proof.
    interface Host { Binding capture() throws Exception; String cookie(Binding binding) throws Exception; }
    interface Validator extends TaskPageRepresentation.PageValidator { String currentServerScope(byte[] bytes,long account) throws Exception; }
    static final class Reply { final int status;final String etag,cacheControl,delta;final byte[] body;Reply(int status,String etag,String cacheControl,byte[] body){this(status,etag,cacheControl,body,null);}Reply(int status,String etag,String cacheControl,byte[] body,String delta){this.status=status;this.etag=etag;this.cacheControl=cacheControl;this.body=body;this.delta=delta;} }
    interface Transport { Reply get(Binding binding,String cookie,boolean session,boolean optIn,String etag) throws Exception; default Reply getWithDelta(Binding binding,String cookie,boolean session,boolean optIn,String etag,String hints)throws Exception{return get(binding,cookie,session,optIn,etag);} }
    static final class Result { final byte[] body; final boolean reused;final String serverScope,admittedRole;final long taskId;Result(byte[] body,boolean reused,String serverScope,String admittedRole,long taskId){this.body=body.clone();this.reused=reused;this.serverScope=serverScope;this.admittedRole=admittedRole;this.taskId=taskId;} }
    private final Host host;private final Validator validator;private final Transport transport;private final TaskPageRepresentation.Store store;private long request;
    TaskPageLiveBroker(Host host,Validator validator,Transport transport,TaskPageRepresentation.Store store){this.host=host;this.validator=validator;this.transport=transport;this.store=store;}
    synchronized void cancel(){request++;}
    private synchronized long start(){return ++request;}
    private synchronized boolean latest(long n){return request==n;}
    private void current(Binding binding,String cookie,long n){try{if(!latest(n)||!binding.same(host.capture())||!cookie.equals(NativeProtocol.sessionCookie(host.cookie(binding)))||!latest(n)||!binding.same(host.capture()))throw new IllegalStateException("cache-stale");}catch(Exception denied){throw new IllegalStateException("cache-stale");}}
    private Reply call(Binding binding,String cookie,long n,boolean session,boolean opt,String etag) throws Exception{return call(binding,cookie,n,session,opt,etag,null);}
    private Reply call(Binding binding,String cookie,long n,boolean session,boolean opt,String etag,String hints) throws Exception {current(binding,cookie,n);Reply r=transport.getWithDelta(binding,cookie,session,opt,etag,hints);current(binding,cookie,n);if(r==null||r.body!=null&&r.body.length>(session?128*1024:TaskPageRepresentation.MAX_BODY+1))throw new IllegalStateException("cache-response");return r;}
    private String session(Binding binding,String cookie,long n) throws Exception {Reply r=call(binding,cookie,n,true,false,null);if(r.status==401||r.status==403){store.invalidateAll();throw new IllegalStateException("cache-session");}if(r.status!=200||r.body==null)throw new IllegalStateException("cache-session");String scope=validator.currentServerScope(r.body,binding.account);if(!TaskPageRepresentation.uuid(scope))throw new IllegalStateException("cache-session");current(binding,cookie,n);return scope;}
    // Called on bounded host worker after UI-thread binding; no URL/body args.
    Result read(){long n=start();TaskPageRepresentation.Record prior=null,next=null;try{
        Binding binding=host.capture();String cookie=NativeProtocol.sessionCookie(host.cookie(binding));if(cookie==null)return null;current(binding,cookie,n);String actualScope=session(binding,cookie,n);TaskPageRepresentation.Scope scope=new TaskPageRepresentation.Scope(binding.origin,actualScope,binding.profile,binding.account,binding.space,binding.taskId);Runnable check=()->current(binding,cookie,n);
        prior=store.read(scope);String role=TaskPageRepresentation.admittedRole(scope,prior,validator);if(role==null){if(prior!=null)prior.clear();prior=null;}check.run();String hints=prior!=null&&binding.taskId==0?TaskPageDelta.hints(prior.body):null;
        Reply r=call(binding,cookie,n,false,true,prior==null?null:prior.etag,hints);boolean reused=false,normal=false;
        if(r.status==401||r.status==403||r.status==404){store.remove(scope);return null;}
        if(r.status==304){reused=prior!=null&&prior.etag.equals(r.etag)&&"no-store".equals(r.cacheControl)&&r.delta==null&&(r.body==null||r.body.length==0);if(!reused){store.remove(scope);normal=true;r=call(binding,cookie,n,false,false,null);if(r.status==401||r.status==403||r.status==404){store.remove(scope);return null;}}}
        byte[] reconstructed=null;
        if(!reused&&r.delta!=null){if(!normal&&r.status==200&&"1".equals(r.delta)&&"no-store".equals(r.cacheControl)&&hints!=null&&prior!=null&&scope.taskId==0&&r.body!=null&&r.body.length>1&&r.body[r.body.length-1]=='\n'&&TaskPageRepresentation.tag(r.etag)){reconstructed=TaskPageDelta.reconstruct(prior.body,Arrays.copyOf(r.body,r.body.length-1));if(reconstructed!=null){next=new TaskPageRepresentation.Record(r.etag,reconstructed);if(TaskPageRepresentation.admittedRole(scope,next,validator)==null){next.clear();next=null;reconstructed=null;}}}
          if(reconstructed==null){store.remove(scope);normal=true;r=call(binding,cookie,n,false,false,null);if(r.status==401||r.status==403||r.status==404){store.remove(scope);return null;}if(r.delta!=null)return null;}}
        byte[] body;if(reused)body=prior.body;else if(reconstructed!=null){body=reconstructed;role=TaskPageRepresentation.admittedRole(scope,next,validator);}else{if(r.status!=200||r.body==null||r.body.length==0)return null;boolean lf=r.body[r.body.length-1]=='\n';body=lf?Arrays.copyOf(r.body,r.body.length-1):r.body.clone();if(body.length>TaskPageRepresentation.MAX_BODY)return null;if(!normal&&lf&&"no-store".equals(r.cacheControl)&&TaskPageRepresentation.tag(r.etag)){next=new TaskPageRepresentation.Record(r.etag,body);role=TaskPageRepresentation.admittedRole(scope,next,validator);if(role==null){store.remove(scope);return null;}}else{store.remove(scope);if(scope.taskId!=0||!normal&&r.etag!=null)return null;role=validator.memberRole(body);if(!"reader".equals(role)&&!"editor".equals(role))return null;}}
        if(!actualScope.equals(session(binding,cookie,n))){store.remove(scope);return null;}check.run();if(reused)store.touch(scope,check);else if(next!=null)store.write(scope,next,check);check.run();return new Result(body,reused,actualScope,role,binding.taskId);
    }catch(Exception denied){return null;}finally{if(prior!=null)prior.clear();if(next!=null)next.clear();}}
}
