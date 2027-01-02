package games.friendlyfire.phara;

import java.nio.file.*;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import javax.crypto.spec.SecretKeySpec;

/** Test-only deterministic synthetic key. Two independent JVM processes; not AndroidKeyStore proof. */
public final class MessengerDiscussionPageCryptoSyntheticReview {
    static void need(boolean b){if(!b)throw new AssertionError();}
    public static void main(String[] args)throws Exception{
        need(args.length==2&&("write".equals(args[0])||"read".equals(args[0])));
        Path dir=Path.of(args[1]).toRealPath();need(Files.isDirectory(dir));Path file=dir.resolve("discussion-fixture.sealed");
        String origin="https://fixture.invalid:8443",tab="11111111-1111-4111-8111-111111111111",profile="phara-22222222-2222-4222-8222-222222222222",server="33333333-3333-4333-8333-333333333333",url=origin+"/messenger/?nativeInstance="+tab;
        need(MessengerDiscussionPageCrypto.frame(origin,tab,url));need(!MessengerDiscussionPageCrypto.frame(origin,tab,url+"&nativeInstance="+tab));need(!MessengerDiscussionPageCrypto.frame(origin,tab,url+"&offset=1"));
        String tag="\"phara-discussion-page-v1-"+"a".repeat(64)+"\"";need(MessengerDiscussionPageCrypto.tag(tag));need(!MessengerDiscussionPageCrypto.tag("W/"+tag));
        MessengerDiscussionPageCrypto.Scope scope=new MessengerDiscussionPageCrypto.Scope(origin,server,profile,7,false),unread=new MessengerDiscussionPageCrypto.Scope(origin,server,profile,7,true);need(!scope.id().equals(unread.id()));
        byte[] raw="{\"rows\":[],\"people\":[],\"more\":false}\n".getBytes(StandardCharsets.UTF_8);MessengerDiscussionPageCrypto.Record record=new MessengerDiscussionPageCrypto.Record(tag,raw);
        byte[] bytes=new byte[32];Arrays.fill(bytes,(byte)29);SecretKeySpec key=new SecretKeySpec(bytes,"AES");Arrays.fill(bytes,(byte)0);
        if("write".equals(args[0])){byte[] sealed=MessengerDiscussionPageCrypto.seal(scope,key,record);need(!Arrays.equals(sealed,MessengerDiscussionPageCrypto.seal(scope,key,record)));need(!new String(sealed,StandardCharsets.ISO_8859_1).contains("\"rows\""));Files.write(file,sealed,StandardOpenOption.CREATE_NEW,StandardOpenOption.WRITE);System.out.println("PASS synthetic discussion encrypted record written; no plaintext");return;}
        byte[] sealed=Files.readAllBytes(file);try{MessengerDiscussionPageCrypto.Record reopened=MessengerDiscussionPageCrypto.open(scope,key,sealed);need(tag.equals(reopened.tag)&&Arrays.equals(reopened.raw,raw));
            for(MessengerDiscussionPageCrypto.Scope wrong:new MessengerDiscussionPageCrypto.Scope[]{unread,new MessengerDiscussionPageCrypto.Scope(origin,server,profile,8,false),new MessengerDiscussionPageCrypto.Scope(origin.replace("8443","8444"),server,profile,7,false),new MessengerDiscussionPageCrypto.Scope(origin,tab,profile,7,false),new MessengerDiscussionPageCrypto.Scope(origin,server,"phara-"+tab,7,false)})try{MessengerDiscussionPageCrypto.open(wrong,key,sealed);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}
            sealed[sealed.length-1]^=1;try{MessengerDiscussionPageCrypto.open(scope,key,sealed);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}System.out.println("PASS second JVM reopen; filter/account/origin/server/profile and tamper rejected");
        }finally{Files.delete(file);}
    }
}
