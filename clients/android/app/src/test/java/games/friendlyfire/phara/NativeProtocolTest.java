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
    @Test public void externalLinksAreOnlyAbsoluteHTTPWithoutCredentials() {
        assertEquals("https://example.test/a?q=1#x",NativeProtocol.externalHttpURL("https://example.test/a?q=1#x"));
        assertEquals("http://localhost:3000/",NativeProtocol.externalHttpURL("http://localhost:3000/"));
        for(String url:new String[]{"//example.test","javascript:alert(1)","data:text/html,test","file:///sdcard/test","intent://x","https://user:pass@example.test","https://example.test/\n","https://a\\b.test","https://a.test:65536","https://a.test:"})assertNull(url,NativeProtocol.externalHttpURL(url));
    }
    @Test public void emojiBridgeAcceptsOnlySmallStaticPng(){
        String png="iVBORw0KGgoAAAANSUhEUgAAACAAAAAgCAYAAABzenr0AAAALklEQVR4nO3OIQEAAAgDsBckHIlPDMzE/NKdfoqAgICAgICAgICAgICAgMB34AD/pHCmmOyDPAAAAABJRU5ErkJggg==";
        assertNotNull(NativeProtocol.emojiPNG(png));
        assertNull(NativeProtocol.emojiPNG("data:image/svg+xml;base64,"+png));
        assertNull(NativeProtocol.emojiPNG("https://example.test/emoji.png"));
        assertNull(NativeProtocol.emojiPNG(png+"junk"));
        byte[] wrong=java.util.Base64.getDecoder().decode(png);wrong[19]=64;
        assertNull(NativeProtocol.emojiPNG(java.util.Base64.getEncoder().encodeToString(wrong)));
    }
    @Test public void onlyUniqueSessionCookieLeavesProfile() {
        String session="__Host-phara_session=ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopq";
        assertEquals(session,NativeProtocol.sessionCookie("extra=private; "+session+"; locale=ru"));
        assertNull(NativeProtocol.sessionCookie(session+"; "+session));
        assertNull(NativeProtocol.sessionCookie("__Host-phara_session=bad; other=private"));
        assertNull(NativeProtocol.sessionCookie(null));
    }
}
