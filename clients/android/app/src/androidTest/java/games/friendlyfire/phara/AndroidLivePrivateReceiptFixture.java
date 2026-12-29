package games.friendlyfire.phara;

import android.content.Context;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructStat;
import java.io.*;
import java.net.Proxy;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.nio.charset.CodingErrorAction;
import java.security.KeyStore;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.nio.file.*;
import java.nio.file.attribute.BasicFileAttributes;
import static java.nio.file.LinkOption.NOFOLLOW_LINKS;
import static java.nio.file.StandardOpenOption.*;
import java.security.MessageDigest;
import java.security.cert.CertificateFactory;
import java.security.cert.X509Certificate;
import java.util.*;
import javax.net.ssl.*;
import org.json.JSONObject;
import static games.friendlyfire.phara.AndroidUIRestorationStore.*;
import static games.friendlyfire.phara.AndroidPrivateTaskPayloadFixture.*;

/** Test APK only. Exact Go live fixture wire and one-shot private FIFO input. */
final class AndroidLivePrivateReceiptFixture {
    static final int MAX_INPUT=16*1024,MAX_RESPONSE=144*1024,MAX_PLAIN_LIVE=96*1024;
    static final String PATH="/fixture/private-task-snapshot-proof-v1",DOCUMENT_PATH="/fixture/private-document-snapshot-proof-v1",MESSAGE_PATH="/fixture/private-message-snapshot-proof-v1",PACKAGE="games.friendlyfire.phara.cachefixture";
    static final String[] CONFIG={"origin","ca","cookie","serverScope","accountId","profileId","tabId","spaceId","taskId","version"};
    static final String[] RECEIPT={"nonce","purpose","origin","serverScope","profileId","tabId","accountId","spaceId","taskId","version","sessionBinding","sessionEpoch","authorityLineage","authorityEpoch","sessionExpiresAt","receiptExpiresAt","payloadDigest"};
    static String[] fields(String[] taskKeys,String kind){requireKind(kind);if("task".equals(kind))return taskKeys;String[] keys=taskKeys.clone();for(int i=0;i<keys.length;i++){if("taskId".equals(keys[i]))keys[i]="message".equals(kind)?"messageId":"documentId";else if("spaceId".equals(keys[i])&&"message".equals(kind))keys[i]="channelId";}return keys;}
    static void requireKind(String kind){if(!"task".equals(kind)&&!"document".equals(kind)&&!"message".equals(kind))throw new IllegalArgumentException();}
    static boolean fifoName(String s){return s!=null&&s.matches("private-live-[0-9a-f]{32}\\.fifo");}
    static boolean origin(String s){return s!=null&&s.matches("https://127\\.0\\.0\\.1:[1-9][0-9]{3,4}")&&canonicalOrigin(s);}
    static boolean exact(JSONObject o,String[] keys,boolean payload){Set<String> observed=new HashSet<>();Iterator<String> it=o.keys();while(it.hasNext())observed.add(it.next());Set<String> expected=new HashSet<>(Arrays.asList(keys));if(payload)expected.add("payload");return observed.equals(expected);}
    static long number(JSONObject j,String key)throws Exception{Object value=j.get(key);require(value instanceof Integer||value instanceof Long);long n=((Number)value).longValue();require(positive(n));return n;}
    static String utf8(byte[] raw)throws Exception{return StandardCharsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(raw)).toString();}
    static String string(JSONObject j,String key)throws Exception{Object v=j.get(key);require(v instanceof String);return (String)v;}
    static byte[] readBounded(InputStream input,int max)throws Exception{byte[] temp=new byte[4096];ByteArrayOutputStream out=new ByteArrayOutputStream();try{for(int n;(n=input.read(temp))!=-1;){require(n>0&&out.size()+n<=max);out.write(temp,0,n);}return out.toByteArray();}finally{Arrays.fill(temp,(byte)0);}}
    private static boolean fifo(StructStat s,int uid){return OsConstants.S_ISFIFO(s.st_mode)&&s.st_uid==uid&&(s.st_mode&0777)==0600&&s.st_nlink==1;}
    // O_NONBLOCK prevents waiting forever for a missing writer; exact inode and
    // private app UID/mode checked before bytes, unlink on first positive read.
    static byte[] readConfig(Context ctx,String name)throws Exception{
        require(PACKAGE.equals(ctx.getPackageName())&&fifoName(name));File base=ctx.getNoBackupFilesDir().getCanonicalFile(),file=new File(base,name);require(base.isDirectory()&&file.getParentFile().equals(base));String path=file.getAbsolutePath();int uid=android.os.Process.myUid();FileDescriptor fd=null;StructStat owned=null;boolean unlinked=false;byte[] raw=new byte[MAX_INPUT];int count=0;
        try{Os.mkfifo(path,0600);owned=Os.lstat(path);require(fifo(owned,uid));fd=Os.open(path,OsConstants.O_RDONLY|OsConstants.O_NONBLOCK|OsConstants.O_NOFOLLOW,0);StructStat opened=Os.fstat(fd);require(fifo(opened,uid)&&opened.st_dev==owned.st_dev&&opened.st_ino==owned.st_ino);long deadline=SystemClock.elapsedRealtime()+10000;
            while(SystemClock.elapsedRealtime()<deadline){int n;try{n=Os.read(fd,raw,count,raw.length-count);}catch(ErrnoException e){if(e.errno!=OsConstants.EAGAIN)throw e;Thread.sleep(10);continue;}if(n>0){if(!unlinked){StructStat live=Os.lstat(path);require(fifo(live,uid)&&live.st_dev==owned.st_dev&&live.st_ino==owned.st_ino);Files.delete(file.toPath());unlinked=true;}count+=n;require(count<MAX_INPUT);continue;}if(count>0)return Arrays.copyOf(raw,count);Thread.sleep(10);}
            throw new IOException();
        }finally{Arrays.fill(raw,(byte)0);try{if(fd!=null)Os.close(fd);}finally{if(owned!=null&&!unlinked){try{StructStat live=Os.lstat(path);if(fifo(live,uid)&&live.st_dev==owned.st_dev&&live.st_ino==owned.st_ino)Files.delete(file.toPath());}catch(ErrnoException ignored){}}}}
    }
    static final class Config {
        final String origin,cookie,server,profile,tab,kind,idKey,path,channel,message;final long account,space,task,version;final SSLSocketFactory tls;
        Config(byte[] raw,String expectedKind)throws Exception{
            requireKind(expectedKind);kind=expectedKind;idKey="message".equals(kind)?"messageId":"document".equals(kind)?"documentId":"taskId";path="message".equals(kind)?MESSAGE_PATH:"document".equals(kind)?DOCUMENT_PATH:PATH;
            require(raw!=null&&raw.length>0&&raw.length<MAX_INPUT);JSONObject o=new JSONObject(utf8(raw));require(exact(o,fields(CONFIG,kind),false));origin=string(o,"origin");cookie=string(o,"cookie");server=string(o,"serverScope");profile=string(o,"profileId");tab=string(o,"tabId");account=number(o,"accountId");if("message".equals(kind)){channel=string(o,"channelId");message=string(o,idKey);require(id(channel)&&id(message));space=0;task=0;}else{channel=null;message=null;space=number(o,"spaceId");task=number(o,idKey);}version=number(o,"version");String pem=string(o,"ca");require(origin(origin)&&cookie.matches("[A-Za-z0-9_-]{43}")&&id(server)&&id(profile)&&id(tab)&&("message".equals(kind)||account==4)&&pem.length()<=8192&&pem.matches("(?s)^-----BEGIN CERTIFICATE-----\\r?\\n.+\\r?\\n-----END CERTIFICATE-----\\r?\\n?$")&&pem.indexOf("-----BEGIN CERTIFICATE-----",1)<0);
            X509Certificate cert=(X509Certificate)CertificateFactory.getInstance("X.509").generateCertificate(new ByteArrayInputStream(pem.getBytes(StandardCharsets.US_ASCII)));cert.checkValidity();byte[] exactCert=cert.getEncoded();KeyStore store=KeyStore.getInstance(KeyStore.getDefaultType());store.load(null);store.setCertificateEntry("fixture",cert);TrustManagerFactory tmf=TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());tmf.init(store);TrustManager[] managers=tmf.getTrustManagers();require(managers.length==1&&managers[0] instanceof X509TrustManager);X509TrustManager delegate=(X509TrustManager)managers[0];X509TrustManager pinned=new X509TrustManager(){public X509Certificate[] getAcceptedIssuers(){return delegate.getAcceptedIssuers();}public void checkClientTrusted(X509Certificate[] chain,String type)throws java.security.cert.CertificateException{throw new java.security.cert.CertificateException();}public void checkServerTrusted(X509Certificate[] chain,String type)throws java.security.cert.CertificateException{delegate.checkServerTrusted(chain,type);if(chain==null||chain.length!=1||!MessageDigest.isEqual(exactCert,chain[0].getEncoded()))throw new java.security.cert.CertificateException();}};SSLContext context=SSLContext.getInstance("TLS");context.init(null,new TrustManager[]{pinned},null);tls=context.getSocketFactory();
        }
        Target target(long epoch){Scope scope=new Scope(origin,server,profile,account,epoch);return "message".equals(kind)?new Target(scope,tab,channel,message,version):new Target(scope,tab,kind,space,task,version);}
    }
    static final class Receipt {final Proof proof;final byte[] raw;Receipt(Proof proof,byte[] raw){this.proof=proof;this.raw=raw;}}
    static Receipt verify(Config c,String operation,Clock now)throws Exception{
        require("enroll".equals(operation)||"inspect".equals(operation));String nonce=UUID.randomUUID().toString();JSONObject req=new JSONObject();req.put("nonce",nonce);req.put("operation",operation);req.put("profileId",c.profile);req.put("tabId",c.tab);if("message".equals(c.kind)){req.put("channelId",c.channel);req.put(c.idKey,c.message);}else{req.put("spaceId",c.space);req.put(c.idKey,c.task);}req.put("version",c.version);byte[] body=req.toString().getBytes(StandardCharsets.UTF_8);
        HttpsURLConnection conn=(HttpsURLConnection)new URL(c.origin+c.path).openConnection(Proxy.NO_PROXY);try{conn.setSSLSocketFactory(c.tls);conn.setInstanceFollowRedirects(false);conn.setConnectTimeout(5000);conn.setReadTimeout(5000);conn.setUseCaches(false);conn.setRequestMethod("POST");conn.setDoOutput(true);conn.setFixedLengthStreamingMode(body.length);conn.setRequestProperty("Origin",c.origin);conn.setRequestProperty("X-Phara-Account",Long.toString(c.account));conn.setRequestProperty("Cookie","__Host-phara_session="+c.cookie);conn.setRequestProperty("Content-Type","application/json");conn.setRequestProperty("Accept-Encoding","identity");try(OutputStream out=conn.getOutputStream()){out.write(body);}int code=conn.getResponseCode();require("no-store".equals(conn.getHeaderField("Cache-Control")));if(code==403){InputStream err=conn.getErrorStream();if(err!=null)try(InputStream in=err){require(in.read()==-1);}return null;}require(code==200&&"application/json".equals(conn.getContentType()));byte[] response;try(InputStream in=conn.getInputStream()){response=readBounded(in,MAX_RESPONSE);}try{return parse(c,nonce,operation,response,now);}finally{Arrays.fill(response,(byte)0);}}finally{Arrays.fill(body,(byte)0);conn.disconnect();}
    }
    static Receipt parse(Config c,String nonce,String operation,byte[] response,Clock now)throws Exception{
        JSONObject j=new JSONObject(utf8(response));boolean enroll="enroll".equals(operation);require(exact(j,fields(RECEIPT,c.kind),enroll)&&nonce.equals(string(j,"nonce"))&&PURPOSE.equals(string(j,"purpose"))&&c.origin.equals(string(j,"origin"))&&c.server.equals(string(j,"serverScope"))&&c.profile.equals(string(j,"profileId"))&&c.tab.equals(string(j,"tabId"))&&c.account==number(j,"accountId")&&("message".equals(c.kind)?c.channel.equals(string(j,"channelId"))&&c.message.equals(string(j,c.idKey)):c.space==number(j,"spaceId")&&c.task==number(j,c.idKey))&&c.version==number(j,"version"));long epoch=number(j,"sessionEpoch");Target t=c.target(epoch);String hex=string(j,"payloadDigest");require(hex.matches("[0-9a-f]{64}"));byte[] hash=new byte[32];for(int i=0;i<32;i++)hash[i]=(byte)Integer.parseInt(hex.substring(i*2,i*2+2),16);Proof proof=new Proof(PURPOSE,"authorized",t,string(j,"sessionBinding"),epoch,string(j,"authorityLineage"),number(j,"authorityEpoch"),number(j,"sessionExpiresAt"),number(j,"receiptExpiresAt"),hash);require(proof.valid(t,now));if(!enroll)return new Receipt(proof,null);String encoded=string(j,"payload");require(encoded.length()<=4*((MAX_PLAIN_LIVE+2)/3));byte[] raw=java.util.Base64.getDecoder().decode(encoded);boolean success=false;try{require(raw.length>0&&raw.length<=MAX_PLAIN_LIVE&&java.util.Base64.getEncoder().encodeToString(raw).equals(encoded)&&MessageDigest.isEqual(hash,digest(raw))&&canonicalFixturePayload(c,raw));success=true;return new Receipt(proof,raw);}finally{if(!success)Arrays.fill(raw,(byte)0);}
    }
    // Exact known synthetic task vector from Go fixture; never general content
    // parsing, no caller title/digest, no arbitrary Markdown/rendering.
    static boolean canonicalFixturePayload(Config c,byte[] raw){return "message".equals(c.kind)?canonicalMessagePayload(c.channel,c.message,c.version,raw):"document".equals(c.kind)?canonicalDocumentPayload(c.space,c.task,c.version,raw):canonicalFixturePayload(c.space,c.task,c.version,raw);}
    static boolean canonicalFixturePayload(long space,long task,long version,byte[] raw){if(!positive(space)||!positive(task)||!positive(version))return false;String expected="{\"schema\":1,\"target\":{\"kind\":\"task\",\"spaceId\":"+space+",\"taskId\":"+task+",\"version\":"+version+"},\"title\":\"<Fixture & Task \uD83D\uDD12>\",\"text\":\"Plain fixture description \\\"exact\\\"\\nsecond\\tline\"}";return Arrays.equals(raw,expected.getBytes(StandardCharsets.UTF_8));}
    static boolean canonicalDocumentPayload(long space,long document,long version,byte[] raw){if(!positive(space)||!positive(document)||!positive(version))return false;String expected="{\"schema\":1,\"target\":{\"kind\":\"document\",\"spaceId\":"+space+",\"documentId\":"+document+",\"version\":"+version+"},\"title\":\"<Published fixture \uD83D\uDD12>\",\"text\":\"First \\\"plain\\\"\\n\\n\\n\\nLast \uD83D\uDD12\"}";return Arrays.equals(raw,expected.getBytes(StandardCharsets.UTF_8));}
    static boolean canonicalMessagePayload(String channel,String message,long version,byte[] raw){if(!id(channel)||!id(message)||!positive(version))return false;String expected="{\"schema\":1,\"target\":{\"kind\":\"message\",\"channelId\":\""+channel+"\",\"messageId\":\""+message+"\",\"version\":"+version+"},\"messageSeq\":1,\"text\":\"<Plain fixture \uD83D\uDD12>\"}";return Arrays.equals(raw,expected.getBytes(StandardCharsets.UTF_8));}
    static final String DIRECTORY_MESSAGE_LIVE="private-message-live-fixture-v1";
    static final byte[] MAGIC_MESSAGE_LIVE="PHARA-MESSAGE-LIVE-1".getBytes(StandardCharsets.US_ASCII);
    static final String DIRECTORY_DOCUMENT_LIVE="private-document-live-fixture-v1";
    static final byte[] MAGIC_DOCUMENT_LIVE="PHARA-PUBLISHED-DOC-LIVE-1".getBytes(StandardCharsets.US_ASCII);
    static final String DIRECTORY_LIVE="private-task-live-fixture-v1",FILE_LIVE="snapshot.bin";
    static final byte[] MAGIC_LIVE="PHARA-PRIVATE-LIVE-1".getBytes(StandardCharsets.US_ASCII);
    static final int MAX_ENCRYPTED_LIVE=MAX_PLAIN_LIVE+MAGIC_LIVE.length+12+16;
    static final class LiveProtector implements Protector {
        final String alias;final byte[] magic;final int max;
        LiveProtector(Config c)throws Exception{StringBuilder id=new StringBuilder();for(byte b:digest(c.target(1).bytes()))id.append(String.format(Locale.ROOT,"%02x",b&255));boolean document="document".equals(c.kind),message="message".equals(c.kind);alias=(message?"phara.private-message-live-fixture-v1.":document?"phara.private-document-live-fixture-v1.":"phara.private-task-live-fixture-v1.")+id;magic=message?MAGIC_MESSAGE_LIVE:document?MAGIC_DOCUMENT_LIVE:MAGIC_LIVE;max=MAX_PLAIN_LIVE+magic.length+28;}
        KeyStore keys()throws Exception{KeyStore k=KeyStore.getInstance("AndroidKeyStore");k.load(null);return k;}
        boolean exists()throws Exception{return keys().containsAlias(alias);}
        SecretKey key(boolean create)throws Exception{KeyStore k=keys();if(!k.containsAlias(alias)){require(create);KeyGenerator g=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore");g.init(new KeyGenParameterSpec.Builder(alias,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setRandomizedEncryptionRequired(true).build());return g.generateKey();}java.security.Key key=k.getKey(alias,null);require(key instanceof SecretKey&&"AES".equalsIgnoreCase(key.getAlgorithm())&&key.getEncoded()==null);return (SecretKey)key;}
        public byte[] seal(byte[] aad,byte[] raw)throws Exception{require(raw.length>0&&raw.length<=MAX_PLAIN_LIVE);Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.ENCRYPT_MODE,key(true));byte[] iv=c.getIV();require(iv!=null&&iv.length==12);c.updateAAD(aad);byte[] enc=c.doFinal(raw);return ByteBuffer.allocate(magic.length+12+enc.length).put(magic).put(iv).put(enc).array();}
        public byte[] open(byte[] aad,byte[] bytes)throws Exception{require(bytes.length>magic.length+28&&bytes.length<=max&&Arrays.equals(magic,Arrays.copyOf(bytes,magic.length)));Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.DECRYPT_MODE,key(false),new GCMParameterSpec(128,Arrays.copyOfRange(bytes,magic.length,magic.length+12)));c.updateAAD(aad);return c.doFinal(bytes,magic.length+12,bytes.length-magic.length-12);}
        public void destroy()throws Exception{KeyStore k=keys();if(k.containsAlias(alias))k.deleteEntry(alias);require(!exists());}
    }
    static final class LiveDisk {
        final Path directory,file;final Object owner;final int max;
        LiveDisk(Context ctx,Config config,boolean create)throws Exception{require(PACKAGE.equals(ctx.getPackageName()));Path base=ctx.getNoBackupFilesDir().getCanonicalFile().toPath();require(base.isAbsolute()&&Files.isDirectory(base,NOFOLLOW_LINKS));boolean document="document".equals(config.kind),message="message".equals(config.kind);directory=base.resolve(message?DIRECTORY_MESSAGE_LIVE:document?DIRECTORY_DOCUMENT_LIVE:DIRECTORY_LIVE);max=MAX_PLAIN_LIVE+(message?MAGIC_MESSAGE_LIVE.length:document?MAGIC_DOCUMENT_LIVE.length:MAGIC_LIVE.length)+28;if(create)Files.createDirectory(directory);file=directory.resolve(FILE_LIVE);owner=identity();require(owner!=null);}
        Object identity()throws Exception{require(directory.toRealPath().equals(directory));for(Path p=directory;p!=null;p=p.getParent())require(Files.isDirectory(p,NOFOLLOW_LINKS)&&!Files.isSymbolicLink(p));return Files.readAttributes(directory,BasicFileAttributes.class,NOFOLLOW_LINKS).fileKey();}
        void check()throws Exception{require(owner.equals(identity()));}
        BasicFileAttributes info()throws Exception{check();BasicFileAttributes a=Files.readAttributes(file,BasicFileAttributes.class,NOFOLLOW_LINKS);require(a.isRegularFile()&&!a.isSymbolicLink()&&a.fileKey()!=null&&a.size()>0&&a.size()<=max);return a;}
        void empty()throws Exception{check();try(DirectoryStream<Path> entries=Files.newDirectoryStream(directory)){require(!entries.iterator().hasNext());}}
        byte[] read()throws Exception{BasicFileAttributes pre=info();byte[] raw=new byte[(int)pre.size()];try(FileChannel ch=FileChannel.open(file,READ,NOFOLLOW_LINKS)){ByteBuffer b=ByteBuffer.wrap(raw);while(b.hasRemaining())require(ch.read(b)>0);require(ch.read(ByteBuffer.allocate(1))==-1);}BasicFileAttributes post=info();require(pre.fileKey().equals(post.fileKey())&&pre.size()==post.size()&&pre.lastModifiedTime().equals(post.lastModifiedTime()));return raw;}
        void write(byte[] encrypted)throws Exception{require(encrypted.length>0&&encrypted.length<=max);empty();try(FileChannel ch=FileChannel.open(file,CREATE_NEW,WRITE,NOFOLLOW_LINKS)){ByteBuffer b=ByteBuffer.wrap(encrypted);while(b.hasRemaining())require(ch.write(b)>0);ch.force(true);}require(Arrays.equals(encrypted,read()));}
        void purge()throws Exception{check();if(Files.exists(file,NOFOLLOW_LINKS)){Object first=info().fileKey();require(first.equals(info().fileKey()));Files.delete(file);}empty();Files.delete(directory);}
    }
    static boolean contains(byte[] raw,byte[] needle){outer:for(int i=0;i<=raw.length-needle.length;i++){for(int j=0;j<needle.length;j++)if(raw[i+j]!=needle[j])continue outer;return true;}return false;}
    static String stage="input";
    static final String BOOT=UUID.randomUUID().toString();
    static Clock currentClock(){return new Clock(BOOT,System.currentTimeMillis(),SystemClock.elapsedRealtime());}
    static void sameProof(Proof first,Proof last,Clock before,Clock after)throws Exception{require(first!=null&&last!=null);recheck(first,last,first.target,before,after);}
    static void run(Context ctx,String mode,String fifo,String expectedKind)throws Exception{
        require(Arrays.asList("live-write","live-read","live-revoke","live-expired").contains(mode));stage="fifo";byte[] input=readConfig(ctx,fifo);stage="config";Config c;try{c=new Config(input,expectedKind);}finally{Arrays.fill(input,(byte)0);}LiveProtector protector=new LiveProtector(c);LiveDisk disk=null;byte[] raw=null,opened=null;boolean success=false;
        try{stage="first-proof";Clock before=currentClock();boolean write="live-write".equals(mode);Receipt first=verify(c,write?"enroll":"inspect",before);if("live-expired".equals(mode)){require(first==null);stage="expiry-purge";disk=new LiveDisk(ctx,c,false);disk.purge();disk=null;protector.destroy();success=true;return;}require(first!=null);Proof p=first.proof;require(p.valid(p.target,currentClock()));
            if(write){raw=first.raw;require(raw!=null&&canonicalFixturePayload(c,raw)&&!protector.exists());stage="encrypt-write";disk=new LiveDisk(ctx,c,true);byte[] encrypted=protector.seal(p.aad(),raw);require(!Arrays.equals(raw,encrypted)&&!contains(encrypted,raw)&&p.matchesDigest(raw));disk.write(encrypted);stage="second-proof";Receipt last=verify(c,"inspect",currentClock());require(last!=null);sameProof(p,last.proof,before,currentClock());}
            else{require(first.raw==null);stage="decrypt-read";disk=new LiveDisk(ctx,c,false);opened=protector.open(p.aad(),disk.read());stage="second-proof";Receipt last=verify(c,"inspect",currentClock());if("live-revoke".equals(mode)){require(last==null);Arrays.fill(opened,(byte)0);opened=null;stage="revoke-purge";disk.purge();disk=null;protector.destroy();}else{require(last!=null);sameProof(p,last.proof,before,currentClock());require(canonicalFixturePayload(c,opened)&&p.matchesDigest(opened));}}
            stage="complete";success=true;
        }finally{if(raw!=null)Arrays.fill(raw,(byte)0);if(opened!=null)Arrays.fill(opened,(byte)0);if(!success){if(disk!=null)try{disk.purge();}catch(Exception ignored){}try{protector.destroy();}catch(Exception ignored){}}}
    }

}
