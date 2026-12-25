package games.friendlyfire.phara;

import org.junit.Test;
import static org.junit.Assert.*;

public class ServerAddressTest {
    @Test public void normalizesHttpsOrigin() {
        assertEquals("https://example.com", ServerAddress.canonical(" EXAMPLE.COM:443/ "));
        assertEquals("https://example.com:8443", ServerAddress.canonical("HTTPS://example.COM:8443"));
        assertEquals("https://[::1]:8443", ServerAddress.canonical("https://[0:0:0:0:0:0:0:1]:8443"));
        assertEquals("https://127.0.0.1", ServerAddress.canonical("127.0.0.1"));
    }
    @Test public void rejectsAmbiguousAndUnsafeAddresses() {
        for (String value : new String[]{"http://example.com", "https://user@example.com", "https://example.com/a", "https://example.com?x=1", "https://example.com#fragment", "https://example.com.", "https://example.com:0443", "https://example.com:0", "https://example.com%2f", "https://127.1", "https://127.00.0.1", "https://0x7f000001", "https://example.com\\@evil.com", "https://[::ffff:7f00:1]"}) {
            try { ServerAddress.canonical(value); fail(value); } catch (IllegalArgumentException expected) { }
        }
    }
    @Test public void matchesOnlyExactOrigin() {
        String origin="https://example.com:8443";
        assertTrue(ServerAddress.sameOrigin(origin,"https://EXAMPLE.COM:8443/path?q=1#x"));
        assertFalse(ServerAddress.sameOrigin(origin,"https://example.com/path"));
        assertFalse(ServerAddress.sameOrigin(origin,"https://other.example.com:8443/path"));
        assertFalse(ServerAddress.sameOrigin(origin,"https://example.com:8443@evil.com/path"));
        assertFalse(ServerAddress.sameOrigin(origin,"http://example.com:8443"));
        assertTrue(ServerAddress.sameOrigin("https://[::1]","https://[0:0:0:0:0:0:0:1]/"));
    }
}
