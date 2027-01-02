package games.friendlyfire.phara;

import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardCopyOption;
import java.security.MessageDigest;
import java.util.HashSet;
import java.util.Objects;
import java.util.Set;
import java.util.function.LongSupplier;

/**
 * Encrypted calendar copy and unsent changes of each server profile. The page owns the content;
 * this class alone decides whether it may be read, also without a network.
 */
final class CalendarStore {
    static final int MAX_DATA=4*1024*1024;
    static final long MAX_OFFLINE=7L*24*3600*1000,CLOCK_DRIFT=5L*60*1000;
    private static final long MAX_FILE=3L*MAX_DATA+4096;

    static final class Answer {
        final boolean denied,unsupported;final long accountId,offlineSeconds;final String serverScope;
        private Answer(boolean denied,boolean unsupported,long accountId,String serverScope,long offlineSeconds){this.denied=denied;this.unsupported=unsupported;this.accountId=accountId;this.serverScope=serverScope;this.offlineSeconds=offlineSeconds;}
        static Answer denied(){return new Answer(true,false,0,"",0);}
        static Answer unsupported(){return new Answer(false,true,0,"",0);}
        static Answer account(long accountId,String serverScope,long offlineSeconds){return new Answer(false,false,accountId,serverScope,offlineSeconds);}
    }
    /** Null means that the server could not be reached. */
    interface Server {Answer check(String origin,String cookie);}
    interface Cipher {
        byte[] seal(String id,byte[] plain) throws Exception;
        byte[] open(String id,byte[] sealed) throws Exception;
        void forget(String id) throws Exception;
    }
    /** The asking page. cookie() is null without a session and throws once the page is gone. */
    interface Page {String origin();String profile();String cookie() throws Exception;}
    static final class Copy {
        final boolean online;final long accountId,revision,until;final String data;
        private Copy(boolean online,Record r){this.online=online;accountId=r.accountId;revision=r.revision;until=r.checkedAt+r.offlineMs;data=r.data;}
    }
    private static final class Record {String session="",serverScope="",data;long accountId,checkedAt,seenAt,offlineMs,revision;}

    private final File root;private final Cipher cipher;private final Server server;private final LongSupplier clock;
    private final Set<String> blocked=new HashSet<>();
    private int purges;

    CalendarStore(File base,Cipher cipher,Server server,LongSupplier clock){root=new File(base,"calendar-v1");this.cipher=cipher;this.server=server;this.clock=clock;}

    /** Null means that the copy is locked. */
    Copy open(Page page) throws Exception {
        String origin=page.origin(),id=id(origin,page.profile()),cookie=page.cookie();
        if(cookie==null||cookie.isEmpty())return null;
        int asked;synchronized(this){asked=purges;}
        Answer answer=server.check(origin,cookie);
        synchronized(this){
            if(asked!=purges||!Objects.equals(cookie,page.cookie()))throw new IOException("calendar-stale");
            if(blocked.contains(id))throw new IOException("calendar-locked");
            if(answer==null||answer.denied||answer.unsupported)return null;
            Record record=read(id);
            // Preserve a previous account/scope's encrypted pending data. A new
            // scoped namespace is required before actual native enablement.
            if(record!=null&&(record.accountId!=answer.accountId||!record.serverScope.equals(answer.serverScope)))return null;
            if(record==null)record=new Record();
            record.accountId=answer.accountId;record.serverScope=answer.serverScope;record.session=digest(cookie);
            record.checkedAt=record.seenAt=clock.getAsLong();record.offlineMs=Math.min(answer.offlineSeconds,MAX_OFFLINE/1000)*1000;
            write(id,record);
            return new Copy(true,record);
        }
    }

    synchronized Copy load(Page page,long accountId) throws Exception {return new Copy(true,access(page,accountId));}

    /** Another tab may have saved meanwhile, so the caller names the copy that it changed. Returns -1 then. */
    synchronized long save(Page page,long accountId,long revision,String data) throws Exception {
        if(data==null||data.length()>MAX_DATA)throw new IOException("calendar-quota");
        String id=id(page.origin(),page.profile());
        Record record=access(page,accountId);
        if(record.revision!=revision)return -1;
        record.revision++;record.seenAt=Math.max(record.seenAt,clock.getAsLong());record.data=data;
        write(id,record);
        return record.revision;
    }

