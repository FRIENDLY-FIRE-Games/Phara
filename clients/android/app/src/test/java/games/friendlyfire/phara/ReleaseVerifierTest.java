package games.friendlyfire.phara;
import org.junit.Test;
import static org.junit.Assert.*;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.security.*;
import java.util.Base64;
import java.util.HexFormat;
import java.util.ArrayList;
import java.util.List;

public class ReleaseVerifierTest {
    @Test public void signedManifestAndExactPackage() throws Exception {
        KeyPairGenerator generator=KeyPairGenerator.getInstance("RSA"); generator.initialize(2048);
        KeyPair key=generator.generateKeyPair();
        byte[] data="synthetic APK".getBytes(StandardCharsets.UTF_8);
        String hash=HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(data));
        String path="/api/client-releases/android/1.0.7/download";
        ReleaseVerifier unsigned=new ReleaseVerifier("android","1.0.7",7,data.length,hash,"",path);
        Signature signer=Signature.getInstance("SHA256withRSA"); signer.initSign(key.getPrivate());
        signer.update(unsigned.payload().getBytes(StandardCharsets.UTF_8));
        String sig=Base64.getEncoder().encodeToString(signer.sign()), pub=Base64.getEncoder().encodeToString(key.getPublic().getEncoded());
        ReleaseVerifier valid=new ReleaseVerifier("android","1.0.7",7,data.length,hash,sig,path);
        valid.validate("1.0.7",6,pub);
        ByteArrayOutputStream out=new ByteArrayOutputStream();
        List<String> stages=new ArrayList<>();
        // Force irregular short reads to represent bytes actually downloaded.
        InputStream chunked=new ByteArrayInputStream(data) {
            @Override public synchronized int read(byte[] b,int off,int len) {
                return super.read(b,off,Math.min(4,len));
            }
        };
        valid.copyVerified(chunked,out,read -> stages.add("bytes:"+read),() -> stages.add("verifying"));
        assertEquals(List.of("bytes:4","bytes:8","bytes:12","bytes:13","verifying"),stages);
        assertArrayEquals(data,out.toByteArray());
        assertThrows(SecurityException.class, () -> valid.validate("1.0.7",7,pub));
        assertThrows(SecurityException.class, () -> valid.validate("1.0.8",6,pub));
        assertThrows(SecurityException.class, () -> new ReleaseVerifier("android","1.0.7",7,data.length+1,hash,sig,path).validate("1.0.7",6,pub));
        assertThrows(SecurityException.class, () -> new ReleaseVerifier("android","1.0.7",7,data.length,hash,sig,"https://other.invalid/app.apk").validate("1.0.7",6,pub));
        assertThrows(SecurityException.class, () -> valid.copyVerified(new ByteArrayInputStream(new byte[data.length]),new ByteArrayOutputStream()));
        assertThrows(SecurityException.class, () -> valid.copyVerified(new ByteArrayInputStream(new byte[data.length+1]),new ByteArrayOutputStream()));
    }
}
