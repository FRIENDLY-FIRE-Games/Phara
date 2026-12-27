package games.friendlyfire.phara;

import java.io.*;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.nio.file.*;
import java.nio.file.attribute.BasicFileAttributes;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.Objects;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicLong;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.function.Supplier;
import static java.nio.file.LinkOption.NOFOLLOW_LINKS;
import static java.nio.file.StandardOpenOption.*;

/** Host-only, unconnected Android restoration proposal. No renderer, network or credentials. */
final class AndroidUIRestorationStore {
    static final String DIRECTORY="private-ui-restoration-v2", FILE="vault-v2.bin";
    static final int SCHEMA=2;
    static final int MAX_PLAIN=4096, MAX_ENVELOPE=MAX_PLAIN+128;
    static final long MAX_AGE=86400000L, MAX_LIVE_AGE=30000L, MAX_SAFE=9007199254740991L;
    private static final String ZERO="00000000-0000-0000-0000-000000000000";
    interface Protector { byte[] seal(byte[] aad,byte[] plain)throws Exception; byte[] open(byte[] aad,byte[] envelope)throws Exception; void destroy()throws Exception; }
    interface Encoder { void write(DataOutputStream out)throws IOException; }
    static boolean id(String s){return ServerAddress.validId(s)&&!ZERO.equals(s);}
    static boolean positive(long n){return n>0&&n<=MAX_SAFE;}
    static boolean optionalId(String s){return s!=null&&(s.isEmpty()||id(s));}
    static boolean optionalNumber(long n){return n==0||positive(n);}
    static boolean canonicalOrigin(String s){try{return s!=null&&s.equals(ServerAddress.canonical(s));}catch(Exception e){return false;}}
    static byte[] encode(Encoder writer)throws IOException{ByteArrayOutputStream bytes=new ByteArrayOutputStream();try(DataOutputStream out=new DataOutputStream(bytes)){writer.write(out);}return bytes.toByteArray();}
    static byte[] digest(byte[] raw)throws Exception{return MessageDigest.getInstance("SHA-256").digest(raw);}
    static final class Scope {
        final String origin, server, profile; final long account, authGeneration;
        Scope(String origin,String server,String profile,long account,long generation){this.origin=origin;this.server=server;this.profile=profile;this.account=account;authGeneration=generation;}
        boolean valid(){return canonicalOrigin(origin)&&id(server)&&id(profile)&&positive(account)&&positive(authGeneration);}
        void write(DataOutputStream out)throws IOException{out.writeUTF(origin);out.writeUTF(server);out.writeUTF(profile);out.writeLong(account);out.writeLong(authGeneration);}
    }
    static final class Key {
        final Scope scope; final String tab,channel; final long space; final boolean messenger;
        Key(Scope scope,String tab,boolean messenger,long space,String channel){this.scope=scope;this.tab=tab;this.messenger=messenger;this.space=space;this.channel=channel;}
        boolean valid(){return scope!=null&&scope.valid()&&id(tab)&&optionalNumber(space)&&optionalId(channel)&&(messenger?space==0:channel.isEmpty());}
        byte[] bytes()throws IOException{return encode(out->{scope.write(out);out.writeUTF(tab);out.writeBoolean(messenger);out.writeLong(space);out.writeUTF(channel);});}
        byte[] aad()throws IOException{return encode(out->{out.writeUTF("phara-android-private-ui-restoration");out.writeInt(SCHEMA);out.write(bytes());});}
        String ownerId()throws Exception{if(!valid())throw new IOException();StringBuilder hex=new StringBuilder();for(byte b:digest(aad()))hex.append(String.format(java.util.Locale.ROOT,"%02x",b&255));return hex.toString();}
        boolean same(Key other)throws IOException{return other!=null&&other.valid()&&Arrays.equals(bytes(),other.bytes());}
    }
    enum View { LAUNCHER, OVERVIEW, DOCUMENTS, TASKS, NOTIFICATIONS, SEARCH, SETTINGS, SPACES_DIRECTORY, PROFILE, ACCOUNT_SETTINGS, APPEARANCE, SYSTEM_CONSOLE, MESSENGER }
    /** Strict small subset of shared DTO, intentionally no generic strings/JSON or content. Empty string / zero means absent. */
    static final class Metadata {
        final View view; final long document,folder,task; final String message,thread; final int leftWidth,rightWidth; final boolean leftCollapsed;
        Metadata(View view,long document,long folder,long task,String message,String thread,int leftWidth,int rightWidth,boolean leftCollapsed){this.view=view;this.document=document;this.folder=folder;this.task=task;this.message=message;this.thread=thread;this.leftWidth=leftWidth;this.rightWidth=rightWidth;this.leftCollapsed=leftCollapsed;}
        boolean valid(Key key){return view!=null&&optionalNumber(document)&&optionalNumber(folder)&&optionalNumber(task)&&optionalId(message)&&optionalId(thread)&&leftWidth>=64&&leftWidth<=640&&(rightWidth==0||rightWidth>=180&&rightWidth<=720)&&
            (key.messenger?view==View.MESSENGER&&document==0&&folder==0&&task==0&&(!key.channel.isEmpty()||message.isEmpty()&&thread.isEmpty()):view!=View.MESSENGER&&message.isEmpty()&&thread.isEmpty()&&(view==View.DOCUMENTS||document==0&&folder==0)&&(view==View.TASKS||task==0)&&
            (!(view==View.OVERVIEW||view==View.DOCUMENTS||view==View.TASKS||view==View.SETTINGS)||key.space>0)&&(view!=View.LAUNCHER||key.space==0));}
        byte[] bytes()throws IOException{return encode(out->{out.writeUTF(view.name());out.writeLong(document);out.writeLong(folder);out.writeLong(task);out.writeUTF(message);out.writeUTF(thread);out.writeInt(leftWidth);out.writeInt(rightWidth);out.writeBoolean(leftCollapsed);});}
        static Metadata decode(byte[] raw)throws IOException{try(DataInputStream in=new DataInputStream(new ByteArrayInputStream(raw))){Metadata result=new Metadata(View.valueOf(in.readUTF()),in.readLong(),in.readLong(),in.readLong(),in.readUTF(),in.readUTF(),in.readInt(),in.readInt(),in.readBoolean());if(in.read()!=-1||!Arrays.equals(raw,result.bytes()))throw new IOException();return result;}}
    }
    static final class Clock {
        final String boot; final long wall,mono;
        Clock(String boot,long wall,long mono){this.boot=boot;this.wall=wall;this.mono=mono;}
        boolean valid(){return id(boot)&&positive(wall)&&mono>=0&&mono<=MAX_SAFE;}
        static long elapsed(Clock a,Clock b){if(a==null||b==null||!a.valid()||!b.valid()||!a.boot.equals(b.boot)||b.wall<a.wall||b.mono<a.mono)return -1;long dw=b.wall-a.wall,dm=b.mono-a.mono;return Math.abs(dw-dm)>1000?-1:Math.max(dw,dm);}
    }
    /** Source supplied by trusted host only. Digest binds exact independently authorized metadata, not a renderer assertion. */
    static final class Authority {
        final Key key; final String binding,session,permissionLineage; final long sessionEpoch,permissionEpoch,sessionExpiry,receiptExpiry; final boolean previouslyAuthorized; private final byte[] metadataDigest; final Clock checked,now;
        Authority(Key key,String binding,String session,long sessionEpoch,String permissionLineage,long permissionEpoch,long sessionExpiry,long receiptExpiry,boolean prior,byte[] digest,Clock checked,Clock now){this.key=key;this.binding=binding;this.session=session;this.sessionEpoch=sessionEpoch;this.permissionLineage=permissionLineage;this.permissionEpoch=permissionEpoch;this.sessionExpiry=sessionExpiry;this.receiptExpiry=receiptExpiry;previouslyAuthorized=prior;metadataDigest=digest==null?null:digest.clone();this.checked=checked;this.now=now;}
        long effective(){long age=Clock.elapsed(checked,now);if(age<0||age>MAX_LIVE_AGE)return -1;long t=Math.max(now.wall,checked.wall+age);return positive(t)&&t<receiptExpiry?t:-1;}
        boolean valid(Key expected)throws IOException{return key!=null&&key.valid()&&key.same(expected)&&id(binding)&&id(session)&&positive(sessionEpoch)&&sessionEpoch==key.scope.authGeneration&&id(permissionLineage)&&positive(permissionEpoch)&&positive(sessionExpiry)&&positive(receiptExpiry)&&receiptExpiry<=sessionExpiry&&previouslyAuthorized&&metadataDigest!=null&&metadataDigest.length==32&&effective()>0;}
        boolean same(Authority other,Key expected)throws IOException{return other!=null&&other.valid(expected)&&binding.equals(other.binding)&&session.equals(other.session)&&sessionEpoch==other.sessionEpoch&&permissionLineage.equals(other.permissionLineage)&&permissionEpoch==other.permissionEpoch&&sessionExpiry==other.sessionExpiry&&receiptExpiry==other.receiptExpiry&&MessageDigest.isEqual(metadataDigest,other.metadataDigest)&&Clock.elapsed(now,other.now)>=0&&effective()<=other.effective();}
    }
    private final Path directory,file; private final Key owner; private final Protector protector; private final Supplier<Authority> source; private final AtomicLong generation=new AtomicLong(); private final AtomicBoolean closed=new AtomicBoolean();
    AndroidUIRestorationStore(Path directory,Key owner,Protector protector,Supplier<Authority> source)throws Exception{if(directory==null||!directory.isAbsolute()||!directory.equals(directory.normalize())||owner==null||!owner.valid()||!owner.ownerId().equals(directory.getFileName().toString())||directory.getParent()==null||!DIRECTORY.equals(directory.getParent().getFileName().toString()))throw new IllegalArgumentException();this.owner=owner;this.directory=directory;file=directory.resolve(FILE);this.protector=Objects.requireNonNull(protector);this.source=Objects.requireNonNull(source);}
    private Authority begin(Key key)throws Exception{if(closed.get()||key==null||!owner.same(key))throw new IOException();Authority a=source.get();if(a==null||!a.valid(key))throw new IOException();return a;}
    private Authority current(Key key,Authority first,long epoch)throws Exception{Authority next=begin(key);if(generation.get()!=epoch||!first.same(next,key))throw new IOException();return next;}
    private void directory()throws IOException{if(!directory.toRealPath().equals(directory)||!Files.isDirectory(directory,NOFOLLOW_LINKS))throw new IOException();for(Path p=directory;p!=null;p=p.getParent())if(!Files.isDirectory(p,NOFOLLOW_LINKS)||Files.isSymbolicLink(p))throw new IOException();}
    private static BasicFileAttributes regular(Path path)throws IOException{try{BasicFileAttributes a=Files.readAttributes(path,BasicFileAttributes.class,NOFOLLOW_LINKS);if(!a.isRegularFile()||a.isSymbolicLink())throw new IOException();return a;}catch(NoSuchFileException e){return null;}}
    private byte[] boundedRead()throws IOException{directory();BasicFileAttributes pre=regular(file);if(pre==null)return null;if(pre.size()<1||pre.size()>MAX_ENVELOPE)throw new IOException();byte[] value=new byte[(int)pre.size()];try(FileChannel ch=FileChannel.open(file,READ,NOFOLLOW_LINKS)){ByteBuffer b=ByteBuffer.wrap(value);while(b.hasRemaining())if(ch.read(b)<=0)throw new IOException();if(ch.read(ByteBuffer.allocate(1))!=-1)throw new IOException();}BasicFileAttributes post=regular(file);directory();if(post==null||post.size()!=pre.size()||!post.lastModifiedTime().equals(pre.lastModifiedTime())||!Objects.equals(post.fileKey(),pre.fileKey()))throw new IOException();return value;}
    private static byte[] payload(Key key,Authority a,Metadata metadata)throws IOException{return encode(out->{out.writeInt(SCHEMA);byte[] k=key.bytes(),m=metadata.bytes();out.writeInt(k.length);out.write(k);out.writeUTF(a.session);out.writeLong(a.sessionEpoch);out.writeUTF(a.permissionLineage);out.writeLong(a.permissionEpoch);out.writeLong(a.sessionExpiry);out.writeLong(a.receiptExpiry);out.writeLong(a.effective());out.writeLong(Math.min(a.receiptExpiry,a.effective()+MAX_AGE));out.write(a.metadataDigest);out.writeInt(m.length);out.write(m);});}
    private static byte[] field(DataInputStream in,int max)throws IOException{int n=in.readInt();if(n<1||n>max)throw new IOException();byte[] value=new byte[n];in.readFully(value);return value;}
    // Structural owner/schema validation is required even for replacing an expired record.
    // Live proof comparison is additionally mandatory before returning any metadata.
    private Metadata verify(byte[] plain,Key key,Authority a)throws Exception{if(plain==null||plain.length>MAX_PLAIN)throw new IOException();try(DataInputStream in=new DataInputStream(new ByteArrayInputStream(plain))){
        if(in.readInt()!=SCHEMA||!Arrays.equals(field(in,2048),key.bytes()))throw new IOException();
        String session=in.readUTF();long sessionEpoch=in.readLong();String lineage=in.readUTF();long permission=in.readLong(),sessionExpiry=in.readLong(),receiptExpiry=in.readLong(),created=in.readLong(),expires=in.readLong();
        if(!id(session)||sessionEpoch!=key.scope.authGeneration||!id(lineage)||!positive(permission)||!positive(sessionExpiry)||!positive(receiptExpiry)||receiptExpiry>sessionExpiry||!positive(created)||!positive(expires)||expires<=created||expires-created>MAX_AGE||expires>receiptExpiry)throw new IOException();
        if(a!=null&&(!session.equals(a.session)||sessionEpoch!=a.sessionEpoch||!lineage.equals(a.permissionLineage)||permission!=a.permissionEpoch||sessionExpiry!=a.sessionExpiry||receiptExpiry!=a.receiptExpiry||created>a.effective()||expires<=a.effective()))throw new IOException();
        byte[] hash=new byte[32];in.readFully(hash);byte[] encoded=field(in,1024);try{Metadata m=Metadata.decode(encoded);if(in.read()!=-1||!m.valid(key)||a!=null&&!MessageDigest.isEqual(hash,a.metadataDigest)||!MessageDigest.isEqual(hash,digest(encoded)))throw new IOException();return m;}finally{Arrays.fill(encoded,(byte)0);}}}
    synchronized Metadata read(Key key){byte[] plain=null;try{long epoch=generation.get();Authority first=begin(key);byte[] encrypted=boundedRead();if(encrypted==null)return null;plain=protector.open(key.aad(),encrypted);Metadata result=verify(plain,key,current(key,first,epoch));current(key,first,epoch);return result;}catch(Exception e){return null;}finally{if(plain!=null)Arrays.fill(plain,(byte)0);}}
    synchronized boolean write(Key key,Metadata metadata){byte[] plain=null,oldPlain=null;Path stage=null;boolean made=false;try{long epoch=generation.get();Authority first=begin(key);if(metadata==null||!metadata.valid(key)||!MessageDigest.isEqual(digest(metadata.bytes()),first.metadataDigest))return false;
        byte[] old=boundedRead();if(old!=null){oldPlain=protector.open(key.aad(),old);verify(oldPlain,key,null);} // Never replace a foreign scope or corrupt file.
        Authority live=current(key,first,epoch);plain=payload(key,live,metadata);if(plain.length>MAX_PLAIN)return false;byte[] encrypted=protector.seal(key.aad(),plain);if(encrypted==null||encrypted.length<1||encrypted.length>MAX_ENVELOPE)return false;
        directory();stage=directory.resolve(".vault-"+UUID.randomUUID()+".tmp");try(FileChannel ch=FileChannel.open(stage,CREATE_NEW,WRITE,NOFOLLOW_LINKS)){made=true;ByteBuffer buffer=ByteBuffer.wrap(encrypted);while(buffer.hasRemaining())if(ch.write(buffer)<=0)throw new IOException();ch.force(true);}directory();regular(file);current(key,first,epoch);Files.move(stage,file,StandardCopyOption.ATOMIC_MOVE,StandardCopyOption.REPLACE_EXISTING);stage=null;
        try{current(key,first,epoch);}catch(Exception stale){if(Arrays.equals(encrypted,boundedRead()))Files.delete(file);return false;}return true;
    }catch(Exception e){return false;}finally{if(plain!=null)Arrays.fill(plain,(byte)0);if(oldPlain!=null)Arrays.fill(oldPlain,(byte)0);if(stage!=null&&made)try{directory();if(regular(stage)!=null)Files.delete(stage);}catch(Exception ignored){}}}
    /** Explicit trusted host logout/revoke. Invalidate in-flight reads/writes before waiting for the serialized slot. */
    boolean purge(){if(!closed.compareAndSet(false,true))return false;generation.incrementAndGet();synchronized(this){boolean ok=true;try{directory();}catch(Exception e){return false;}try{protector.destroy();}catch(Exception e){ok=false;}try{directory();if(regular(file)!=null)Files.delete(file);try(DirectoryStream<Path> entries=Files.newDirectoryStream(directory,".vault-*.tmp")){int count=0;for(Path p:entries){if(++count>16)return false;if(p.getFileName().toString().matches("\\.vault-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\\.tmp")&&regular(p)!=null)Files.delete(p);}}return ok;}catch(Exception e){return false;}}}
}