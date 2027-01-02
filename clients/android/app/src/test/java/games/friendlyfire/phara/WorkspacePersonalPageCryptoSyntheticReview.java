package games.friendlyfire.phara;
import java.nio.file.*;
import java.util.Arrays;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import java.nio.charset.StandardCharsets;
public final class WorkspacePersonalPageCryptoSyntheticReview {
    static void need(boolean b){if(!b)throw new AssertionError();}
    public static void main(String[] args)throws Exception{
        String origin="https://fixture.invalid:8443",tab="11111111-1111-4111-8111-111111111111",profile="phara-22222222-2222-4222-8222-222222222222",server="33333333-3333-4333-8333-333333333333";
        String url=origin+"/?nativeInstance="+tab;need(WorkspacePersonalPageCrypto.frame(origin,tab,url));need(!WorkspacePersonalPageCrypto.frame(origin,tab,url+"&service=system-console"));need(!WorkspacePersonalPageCrypto.frame(origin,tab,url+"&returnService=messenger"));need(!WorkspacePersonalPageCrypto.frame(origin,tab,url+"&nativeInstance="+tab));need(WorkspacePersonalPageCrypto.frame(origin,tab,url+"&space=7&document=8"));
        byte[] raw="{\"visibleTabs\":[\"tasks\"],\"recentSpaces\":[1]}".getBytes(StandardCharsets.UTF_8);
        var lane=WorkspacePersonalPageCrypto.Lane.NAVIGATION;
        String tag=WorkspacePersonalPageCrypto.exactTag(raw,lane,7);need(tag.equals(args[1]));need(!tag.equals(WorkspacePersonalPageCrypto.exactTag(raw,lane,8)));need(!tag.equals(WorkspacePersonalPageCrypto.exactTag(raw,WorkspacePersonalPageCrypto.Lane.INBOX,7)));
        WorkspacePersonalPageCrypto.Scope s=new WorkspacePersonalPageCrypto.Scope(origin,server,profile,7,lane);WorkspacePersonalPageCrypto.Record r=new WorkspacePersonalPageCrypto.Record(tag,raw);
        KeyGenerator g=KeyGenerator.getInstance("AES");g.init(256);SecretKey k=g.generateKey();byte[] sealed=WorkspacePersonalPageCrypto.seal(s,k,r),again=WorkspacePersonalPageCrypto.seal(s,k,r);need(!Arrays.equals(sealed,again));need(!new String(sealed,StandardCharsets.ISO_8859_1).contains("visibleTabs"));
        Path file=Files.createTempFile(Path.of(args[0]),"personal-page-",".sealed");try{Files.write(file,sealed);WorkspacePersonalPageCrypto.Record reopened=WorkspacePersonalPageCrypto.open(s,k,Files.readAllBytes(file));need(tag.equals(reopened.tag)&&Arrays.equals(reopened.raw,raw));
            for(WorkspacePersonalPageCrypto.Scope wrong:new WorkspacePersonalPageCrypto.Scope[]{new WorkspacePersonalPageCrypto.Scope(origin,server,profile,8,lane),new WorkspacePersonalPageCrypto.Scope(origin,server,profile,7,WorkspacePersonalPageCrypto.Lane.UNREAD),new WorkspacePersonalPageCrypto.Scope(origin.replace("8443","8444"),server,profile,7,lane)})try{WorkspacePersonalPageCrypto.open(wrong,k,sealed);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}
            sealed[sealed.length-1]^=1;try{WorkspacePersonalPageCrypto.open(s,k,sealed);throw new AssertionError();}catch(java.security.GeneralSecurityException expected){}System.out.println("PASS server exact account/route/raw ETag, AES-GCM file reopen, scope/lane/origin/tamper rejection");
        }finally{Files.delete(file);}
    }
}
