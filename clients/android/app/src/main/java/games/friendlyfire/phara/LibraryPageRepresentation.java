package games.friendlyfire.phara;

import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** Host-only live representation format. No WebMessage entry, offline grant or generic payload. */
final class LibraryPageRepresentation {
    static final int MAX_BODY=1024*1024, MAX_FILE=MAX_BODY+256, MAX_RECORDS=8;
    static final String PURPOSE="phara-library-page-representation-v1";
    static final long MAX_SAFE=9007199254740991L;
    private static final byte[] MAGIC={'P','L','A','1'};
    static boolean uuid(String value){return ServerAddress.validId(value)&&!"00000000-0000-0000-0000-000000000000".equals(value);}
    static boolean positive(long n){return n>0&&n<=MAX_SAFE;}
    static boolean tag(String value){return value!=null&&value.matches("\"phara-(folder-page|tree-page|document-page|editable-document-page|document-version|board-page)-v1-[a-f0-9]{64}\"");}
    enum Lane { SELECTION,TREE,EDITABLE,BOARD }
    static final class Selection {
        final String path,query,header,namespace,kind;final long id;
        Selection(String path,String query,String header,String namespace,String kind,long id){this.path=path;this.query=query;this.header=header;this.namespace=namespace;this.kind=kind;this.id=id;}
        String route(){return path+(query.isEmpty()?"":"?"+query);}
        boolean allowsRole(String role){return "document".equals(kind)?"reader".equals(role):"editable".equals(kind)?"editor".equals(role):"reader".equals(role)||"editor".equals(role);}
    }
    private static long decimal(String s){if(s==null||!s.matches("[1-9][0-9]{0,15}"))throw new IllegalArgumentException("cache-selector");long n=Long.parseLong(s);if(!positive(n))throw new IllegalArgumentException("cache-selector");return n;}
    // Exact current native frame query only. No renderer caller ID or URL.
    static Selection selection(String origin,String tab,long space,String frame,Lane lane){
        if(origin==null||!origin.equals(ServerAddress.canonical(origin))||!uuid(tab)||!positive(space)||lane==null)throw new IllegalArgumentException("cache-selector");
        java.net.URI u=java.net.URI.create(frame);String prefix=origin+"/?";
        if(!frame.startsWith(prefix)||!"/".equals(u.getRawPath())||u.getRawFragment()!=null||u.getRawQuery()==null||u.getRawQuery().length()>512)throw new IllegalArgumentException("cache-selector");
        java.util.Map<String,String> p=new java.util.HashMap<>();for(String part:u.getRawQuery().split("&",-1)){String[] pair=part.split("=",2);if(pair.length!=2||!java.util.Arrays.asList("space","nativeInstance","document","folder","version").contains(pair[0])||p.putIfAbsent(pair[0],pair[1])!=null)throw new IllegalArgumentException("cache-selector");}
        if(!tab.equals(p.get("nativeInstance"))||decimal(p.get("space"))!=space)throw new IllegalArgumentException("cache-selector");
        long doc=p.containsKey("document")?decimal(p.get("document")):0,folder=p.containsKey("folder")?decimal(p.get("folder")):0,version=p.containsKey("version")?decimal(p.get("version")):0;
        if(doc>0&&folder>0||version>0&&doc==0)throw new IllegalArgumentException("cache-selector");String base="/api/spaces/"+space;
        if(lane==Lane.BOARD){if(doc!=0||folder!=0||version!=0||p.size()!=2)throw new IllegalArgumentException("cache-selector");return new Selection(base+"/board/cache-snapshot","","X-Phara-Board-Page-Cache","phara-board-page-v1","board",space);}
        if(lane==Lane.TREE)return new Selection(base+"/library/tree","kind=root","X-Phara-Tree-Page-Cache","phara-tree-page-v1","tree",0);
        if(lane==Lane.EDITABLE){if(doc==0||version!=0)throw new IllegalArgumentException("cache-selector");return new Selection(base+"/documents/"+doc,"","X-Phara-Editable-Document-Page-Cache","phara-editable-document-page-v1","editable",doc);}
        if(doc==0)return new Selection(base+"/library",folder==0?"":"folder="+folder,"X-Phara-Folder-Page-Cache","phara-folder-page-v1","folder",folder);
        if(version==0)return new Selection(base+"/documents/"+doc,"","X-Phara-Document-Page-Cache","phara-document-page-v1","document",doc);
        return new Selection(base+"/documents/"+doc+"/versions/"+version,"","X-Phara-Document-Version-Cache","phara-document-version-v1","version",version);
    }
    static final class Scope {
        final String origin, serverScope, profile; final long account,space;final Selection selection;
        Scope(String origin,String serverScope,String profile,long account,long space,Selection selection){
            if(origin==null||!origin.equals(ServerAddress.canonical(origin))||!uuid(serverScope)||profile==null||!profile.startsWith("phara-")||!uuid(profile.substring(6))||!positive(account)||!positive(space)||selection==null)throw new IllegalArgumentException("cache-scope");
            this.origin=origin;this.serverScope=serverScope;this.profile=profile;this.account=account;this.space=space;this.selection=selection;
        }
        byte[] aad(){return (PURPOSE+"\0"+origin+"\0"+serverScope+"\0"+profile+"\0"+account+"\0"+space+"\0"+selection.route()+"\0"+selection.namespace).getBytes(StandardCharsets.UTF_8);}
        String id(){return hex(sha(aad()));}
    }
    interface PageValidator { boolean valid(byte[] bytes,Selection selection) throws Exception; }
    static final class Record {
        final String etag; final byte[] body;
        Record(String etag,byte[] body){if(!tag(etag)||body==null||body.length<1||body.length>MAX_BODY)throw new IllegalArgumentException("cache-record");this.etag=etag;this.body=body.clone();}
        void clear(){Arrays.fill(body,(byte)0);}
    }
    private static byte[] sha(byte[] bytes){try{return MessageDigest.getInstance("SHA-256").digest(bytes);}catch(Exception impossible){throw new IllegalStateException(impossible);}}
    private static String hex(byte[] bytes){StringBuilder out=new StringBuilder(bytes.length*2);for(byte b:bytes)out.append(Character.forDigit((b&255)>>>4,16)).append(Character.forDigit(b&15,16));return out.toString();}
    static String exactTag(Scope scope,String role,byte[] raw) throws Exception {
        if(!scope.selection.allowsRole(role)||raw.length>MAX_BODY)throw new IllegalArgumentException("cache-role");
        Selection select=scope.selection;MessageDigest hash=MessageDigest.getInstance("SHA-256");hash.update((select.namespace+"\0"+scope.account+"\0"+scope.space+"\0"+role+"\0"+select.path+"\0"+select.query+"\0").getBytes(StandardCharsets.UTF_8));hash.update(raw);
        return "\""+select.namespace+"-"+hex(hash.digest())+"\"";
    }
    static boolean exact(Scope scope,Record value,PageValidator validator){try{if(value==null||!validator.valid(value.body,scope.selection))return false;for(String role:new String[]{"reader","editor"})if(scope.selection.allowsRole(role)&&value.etag.equals(exactTag(scope,role,value.body)))return true;return false;}catch(Exception denied){return false;}}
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
    interface Store { Record read(Scope scope); boolean write(Scope scope,Record record,Runnable current); void remove(Scope scope); void touch(Scope scope,Runnable current); boolean invalidateAll(); }
    static final class Slot { final String id;final long recency;Slot(String id,long recency){if(id==null||!id.matches("[a-f0-9]{64}")||recency<0)throw new IllegalArgumentException();this.id=id;this.recency=recency;} }
    /** Only evict a complete exact opaque record, never individual bytes or other directories. */
    static String eviction(java.util.List<Slot> slots,String incoming){if(slots.size()>MAX_RECORDS)throw new IllegalStateException("cache-quota");if(slots.stream().anyMatch(s->s.id.equals(incoming))||slots.size()<MAX_RECORDS)return null;return slots.stream().min(java.util.Comparator.comparingLong((Slot s)->s.recency).thenComparing(s->s.id)).get().id;}
}
