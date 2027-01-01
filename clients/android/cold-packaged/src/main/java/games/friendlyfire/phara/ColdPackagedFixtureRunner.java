package games.friendlyfire.phara;

import android.app.Activity;
import android.app.Instrumentation;
import android.content.Intent;
import android.os.Build;
import android.os.Bundle;
import android.util.AtomicFile;
import java.io.File;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.security.*;
import java.util.Arrays;
import java.util.concurrent.*;
import static games.friendlyfire.phara.AndroidPrivateTaskPayloadFixture.*;
import static games.friendlyfire.phara.AndroidUIRestorationStore.*;

/** Disposable installed-package test; all authority, witnesses and payloads are synthetic. */
public final class ColdPackagedFixtureRunner extends Instrumentation {
    static final String APP="games.friendlyfire.phara.coldpackagedfixture";
    static final byte[] RECOVERY="fixture-only/epoch-7/identity-7/messenger-7".getBytes(StandardCharsets.US_ASCII);
    String phase,api;
    @Override public void onCreate(Bundle b) {
        super.onCreate(b);
        phase=b==null?null:b.getString("phase"); api=b==null?null:b.getString("api");
        if(b==null || !"1".equals(b.getString("isolated")) || !APP.equals(getTargetContext().getPackageName()) ||
           !("write".equals(phase)||"read".equals(phase)) || !("28".equals(api)||"33".equals(api)) ||
           !Integer.toString(Build.VERSION.SDK_INT).equals(api) ||
           !("ranchu".equals(Build.HARDWARE)||"goldfish".equals(Build.HARDWARE)) ||
           !("userdebug".equals(Build.TYPE)||"eng".equals(Build.TYPE))) { finish(Activity.RESULT_CANCELED,new Bundle()); return; }
        start();
    }
    static void check(boolean b)throws Exception { if(!b)throw new Exception(); }
    static byte[] concat(byte[] a,byte[] b){byte[] r=Arrays.copyOf(a,a.length+b.length);System.arraycopy(b,0,r,a.length,b.length);return r;}
    static final class Host {
        final Target target=target();
        final NativeProtector nativeProvider=new NativeProtector(target);
        final File file;
        final AtomicFile disk;
        final KeyPair signer;
        int reads,unwraps,checks; boolean revoked;
        Host(File base)throws Exception{
            file=new File(base,"cold-packaged-fixture.bin");disk=new AtomicFile(file);
            KeyPairGenerator g=KeyPairGenerator.getInstance("EC");g.initialize(256);signer=g.generateKeyPair();
        }
        final Protector provider=new Protector(){
            public byte[] seal(byte[] aad,byte[] raw)throws Exception{return nativeProvider.seal(concat(aad,RECOVERY),raw);}
            public byte[] open(byte[] aad,byte[] raw)throws Exception{unwraps++;return nativeProvider.open(concat(aad,RECOVERY),raw);}
            public void destroy()throws Exception{nativeProvider.destroy();}
        };
        Proof live(String mode,boolean post)throws Exception{
            checks++;
            if(revoked||"revoked".equals(mode)||"post-revoked".equals(mode)&&post)throw new SecurityException();
            Proof p=proof(target);
            long now="expired".equals(mode)?p.receiptExpiry:point().wall;
            long account="wrong-account".equals(mode)?8:target.scope.account;
            String origin="wrong-origin".equals(mode)?"https://other.invalid":target.scope.origin;
            String session="wrong-session".equals(mode)?fixtureId(50):p.session;
            if(now>=p.receiptExpiry||account!=target.scope.account||!origin.equals(target.scope.origin)||!session.equals(p.session))throw new SecurityException();
            String identity="stale-identity".equals(mode)?"6":"7", messenger="stale-echo".equals(mode)?"6":"7";
            if(!"7".equals(identity)||!"7".equals(messenger)||"no-witness".equals(mode))throw new SecurityException();
            byte[] challenge=new byte[32];new SecureRandom().nextBytes(challenge);
            byte[] statement=concat(concat(RECOVERY,p.aad()),challenge);
            Signature s=Signature.getInstance("SHA256withECDSA");s.initSign(signer.getPrivate());s.update(statement);byte[] signed=s.sign();
            s.initVerify(signer.getPublic());s.update("stale-witness".equals(mode)?concat(statement,new byte[]{1}):statement);
            if(!s.verify(signed)||!p.valid(target,point()))throw new SecurityException();
            return p;
        }
        void write()throws Exception{
            check(!file.exists()&&!nativeProvider.exists());
            Proof first=live("valid",false);
            byte[] raw=vector(),encrypted=null;FileOutputStream stream=null;
            try { encrypted=seal(provider,target,first,point(),raw);check(!Arrays.equals(raw,encrypted));
                recheck(first,live("valid",true),target,point(),point());
                stream=disk.startWrite();stream.write(encrypted);disk.finishWrite(stream);stream=null;
            } finally { if(stream!=null)disk.failWrite(stream);Arrays.fill(raw,(byte)0); }
        }
        byte[] restore(String mode)throws Exception{
            byte[] opened=null;
            try {
                Proof first=live(mode,false);
                reads++;byte[] encrypted=disk.readFully();
                // Recheck before any native unwrap, and on completion before release.
                recheck(first,live(mode,false),target,point(),point());
                opened=open(provider,target,first,point(),encrypted);
                recheck(first,live(mode,true),target,point(),point());
                byte[] result=opened;opened=null;return result;
            } catch(Exception denial) {
                if("post-revoked".equals(mode)||"revoked".equals(mode)) { revoked=true; disk.delete();provider.destroy(); }
                return null;
            } finally {if(opened!=null)Arrays.fill(opened,(byte)0);}
        }
    }
    void guest(ColdPackagedFixtureActivity activity,Host h)throws Exception {
        check(activity.loaded.await(30,TimeUnit.SECONDS));
        int before=activity.guestCalls.get(), reads=h.reads, unwraps=h.unwraps, checks=h.checks;
        CompletableFuture<String> result=new CompletableFuture<>();
        runOnMainSync(()->activity.view.evaluateJavascript("JSON.stringify([ColdFixture.restore(),ColdFixture.restoreWithArgs('forged-account-and-receipt'),document.body.innerText.trim(),location.href])",result::complete));
        String value=result.get(15,TimeUnit.SECONDS);
        org.json.JSONArray values=new org.json.JSONArray((String)new org.json.JSONTokener(value).nextValue());\n        check(values.length()==4&&"DENIED".equals(values.getString(0))&&"DENIED".equals(values.getString(1))&&"Neutral fixture".equals(values.getString(2))&&"file:///android_asset/cold-fixture.html".equals(values.getString(3)));
        check(activity.guestCalls.get()==before+2 && h.reads==reads && h.unwraps==unwraps && h.checks==checks);
    }
    @Override public void onStart(){
        Bundle out=new Bundle();String step="host";ColdPackagedFixtureActivity activity=null;
        try{
            Host h=new Host(getTargetContext().getNoBackupFilesDir());
            step="local-webview";Intent i=new Intent(getTargetContext(),ColdPackagedFixtureActivity.class);i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            activity=(ColdPackagedFixtureActivity)startActivitySync(i);guest(activity,h);
            step="cold-denial";check(h.restore("no-witness")==null&&h.reads==0&&h.unwraps==0);
            if("write".equals(phase)){step="write";h.write();check(h.file.isFile()&&h.nativeProvider.exists());}
            else {
                step="restart-denials";check(h.file.isFile()&&h.nativeProvider.exists());
                for(String mode:new String[]{"stale-identity","stale-echo","stale-witness","expired","wrong-account","wrong-origin","wrong-session"})
                    check(h.restore(mode)==null&&h.reads==0&&h.unwraps==0);
                step="authorized-host";byte[] opened=h.restore("valid");check(Arrays.equals(opened,vector())&&h.reads==1&&h.unwraps==1);Arrays.fill(opened,(byte)0);
                guest(activity,h);
                step="postcheck-purge";check(h.restore("post-revoked")==null&&h.reads==2&&h.unwraps==2&&!h.file.exists()&&!h.nativeProvider.exists());
                check(h.restore("valid")==null&&h.restore("revoked")==null&&h.reads==2&&h.unwraps==2);
                guest(activity,h);
            }
            out.putString("cold-packaged-android","PASS-"+phase);out.putString("cold-packaged-pid",Integer.toString(android.os.Process.myPid()));
            out.putString("cold-packaged-api",api);
            ColdPackagedFixtureActivity owned=activity;runOnMainSync(owned::finish);activity=null;\n            finish(Activity.RESULT_OK,out);
        }catch(Exception e){out.putString("cold-packaged-android","FAILED");out.putString("cold-packaged-stage",step);finish(Activity.RESULT_CANCELED,out);}
        finally{if(activity!=null){ColdPackagedFixtureActivity owned=activity;runOnMainSync(owned::finish);}}
    }
}
