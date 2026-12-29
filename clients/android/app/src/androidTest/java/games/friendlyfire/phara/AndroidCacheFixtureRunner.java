package games.friendlyfire.phara;

import android.app.Activity;
import android.app.Instrumentation;
import android.os.Build;
import android.os.Bundle;
import java.nio.file.*;
import java.util.Arrays;
import java.security.SecureRandom;
import static games.friendlyfire.phara.AndroidUIRestorationStore.*;

/** Optional, test-APK-only runner; the real package and physical devices are refused. */
public final class AndroidCacheFixtureRunner extends Instrumentation {
    private String phase,expectedApi,liveFifo,liveKind;
    @Override public void onCreate(Bundle args){super.onCreate(args);phase=args==null?null:args.getString("phase");expectedApi=args==null?null:args.getString("expected-api");liveFifo=args==null?null:args.getString("live-fifo");liveKind=args==null?null:args.getString("live-kind","task");if(args==null||!("28".equals(expectedApi)||"33".equals(expectedApi))||!Integer.toString(Build.VERSION.SDK_INT).equals(expectedApi)||!"1".equals(args.getString("isolated-cache-fixture"))||!"games.friendlyfire.phara.cachefixture".equals(getTargetContext().getPackageName())||!("ranchu".equals(Build.HARDWARE)||"goldfish".equals(Build.HARDWARE))||!("userdebug".equals(Build.TYPE)||"eng".equals(Build.TYPE))||!("write".equals(phase)||"read".equals(phase)||(Arrays.asList("live-write","live-read","live-revoke","live-expired").contains(phase)&&AndroidLivePrivateReceiptFixture.fifoName(liveFifo)&&("task".equals(liveKind)||"document".equals(liveKind)||"message".equals(liveKind))))){finish(Activity.RESULT_CANCELED,new Bundle());return;}start();}
    private static String uuid(int n){return String.format(java.util.Locale.ROOT,"00000000-0000-0000-0000-%012d",n);}
    private static void require(boolean value)throws Exception{if(!value)throw new Exception();}
    @Override public void onStart(){Bundle result=new Bundle();String step="fixture-authority";try{
        if(phase.startsWith("live-")){step="live-private-boundary";AndroidLivePrivateReceiptFixture.run(getTargetContext(),phase,liveFifo,liveKind);result.putString("live-private-keystore","PASS-"+phase);if(!"task".equals(liveKind))result.putString("live-private-kind",liveKind);result.putString("cache-fixture-api",expectedApi);result.putString("cache-fixture-pid",Integer.toString(android.os.Process.myPid()));finish(Activity.RESULT_OK,result);return;}
        Scope scope=new Scope("https://fixture.invalid:8443",uuid(1),uuid(2),3,4);Key key=new Key(scope,uuid(5),true,0,uuid(6));Metadata view=new Metadata(View.MESSENGER,0,0,0,uuid(7),"",240,360,false);Clock fixed=new Clock(uuid(8),1700000000000L,1000);Authority auth=new Authority(key,uuid(9),uuid(10),4,uuid(11),1,fixed.wall+MAX_AGE,fixed.wall+2000,true,digest(view.bytes()),fixed,fixed);
        step="private-directory";Path file=getTargetContext().getNoBackupFilesDir().getCanonicalFile().toPath().resolve(DIRECTORY).resolve(key.ownerId()).resolve(FILE);AndroidUIRestorationStore vault=AndroidUIRestorationKeyStore.create(getTargetContext(),key,()->auth);
        if("write".equals(phase)){require(!Files.exists(file));step="provider-roundtrip";AndroidUIRestorationKeyStore provider=new AndroidUIRestorationKeyStore(key);byte[] probe=new byte[32],opened=null;new SecureRandom().nextBytes(probe);try{byte[] wrapped=provider.seal(key.aad(),probe);opened=provider.open(key.aad(),wrapped);require(Arrays.equals(probe,opened));}finally{Arrays.fill(probe,(byte)0);if(opened!=null)Arrays.fill(opened,(byte)0);}step="first-vault-write";require(vault.write(key,view));require(Files.size(file)>29&&Files.size(file)<MAX_ENVELOPE);byte[] first=Files.readAllBytes(file);require(!new String(first,java.nio.charset.StandardCharsets.ISO_8859_1).contains(uuid(7)));step="atomic-replacement";require(vault.write(key,view));require(!Arrays.equals(first,Files.readAllBytes(file)));}
        else{step="restart-vault-read";require(Files.isRegularFile(file));Metadata restored=vault.read(key);require(restored!=null&&Arrays.equals(view.bytes(),restored.bytes()));step="schema2-proof-rejection";
            for(Authority wrong:new Authority[]{
                new Authority(key,uuid(9),uuid(10),3,uuid(11),1,auth.sessionExpiry,auth.receiptExpiry,true,digest(view.bytes()),fixed,fixed),
                new Authority(key,uuid(9),uuid(10),4,uuid(12),1,auth.sessionExpiry,auth.receiptExpiry,true,digest(view.bytes()),fixed,fixed),
                new Authority(key,uuid(9),uuid(10),4,uuid(11),2,auth.sessionExpiry,auth.receiptExpiry,true,digest(view.bytes()),fixed,fixed),
                new Authority(key,uuid(9),uuid(10),4,uuid(11),1,auth.sessionExpiry,auth.receiptExpiry+1,true,digest(view.bytes()),fixed,fixed),
                new Authority(key,uuid(9),uuid(10),4,uuid(11),1,auth.sessionExpiry,auth.receiptExpiry,true,digest(view.bytes()),fixed,new Clock(fixed.boot,auth.receiptExpiry,fixed.mono+2000))})
                require(AndroidUIRestorationKeyStore.create(getTargetContext(),key,()->wrong).read(key)==null);
            step="schema1-rejection";AndroidUIRestorationKeyStore provider=new AndroidUIRestorationKeyStore(key);byte[] good=Files.readAllBytes(file),legacy=good.clone();legacy[0]=1;Files.write(file,legacy);require(vault.read(key)==null&&!vault.write(key,view));Files.write(file,good);byte[] plain=provider.open(key.aad(),good);try{plain[3]=1;Files.write(file,provider.seal(key.aad(),plain));require(vault.read(key)==null&&!vault.write(key,view));}finally{Arrays.fill(plain,(byte)0);}Files.write(file,good);
            step="tamper-rejection";byte[] bytes=Files.readAllBytes(file);bytes[bytes.length-1]^=1;Files.write(file,bytes);require(vault.read(key)==null&&!vault.write(key,view));step="purge";Key other=new Key(scope,uuid(55),true,0,key.channel);Authority otherAuth=new Authority(other,uuid(9),uuid(10),4,uuid(11),1,auth.sessionExpiry,auth.receiptExpiry,true,digest(view.bytes()),fixed,fixed);AndroidUIRestorationStore otherVault=AndroidUIRestorationKeyStore.create(getTargetContext(),other,()->otherAuth);require(otherVault.write(other,view));require(vault.purge()&&!Files.exists(file));require(otherVault.read(other)!=null&&otherVault.purge());}
        step="private-task-payload-"+phase;AndroidPrivateTaskPayloadFixture.run(getTargetContext(),phase);
        result.putString("private-task-keystore","PASS-"+phase);result.putString("private-task-purpose",AndroidPrivateTaskPayloadFixture.PURPOSE);result.putString("cache-fixture-pid",Integer.toString(android.os.Process.myPid()));
        result.putString("cache-fixture", "PASS-"+phase);result.putString("cache-fixture-api",expectedApi);result.putString("cache-fixture-schema",Integer.toString(SCHEMA));finish(Activity.RESULT_OK,result);
    }catch(Exception e){result.putString("cache-fixture","FAILED");result.putString("cache-fixture-phase",step);if(phase!=null&&phase.startsWith("live-"))result.putString("live-private-stage",AndroidLivePrivateReceiptFixture.stage);finish(Activity.RESULT_CANCELED,result);}}
}