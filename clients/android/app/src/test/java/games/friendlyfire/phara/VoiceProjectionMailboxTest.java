package games.friendlyfire.phara;
import org.junit.Test;
import static org.junit.Assert.*;

public class VoiceProjectionMailboxTest {
    private static final String ORIGIN="https://phara.example",TAB="11111111-2222-3333-4444-555555555555",OTHER="99999999-2222-3333-4444-555555555555",ROOM="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";
    private static VoiceMediaAdmission.Scope scope(String tab){return new VoiceMediaAdmission.Scope(ORIGIN,tab,4,7,ROOM,"a".repeat(32),"b".repeat(32));}
    @Test public void onlyOwnedOneShotConsentReachesServiceAndCompletionReleases(){VoiceProjectionMailbox<Object> mailbox=new VoiceProjectionMailbox<>();Object fakeConsentAndPublisher=new Object();assertTrue(mailbox.offer(scope(TAB),"nonce",fakeConsentAndPublisher,5,50));assertFalse(mailbox.offer(scope(OTHER),"other",new Object(),5,50));assertNull(mailbox.take("other",6));assertFalse(mailbox.invalidate(ORIGIN,OTHER));assertSame(fakeConsentAndPublisher,mailbox.take("nonce",7));assertNull(mailbox.take("nonce",8));assertFalse(mailbox.available(8));assertFalse(mailbox.invalidate("https://foreign.example",TAB));assertFalse(mailbox.invalidate(ORIGIN,OTHER));assertTrue(mailbox.invalidate(ORIGIN,TAB));mailbox.complete(scope(OTHER));assertFalse(mailbox.available(9));mailbox.complete(scope(TAB));assertTrue(mailbox.available(9));}
    @Test public void expiredCancelledOrScopedRevokedConsentCannotStartService(){VoiceProjectionMailbox<Object> mailbox=new VoiceProjectionMailbox<>();assertTrue(mailbox.offer(scope(TAB),"nonce",new Object(),5,50));assertNull(mailbox.take("nonce",50));assertTrue(mailbox.available(50));assertTrue(mailbox.offer(scope(TAB),"nonce2",new Object(),50,80));mailbox.cancel("wrong");assertFalse(mailbox.available(51));mailbox.cancel("nonce2");assertNull(mailbox.take("nonce2",52));assertTrue(mailbox.offer(scope(TAB),"nonce3",new Object(),52,80));assertFalse(mailbox.invalidate(ORIGIN,TAB));assertNull(mailbox.take("nonce3",53));assertTrue(mailbox.available(53));}
}
