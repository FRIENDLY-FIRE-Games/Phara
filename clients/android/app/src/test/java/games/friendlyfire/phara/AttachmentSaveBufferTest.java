package games.friendlyfire.phara;

import org.junit.Test;
import java.util.Base64;
import java.util.Arrays;
import static org.junit.Assert.*;

public class AttachmentSaveBufferTest {
    @Test public void rejectsPathsAndUnsafeNames(){
        for(String name:new String[]{"","../x","a/b","a\\b","C:x","NUL.txt","COM1","LPT\u00b2.txt","bad\u202e.txt","file."," file","file\u00a0"})assertFalse(name,AttachmentSaveBuffer.filename(name));
        assertTrue(AttachmentSaveBuffer.filename("\u0444\u0430\u0439\u043b.txt"));assertTrue(AttachmentSaveBuffer.filename("normal.bin"));
    }
    @Test public void transferExactBytesOnlyOnce(){
        byte[] all=new byte[AttachmentSaveBuffer.CHUNK+7];for(int i=0;i<all.length;i++)all[i]=(byte)i;
        AttachmentSaveBuffer b=new AttachmentSaveBuffer(all.length);String first=Base64.getEncoder().encodeToString(Arrays.copyOfRange(all,0,AttachmentSaveBuffer.CHUNK));String last=Base64.getEncoder().encodeToString(Arrays.copyOfRange(all,AttachmentSaveBuffer.CHUNK,all.length));
        assertNull(b.finish());assertFalse(b.append(1,first));assertFalse(b.append(0,last));assertTrue(b.append(0,first));assertFalse(b.append(0,first));assertTrue(b.append(AttachmentSaveBuffer.CHUNK,last));assertArrayEquals(all,b.finish());assertNull(b.finish());assertFalse(b.append(0,first));
    }
    @Test public void cancellationAndOversizeFailClosed(){
        AttachmentSaveBuffer b=new AttachmentSaveBuffer(1);assertFalse(b.append(0,"!!!!"));assertFalse(b.append(0,"AQ"));assertTrue(b.append(0,"AQ=="));b.clear();assertNull(b.finish());assertFalse(b.append(0,"AQ=="));
        try{new AttachmentSaveBuffer(AttachmentSaveBuffer.MAX_BYTES+1);fail();}catch(IllegalArgumentException expected){}
    }
}
