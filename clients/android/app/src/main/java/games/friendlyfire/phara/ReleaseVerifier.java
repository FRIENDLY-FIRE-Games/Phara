package games.friendlyfire.phara;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.security.KeyFactory;
import java.security.MessageDigest;
import java.security.Signature;
import java.security.spec.X509EncodedKeySpec;
import java.util.Base64;
import java.util.function.LongConsumer;

final class ReleaseVerifier {
    static final long MAX_SIZE = 512L * 1024 * 1024;
    final String platform, version, sha256, signature, downloadPath;
    final int build;
    final long size;

    ReleaseVerifier(String platform, String version, int build, long size, String sha256, String signature, String downloadPath) {
        this.platform = platform; this.version = version; this.build = build; this.size = size;
        this.sha256 = sha256; this.signature = signature; this.downloadPath = downloadPath;
    }
    String payload() {
        return "phara-release-v1\n" + platform + "\n" + version + "\n" + build + "\n" + size + "\n" + sha256 + "\n";
    }
    void validate(String expected, int current, String key) throws Exception {
        if (!"android".equals(platform) || build <= current || build > 2100000000 ||
                !version.equals("1.0." + build) || !version.equals(expected) || size < 1 || size > MAX_SIZE ||
                !sha256.matches("[a-f0-9]{64}") || !downloadPath.equals("/api/client-releases/android/" + version + "/download")) {
            throw new SecurityException("invalid release");
        }
        Signature verifier = Signature.getInstance("SHA256withRSA");
        verifier.initVerify(KeyFactory.getInstance("RSA").generatePublic(new X509EncodedKeySpec(Base64.getDecoder().decode(key))));
        verifier.update(payload().getBytes(StandardCharsets.UTF_8));
        if (!verifier.verify(Base64.getDecoder().decode(signature))) throw new SecurityException("invalid signature");
    }
    void copyVerified(InputStream from, OutputStream to) throws Exception {
        copyVerified(from,to,received -> {},() -> {});
    }
    void copyVerified(InputStream from, OutputStream to, LongConsumer progress, Runnable verifying) throws Exception {
        MessageDigest digest = MessageDigest.getInstance("SHA-256");
        byte[] buffer = new byte[64 * 1024];
        long read = 0;
        int n;
        while ((n = from.read(buffer)) != -1) {
            read += n;
            if (read > size) throw new SecurityException("oversized package");
            digest.update(buffer, 0, n);
            to.write(buffer, 0, n);
            progress.accept(read);
        }
        verifying.run();
        verifyDigest(read,digest.digest());
    }
    void verifyDigest(long read,byte[] digest) {
        if (read != size || !MessageDigest.isEqual(digest, parseHex(sha256))) throw new SecurityException("invalid-package");
    }
    private static byte[] parseHex(String hex) {
        byte[] bytes = new byte[hex.length()/2];
        for (int i=0;i<bytes.length;i++) bytes[i] = (byte)Integer.parseInt(hex.substring(i*2,i*2+2),16);
        return bytes;
    }
}
