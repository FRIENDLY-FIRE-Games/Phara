package games.friendlyfire.phara;

import java.util.Objects;
import java.util.UUID;
import java.util.function.LongSupplier;

/** Internal, ephemeral consent state for a future trusted native publisher. No guest token or device identifier is retained. */
final class VoiceMediaAdmission {
    enum Kind { MICROPHONE, CAMERA, PROJECTION }
    record Scope(String origin, String tab, long generation, long account, String room, String session, String client) implements VoiceNativeAuthorization.Scope {
        Scope {
            if(!ServerAddress.canonical(origin).equals(origin)||!ServerAddress.validId(tab)||generation<0||account<1||!ServerAddress.validId(room)||!hex(session)||!hex(client))throw new IllegalArgumentException("voice-scope");
        }
        private static boolean hex(String value){return value!=null&&value.matches("[a-f0-9]{32}");}
    }
    record Request(String nonce, Scope scope, Kind kind, long expires, long epoch) {}
    static final class Grant {
        final Request request;
        private final VoiceMediaAdmission owner;
        private boolean used;
        private Grant(VoiceMediaAdmission owner,Request request){this.owner=owner;this.request=request;}
        synchronized boolean claim(VoiceMediaAdmission admission){if(used||owner!=admission||request.expires()<=owner.time.getAsLong()||!owner.valid(request))return false;used=true;return true;}
    }
    interface Environment {
        /** Must match current validated visible tab, foreground, and document generation. */
        boolean current(Scope scope);
        /** Must represent real trusted publisher and fresh exact server-side capability, never guest claims. */
        boolean authorized(Scope scope,Kind kind);
        boolean publisherReady(Kind kind);
    }
    private final Environment environment;
    private final LongSupplier time;
    private Request pending;
    private long epoch;
    VoiceMediaAdmission(Environment environment,LongSupplier time){this.environment=Objects.requireNonNull(environment);this.time=Objects.requireNonNull(time);}
    static boolean messengerFrame(String origin,String url,boolean main){return NativeProtocol.messengerFrame(origin,url,main);}
    synchronized Request begin(Scope scope,Kind kind,boolean trustedUserAction){
        if(!trustedUserAction||scope==null||kind==null||pending!=null&&pending.expires()>time.getAsLong()||!eligible(scope,kind))return null;
        pending=new Request(UUID.randomUUID().toString(),scope,kind,time.getAsLong()+120_000L,epoch);return pending;
    }
    synchronized Grant consume(String nonce,Scope scope,Kind kind,boolean systemGranted){
        Request request=pending;
        // Never allow an unrelated consent result to consume another active request.
        if(request==null||!request.nonce().equals(nonce)||!request.scope().equals(scope)||request.kind()!=kind)return null;
        pending=null;
        return systemGranted&&request.expires()>time.getAsLong()&&eligible(scope,kind)?new Grant(this,request):null;
    }
    synchronized boolean valid(Request request){return request!=null&&request.epoch()==epoch&&eligible(request.scope(),request.kind());}
    synchronized void invalidate(){pending=null;epoch++;}
    private boolean eligible(Scope scope,Kind kind){try{return environment.current(scope)&&environment.publisherReady(kind)&&environment.authorized(scope,kind);}catch(RuntimeException e){return false;}}
}
