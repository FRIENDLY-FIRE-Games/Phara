package games.friendlyfire.phara;

import org.junit.Test;
import static org.junit.Assert.*;
import java.io.*;
import java.net.HttpURLConnection;
import java.net.URL;
import java.net.SocketTimeoutException;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;

public class ResumableDownloadTest {
    private static final byte[] DATA="synthetic package, every byte verified after resume".getBytes(java.nio.charset.StandardCharsets.UTF_8);
    private ReleaseVerifier release() throws Exception {
        return new ReleaseVerifier("android","1.0.7",7,DATA.length,HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(DATA)),"","/api/client-releases/android/1.0.7/download");
    }
    private static HttpURLConnection response(int status,Map<String,String> headers,InputStream body) throws Exception {
        return new HttpURLConnection(new URL("https://fixture.invalid/download")) {
            public void disconnect() {} public boolean usingProxy(){return false;} public void connect() {}
            public int getResponseCode(){return status;} public String getHeaderField(String name){return headers.get(name);} public InputStream getInputStream(){return body;}
        };
    }
    private static InputStream failing(int offset,int count) {
        return new InputStream(){int pos=offset;public int read() throws IOException{if(pos>=offset+count)throw new SocketTimeoutException("fixture stalled");return DATA[pos++]&255;}
            public int read(byte[] b,int at,int len) throws IOException{if(pos>=offset+count)throw new SocketTimeoutException("fixture stalled");int n=Math.min(len,offset+count-pos);System.arraycopy(DATA,pos,b,at,n);pos+=n;return n;}};
    }
    private static HttpURLConnection ranged(long offset) throws Exception {
        int remaining=DATA.length-(int)offset;return response(206,Map.of("Content-Range","bytes "+offset+"-"+(DATA.length-1)+"/"+DATA.length,"Content-Length",String.valueOf(remaining)),new ByteArrayInputStream(DATA,(int)offset,remaining));
    }
    @Test public void resumeAfterTimeoutAndAnotherDropVerifiesWholePackage() throws Exception {
        File output=File.createTempFile("phara-test-",".apk");
        List<Long> offsets=new ArrayList<>(),bytes=new ArrayList<>(),retries=new ArrayList<>();
        try {
            ResumableDownload.copy(release(),output,offset->{offsets.add(offset);if(offset==0)return response(200,Map.of("Content-Length",String.valueOf(DATA.length)),failing(0,20));
                if(offset==20)return response(206,Map.of("Content-Range","bytes 20-"+(DATA.length-1)+"/"+DATA.length),failing(20,5));return ranged(offset);},()->{},bytes::add,retries::add,()->{},4,10000,0);
            assertEquals(List.of(0L,20L,25L),offsets);assertEquals(List.of(20L,25L),retries);assertEquals((long)DATA.length,bytes.get(bytes.size()-1).longValue());
            for(int i=1;i<bytes.size();i++)assertTrue(bytes.get(i)>=bytes.get(i-1));assertArrayEquals(DATA,Files.readAllBytes(output.toPath()));
        }finally{output.delete();}
    }
    @Test public void oldServerIgnoringRangeRestartsNotAppends() throws Exception {
        File output=File.createTempFile("phara-test-",".apk");List<Long> offsets=new ArrayList<>(),bytes=new ArrayList<>();
        try {
            ResumableDownload.copy(release(),output,offset->{offsets.add(offset);return response(200,Map.of("Content-Length",String.valueOf(DATA.length)),offset==0?failing(0,7):new ByteArrayInputStream(DATA));},()->{},bytes::add,v->{},()->{},4,10000,0);
            assertEquals(List.of(0L,7L),offsets);assertEquals(List.of(0L,7L,0L,(long)DATA.length),bytes);assertArrayEquals(DATA,Files.readAllBytes(output.toPath()));
        }finally{output.delete();}
    }
    @Test public void rejectsWrongRangeAuthAndCorruptPackageAndDeletesPartial() throws Exception {
        for(int variant=0;variant<7;variant++){
            final int mode=variant;File output=File.createTempFile("phara-test-",".apk");
            assertThrows(Exception.class,()->ResumableDownload.copy(release(),output,offset->{
                if(mode==0)return response(206,Map.of("Content-Range","bytes 0-"+(DATA.length-1)+"/"+DATA.length),new ByteArrayInputStream(DATA));
                if(mode==1)return response(200,Map.of("Content-Length","0"),new ByteArrayInputStream(DATA));
                if(mode==2)return response(200,Map.of("Content-Encoding","gzip"),new ByteArrayInputStream(DATA));
                if(mode==3)return response(200,Map.of(),new ByteArrayInputStream(new byte[DATA.length]));
                if(offset==0)return response(200,Map.of(),failing(0,8));
                if(mode==4)return response(401,Map.of(),new ByteArrayInputStream(DATA));
                if(mode==5)return response(416,Map.of(),new ByteArrayInputStream(DATA));
                return response(206,Map.of("Content-Range","bytes 0-"+(DATA.length-1)+"/"+DATA.length),new ByteArrayInputStream(DATA));
            },()->{},v->{},v->{},()->{},4,10000,0));assertFalse(output.exists());
        }
        File output=File.createTempFile("phara-test-",".apk");int[] count={0};
        Exception exhausted=assertThrows(IOException.class,()->ResumableDownload.copy(release(),output,offset->{count[0]++;return response(503,Map.of(),new ByteArrayInputStream(DATA));},()->{},v->{},v->{},()->{},4,10000,0));assertEquals("download-retries-exhausted",exhausted.getMessage());assertEquals(4,count[0]);assertFalse(output.exists());
    }
    @Test public void interruptedOrExpiredSourceCannotResume() throws Exception {
        File output=File.createTempFile("phara-test-",".apk");boolean[] valid={true};int[] requests={0};
        Exception error=assertThrows(SecurityException.class,()->ResumableDownload.copy(release(),output,offset->{requests[0]++;return response(200,Map.of(),failing(0,8));},()->{if(!valid[0])throw new SecurityException("session-expired");},v->{},v->valid[0]=false,()->{},4,10000,0));assertEquals("session-expired",error.getMessage());assertEquals(1,requests[0]);assertFalse(output.exists());
    }
}