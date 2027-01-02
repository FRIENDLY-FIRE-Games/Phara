package games.friendlyfire.phara;
import java.nio.file.*;
import java.util.Arrays;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import java.nio.charset.StandardCharsets;

public final class MessengerHistoryCryptoSyntheticReview {
    static final String ORIGIN="https://fixture.invalid:8443",TAB="11111111-1111-4111-8111-111111111111",CHANNEL="22222222-2222-4222-8222-222222222222",PROFILE="phara-33333333-3333-4333-8333-333333333333",SERVER="44444444-4444-4444-8444-444444444444",PROOF="A".repeat(43);
    static void need(boolean b){if(!b)throw new AssertionError();}
    public static void main(String[] args)throws Exception{
        Path parent=Path.of(args[0]).toRealPath(),file=Files.createTempFile(parent,"messenger-history-",".sealed");
        try{
            String url=ORIGIN+"/messenger/?nativeInstance="+TAB+"&channel="+CHANNEL;
            need(CHANNEL.equals(MessengerHistoryCrypto.channel(ORIGIN,TAB,url)));
            for(String bad:new String[]{url+"&channel="+CHANNEL,url+"&message="+CHANNEL,url+"&url=x",url+"#x",url.replace(TAB,CHANNEL),url.replace("8443","8444")})need(MessengerHistoryCrypto.channel(ORIGIN,TAB,bad)==null);
            MessengerHistoryCrypto.Scope s=new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,PROOF);
            byte[] body="{\"schema\":1,\"cursor\":2,\"messages\":[\"synthetic-body\"],\"more\":false}".getBytes(StandardCharsets.UTF_8);
            KeyGenerator g=KeyGenerator.getInstance("AES");g.init(256);SecretKey k=g.generateKey();
            byte[] a=MessengerHistoryCrypto.seal(s,k,body),b=MessengerHistoryCrypto.seal(s,k,body);
            need(!Arrays.equals(Arrays.copyOfRange(a,4,16),Arrays.copyOfRange(b,4,16)));need(!new String(a,StandardCharsets.ISO_8859_1).contains("synthetic-body"));
            Files.write(file,a);need(Arrays.equals(body,MessengerHistoryCrypto.open(new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,PROOF),k,Files.readAllBytes(file))));
            MessengerHistoryCrypto.Scope changed=new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,"B".repeat(43)),other=new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,8,CHANNEL,PROOF);
            need(s.id().equals(changed.id())&&!s.id().equals(other.id()));
            for(MessengerHistoryCrypto.Scope wrong:new MessengerHistoryCrypto.Scope[]{changed,other,new MessengerHistoryCrypto.Scope(ORIGIN.replace("8443","8444"),SERVER,PROFILE,7,CHANNEL,PROOF)})try{MessengerHistoryCrypto.open(wrong,k,a);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}
            MessengerHistoryCrypto.Scope older=new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,PROOF,5),olderOther=new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,PROOF,10),olderChanged=new MessengerHistoryCrypto.Scope(ORIGIN,SERVER,PROFILE,7,CHANNEL,"B".repeat(43),5);
            need(!older.id().equals(s.id())&&!older.id().equals(olderOther.id())&&older.id().equals(olderChanged.id()));byte[] olderSealed=MessengerHistoryCrypto.seal(older,k,body);Files.write(file,olderSealed);need(Arrays.equals(body,MessengerHistoryCrypto.open(older,k,Files.readAllBytes(file))));
            for(MessengerHistoryCrypto.Scope wrong:new MessengerHistoryCrypto.Scope[]{s,olderOther,olderChanged})try{MessengerHistoryCrypto.open(wrong,k,olderSealed);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}
            a[a.length-1]^=1;try{MessengerHistoryCrypto.open(s,k,a);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}
            System.out.println("PASS Messenger scoped AEAD actual file reopen, proof/account/port/before mismatch, recent/older separation, tamper, nonce, canonical route");
        }finally{Files.delete(file);}
    }
}
