package games.friendlyfire.phara;

import java.net.URI;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** Separate bounded Messenger namespace. No receipt capability in a stored record. */
final class MessengerHistoryCrypto {
    static final int MAX=2*1024*1024,MAXFILE=MAX+32,MAX_RECORDS=8;
    private static final byte[] MAGIC={'P','M','H','2'};
    static void need(boolean b){if(!b)throw new IllegalArgumentException("history-cache");}
    static boolean uuid(String v){return TaskPageRepresentation.uuid(v);}
    static boolean proof(String v){return v!=null&&v.matches("[A-Za-z0-9_-]{43}");}
    static String channel(String origin,String tab,String raw){
        try {
            need(uuid(tab)&&ServerAddress.sameOrigin(origin,raw));URI u=URI.create(raw);
            need("/messenger/".equals(u.getRawPath())&&u.getRawFragment()==null&&u.getRawQuery()!=null);
            String channel=null,instance=null;
            for(String part:u.getRawQuery().split("&",-1)){
                String[] pair=part.split("=",-1);need(pair.length==2);
                if("channel".equals(pair[0])){need(channel==null&&uuid(pair[1]));channel=pair[1];}
                else if("nativeInstance".equals(pair[0])){need(instance==null&&tab.equals(pair[1]));instance=pair[1];}
                else throw new IllegalArgumentException();
            }
            need(channel!=null&&instance!=null);return channel;
        }catch(Exception e){return null;}
    }
    static final class Scope {
        final String origin,server,profile,channel,proof;final long account,before;
        Scope(String origin,String server,String profile,long account,String channel,String proof){this(origin,server,profile,account,channel,proof,0);}
        Scope(String origin,String server,String profile,long account,String channel,String proof,long before){
            need(origin!=null&&origin.equals(ServerAddress.canonical(origin))&&uuid(server)&&profile!=null&&profile.startsWith("phara-")&&uuid(profile.substring(6))&&TaskPageRepresentation.positive(account)&&uuid(channel)&&proof(proof)&&(before==0||TaskPageRepresentation.positive(before)));
            this.origin=origin;this.server=server;this.profile=profile;this.account=account;this.channel=channel;this.proof=proof;this.before=before;
        }
        byte[] namespace(){return ((before==0?"phara-messenger-history-v2":"phara-messenger-older-history-v1")+"\0"+origin+"\0"+server+"\0"+profile+"\0"+account+"\0"+channel+(before==0?"":"\0"+before)).getBytes(StandardCharsets.UTF_8);}
        String id(){try{byte[] hash=MessageDigest.getInstance("SHA-256").digest(namespace());StringBuilder b=new StringBuilder();for(byte x:hash)b.append(String.format(java.util.Locale.ROOT,"%02x",x&255));return b.toString();}catch(Exception e){throw new IllegalStateException(e);}}
        byte[] aad(){byte[] n=namespace(),p=proof.getBytes(StandardCharsets.US_ASCII);return ByteBuffer.allocate(n.length+1+p.length).put(n).put((byte)0).put(p).array();}
    }
    static byte[] seal(Scope s,SecretKey k,byte[] plain)throws Exception{
        need(plain!=null&&plain.length>0&&plain.length<=MAX);Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.ENCRYPT_MODE,k);
        byte[] iv=c.getIV();need(iv!=null&&iv.length==12);c.updateAAD(MAGIC);c.updateAAD(s.aad());byte[] enc=c.doFinal(plain);
        return ByteBuffer.allocate(16+enc.length).put(MAGIC).put(iv).put(enc).array();
    }
    static byte[] open(Scope s,SecretKey k,byte[] file)throws Exception{
        need(file!=null&&file.length>32&&file.length<=MAXFILE&&Arrays.equals(MAGIC,Arrays.copyOf(file,4)));
        Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.DECRYPT_MODE,k,new GCMParameterSpec(128,Arrays.copyOfRange(file,4,16)));c.updateAAD(MAGIC);c.updateAAD(s.aad());
        return c.doFinal(file,16,file.length-16);
    }
}
