package games.friendlyfire.phara;

import org.junit.Test;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;
import static org.junit.Assert.*;
import static games.friendlyfire.phara.AndroidPrivateTaskPayloadFixture.*;
import static games.friendlyfire.phara.AndroidUIRestorationStore.*;

/** Local synthetic-only harness; real provider/FS tests run in instrumentation. */
public class AndroidPrivateTaskPayloadFixtureTest {
    private static final class Fake implements Protector {
        final byte[] key=new byte[32];boolean destroyed;
        public byte[] seal(byte[] aad,byte[] raw)throws Exception{if(destroyed)throw new Exception();Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.ENCRYPT_MODE,new SecretKeySpec(key,"AES"));c.updateAAD(aad);byte[] enc=c.doFinal(raw),r=Arrays.copyOf(c.getIV(),12+enc.length);System.arraycopy(enc,0,r,12,enc.length);return r;}
        public byte[] open(byte[] aad,byte[] enc)throws Exception{if(destroyed)throw new Exception();Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.DECRYPT_MODE,new SecretKeySpec(key,"AES"),new GCMParameterSpec(128,Arrays.copyOf(enc,12)));c.updateAAD(aad);return c.doFinal(enc,12,enc.length-12);}
        public void destroy(){destroyed=true;Arrays.fill(key,(byte)0);}
    }
    private static void rejected(Action a)throws Exception{try{a.run();fail("invalid proof accepted");}catch(Exception expected){}}
    interface Action {void run()throws Exception;}
    @Test public void exactCanonicalAndProof()throws Exception{Target t=target();Proof proof=proof(t);byte[] raw=vector();assertEquals(SIZE,raw.length);Fake p=new Fake();byte[] sealed=seal(p,t,proof,point(),raw);assertArrayEquals(raw,open(p,t,proof(t),point(),sealed));recheck(proof,proof(t),t,point(),point());raw[0]^=1;rejected(()->seal(p,t,proof,point(),raw));}
    @Test public void changedProofExpiresDeletedAndWrongScope()throws Exception{Target t=target();Proof proof=proof(t);Fake p=new Fake();byte[] encrypted=seal(p,t,proof,point(),vector());Target wrong=new Target(new Scope(t.scope.origin,t.scope.server,t.scope.profile,8,3),t.tab,t.space,t.task,t.version);
        rejected(()->open(p,t,null,point(),encrypted));rejected(()->open(p,t,proof(wrong),point(),encrypted));rejected(()->open(p,wrong,proof(wrong),point(),encrypted));
        for(Proof bad:new Proof[]{new Proof("metadata","authorized",t,proof.session,3,proof.lineage,8,proof.sessionExpiry,proof.receiptExpiry,digest(vector())),new Proof(PURPOSE,"deleted",t,proof.session,3,proof.lineage,8,proof.sessionExpiry,proof.receiptExpiry,digest(vector())),new Proof(PURPOSE,"authorized",t,proof.session,3,fixtureId(41),8,proof.sessionExpiry,proof.receiptExpiry,digest(vector())),new Proof(PURPOSE,"authorized",t,proof.session,3,proof.lineage,8,proof.sessionExpiry,proof.receiptExpiry,new byte[32])}){rejected(()->open(p,t,bad,point(),encrypted));rejected(()->recheck(proof,bad,t,point(),point()));}
        rejected(()->open(p,t,proof,new Clock(point().boot,proof.receiptExpiry,31000),encrypted));byte[] bad=encrypted.clone();bad[bad.length-1]^=1;rejected(()->open(p,t,proof,point(),bad));p.destroy();rejected(()->open(p,t,proof,point(),encrypted));}
}
