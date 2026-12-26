package games.friendlyfire.phara;
import org.junit.Test;
import static org.junit.Assert.*;

public class VoiceNativeSignalPolicyTest {
    private static final String ORIGIN="https://phara.example:8443",BASE="wss://phara.example:8443/api/messenger/v1/voice/signal/rtc",TOKEN="synthetic.header.signature",COOKIE="__Host-phara_session="+"A".repeat(43);
    private static final VoiceMediaAdmission.Scope SCOPE=new VoiceMediaAdmission.Scope(ORIGIN,"11111111-2222-3333-4444-555555555555",4,7,"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee","a".repeat(32),"b".repeat(32));
    private static VoiceNativeSignalPolicy.Plan plan(String url){return VoiceNativeSignalPolicy.plan(SCOPE,url,"GET","Bearer "+TOKEN,TOKEN,COOKIE,true);}
    @Test public void exactNativeSdkSignalAndValidateStayWithinGateway(){VoiceNativeSignalPolicy.Plan result=plan(BASE+"?protocol=13&sdk=android&auto_subscribe=1");assertNotNull(result);assertEquals(ORIGIN,result.origin);assertEquals("7",result.account);assertEquals(COOKIE,result.cookie);assertTrue(result.url.endsWith("&access_token="+TOKEN+"&phara_client_id="+SCOPE.client()));assertFalse(result.toString().contains(TOKEN));assertFalse(result.toString().contains(COOKIE));assertNotNull(plan(BASE.replace("wss:","https:")+"/validate?protocol=13&sdk=android"));}
    @Test public void rejectRedirectDirectSfuWrongPortPathAndUnreviewedQuery(){for(String invalid:new String[]{BASE.replace(":8443",":8444"),BASE.replace("phara.example","other.example"),BASE.replace("wss:","ws:"),BASE.replace("/api/messenger/v1/voice/signal/rtc","/rtc"),BASE+"/../rtc",BASE+"#fragment",BASE+"?sdk=android&sdk=android",BASE+"?access_token=other",BASE+"?phara_client_id=x",BASE+"?capabilities=UNREVIEWED",BASE+"?sdk=browser",BASE+"?device_model=%0Asecret",BASE+"?version="+"x".repeat(257),BASE+"/validate"})assertNull(plan(invalid));}
    @Test public void rejectStaleWrongTokenMethodAndAmbiguousCookie(){assertNull(VoiceNativeSignalPolicy.plan(SCOPE,BASE,"GET","Bearer "+TOKEN,TOKEN,COOKIE,false));assertNull(VoiceNativeSignalPolicy.plan(SCOPE,BASE,"POST","Bearer "+TOKEN,TOKEN,COOKIE,true));assertNull(VoiceNativeSignalPolicy.plan(SCOPE,BASE,"GET","Bearer different.token.value",TOKEN,COOKIE,true));assertNull(VoiceNativeSignalPolicy.plan(SCOPE,BASE,"GET","Bearer "+TOKEN,TOKEN,COOKIE+"; "+COOKIE,true));}
}
