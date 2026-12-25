package games.friendlyfire.phara;

import org.junit.Test;
import static org.junit.Assert.*;

public class NativeProtocolTest {
    private static final String ORIGIN="https://phara.example";
    private static final String PROFILE="phara-12345678-1234-1234-1234-123456789abc";
    @Test public void bridgeRequiresLiveMainFrameAndSameOrigin() {
        assertTrue(NativeProtocol.validFrame(ORIGIN,ORIGIN,ORIGIN+"/?space=3",true));
        assertFalse(NativeProtocol.validFrame(ORIGIN,ORIGIN,ORIGIN,false));
        assertFalse(NativeProtocol.validFrame(ORIGIN,"https://evil.example",ORIGIN,true));
        assertFalse(NativeProtocol.validFrame(ORIGIN,ORIGIN,"https://evil.example",true));
        assertFalse(NativeProtocol.validFrame(ORIGIN,ORIGIN+":8443",ORIGIN,true));
    }
    @Test public void noDefaultProfileForThirdPartyServers() {
        assertTrue(NativeProtocol.profileSupported(false,ServerAddress.OFFICIAL,"legacy"));
        assertFalse(NativeProtocol.profileSupported(false,ORIGIN,"legacy"));
        assertFalse(NativeProtocol.profileSupported(true,ORIGIN,"legacy"));
        assertFalse(NativeProtocol.profileSupported(false,ORIGIN,PROFILE));
        assertTrue(NativeProtocol.profileSupported(true,ORIGIN,PROFILE));
        assertFalse(NativeProtocol.profileSupported(true,ORIGIN,"phara-bad"));
    }
    @Test public void onlyUniqueSessionCookieLeavesProfile() {
        String session="__Host-phara_session=ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopq";
        assertEquals(session,NativeProtocol.sessionCookie("extra=private; "+session+"; locale=ru"));
        assertNull(NativeProtocol.sessionCookie(session+"; "+session));
        assertNull(NativeProtocol.sessionCookie("__Host-phara_session=bad; other=private"));
        assertNull(NativeProtocol.sessionCookie(null));
    }
}
