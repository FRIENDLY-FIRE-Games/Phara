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
    @Test public void newServiceTabAndLegacyWorkspaceRoutesStayOnAssignedServer() {
        NativeRegistry.Server a=new NativeRegistry.Server("id-a","https://alpha.test","Alpha","profile-a");
        NativeRegistry.Server b=new NativeRegistry.Server("id-b","https://beta.test","Beta","profile-b");
        NativeRegistry.Tab initial=a.addTab(false), launcher=a.addTab(true), other=b.addTab(true);
        assertEquals("/?nativeInstance="+initial.id,initial.route());
        assertEquals("/?nativeTab=new&service=launcher&nativeInstance="+launcher.id,launcher.route());
        assertNotEquals(launcher.id,other.id);assertEquals(1,b.tabs.size());
        launcher.launcher=false;
        assertEquals("/?nativeTab=new&nativeInstance="+launcher.id,launcher.route());
        launcher.spaceId=42;launcher.directory=false;
        assertEquals("/?space=42&nativeInstance="+launcher.id,launcher.route());
        assertEquals("/?nativeTab=new&service=launcher&nativeInstance="+other.id,other.route());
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
        assertNull(NativeProtocol.sessionCookie(session+"; __Host-phara_session=bad"));
        assertNull(NativeProtocol.sessionCookie("__Host-phara_session =bad; "+session));
        assertNull(NativeProtocol.sessionCookie("__Host-phara_session; "+session));
        assertNull(NativeProtocol.sessionCookie("__Host-phara_session=bad; other=private"));
        assertNull(NativeProtocol.sessionCookie(null));
    }
    @Test public void filePickerReservesOriginalRequestUntilResultAndRejectsInternalOrNonContentURI(){
        NativeProtocol.FilePickerGate gate=new NativeProtocol.FilePickerGate();
        assertTrue(gate.begin());assertFalse(gate.begin()); // Do not replace original callback.
        assertTrue(gate.complete());assertFalse(gate.complete());assertTrue(gate.begin());assertTrue(gate.complete());
        String own="games.friendlyfire.phara.updates";
        assertTrue(NativeProtocol.pickerURI("content://com.android.providers.media.documents/document/image%3A1",own));
        for(String bad:new String[]{"file:///data/data/games.friendlyfire.phara/shared_prefs/native-servers.xml","https://other.invalid/file","intent://x","content://"+own+"/updates/app.apk","content://user@provider/file","content://provider:9/file","content:/file"})assertFalse(bad,NativeProtocol.pickerURI(bad,own));
    }
    @Test public void logoutClearsPrivateTabTitlesAndEmojiButPreservesRouteAndOtherServer(){
        NativeRegistry.Server a=new NativeRegistry.Server("id-a","https://alpha.test","Alpha","profile-a");
        NativeRegistry.Server b=new NativeRegistry.Server("id-b","https://beta.test","Beta","profile-b");
        NativeRegistry.Tab old=a.addTab(false),hidden=a.addTab(false),other=b.addTab(false);
        old.title="Private";old.emoji="x";old.spaceId=9;hidden.title="Hidden";hidden.emoji="y";other.title="Other server";
        a.clearDisplay(old);assertEquals("Private",old.title);assertEquals("Вход",hidden.title);
        a.clearDisplay(null);assertEquals("Вход",old.title);assertEquals("",old.emoji);assertEquals(9,old.spaceId);assertEquals("Other server",other.title);
    }
    @Test public void messengerServiceRequiresExactRouteAndRestoresWithoutWorkspaceMetadata(){
        assertTrue(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/messenger/",true,true,"messenger"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/messenger/",true,true,"workspace"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/",true,true,"messenger"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/%6dessenger/",true,true,"messenger"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/messenger/",false,true,"messenger"));
        NativeRegistry.Tab tab=new NativeRegistry.Tab("11111111-2222-3333-4444-555555555555");tab.spaceId=9;tab.messenger=true;assertEquals("/messenger/?nativeInstance="+tab.id,tab.route());
    }
    @Test public void consoleIsExactRootRouteAndRestoresWithoutWorkspaceMetadata(){
        String route=ORIGIN+"/?service=system-console",id="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";
        assertTrue(NativeProtocol.messengerContext(ORIGIN,route,true,true,"system-console"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,route,true,true,"workspace"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,route+"&service=workspace",true,true,"system-console"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,route+"&space=7",true,true,"system-console"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,ORIGIN+"/messenger/?service=system-console",true,true,"system-console"));
        assertFalse(NativeProtocol.messengerContext(ORIGIN,route,false,true,"system-console"));
        assertEquals("/?service=system-console&nativeInstance="+id,NativeProtocol.tabRoute(id,7,true,false,false,true));
    }
}
