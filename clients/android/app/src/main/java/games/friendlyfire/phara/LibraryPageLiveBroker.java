package games.friendlyfire.phara;

import java.net.URI;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;

/** Typed host library broker. Native provider/packaging gate; no offline data. */
final class LibraryPageLiveBroker {

    static final class Binding {
        final String origin,profile,tab,frameURL;final long account,space,generation;final Object profileIdentity;final LibraryPageRepresentation.Lane lane;final LibraryPageRepresentation.Selection selection;
        Binding(String origin,String profile,String tab,String frameURL,long account,long space,long generation,Object profileIdentity,LibraryPageRepresentation.Lane lane){
            if(origin==null||!origin.equals(ServerAddress.canonical(origin))||!NativeProtocol.profileSupported(true,origin,profile)||"legacy".equals(profile)||!LibraryPageRepresentation.uuid(tab)||!LibraryPageRepresentation.positive(account)||!LibraryPageRepresentation.positive(space)||generation<0||profileIdentity==null||!NativeProtocol.validFrame(origin,origin,frameURL,true))throw new IllegalArgumentException("cache-binding");
            this.selection=LibraryPageRepresentation.selection(origin,tab,space,frameURL,lane);this.lane=lane;
            this.origin=origin;this.profile=profile;this.tab=tab;this.frameURL=frameURL;this.account=account;this.space=space;this.generation=generation;this.profileIdentity=profileIdentity;
        }
        boolean same(Binding b){return b!=null&&profileIdentity==b.profileIdentity&&account==b.account&&space==b.space&&generation==b.generation&&lane==b.lane&&origin.equals(b.origin)&&profile.equals(b.profile)&&tab.equals(b.tab)&&frameURL.equals(b.frameURL);}
    }
    // Host implementation must obtain actual current WebView profile/cookie
    // via WebViewCompat.getProfile(view) (never CookieManager.getInstance),
    // exact current assigned frame and registry/visible generation on UI thread.
    // No guest-supplied values; real registration stays OFF pending provider proof.
    interface Host { Binding capture() throws Exception; String cookie(Binding binding) throws Exception; }
    interface Validator extends LibraryPageRepresentation.PageValidator { String currentServerScope(byte[] bytes,long account) throws Exception; }
    static final class Reply { final int status;final String etag,cacheControl;final byte[] body;Reply(int status,String etag,String cacheControl,byte[] body){this.status=status;this.etag=etag;this.cacheControl=cacheControl;this.body=body;} }
    interface Transport { Reply get(Binding binding,String cookie,boolean session,boolean optIn,String etag) throws Exception; }
    static final class Result { final byte[] body; final boolean reused;final String serverScope,route;Result(byte[] body,boolean reused,String serverScope,String route){this.body=body.clone();this.reused=reused;this.serverScope=serverScope;this.route=route;} }
    private final Host host;private final Validator validator;private final Transport transport;private final LibraryPageRepresentation.Store store;private long request;
    LibraryPageLiveBroker(Host host,Validator validator,Transport transport,LibraryPageRepresentation.Store store){this.host=host;this.validator=validator;this.transport=transport;this.store=store;}
    synchronized void cancel(){request++;}
    private synchronized long start(){return ++request;}
    private synchronized boolean latest(long n){return request==n;}
    private void current(Binding binding,String cookie,long n){try{if(!latest(n)||!binding.same(host.capture())||!cookie.equals(NativeProtocol.sessionCookie(host.cookie(binding)))||!latest(n)||!binding.same(host.capture()))throw new IllegalStateException("cache-stale");}catch(Exception denied){throw new IllegalStateException("cache-stale");}}
    private Reply call(Binding binding,String cookie,long n,boolean session,boolean opt,String etag) throws Exception {current(binding,cookie,n);Reply r=transport.get(binding,cookie,session,opt,etag);current(binding,cookie,n);if(r==null||r.body!=null&&r.body.length>(session?128*1024:LibraryPageRepresentation.MAX_BODY+1))throw new IllegalStateException("cache-response");return r;}
    private String session(Binding binding,String cookie,long n) throws Exception {Reply r=call(binding,cookie,n,true,false,null);if(r.status==401||r.status==403){store.invalidateAll();throw new IllegalStateException("cache-session");}if(r.status!=200||r.body==null)throw new IllegalStateException("cache-session");String scope=validator.currentServerScope(r.body,binding.account);if(!LibraryPageRepresentation.uuid(scope))throw new IllegalStateException("cache-session");current(binding,cookie,n);return scope;}
    // Called on bounded host worker after UI-thread binding; no URL/body args.
    Result read(){long n=start();LibraryPageRepresentation.Record prior=null,next=null;try{
        Binding binding=host.capture();String cookie=NativeProtocol.sessionCookie(host.cookie(binding));if(cookie==null)return null;current(binding,cookie,n);String actualScope=session(binding,cookie,n);LibraryPageRepresentation.Scope scope=new LibraryPageRepresentation.Scope(binding.origin,actualScope,binding.profile,binding.account,binding.space,binding.selection);Runnable check=()->current(binding,cookie,n);
        prior=store.read(scope);if(!LibraryPageRepresentation.exact(scope,prior,validator)){if(prior!=null)prior.clear();prior=null;}check.run();Reply r=call(binding,cookie,n,false,true,prior==null?null:prior.etag);boolean reused=false;
        if(r.status==401||r.status==403||r.status==404){store.remove(scope);return null;}
        if(r.status==304){reused=prior!=null&&prior.etag.equals(r.etag)&&"no-store".equals(r.cacheControl)&&(r.body==null||r.body.length==0);if(!reused){store.remove(scope);return null;}}
        byte[] body;if(reused)body=prior.body;else{if(r.status!=200||r.body==null||r.body.length<2||r.body[r.body.length-1]!='\n'||!"no-store".equals(r.cacheControl)||!LibraryPageRepresentation.tag(r.etag)){store.remove(scope);return null;}
          body=Arrays.copyOf(r.body,r.body.length-1);if(body.length>LibraryPageRepresentation.MAX_BODY)return null;next=new LibraryPageRepresentation.Record(r.etag,body);if(!LibraryPageRepresentation.exact(scope,next,validator)){store.remove(scope);return null;}}
        if(!actualScope.equals(session(binding,cookie,n))){store.remove(scope);return null;}check.run();if(reused)store.touch(scope,check);else if(next!=null)store.write(scope,next,check);check.run();return new Result(body,reused,actualScope,binding.selection.route());
    }catch(Exception denied){return null;}finally{if(prior!=null)prior.clear();if(next!=null)next.clear();}}
}
