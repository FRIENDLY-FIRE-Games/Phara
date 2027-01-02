package games.friendlyfire.phara;

import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** Host-only live representation format. No WebMessage entry, offline grant or generic payload. */
final class TaskPageRepresentation {
    static final int MAX_BODY=1024*1024, MAX_FILE=MAX_BODY+256, MAX_RECORDS=8;
    static final String QUERY="board=1", PURPOSE="phara-task-page-representation-v1";
    static final long MAX_SAFE=9007199254740991L;
    private static final byte[] MAGIC={'P','T','A','1'};
    static boolean uuid(String value){return ServerAddress.validId(value)&&!"00000000-0000-0000-0000-000000000000".equals(value);}
    static boolean positive(long n){return n>0&&n<=MAX_SAFE;}
    static boolean tag(String value){return value!=null&&value.matches("\"phara-task-(page|detail)-v1-[a-f0-9]{64}\"");}
    static final class Scope {
        final String origin, serverScope, profile; final long account,space,taskId;
        Scope(String origin,String serverScope,String profile,long account,long space){this(origin,serverScope,profile,account,space,0);}
        Scope(String origin,String serverScope,String profile,long account,long space,long taskId){
            if(origin==null||!origin.equals(ServerAddress.canonical(origin))||!uuid(serverScope)||profile==null||!profile.startsWith("phara-")||!uuid(profile.substring(6))||!positive(account)||!positive(space)||taskId!=0&&!positive(taskId))throw new IllegalArgumentException("cache-scope");
            this.origin=origin;this.serverScope=serverScope;this.profile=profile;this.account=account;this.space=space;this.taskId=taskId;
        }
        String path(){return "/api/spaces/"+space+"/tasks"+(taskId==0?"":"/"+taskId);}
        String query(){return taskId==0?QUERY:"";}
        String namespace(){return taskId==0?"phara-task-page-v1":"phara-task-detail-v1";}
        String route(){return path()+(query().isEmpty()?"":"?"+query());}
        byte[] aad(){return (PURPOSE+"\0"+origin+"\0"+serverScope+"\0"+profile+"\0"+account+"\0"+space+"\0"+(taskId==0?QUERY:"detail\0"+taskId)).getBytes(StandardCharsets.UTF_8);}
        String id(){return hex(sha(aad()));}
    }
    interface PageValidator { String memberRole(byte[] bytes) throws Exception; default boolean validDetail(byte[] bytes,long taskId)throws Exception{return false;} }
    static final class Record {
        final String etag; final byte[] body;
        Record(String etag,byte[] body){if(!tag(etag)||body==null||body.length<1||body.length>MAX_BODY)throw new IllegalArgumentException("cache-record");this.etag=etag;this.body=body.clone();}
        void clear(){Arrays.fill(body,(byte)0);}
    }
    private static byte[] sha(byte[] bytes){try{return MessageDigest.getInstance("SHA-256").digest(bytes);}catch(Exception impossible){throw new IllegalStateException(impossible);}}
    private static String hex(byte[] bytes){StringBuilder out=new StringBuilder(bytes.length*2);for(byte b:bytes)out.append(Character.forDigit((b&255)>>>4,16)).append(Character.forDigit(b&15,16));return out.toString();}
    static String exactTag(Scope scope,String role,byte[] raw) throws Exception {
        if(!"reader".equals(role)&&!"editor".equals(role)||raw.length>MAX_BODY)throw new IllegalArgumentException("cache-role");
        MessageDigest hash=MessageDigest.getInstance("SHA-256");hash.update((scope.namespace()+"\0"+scope.account+"\0"+scope.space+"\0"+role+"\0"+scope.path()+"\0"+scope.query()+"\0").getBytes(StandardCharsets.UTF_8));hash.update(raw);
        return "\""+scope.namespace()+"-"+hex(hash.digest())+"\"";
    }
    static String admittedRole(Scope scope,Record value,PageValidator validator){try{if(value==null)return null;if(scope.taskId==0){String role=validator.memberRole(value.body);return value.etag.equals(exactTag(scope,role,value.body))?role:null;}if(!validator.validDetail(value.body,scope.taskId))return null;for(String role:new String[]{"reader","editor"})if(value.etag.equals(exactTag(scope,role,value.body)))return role;return null;}catch(Exception denied){return null;}}
    static boolean exact(Scope scope,Record value,PageValidator validator){return admittedRole(scope,value,validator)!=null;}
    // AndroidKeyStore nonexportable SecretKey is passed directly to Cipher;
    // its provider generates the unique randomized 96-bit GCM IV.
    static byte[] seal(Scope scope,SecretKey key,Record record) throws Exception {
        byte[] tag=record.etag.getBytes(StandardCharsets.US_ASCII);byte[] plain=ByteBuffer.allocate(2+tag.length+record.body.length).putShort((short)tag.length).put(tag).put(record.body).array();
        try{Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.ENCRYPT_MODE,key);byte[] nonce=c.getIV();if(nonce==null||nonce.length!=12)throw new IllegalStateException("cache-nonce");c.updateAAD(scope.aad());c.updateAAD(MAGIC);byte[] sealed=c.doFinal(plain);return ByteBuffer.allocate(16+sealed.length).put(MAGIC).put(nonce).put(sealed).array();}finally{Arrays.fill(plain,(byte)0);}
    }
    static Record open(Scope scope,SecretKey key,byte[] bytes) throws Exception {
        if(bytes==null||bytes.length<33||bytes.length>MAX_FILE||!Arrays.equals(MAGIC,Arrays.copyOf(bytes,4)))throw new IllegalArgumentException("cache-record");
        Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.DECRYPT_MODE,key,new GCMParameterSpec(128,Arrays.copyOfRange(bytes,4,16)));c.updateAAD(scope.aad());c.updateAAD(MAGIC);byte[] plain=c.doFinal(bytes,16,bytes.length-16);
        try{ByteBuffer in=ByteBuffer.wrap(plain);int length=in.getShort()&65535;if(length<1||length>=in.remaining())throw new IllegalArgumentException("cache-record");byte[] tag=new byte[length];in.get(tag);byte[] body=new byte[in.remaining()];in.get(body);try{return new Record(new String(tag,StandardCharsets.US_ASCII),body);}finally{Arrays.fill(body,(byte)0);}}finally{Arrays.fill(plain,(byte)0);}
    }
    interface Store { Record read(Scope scope); boolean write(Scope scope,Record record,Runnable current); void remove(Scope scope); void touch(Scope scope,Runnable current); default boolean invalidateAll(){return false;} }
    static final class Slot { final String id;final long recency;Slot(String id,long recency){if(id==null||!id.matches("[a-f0-9]{64}")||recency<0)throw new IllegalArgumentException();this.id=id;this.recency=recency;} }
    /** Only evict a complete exact opaque record, never individual bytes or other directories. */
    static String eviction(java.util.List<Slot> slots,String incoming){if(slots.size()>MAX_RECORDS)throw new IllegalStateException("cache-quota");if(slots.stream().anyMatch(s->s.id.equals(incoming))||slots.size()<MAX_RECORDS)return null;return slots.stream().min(java.util.Comparator.comparingLong((Slot s)->s.recency).thenComparing(s->s.id)).get().id;}
}
