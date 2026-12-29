package games.friendlyfire.phara;

import org.junit.*;
import java.nio.file.*;
import java.security.SecureRandom;
import java.util.Arrays;
import java.util.concurrent.atomic.AtomicReference;
import javax.crypto.Cipher;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;
import static org.junit.Assert.*;
import static games.friendlyfire.phara.AndroidUIRestorationStore.*;

public class AndroidUIRestorationStoreTest {
    private static String uuid(int n){return String.format("00000000-0000-0000-0000-%012d",n);}
    private static final long NOW=1700000000000L;
    private Path root,dir; private Fake protector; private AtomicReference<Authority> auth; private Key key; private Metadata view;
    private static final class Fake implements Protector {
        final byte[] key=new byte[32]; boolean destroyed,unavailable; Runnable afterSeal=()->{};
        Fake(){new SecureRandom().nextBytes(key);}
        public byte[] seal(byte[] aad,byte[] plain)throws Exception{if(destroyed||unavailable)throw new Exception();byte[] nonce=new byte[12];new SecureRandom().nextBytes(nonce);Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.ENCRYPT_MODE,new SecretKeySpec(key,"AES"),new GCMParameterSpec(128,nonce));c.updateAAD(aad);byte[] enc=c.doFinal(plain),out=Arrays.copyOf(nonce,nonce.length+enc.length);System.arraycopy(enc,0,out,12,enc.length);afterSeal.run();return out;}
        public byte[] open(byte[] aad,byte[] encrypted)throws Exception{if(destroyed||unavailable)throw new Exception();Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.DECRYPT_MODE,new SecretKeySpec(key,"AES"),new GCMParameterSpec(128,Arrays.copyOf(encrypted,12)));c.updateAAD(aad);return c.doFinal(encrypted,12,encrypted.length-12);}
        public void destroy(){destroyed=true;Arrays.fill(key,(byte)0);}
    }
    @Before public void setup()throws Exception {root=Files.createTempDirectory("phara-android-vault-test-").toRealPath();protector=new Fake();auth=new AtomicReference<>();key=key("https://example.test:8443",1,2,3,4);dir=Files.createDirectory(Files.createDirectory(root.resolve(DIRECTORY)).resolve(key.ownerId()));view=new Metadata(View.MESSENGER,0,0,0,uuid(9),"",240,360,false);auth.set(authority(key,1,1,1,NOW+2*MAX_AGE,NOW,NOW,view));}
    @After public void cleanup()throws Exception{if(root!=null){assertTrue(root.getFileName().toString().startsWith("phara-android-vault-test-"));try(java.util.stream.Stream<Path> paths=Files.walk(root)){for(Path p:paths.sorted(java.util.Comparator.reverseOrder()).toArray(Path[]::new))Files.deleteIfExists(p);}}}
    private Key key(String origin,int account,int server,int profile,int epoch){return new Key(new Scope(origin,uuid(server),uuid(profile),account,epoch),uuid(5),true,0,uuid(6));}
    private Authority authority(Key k,long session,long rev,long permission,long expiry,long checked,long now,Metadata m)throws Exception{return new Authority(k,uuid(7),uuid((int)session+20),k.scope.authGeneration,uuid((int)rev+30),permission,expiry,expiry,true,digest(m.bytes()),new Clock(uuid(8),checked,checked-NOW+100000),new Clock(uuid(8),now,now-NOW+100000));}
    private AndroidUIRestorationStore store()throws Exception{return new AndroidUIRestorationStore(dir,key,protector,auth::get);}
    @Test public void actualSyntheticEncryptionRestartAndPurge()throws Exception{AndroidUIRestorationStore a=store();assertTrue(a.write(key,view));byte[] first=Files.readAllBytes(dir.resolve(FILE));assertFalse(new String(first,java.nio.charset.StandardCharsets.ISO_8859_1).contains(uuid(9)));assertArrayEquals(view.bytes(),store().read(key).bytes());assertTrue(a.write(key,view));assertFalse(Arrays.equals(first,Files.readAllBytes(dir.resolve(FILE))));Path unknown=Files.write(dir.resolve("unrelated"),new byte[]{7});assertTrue(a.purge());assertTrue(protector.destroyed);assertFalse(Files.exists(dir.resolve(FILE)));assertTrue(Files.exists(unknown));assertNull(a.read(key));assertFalse(a.write(key,view));}
    @Test public void exactScopeAndAuthority()throws Exception{AndroidUIRestorationStore a=store();assertTrue(a.write(key,view));Authority original=auth.get();for(Key wrong:new Key[]{key("https://example.test:8444",1,2,3,4),key("https://example.test:8443",2,2,3,4),key("https://example.test:8443",1,3,3,4),key("https://example.test:8443",1,2,4,4),key("https://example.test:8443",1,2,3,5)}){auth.set(authority(wrong,1,1,1,original.sessionExpiry,NOW,NOW,view));assertNull(a.read(wrong));assertFalse(a.write(wrong,view));}for(long[] changed:new long[][]{{2,1,1},{1,2,1},{1,1,2}}){auth.set(authority(key,changed[0],changed[1],changed[2],original.sessionExpiry,NOW,NOW,view));assertNull(a.read(key));}auth.set(original);assertNotNull(a.read(key));}
    @Test public void digestExpiryRollbackAndNoLiveAuthorization()throws Exception{AndroidUIRestorationStore a=store();assertTrue(a.write(key,view));Authority original=auth.get();Metadata changed=new Metadata(View.MESSENGER,0,0,0,uuid(10),"",240,360,false);auth.set(authority(key,1,1,1,original.sessionExpiry,NOW,NOW,changed));assertNull(a.read(key));assertFalse(a.write(key,view));auth.set(authority(key,1,1,1,original.sessionExpiry,NOW,NOW+MAX_LIVE_AGE+1,view));assertNull(a.read(key));auth.set(authority(key,1,1,1,original.sessionExpiry,NOW,NOW-1,view));assertNull(a.read(key));auth.set(authority(key,1,1,1,original.sessionExpiry,NOW+MAX_AGE,NOW+MAX_AGE,view));assertNull(a.read(key));auth.set(null);assertNull(a.read(key));assertFalse(a.write(key,view));auth.set(original);protector.unavailable=true;assertNull(a.read(key));assertFalse(a.write(key,view));}
    @Test public void tamperBoundAndCurrentGeneration()throws Exception{AndroidUIRestorationStore a=store();assertTrue(a.write(key,view));Path file=dir.resolve(FILE);byte[] enc=Files.readAllBytes(file);enc[enc.length-1]^=1;Files.write(file,enc);assertNull(a.read(key));assertFalse(a.write(key,view));Files.write(file,new byte[MAX_ENVELOPE+1]);assertNull(a.read(key));assertFalse(a.write(key,view));Files.delete(file);protector.afterSeal=()->auth.set(null);assertFalse(a.write(key,view));assertFalse(Files.exists(file));try(DirectoryStream<Path> entries=Files.newDirectoryStream(dir)){assertFalse(entries.iterator().hasNext());}}
    @Test public void strictMetadataAndKey()throws Exception{AndroidUIRestorationStore a=store();assertFalse(a.write(key,new Metadata(View.DOCUMENTS,1,0,0,"","",240,360,false)));assertFalse(a.write(key,new Metadata(View.MESSENGER,0,0,0,"<img>","",240,360,false)));assertFalse(a.write(key,new Metadata(View.MESSENGER,0,0,0,uuid(9),"",641,360,false)));assertFalse(key("https://example.test/",1,2,3,4).valid());assertFalse(key("https://example.test:443",1,2,3,4).valid());assertFalse(key("https://someone@example.test",1,2,3,4).valid());assertFalse(key("https://example.test",1,0,3,4).valid());assertFalse(new Key(key.scope,uuid(5),false,0,uuid(6)).valid());}
    private Authority proof(Key k,long epoch,String lineage,long permission,long receipt,long now)throws Exception {return new Authority(k,uuid(7),uuid(21),epoch,lineage,permission,NOW+MAX_AGE,receipt,true,digest(view.bytes()),new Clock(uuid(8),now,now-NOW+100000),new Clock(uuid(8),now,now-NOW+100000));}
    @Test public void schema2ProofLineageEpochReceiptAndExpiry()throws Exception{
        AndroidUIRestorationStore a=store();Authority trusted=proof(key,4,uuid(31),1,NOW+2000,NOW);auth.set(trusted);assertTrue(a.write(key,view));
        for(Authority wrong:new Authority[]{proof(key,3,uuid(31),1,NOW+2000,NOW),proof(key,4,uuid(32),1,NOW+2000,NOW),proof(key,4,uuid(31),2,NOW+2000,NOW),proof(key,4,uuid(31),1,NOW+3000,NOW),proof(key,4,uuid(31),1,NOW+2000,NOW+2000),proof(key,4,uuid(31),1,NOW+MAX_AGE+1,NOW),proof(key,4,"",1,NOW+2000,NOW)}){auth.set(wrong);assertNull(a.read(key));}
        auth.set(trusted);assertNotNull(a.read(key));protector.afterSeal=()->{try{auth.set(proof(key,4,uuid(32),1,NOW+2000,NOW));}catch(Exception e){throw new AssertionError(e);}};assertFalse(a.write(key,view));assertNull(a.read(key));
    }
    @Test public void oldSchemaAndExactOwnerPurge()throws Exception{
        AndroidUIRestorationStore a=store();assertTrue(a.write(key,view));Path file=dir.resolve(FILE);byte[] plain=protector.open(key.aad(),Files.readAllBytes(file));plain[3]=1;byte[] legacy=protector.seal(key.aad(),plain);Arrays.fill(plain,(byte)0);Files.write(file,legacy);assertNull(a.read(key));assertFalse(a.write(key,view));assertArrayEquals(legacy,Files.readAllBytes(file));
        Path old=Files.createDirectory(root.resolve("private-ui-restoration-v1"));Path oldFile=Files.write(old.resolve("vault-v1.bin"),new byte[]{1,2,3});
        Key other=new Key(key.scope,uuid(55),true,0,key.channel);assertNotEquals(key.ownerId(),other.ownerId());Path otherDir=Files.createDirectory(dir.getParent().resolve(other.ownerId()));Path otherFile=Files.write(otherDir.resolve(FILE),new byte[]{4,5,6});
        try{new AndroidUIRestorationStore(otherDir,key,protector,auth::get);fail("foreign owner accepted");}catch(IllegalArgumentException expected){}
        auth.set(authority(other,1,1,1,NOW+MAX_AGE,NOW,NOW,view));assertNull(a.read(other));assertFalse(a.write(other,view));assertTrue(a.purge());assertArrayEquals(new byte[]{1,2,3},Files.readAllBytes(oldFile));assertArrayEquals(new byte[]{4,5,6},Files.readAllBytes(otherFile));
    }
}