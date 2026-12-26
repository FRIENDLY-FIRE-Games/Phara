package games.friendlyfire.phara;

import org.junit.Test;
import static org.junit.Assert.*;

public class VoiceMediaAdmissionTest {
    private static final String ORIGIN="https://phara.example",TAB="11111111-2222-3333-4444-555555555555",ROOM="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";
    private static final VoiceMediaAdmission.Scope SCOPE=new VoiceMediaAdmission.Scope(ORIGIN,TAB,4,7,ROOM,"a".repeat(32),"b".repeat(32));
    private static final class Fixture implements VoiceMediaAdmission.Environment {
        boolean current=true,authorized=true,ready=true;long time=100;
        final VoiceMediaAdmission admission=new VoiceMediaAdmission(this,()->time);
        public boolean current(VoiceMediaAdmission.Scope scope){return current&&scope.equals(SCOPE);}
        public boolean authorized(VoiceMediaAdmission.Scope scope,VoiceMediaAdmission.Kind kind){return authorized;}
        public boolean publisherReady(VoiceMediaAdmission.Kind kind){return ready;}
    }
    @Test public void onlyExactMainMessengerFrame(){
        assertTrue(VoiceMediaAdmission.messengerFrame(ORIGIN,ORIGIN+"/messenger/?room=one",true));
        assertFalse(VoiceMediaAdmission.messengerFrame(ORIGIN,ORIGIN+"/messenger/",false));
        assertFalse(VoiceMediaAdmission.messengerFrame(ORIGIN,"https://foreign.example/messenger/",true));
        assertFalse(VoiceMediaAdmission.messengerFrame(ORIGIN,ORIGIN+"/workspace",true));
        assertThrows(IllegalArgumentException.class,()->new VoiceMediaAdmission.Scope("http://phara.example",TAB,4,7,ROOM,"a".repeat(32),"b".repeat(32)));
    }
    @Test public void messengerContextIsRouteBoundAndRestorable(){
        assertTrue(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/messenger/",true,true,"messenger"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/messenger/",true,true,"workspace"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/",true,true,"messenger"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/messenger/",false,true,"messenger"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/%6dessenger/",true,true,"messenger"));
        assertTrue(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/messenger/",true,false,"messenger"));
        assertEquals("/messenger/?nativeInstance="+TAB,NativeProtocol.tabRoute(TAB,7,true,false,true));
        assertEquals("/?space=7&nativeInstance="+TAB,NativeProtocol.tabRoute(TAB,7,false,false,false));
    }
    @Test public void noPromptWithoutRealPublisherTrustedActionAndCurrentLease(){Fixture f=new Fixture();for(VoiceMediaAdmission.Kind kind:VoiceMediaAdmission.Kind.values()){
        assertNull(f.admission.begin(SCOPE,kind,false));f.ready=false;assertNull(f.admission.begin(SCOPE,kind,true));f.ready=true;f.current=false;assertNull(f.admission.begin(SCOPE,kind,true));f.current=true;f.authorized=false;assertNull(f.admission.begin(SCOPE,kind,true));f.authorized=true;
    }}
    @Test public void consentIsSingleUseExactScopeAndKind(){Fixture f=new Fixture();VoiceMediaAdmission.Request request=f.admission.begin(SCOPE,VoiceMediaAdmission.Kind.PROJECTION,true);assertNotNull(request);assertNull(f.admission.begin(SCOPE,VoiceMediaAdmission.Kind.CAMERA,true));assertNull(f.admission.consume("bogus",SCOPE,request.kind(),true));assertNull(f.admission.consume(request.nonce(),SCOPE,VoiceMediaAdmission.Kind.CAMERA,true));VoiceMediaAdmission.Scope wrong=new VoiceMediaAdmission.Scope(ORIGIN,TAB,5,7,ROOM,"a".repeat(32),"b".repeat(32));assertNull(f.admission.consume(request.nonce(),wrong,request.kind(),true));VoiceMediaAdmission.Grant grant=f.admission.consume(request.nonce(),SCOPE,request.kind(),true);assertNotNull(grant);assertNull(f.admission.consume(request.nonce(),SCOPE,request.kind(),true));assertFalse(grant.claim(new Fixture().admission));assertTrue(grant.claim(f.admission));assertFalse(grant.claim(f.admission));}
    @Test public void permissionCancellationExpiryRevocationAndInvalidationFailClosed(){Fixture f=new Fixture();VoiceMediaAdmission.Request request=f.admission.begin(SCOPE,VoiceMediaAdmission.Kind.CAMERA,true);assertNull(f.admission.consume(request.nonce(),SCOPE,request.kind(),false));request=f.admission.begin(SCOPE,VoiceMediaAdmission.Kind.MICROPHONE,true);f.time+=120_001;assertNull(f.admission.consume(request.nonce(),SCOPE,request.kind(),true));request=f.admission.begin(SCOPE,VoiceMediaAdmission.Kind.PROJECTION,true);f.current=false;assertNull(f.admission.consume(request.nonce(),SCOPE,request.kind(),true));f.current=true;request=f.admission.begin(SCOPE,VoiceMediaAdmission.Kind.PROJECTION,true);VoiceMediaAdmission.Grant grant=f.admission.consume(request.nonce(),SCOPE,request.kind(),true);f.admission.invalidate();assertFalse(grant.claim(f.admission));assertFalse(f.admission.valid(request));request=f.admission.begin(SCOPE,VoiceMediaAdmission.Kind.PROJECTION,true);grant=f.admission.consume(request.nonce(),SCOPE,request.kind(),true);assertTrue(grant.claim(f.admission));f.authorized=false;assertFalse(f.admission.valid(request));}
}
