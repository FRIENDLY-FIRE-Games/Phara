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
    private String phase,expectedApi;
    @Override public void onCreate(Bundle args){super.onCreate(args);phase=args==null?null:args.getString("phase");expectedApi=args==null?null:args.getString("expected-api");if(args==null||!("28".equals(expectedApi)||"33".equals(expectedApi))||!Integer.toString(Build.VERSION.SDK_INT).equals(expectedApi)||!"1".equals(args.getString("isolated-cache-fixture"))||!"games.friendlyfire.phara.cachefixture".equals(getTargetContext().getPackageName())||!("ranchu".equals(Build.HARDWARE)||"goldfish".equals(Build.HARDWARE))||!("userdebug".equals(Build.TYPE)||"eng".equals(Build.TYPE))||!("write".equals(phase)||"read".equals(phase))){finish(Activity.RESULT_CANCELED,new Bundle());return;}start();}
    private static String uuid(int n){return String.format(java.util.Locale.ROOT,"00000000-0000-0000-0000-%012d",n);}
    private static void require(boolean value)throws Exception{if(!value)throw new Exception();}
    @Override public void onStart(){Bundle result=new Bundle();String step="fixture-authority";try{
        Scope scope=new Scope("https://fixture.invalid:8443",uuid(1),uuid(2),3,4);Key key=new Key(scope,uuid(5),true,0,uuid(6));Metadata view=new Metadata(View.MESSENGER,0,0,0,uuid(7),"",240,360,false);Clock fixed=new Clock(uuid(8),1700000000000L,1000);Authority auth=new Authority(key,uuid(9),uuid(10),1,1,fixed.wall+MAX_AGE,true,digest(view.bytes()),fixed,fixed);
        step="private-directory";Path file=getTargetContext().getNoBackupFilesDir().getCanonicalFile().toPath().resolve(DIRECTORY).resolve(FILE);AndroidUIRestorationStore vault=AndroidUIRestorationKeyStore.create(getTargetContext(),()->auth);
        if("write".equals(phase)){require(!Files.exists(file));step="provider-roundtrip";AndroidUIRestorationKeyStore provider=new AndroidUIRestorationKeyStore();byte[] probe=new byte[32],opened=null;new SecureRandom().nextBytes(probe);try{byte[] wrapped=provider.seal(scope.aad(),probe);opened=provider.open(scope.aad(),wrapped);require(Arrays.equals(probe,opened));}finally{Arrays.fill(probe,(byte)0);if(opened!=null)Arrays.fill(opened,(byte)0);}step="first-vault-write";require(vault.write(key,view));require(Files.size(file)>29&&Files.size(file)<MAX_ENVELOPE);byte[] first=Files.readAllBytes(file);require(!new String(first,java.nio.charset.StandardCharsets.ISO_8859_1).contains(uuid(7)));step="atomic-replacement";require(vault.write(key,view));require(!Arrays.equals(first,Files.readAllBytes(file)));}
        else{step="restart-vault-read";require(Files.isRegularFile(file));Metadata restored=vault.read(key);require(restored!=null&&Arrays.equals(view.bytes(),restored.bytes()));step="tamper-rejection";byte[] bytes=Files.readAllBytes(file);bytes[bytes.length-1]^=1;Files.write(file,bytes);require(vault.read(key)==null&&!vault.write(key,view));step="purge";require(vault.purge()&&!Files.exists(file));}
        result.putString("cache-fixture", "PASS-"+phase);result.putString("cache-fixture-api",expectedApi);finish(Activity.RESULT_OK,result);
    }catch(Exception e){result.putString("cache-fixture","FAILED");result.putString("cache-fixture-phase",step);finish(Activity.RESULT_CANCELED,result);}}
}