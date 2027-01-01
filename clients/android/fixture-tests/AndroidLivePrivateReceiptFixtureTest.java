package games.friendlyfire.phara;

import org.junit.Test;
import java.io.ByteArrayInputStream;
import java.nio.charset.StandardCharsets;
import static org.junit.Assert.*;

/** Pure JVM guards only, no Android provider, filesystem, network or device. */
public class AndroidLivePrivateReceiptFixtureTest {
    @Test public void exactLoopbackAndFifoOnly(){assertTrue(AndroidLivePrivateReceiptFixture.origin("https://127.0.0.1:53421"));for(String s:new String[]{"https://localhost:53421","https://10.0.2.2:53421","http://127.0.0.1:53421","https://127.0.0.1:53421/","https://127.0.0.1:65536","https://127.0.0.1:443","https://127.0.0.1:53421/?q=x"})assertFalse(AndroidLivePrivateReceiptFixture.origin(s));assertTrue(AndroidLivePrivateReceiptFixture.fifoName("private-live-0123456789abcdef0123456789abcdef.fifo"));for(String s:new String[]{"../config","private-live-x.fifo","/sdcard/config","private-live-0123456789abcdef0123456789abcdef.fifo/x"})assertFalse(AndroidLivePrivateReceiptFixture.fifoName(s));}
    @Test public void boundedResponseAndExactTaskVector()throws Exception{byte[] raw="{\"schema\":1,\"target\":{\"kind\":\"task\",\"spaceId\":1,\"taskId\":12,\"version\":4},\"title\":\"<Fixture & Task \uD83D\uDD12>\",\"text\":\"Plain fixture description \\\"exact\\\"\\nsecond\\tline\"}".getBytes(StandardCharsets.UTF_8);assertArrayEquals(raw,AndroidLivePrivateReceiptFixture.readBounded(new ByteArrayInputStream(raw),raw.length));assertTrue(AndroidLivePrivateReceiptFixture.canonicalFixturePayload(1,12,4,raw));assertFalse(AndroidLivePrivateReceiptFixture.canonicalFixturePayload(1,12,5,raw));raw[0]^=1;assertFalse(AndroidLivePrivateReceiptFixture.canonicalFixturePayload(1,12,4,raw));try{AndroidLivePrivateReceiptFixture.readBounded(new ByteArrayInputStream(raw),raw.length-1);fail();}catch(Exception expected){}}
    @Test public void documentExactVectorAndTaskAadDoNotAlias()throws Exception{
        byte[] raw="{\"schema\":1,\"target\":{\"kind\":\"document\",\"spaceId\":11,\"documentId\":12,\"version\":4},\"title\":\"<Published fixture \uD83D\uDD12>\",\"text\":\"First \\\"plain\\\"\\n\\n\\n\\nLast \uD83D\uDD12\"}".getBytes(StandardCharsets.UTF_8);
        assertTrue(AndroidLivePrivateReceiptFixture.canonicalDocumentPayload(11,12,4,raw));assertFalse(AndroidLivePrivateReceiptFixture.canonicalDocumentPayload(11,12,5,raw));assertFalse(AndroidLivePrivateReceiptFixture.canonicalFixturePayload(11,12,4,raw));
        AndroidPrivateTaskPayloadFixture.Target task=AndroidPrivateTaskPayloadFixture.target(),document=new AndroidPrivateTaskPayloadFixture.Target(task.scope,task.tab,"document",task.space,task.task,task.version);
        assertTrue(document.valid());assertFalse(task.same(document));assertFalse(AndroidPrivateTaskPayloadFixture.exactVectorTarget(document));assertArrayEquals(AndroidUIRestorationStore.encode(out->{out.writeUTF(AndroidPrivateTaskPayloadFixture.PURPOSE);task.scope.write(out);out.writeUTF(task.tab);out.writeUTF("task");out.writeLong(task.space);out.writeLong(task.task);out.writeLong(task.version);}),task.bytes());
        assertFalse(java.util.Arrays.equals(AndroidLivePrivateReceiptFixture.MAGIC_LIVE,AndroidLivePrivateReceiptFixture.MAGIC_DOCUMENT_LIVE));assertNotEquals(AndroidLivePrivateReceiptFixture.DIRECTORY_LIVE,AndroidLivePrivateReceiptFixture.DIRECTORY_DOCUMENT_LIVE);
        assertTrue(java.util.Arrays.asList(AndroidLivePrivateReceiptFixture.fields(AndroidLivePrivateReceiptFixture.CONFIG,"document")).contains("documentId"));assertFalse(java.util.Arrays.asList(AndroidLivePrivateReceiptFixture.fields(AndroidLivePrivateReceiptFixture.CONFIG,"document")).contains("taskId"));assertTrue(java.util.Arrays.asList(AndroidLivePrivateReceiptFixture.CONFIG).contains("taskId"));
    }

    @Test public void messageExactVectorScopeAndSeparateAad()throws Exception{
        String channel="aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb",message="cccccccc-1111-2222-3333-dddddddddddd";
        byte[] raw=("{\"schema\":1,\"target\":{\"kind\":\"message\",\"channelId\":\""+channel+"\",\"messageId\":\""+message+"\",\"version\":1},\"messageSeq\":1,\"text\":\"<Plain fixture \uD83D\uDD12>\"}").getBytes(StandardCharsets.UTF_8);
        assertTrue(AndroidLivePrivateReceiptFixture.canonicalMessagePayload(channel,message,1,raw));assertFalse(AndroidLivePrivateReceiptFixture.canonicalMessagePayload(message,channel,1,raw));assertFalse(AndroidLivePrivateReceiptFixture.canonicalMessagePayload(channel,message,2,raw));
        AndroidPrivateTaskPayloadFixture.Target task=AndroidPrivateTaskPayloadFixture.target(),msg=new AndroidPrivateTaskPayloadFixture.Target(task.scope,task.tab,channel,message,1);
        assertTrue(msg.valid());assertFalse(task.same(msg));assertFalse(AndroidPrivateTaskPayloadFixture.exactVectorTarget(msg));assertFalse(msg.same(new AndroidPrivateTaskPayloadFixture.Target(task.scope,task.tab,message,channel,1)));
        assertFalse(java.util.Arrays.equals(AndroidLivePrivateReceiptFixture.MAGIC_MESSAGE_LIVE,AndroidLivePrivateReceiptFixture.MAGIC_LIVE));assertFalse(java.util.Arrays.equals(AndroidLivePrivateReceiptFixture.MAGIC_MESSAGE_LIVE,AndroidLivePrivateReceiptFixture.MAGIC_DOCUMENT_LIVE));assertNotEquals(AndroidLivePrivateReceiptFixture.DIRECTORY_MESSAGE_LIVE,AndroidLivePrivateReceiptFixture.DIRECTORY_DOCUMENT_LIVE);
        assertTrue(java.util.Arrays.asList(AndroidLivePrivateReceiptFixture.fields(AndroidLivePrivateReceiptFixture.CONFIG,"message")).contains("channelId"));assertFalse(java.util.Arrays.asList(AndroidLivePrivateReceiptFixture.fields(AndroidLivePrivateReceiptFixture.CONFIG,"message")).contains("spaceId"));
    }
}
