package games.friendlyfire.phara;

import android.app.Activity;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.webkit.CookieManager;
import androidx.webkit.JavaScriptReplyProxy;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.CookieHandler;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.util.Arrays;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.BooleanSupplier;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import javax.net.ssl.HttpsURLConnection;
import org.json.JSONObject;

/** The device side of the calendar copy: the key, the account check and the page messages. */
final class CalendarBridge {
    private static final boolean CALENDAR_NATIVE_APPROVED=false;
    private static final String PREFIX="phara-calendar-v1-";
    private final Activity activity;
    private final ExecutorService executor=Executors.newFixedThreadPool(2);
    private final CalendarStore store;

    CalendarBridge(Activity activity){this.activity=activity;store=new CalendarStore(activity.getNoBackupFilesDir(),new Keys(),CalendarBridge::check,System::currentTimeMillis);}

    boolean purge(String origin,String profile){return store.purge(origin,profile);}
    void close(){executor.shutdown();}

    void handle(String origin,String profile,CookieManager cookies,BooleanSupplier alive,String data,JavaScriptReplyProxy reply){
        if(!CALENDAR_NATIVE_APPROVED||executor.isShutdown()||data==null||data.length()>2*CalendarStore.MAX_DATA+256)return;
        CalendarStore.Page page=new CalendarStore.Page(){
            @Override public String origin(){return origin;}
            @Override public String profile(){return profile;}
            @Override public String cookie() throws IOException {if(!alive.getAsBoolean())throw new IOException("calendar-stale");return NativeProtocol.sessionCookie(cookies.getCookie(origin));}
        };
        executor.execute(()->{
            JSONObject answer=new JSONObject();
            try{
                JSONObject request=new JSONObject(data);String action=request.getString("action");answer.put("id",request.getString("id"));
                try{answer.put("result",result(page,action,request));}
                catch(Exception failed){String code=failed.getMessage();answer.put("error",code!=null&&code.startsWith("calendar-")?code:"calendar-unavailable");}
            }catch(Exception rejected){return;}
            activity.runOnUiThread(()->{if(alive.getAsBoolean())try{reply.postMessage(answer.toString());}catch(Exception ignored){}});
        });
    }

    private JSONObject result(CalendarStore.Page page,String action,JSONObject request) throws Exception {
        if("open".equals(action)){
            CalendarStore.Copy copy=store.open(page);
            if(copy==null)return new JSONObject().put("state","locked");
            return new JSONObject().put("state",copy.online?"online":"offline").put("accountId",copy.accountId).put("revision",copy.revision).put("data",copy.data==null?JSONObject.NULL:copy.data).put("until",copy.until);
        }
        if("load".equals(action)){
            CalendarStore.Copy copy=store.load(page,request.getLong("accountId"));
            return new JSONObject().put("revision",copy.revision).put("data",copy.data==null?JSONObject.NULL:copy.data);
        }
        if(!"save".equals(action))throw new IOException("calendar-unavailable");
        long revision=store.save(page,request.getLong("accountId"),request.getLong("revision"),request.getString("data"));
        return new JSONObject().put("saved",revision>=0);
    }

    private static CalendarStore.Answer check(String origin,String cookie){
        try{
            if(CookieHandler.getDefault()!=null)return null;
            HttpsURLConnection c=(HttpsURLConnection)new URL(origin+"/api/calendar/offline").openConnection();
            try{
                c.setInstanceFollowRedirects(false);c.setUseCaches(false);c.setConnectTimeout(5000);c.setReadTimeout(5000);
                c.setRequestProperty("Cache-Control","no-store");if(cookie!=null)c.setRequestProperty("Cookie",cookie);
                int status=c.getResponseCode();
                if(status==401||status==403)return CalendarStore.Answer.denied();
                if(status==429||status>=500||status>=300&&status<400)return null;
                if(status!=200)return CalendarStore.Answer.unsupported();
                try(InputStream in=c.getInputStream();ByteArrayOutputStream out=new ByteArrayOutputStream()){
                    byte[] chunk=new byte[1024];int n;
                    while((n=in.read(chunk))!=-1){if(out.size()+n>4096)return null;out.write(chunk,0,n);}
                    JSONObject value=new JSONObject(new String(out.toByteArray(),StandardCharsets.UTF_8));
                    long account=value.getLong("accountId"),seconds=value.getLong("offlineSeconds");
                    return account>0&&seconds>0?CalendarStore.Answer.account(account,value.getString("serverScope"),seconds):null;
                }
            }finally{c.disconnect();}
        }catch(Exception unreachable){return null;}
    }

    /** One AndroidKeyStore key for each server profile. */
    private static final class Keys implements CalendarStore.Cipher {
        private KeyStore keys() throws Exception {KeyStore store=KeyStore.getInstance("AndroidKeyStore");store.load(null);return store;}
        private javax.crypto.Cipher cipher() throws Exception {return javax.crypto.Cipher.getInstance("AES/GCM/NoPadding");}
        @Override public byte[] seal(String id,byte[] plain) throws Exception {
            SecretKey key=(SecretKey)keys().getKey(PREFIX+id,null);
            if(key==null){
                KeyGenerator generator=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore");
                generator.init(new KeyGenParameterSpec.Builder(PREFIX+id,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());
                key=generator.generateKey();
            }
            javax.crypto.Cipher cipher=cipher();cipher.init(javax.crypto.Cipher.ENCRYPT_MODE,key);cipher.updateAAD(id.getBytes(StandardCharsets.UTF_8));
            byte[] iv=cipher.getIV(),sealed=cipher.doFinal(plain),result=Arrays.copyOf(iv,iv.length+sealed.length);
            if(iv.length!=12)throw new IOException("calendar-unavailable");
            System.arraycopy(sealed,0,result,iv.length,sealed.length);return result;
        }
        @Override public byte[] open(String id,byte[] sealed) throws Exception {
            javax.crypto.Cipher cipher=cipher();cipher.init(javax.crypto.Cipher.DECRYPT_MODE,(SecretKey)keys().getKey(PREFIX+id,null),new GCMParameterSpec(128,sealed,0,12));
            cipher.updateAAD(id.getBytes(StandardCharsets.UTF_8));return cipher.doFinal(sealed,12,sealed.length-12);
        }
        @Override public void forget(String id) throws Exception {keys().deleteEntry(PREFIX+id);}
    }
}
