package games.friendlyfire.phara;
import java.nio.*;
import java.nio.charset.*;
import java.security.*;
import javax.crypto.*;
import javax.crypto.spec.GCMParameterSpec;
import java.net.URI;
import java.util.*;

final class WorkspacePersonalPageCrypto {
    static final int MAX=1024*1024,MAXFILE=MAX+160,MAX_RECORDS=8;
    private static final byte[] MAGIC={'P','P','P','1'};
    static void need(boolean b){if(!b)throw new IllegalArgumentException("personal-page-cache");}
    static boolean tag(String s){return s!=null&&s.matches("\\\"phara-personal-page-v1-[a-f0-9]{64}\\\"");}
    enum Lane {
        NAVIGATION("/api/auth/navigation"), INBOX("/api/content-notifications"), UNREAD("/api/content-notifications?unread=1");
        final String route;Lane(String route){this.route=route;}
    }
    static boolean frame(String origin,String tab,String url){
        try{
            need(TaskPageRepresentation.uuid(tab)&&ServerAddress.sameOrigin(origin,url));URI u=URI.create(url);
            need("/".equals(u.getRawPath())&&u.getRawFragment()==null&&u.getRawQuery()!=null);
            String found=null;Set<String> seen=new HashSet<>();
            for(String part:u.getRawQuery().split("&",-1)){String[] pair=part.split("=",-1);need(pair.length==2&&seen.add(pair[0]));
                if("nativeInstance".equals(pair[0]))found=pair[1];
                else if("nativeTab".equals(pair[0]))need("new".equals(pair[1]));
                else if(Arrays.asList("space","document","folder","mention","version","revision").contains(pair[0])){need(pair[1].matches("[1-9][0-9]{0,15}")&&TaskPageRepresentation.positive(Long.parseLong(pair[1])));}
                else if("accountView".equals(pair[0]))need(pair[1].matches("[a-z-]{1,32}"));
                else return false;
            }
            return tab.equals(found);
        }catch(Exception e){return false;}
    }
    static String exactTag(byte[] raw,Lane lane,long account)throws Exception{
        need(raw!=null&&raw.length>0&&raw.length<=MAX&&lane!=null&&TaskPageRepresentation.positive(account));
        String[] parts=lane.route.split("\\?",-1);String prefix="phara-personal-page-v1\0"+account+"\0"+parts[0]+"\0"+(parts.length==2?parts[1]:"")+"\0";
        MessageDigest h=MessageDigest.getInstance("SHA-256");h.update(prefix.getBytes(StandardCharsets.UTF_8));byte[] digest=h.digest(raw);
        StringBuilder out=new StringBuilder("\"phara-personal-page-v1-");for(byte b:digest)out.append(String.format(Locale.ROOT,"%02x",b&255));return out.append('"').toString();
    }
    static final class Scope {
        final String origin,server,profile;final long account;final Lane lane;
        Scope(String origin,String server,String profile,long account,Lane lane){need(lane!=null&&origin!=null&&origin.equals(ServerAddress.canonical(origin))&&TaskPageRepresentation.uuid(server)&&profile!=null&&profile.startsWith("phara-")&&TaskPageRepresentation.uuid(profile.substring(6))&&TaskPageRepresentation.positive(account));this.origin=origin;this.server=server;this.profile=profile;this.account=account;this.lane=lane;}
        byte[] aad(){return ("phara-workspace-personal-page-v1\0"+origin+"\0"+server+"\0"+profile+"\0"+account+"\0"+lane.route).getBytes(StandardCharsets.UTF_8);}
        String id(){try{byte[] hash=MessageDigest.getInstance("SHA-256").digest(aad());StringBuilder b=new StringBuilder();for(byte x:hash)b.append(String.format(Locale.ROOT,"%02x",x&255));return b.toString();}catch(Exception e){throw new IllegalStateException(e);}}
    }
    static final class Record {final String tag;final byte[] raw;Record(String tag,byte[] raw){need(tag(tag)&&raw!=null&&raw.length>0&&raw.length<=MAX);this.tag=tag;this.raw=raw.clone();}}
    static byte[] seal(Scope s,SecretKey k,Record r)throws Exception{
        need(exactTag(r.raw,s.lane,s.account).equals(r.tag));byte[] t=r.tag.getBytes(StandardCharsets.US_ASCII),plain=ByteBuffer.allocate(2+t.length+r.raw.length).putShort((short)t.length).put(t).put(r.raw).array();
        try{Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.ENCRYPT_MODE,k);byte[] iv=c.getIV();need(iv!=null&&iv.length==12);c.updateAAD(MAGIC);c.updateAAD(s.aad());byte[] enc=c.doFinal(plain);return ByteBuffer.allocate(16+enc.length).put(MAGIC).put(iv).put(enc).array();}finally{Arrays.fill(plain,(byte)0);}
    }
    static Record open(Scope s,SecretKey k,byte[] file)throws Exception{
        need(file!=null&&file.length>34&&file.length<=MAXFILE&&Arrays.equals(MAGIC,Arrays.copyOf(file,4)));
        Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.DECRYPT_MODE,k,new GCMParameterSpec(128,Arrays.copyOfRange(file,4,16)));c.updateAAD(MAGIC);c.updateAAD(s.aad());byte[] plain=c.doFinal(file,16,file.length-16);
        try{ByteBuffer in=ByteBuffer.wrap(plain);int n=in.getShort()&65535;need(n>0&&n<100&&n<in.remaining());byte[] t=new byte[n],r=new byte[in.remaining()-n];in.get(t);in.get(r);try{Record record=new Record(new String(t,StandardCharsets.US_ASCII),r);need(exactTag(record.raw,s.lane,s.account).equals(record.tag));return record;}finally{Arrays.fill(r,(byte)0);}}finally{Arrays.fill(plain,(byte)0);}
    }
}
