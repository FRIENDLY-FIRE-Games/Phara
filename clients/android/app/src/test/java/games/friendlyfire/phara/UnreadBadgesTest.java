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
    @Test public void stableServiceSetPreservesCountAndOriginalFreshness(){
        UnreadBadges.Cache cache=new UnreadBadges.Cache();cache.services(1);
        assertTrue(cache.apply(1,9,10));assertEquals(9,cache.count(1,11));
        cache.services(1);assertEquals(9,cache.count(1,12));cache.services(3);
        assertEquals(9,cache.count(1,13));assertTrue(cache.apply(2,120,14));
        assertFalse(cache.apply(1,UnreadBadges.TEMPORARY,34000));assertEquals(9,cache.count(1,34000));assertEquals(1011,cache.nextExpiry(34000));
        assertTrue(cache.expire(35011));assertEquals(0,cache.count(1,35011));assertEquals(120,cache.count(2,35011));assertEquals(4,cache.nextExpiry(35011));
        cache.services(1);assertEquals(0,cache.count(2,35011));cache.services(3);assertEquals(0,cache.count(2,35011));
        assertTrue(cache.apply(2,7,35011));cache.clear();cache.services(3);assertEquals(0,cache.count(2,35011));
    }
}
