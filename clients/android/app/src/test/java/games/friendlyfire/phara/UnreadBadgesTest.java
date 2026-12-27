package games.friendlyfire.phara;

import org.junit.Test;
import static org.junit.Assert.*;

public class UnreadBadgesTest {
    @Test public void onlyExactServiceRoutesAndSafeIntegers(){
        assertEquals("/api/content-notifications?summary=1",UnreadBadges.path(UnreadBadges.WORKSPACE));
        assertEquals("/api/messenger/v1/unread/summary",UnreadBadges.path(UnreadBadges.MESSENGER));
        assertNull(UnreadBadges.path(3));assertEquals(7,UnreadBadges.integer(7));assertEquals(7,UnreadBadges.integer(7L));
        assertEquals(0,UnreadBadges.integer("7"));assertEquals(0,UnreadBadges.integer(7.0));assertEquals(0,UnreadBadges.integer(-1));assertEquals(0,UnreadBadges.integer(9007199254740992L));
        assertEquals("",UnreadBadges.caption(0));assertEquals("99",UnreadBadges.caption(99));assertEquals("99+",UnreadBadges.caption(100));
    }
}