    synchronized boolean purge(String origin,String profile){
        purges++;String id=null;
        try{
            id=id(origin,profile);
            Files.deleteIfExists(new File(root,id+".tmp").toPath());Files.deleteIfExists(new File(root,id+".bin").toPath());
            cipher.forget(id);blocked.remove(id);return true;
        }catch(Exception failed){if(id!=null)blocked.add(id);return false;}
    }

    private Record access(Page page,long accountId) throws Exception {
        String id=id(page.origin(),page.profile()),cookie=page.cookie();int asked=purges;
        if(cookie==null||cookie.isEmpty()||accountId<=0)throw new IOException("calendar-locked");
        Answer answer=server.check(page.origin(),cookie);
        if(asked!=purges||!Objects.equals(cookie,page.cookie()))throw new IOException("calendar-stale");
        if(answer==null||answer.denied||answer.unsupported||answer.accountId!=accountId)throw new IOException("calendar-locked");
        Record record=blocked.contains(id)?null:read(id);
        if(!usable(record,cookie)||record.accountId!=accountId||!record.serverScope.equals(answer.serverScope))throw new IOException("calendar-locked");
        return record;
    }

    // A record is never an offline authorization. Only after a fresh server check.
    private boolean usable(Record record,String cookie){
        long now=clock.getAsLong();
        return record!=null&&!record.session.isEmpty()&&cookie!=null&&!cookie.isEmpty()&&record.session.equals(digest(cookie))
            &&now>=record.seenAt-CLOCK_DRIFT&&now-record.checkedAt<record.offlineMs;
    }

    private Record read(String id){
        File file=new File(root,id+".bin");
        if(!file.isFile()||file.length()>MAX_FILE)return null;
        try(DataInputStream in=new DataInputStream(new ByteArrayInputStream(cipher.open(id,Files.readAllBytes(file.toPath()))))){
            if(in.readInt()!=1)return null;
            Record r=new Record();r.session=in.readUTF();r.serverScope=in.readUTF();
            r.accountId=in.readLong();r.checkedAt=in.readLong();r.seenAt=in.readLong();r.offlineMs=in.readLong();r.revision=in.readLong();
            int length=in.readInt();
            if(length>=0){byte[] bytes=new byte[length];in.readFully(bytes);r.data=new String(bytes,StandardCharsets.UTF_8);}
            return r;
        }catch(Exception unreadable){return null;}
    }

    private void write(String id,Record r) throws Exception {
        ByteArrayOutputStream plain=new ByteArrayOutputStream();
        try(DataOutputStream out=new DataOutputStream(plain)){
            out.writeInt(1);out.writeUTF(r.session);out.writeUTF(r.serverScope);
            out.writeLong(r.accountId);out.writeLong(r.checkedAt);out.writeLong(r.seenAt);out.writeLong(r.offlineMs);out.writeLong(r.revision);
            byte[] bytes=r.data==null?null:r.data.getBytes(StandardCharsets.UTF_8);
            out.writeInt(bytes==null?-1:bytes.length);if(bytes!=null)out.write(bytes);
        }
        byte[] sealed=cipher.seal(id,plain.toByteArray());
        if(!root.mkdirs()&&!root.isDirectory())throw new IOException("calendar-unavailable");
        File temporary=new File(root,id+".tmp");
        try(FileOutputStream out=new FileOutputStream(temporary)){out.write(sealed);out.getFD().sync();}
        Files.move(temporary.toPath(),new File(root,id+".bin").toPath(),StandardCopyOption.ATOMIC_MOVE,StandardCopyOption.REPLACE_EXISTING);
    }

    private static String id(String origin,String profile){return digest(origin+"|"+profile);}
    private static String digest(String value){
        try{
            StringBuilder hex=new StringBuilder();
            for(byte b:MessageDigest.getInstance("SHA-256").digest(value.getBytes(StandardCharsets.UTF_8)))hex.append(String.format("%02x",b&255));
            return hex.toString();
        }catch(Exception impossible){throw new IllegalStateException(impossible);}
    }
}
