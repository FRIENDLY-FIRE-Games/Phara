package games.friendlyfire.phara;
import java.nio.file.*;
import java.util.Arrays;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import java.nio.charset.StandardCharsets;
public final class MessengerMemberListCryptoSyntheticReview {
    public static void main(String[] args)throws Exception{
        String origin="https://fixture.invalid:8443",tab="11111111-1111-4111-8111-111111111111",profile="phara-22222222-2222-4222-8222-222222222222",server="33333333-3333-4333-8333-333333333333";
        String url=origin+"/messenger/?nativeInstance="+tab;need(MessengerMemberListCrypto.frame(origin,tab,url));need(!MessengerMemberListCrypto.frame(origin,tab,url+"&nativeInstance="+tab));need(!MessengerMemberListCrypto.frame(origin,tab,url+"&q=x"));
        String tag="\"phara-member-list-v1-"+"a".repeat(64)+"\"";need(MessengerMemberListCrypto.tag(tag));need(!MessengerMemberListCrypto.tag("W/"+tag));
        MessengerMemberListCrypto.Scope s=new MessengerMemberListCrypto.Scope(origin,server,profile,7);
        MessengerMemberListCrypto.Record record=new MessengerMemberListCrypto.Record(tag,"{\"channels\":[\"fixture-name\"]}".getBytes(StandardCharsets.UTF_8));
        KeyGenerator g=KeyGenerator.getInstance("AES");g.init(256);SecretKey k=g.generateKey();byte[] sealed=MessengerMemberListCrypto.seal(s,k,record),again=MessengerMemberListCrypto.seal(s,k,record);need(!Arrays.equals(sealed,again));need(!new String(sealed,StandardCharsets.ISO_8859_1).contains("fixture-name"));
        Path file=Files.createTempFile(Path.of(args[0]),"joined-list-",".sealed");try{Files.write(file,sealed);MessengerMemberListCrypto.Record reopened=MessengerMemberListCrypto.open(s,k,Files.readAllBytes(file));need(tag.equals(reopened.tag)&&Arrays.equals(reopened.raw,record.raw));for(MessengerMemberListCrypto.Scope wrong:new MessengerMemberListCrypto.Scope[]{new MessengerMemberListCrypto.Scope(origin,server,profile,8),new MessengerMemberListCrypto.Scope(origin.replace("8443","8444"),server,profile,7)})try{MessengerMemberListCrypto.open(wrong,k,sealed);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}sealed[sealed.length-1]^=1;try{MessengerMemberListCrypto.open(s,k,sealed);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}System.out.println("PASS joined-list AES-GCM file reopen, conditional strong tag, account/origin/tamper rejection");}finally{Files.delete(file);}
    }
    static void need(boolean b){if(!b)throw new AssertionError();}
}
