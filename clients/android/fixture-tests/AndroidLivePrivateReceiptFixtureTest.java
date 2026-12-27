package games.friendlyfire.phara;

import org.junit.Test;
import java.io.ByteArrayInputStream;
import java.nio.charset.StandardCharsets;
import static org.junit.Assert.*;

/** Pure JVM guards only, no Android provider, filesystem, network or device. */
public class AndroidLivePrivateReceiptFixtureTest {
    @Test public void exactLoopbackAndFifoOnly(){assertTrue(AndroidLivePrivateReceiptFixture.origin("https://127.0.0.1:53421"));for(String s:new String[]{"https://localhost:53421","https://10.0.2.2:53421","http://127.0.0.1:53421","https://127.0.0.1:53421/","https://127.0.0.1:65536","https://127.0.0.1:443","https://127.0.0.1:53421/?q=x"})assertFalse(AndroidLivePrivateReceiptFixture.origin(s));assertTrue(AndroidLivePrivateReceiptFixture.fifoName("private-live-0123456789abcdef0123456789abcdef.fifo"));for(String s:new String[]{"../config","private-live-x.fifo","/sdcard/config","private-live-0123456789abcdef0123456789abcdef.fifo/x"})assertFalse(AndroidLivePrivateReceiptFixture.fifoName(s));}
    @Test public void boundedResponseAndExactTaskVector()throws Exception{byte[] raw="{\"schema\":1,\"target\":{\"kind\":\"task\",\"spaceId\":1,\"taskId\":12,\"version\":4},\"title\":\"<Fixture & Task \uD83D\uDD12>\",\"text\":\"Plain fixture description \\\"exact\\\"\\nsecond\\tline\"}".getBytes(StandardCharsets.UTF_8);assertArrayEquals(raw,AndroidLivePrivateReceiptFixture.readBounded(new ByteArrayInputStream(raw),raw.length));assertTrue(AndroidLivePrivateReceiptFixture.canonicalFixturePayload(1,12,4,raw));assertFalse(AndroidLivePrivateReceiptFixture.canonicalFixturePayload(1,12,5,raw));raw[0]^=1;assertFalse(AndroidLivePrivateReceiptFixture.canonicalFixturePayload(1,12,4,raw));try{AndroidLivePrivateReceiptFixture.readBounded(new ByteArrayInputStream(raw),raw.length-1);fail();}catch(Exception expected){}}
}
