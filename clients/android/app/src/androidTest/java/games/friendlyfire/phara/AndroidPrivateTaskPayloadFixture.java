package games.friendlyfire.phara;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.nio.file.attribute.BasicFileAttributes;
import java.security.KeyStore;
import java.security.MessageDigest;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import static java.nio.file.LinkOption.NOFOLLOW_LINKS;
import static java.nio.file.StandardOpenOption.*;
import static games.friendlyfire.phara.AndroidUIRestorationStore.*;

/** Test APK only. Fixed synthetic task proof, NOT a PG receipt or live host API. */
final class AndroidPrivateTaskPayloadFixture {
    static final String PURPOSE="private-snapshot-draft-v1", DIRECTORY="private-task-payload-fixture-v1", FILE="snapshot.bin";
    static final int SIZE=144, MAX_ENVELOPE=256;
    static final String VECTOR_SHA256="fbfcbcff0f8ad135feb28da47922c08585cec0909f08235b656b1861ea7c0e39";
    private static final byte[] MAGIC="PHARA-PRIVATE-TASK-1".getBytes(StandardCharsets.US_ASCII);
    static final long NOW=1800000000000L;
    static String fixtureId(int n){return String.format(java.util.Locale.ROOT,"00000000-0000-4000-8000-%012d",n);}
    // Exact Go TestPrivateTaskSnapshotCanonicalFixture and Node privateTaskVector.
    static byte[] vector(){return "{\"schema\":1,\"target\":{\"kind\":\"task\",\"spaceId\":11,\"taskId\":12,\"version\":4},\"title\":\"<Title & \uD83D\uDD12>\",\"text\":\"text \\\"quote\\\" \\\\ slash\\nnext\\tline\"}".getBytes(StandardCharsets.UTF_8);}
    static final class Target {
        final Scope scope; final String tab,kind,channel,message; final long space,task,version;
        Target(Scope scope,String tab,long space,long task,long version){this(scope,tab,"task",space,task,version);}
        Target(Scope scope,String tab,String kind,long space,long object,long version){this.scope=scope;this.tab=tab;this.kind=kind;this.space=space;this.task=object;this.version=version;this.channel=null;this.message=null;}
        Target(Scope scope,String tab,String channel,String message,long version){this.scope=scope;this.tab=tab;this.kind="message";this.channel=channel;this.message=message;this.version=version;this.space=0;this.task=0;}
        boolean valid(){return scope!=null&&scope.valid()&&id(tab)&&positive(version)&&("message".equals(kind)?id(channel)&&id(message):("task".equals(kind)||"document".equals(kind))&&positive(space)&&positive(task)&&channel==null&&message==null);}
        byte[] bytes()throws IOException{return encode(out->{out.writeUTF(PURPOSE);scope.write(out);out.writeUTF(tab);out.writeUTF(kind);if("message".equals(kind)){out.writeUTF(channel);out.writeUTF(message);}else{out.writeLong(space);out.writeLong(task);}out.writeLong(version);});}
        boolean same(Target t)throws IOException{return t!=null&&t.valid()&&Arrays.equals(bytes(),t.bytes());}
    }
    static Target target(){return new Target(new Scope("https://private-task-fixture.invalid:8443",fixtureId(1),fixtureId(2),7,3),fixtureId(3),11,12,4);}
    static final class Proof {
        final String purpose,status,session,lineage; final Target target; final long epoch,authorityEpoch,sessionExpiry,receiptExpiry; private final byte[] hash;
        Proof(String purpose,String status,Target target,String session,long epoch,String lineage,long authorityEpoch,long sessionExpiry,long receiptExpiry,byte[] hash){this.purpose=purpose;this.status=status;this.target=target;this.session=session;this.epoch=epoch;this.lineage=lineage;this.authorityEpoch=authorityEpoch;this.sessionExpiry=sessionExpiry;this.receiptExpiry=receiptExpiry;this.hash=hash==null?null:hash.clone();}
        boolean valid(Target expected,Clock now)throws IOException{return PURPOSE.equals(purpose)&&"authorized".equals(status)&&target!=null&&target.valid()&&target.same(expected)&&id(session)&&positive(epoch)&&epoch==target.scope.authGeneration&&id(lineage)&&positive(authorityEpoch)&&positive(sessionExpiry)&&positive(receiptExpiry)&&receiptExpiry<=sessionExpiry&&now!=null&&now.valid()&&receiptExpiry>now.wall&&receiptExpiry-now.wall<=MAX_AGE&&hash!=null&&hash.length==32;}
        boolean matchesDigest(byte[] raw)throws Exception{return raw!=null&&hash!=null&&MessageDigest.isEqual(hash,digest(raw));}
        byte[] aad()throws IOException{return encode(out->{out.writeUTF(PURPOSE);out.writeUTF(status);out.write(target.bytes());out.writeUTF(session);out.writeLong(epoch);out.writeUTF(lineage);out.writeLong(authorityEpoch);out.writeLong(sessionExpiry);out.writeLong(receiptExpiry);out.write(hash);});}
    }
    static Proof proof(Target t)throws Exception{require(t!=null&&"task".equals(t.kind));byte[] hash=digest(vector());StringBuilder hex=new StringBuilder();for(byte b:hash)hex.append(String.format(java.util.Locale.ROOT,"%02x",b&255));require(VECTOR_SHA256.contentEquals(hex));return new Proof(PURPOSE,"authorized",t,fixtureId(5),3,fixtureId(40),8,NOW+60000,NOW+30000,hash);}
    static Clock point(){return new Clock(fixtureId(99),NOW,1000);}
    static void require(boolean value)throws IOException{if(!value)throw new IOException();}
    // Never accepts a metadata receipt, missing/deleted authority, noncanonical
    // payload or digest supplied by a renderer. This verifies ONLY the exact fixed vector.
    static boolean exactVectorTarget(Target t){return t!=null&&t.valid()&&"task".equals(t.kind)&&t.space==11&&t.task==12&&t.version==4;}
    static byte[] seal(Protector p,Target t,Proof proof,Clock now,byte[] raw)throws Exception{
        require(exactVectorTarget(t)&&proof!=null&&proof.valid(t,now)&&raw!=null&&raw.length==SIZE&&Arrays.equals(raw,vector())&&MessageDigest.isEqual(digest(raw),proof.hash));
        return p.seal(proof.aad(),raw);
    }
    static byte[] open(Protector p,Target t,Proof proof,Clock now,byte[] encrypted)throws Exception{
        require(exactVectorTarget(t)&&proof!=null&&proof.valid(t,now)&&encrypted!=null&&encrypted.length<=MAX_ENVELOPE);
        byte[] raw=p.open(proof.aad(),encrypted);boolean success=false;try{require(raw!=null&&raw.length==SIZE&&Arrays.equals(raw,vector())&&MessageDigest.isEqual(digest(raw),proof.hash));success=true;return raw;}finally{if(!success&&raw!=null)Arrays.fill(raw,(byte)0);}
    }
    static void recheck(Proof first,Proof last,Target t,Clock before,Clock after)throws Exception{
        long age=Clock.elapsed(before,after);require(first!=null&&last!=null&&age>=0&&age<=10000&&last.valid(t,after)&&Math.max(after.wall,before.wall+age)<last.receiptExpiry&&MessageDigest.isEqual(first.aad(),last.aad()));
    }
    static final class NativeProtector implements Protector {
        private static final String PROVIDER="AndroidKeyStore";
        private final String alias;
        NativeProtector(Target t)throws Exception{require(t.valid()&&"task".equals(t.kind));StringBuilder hex=new StringBuilder();for(byte b:digest(t.bytes()))hex.append(String.format(java.util.Locale.ROOT,"%02x",b&255));alias="phara.private-task-payload-fixture-v1."+hex;}
        private KeyStore keys()throws Exception{KeyStore k=KeyStore.getInstance(PROVIDER);k.load(null);return k;}
        boolean exists()throws Exception{return keys().containsAlias(alias);}
        private SecretKey key(boolean create)throws Exception{KeyStore k=keys();if(!k.containsAlias(alias)){require(create);KeyGenerator g=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,PROVIDER);g.init(new KeyGenParameterSpec.Builder(alias,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setRandomizedEncryptionRequired(true).build());return g.generateKey();}java.security.Key key=k.getKey(alias,null);require(key instanceof SecretKey&&"AES".equalsIgnoreCase(key.getAlgorithm())&&key.getEncoded()==null);return (SecretKey)key;}
        public byte[] seal(byte[] aad,byte[] raw)throws Exception{require(raw.length==SIZE);Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.ENCRYPT_MODE,key(true));byte[] iv=c.getIV();require(iv!=null&&iv.length==12);c.updateAAD(aad);byte[] enc=c.doFinal(raw);return ByteBuffer.allocate(MAGIC.length+12+enc.length).put(MAGIC).put(iv).put(enc).array();}
        public byte[] open(byte[] aad,byte[] encrypted)throws Exception{require(encrypted.length==MAGIC.length+12+SIZE+16&&Arrays.equals(MAGIC,Arrays.copyOf(encrypted,MAGIC.length)));Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.DECRYPT_MODE,key(false),new GCMParameterSpec(128,Arrays.copyOfRange(encrypted,MAGIC.length,MAGIC.length+12)));c.updateAAD(aad);return c.doFinal(encrypted,MAGIC.length+12,SIZE+16);}
        public void destroy()throws Exception{KeyStore k=keys();if(k.containsAlias(alias))k.deleteEntry(alias);require(!keys().containsAlias(alias));}
    }
    private final Path directory,file;
    private final Object dirKey;
    private AndroidPrivateTaskPayloadFixture(Context context,boolean create)throws Exception{
        require("games.friendlyfire.phara.cachefixture".equals(context.getPackageName()));
        Path base=context.getNoBackupFilesDir().getCanonicalFile().toPath();require(base.isAbsolute()&&Files.isDirectory(base,NOFOLLOW_LINKS));
        directory=base.resolve(DIRECTORY);if(create)Files.createDirectory(directory);file=directory.resolve(FILE);
        dirKey=directoryIdentity();require(dirKey!=null);
    }
    private Object directoryIdentity()throws Exception{
        require(directory.toRealPath().equals(directory));for(Path p=directory;p!=null;p=p.getParent())require(Files.isDirectory(p,NOFOLLOW_LINKS)&&!Files.isSymbolicLink(p));
        return Files.readAttributes(directory,BasicFileAttributes.class,NOFOLLOW_LINKS).fileKey();
    }
    private void checkDirectory()throws Exception{require(dirKey.equals(directoryIdentity()));}
    private BasicFileAttributes info()throws Exception{checkDirectory();BasicFileAttributes a=Files.readAttributes(file,BasicFileAttributes.class,NOFOLLOW_LINKS);require(a.isRegularFile()&&!a.isSymbolicLink()&&a.fileKey()!=null&&a.size()>0&&a.size()<=MAX_ENVELOPE);return a;}
    private byte[] readOwned()throws Exception{BasicFileAttributes pre=info();byte[] raw=new byte[(int)pre.size()];try(FileChannel ch=FileChannel.open(file,READ,NOFOLLOW_LINKS)){ByteBuffer b=ByteBuffer.wrap(raw);while(b.hasRemaining())require(ch.read(b)>0);require(ch.read(ByteBuffer.allocate(1))==-1);}BasicFileAttributes post=info();require(pre.fileKey().equals(post.fileKey())&&pre.size()==post.size()&&pre.lastModifiedTime().equals(post.lastModifiedTime()));return raw;}
    private void empty()throws Exception{checkDirectory();try(DirectoryStream<Path> entries=Files.newDirectoryStream(directory)){require(!entries.iterator().hasNext());}}
    private void writeOwned(byte[] encrypted)throws Exception{require(encrypted.length>0&&encrypted.length<=MAX_ENVELOPE);empty();try(FileChannel ch=FileChannel.open(file,CREATE_NEW,WRITE,NOFOLLOW_LINKS)){ByteBuffer b=ByteBuffer.wrap(encrypted);while(b.hasRemaining())require(ch.write(b)>0);ch.force(true);}require(Arrays.equals(encrypted,readOwned()));}
    private void tamperOwned(Object owner,byte[] bytes)throws Exception{BasicFileAttributes before=info();require(owner.equals(before.fileKey())&&before.size()==bytes.length);try(FileChannel ch=FileChannel.open(file,WRITE,NOFOLLOW_LINKS)){ByteBuffer b=ByteBuffer.wrap(bytes);while(b.hasRemaining())require(ch.write(b)>0);ch.force(true);}require(owner.equals(info().fileKey())&&Arrays.equals(bytes,readOwned()));}
    private void purgeOwned(Object owner)throws Exception{require(owner.equals(info().fileKey()));Files.delete(file);empty();}
    private static boolean contains(byte[] raw,byte[] needle){outer:for(int i=0;i<=raw.length-needle.length;i++){for(int j=0;j<needle.length;j++)if(raw[i+j]!=needle[j])continue outer;return true;}return false;}
    private static void deny(Protector p,Target t,Proof proof,Clock now,byte[] encrypted)throws Exception{byte[] opened=null;boolean rejected=false;try{opened=open(p,t,proof,now,encrypted);}catch(Exception expected){rejected=true;}finally{if(opened!=null)Arrays.fill(opened,(byte)0);}require(rejected);}
    static void run(Context context,String phase)throws Exception{
        require("write".equals(phase)||"read".equals(phase));Target t=target();NativeProtector p=new NativeProtector(t);Clock before=point();Proof first=proof(t);byte[] raw=vector();require(raw.length==SIZE);
        AndroidPrivateTaskPayloadFixture disk=new AndroidPrivateTaskPayloadFixture(context,"write".equals(phase));
        try{
            if("write".equals(phase)){require(!p.exists());byte[] encrypted=seal(p,t,first,before,raw);require(!Arrays.equals(raw,encrypted));disk.writeOwned(encrypted);recheck(first,proof(t),t,before,point());require(!contains(encrypted,raw)&&!contains(encrypted,"<Title & \uD83D\uDD12>".getBytes(StandardCharsets.UTF_8))&&!contains(encrypted,"text \"quote\" \\ slash\nnext\tline".getBytes(StandardCharsets.UTF_8))&&!contains(encrypted,t.scope.origin.getBytes(StandardCharsets.UTF_8))&&!contains(encrypted,first.hash)&&!contains(encrypted,VECTOR_SHA256.getBytes(StandardCharsets.US_ASCII)));}
            else{
                Object owner=disk.info().fileKey();byte[] encrypted=disk.readOwned();byte[] restored=open(p,t,first,before,encrypted);try{require(Arrays.equals(restored,raw));recheck(first,proof(t),t,before,point());}finally{Arrays.fill(restored,(byte)0);}
                Target wrongActor=new Target(new Scope(t.scope.origin,t.scope.server,t.scope.profile,8,3),t.tab,t.space,t.task,t.version);
                Target wrongOrigin=new Target(new Scope("https://private-task-fixture.invalid:8444",t.scope.server,t.scope.profile,7,3),t.tab,t.space,t.task,t.version);
                Target wrongVersion=new Target(t.scope,t.tab,t.space,t.task,5);
                Target wrongProfile=new Target(new Scope(t.scope.origin,t.scope.server,fixtureId(23),7,3),t.tab,t.space,t.task,t.version);
                Target wrongTab=new Target(t.scope,fixtureId(24),t.space,t.task,t.version);
                deny(p,t,null,before,encrypted); // absent/deleted live receipt
                deny(p,t,proof(wrongActor),before,encrypted);
                deny(p,wrongActor,proof(wrongActor),before,encrypted);deny(p,t,proof(wrongOrigin),before,encrypted);deny(p,t,proof(wrongVersion),before,encrypted);
                deny(p,wrongOrigin,proof(wrongOrigin),before,encrypted);deny(p,wrongVersion,proof(wrongVersion),before,encrypted);
                deny(p,t,proof(wrongProfile),before,encrypted);deny(p,wrongProfile,proof(wrongProfile),before,encrypted);
                deny(p,t,proof(wrongTab),before,encrypted);deny(p,wrongTab,proof(wrongTab),before,encrypted);
                deny(p,t,new Proof(PURPOSE,"authorized",t,first.session,4,first.lineage,8,first.sessionExpiry,first.receiptExpiry,first.hash),before,encrypted);
                deny(p,t,new Proof(PURPOSE,"authorized",t,fixtureId(25),3,first.lineage,8,first.sessionExpiry,first.receiptExpiry,first.hash),before,encrypted);
                deny(p,t,new Proof("metadata","authorized",t,first.session,3,first.lineage,8,first.sessionExpiry,first.receiptExpiry,first.hash),before,encrypted);
                deny(p,t,new Proof(PURPOSE,"deleted",t,first.session,3,first.lineage,8,first.sessionExpiry,first.receiptExpiry,first.hash),before,encrypted);
                deny(p,t,new Proof(PURPOSE,"authorized",t,first.session,3,fixtureId(41),8,first.sessionExpiry,first.receiptExpiry,first.hash),before,encrypted);
                deny(p,t,new Proof(PURPOSE,"authorized",t,first.session,3,first.lineage,9,first.sessionExpiry,first.receiptExpiry,first.hash),before,encrypted);
                deny(p,t,new Proof(PURPOSE,"authorized",t,first.session,3,first.lineage,8,first.sessionExpiry,first.receiptExpiry,new byte[32]),before,encrypted);
                deny(p,t,first,new Clock(before.boot,first.receiptExpiry,before.mono+30000),encrypted);
                byte[] legacy=encrypted.clone();legacy[0]=1;deny(p,t,first,before,legacy); // metadata v1 marker is not a private envelope
                byte[] bad=encrypted.clone();bad[bad.length-1]^=1;disk.tamperOwned(owner,bad);deny(p,t,first,before,disk.readOwned());
                disk.purgeOwned(owner);p.destroy();require(!p.exists());deny(p,t,first,before,encrypted);require(!Files.exists(disk.file,NOFOLLOW_LINKS));disk.empty();Files.delete(disk.directory);
            }
        }finally{Arrays.fill(raw,(byte)0);}
    }
}
