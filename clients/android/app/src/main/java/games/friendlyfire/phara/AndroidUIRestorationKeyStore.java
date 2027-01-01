package games.friendlyfire.phara;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import java.io.IOException;
import java.nio.file.*;
import java.security.KeyStore;
import java.util.Arrays;
import java.util.function.Supplier;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import static java.nio.file.LinkOption.NOFOLLOW_LINKS;

/** AndroidKeyStore only; not instantiated by current Activity/Application or any bridge. */
final class AndroidUIRestorationKeyStore implements AndroidUIRestorationStore.Protector {
    private static final String PROVIDER="AndroidKeyStore",MODE="AES/GCM/NoPadding";
    private final String alias;
    AndroidUIRestorationKeyStore(AndroidUIRestorationStore.Key owner)throws Exception{alias="phara.private-ui-restoration.v2."+owner.ownerId();}
    private static KeyStore keys()throws Exception{KeyStore ks=KeyStore.getInstance(PROVIDER);ks.load(null);return ks;}
    private SecretKey key(boolean create)throws Exception{KeyStore ks=keys();if(!ks.containsAlias(alias)){if(!create)throw new IOException();KeyGenerator gen=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,PROVIDER);gen.init(new KeyGenParameterSpec.Builder(alias,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setRandomizedEncryptionRequired(true).build());return gen.generateKey();}java.security.Key key=ks.getKey(alias,null);if(!(key instanceof SecretKey)||!"AES".equalsIgnoreCase(key.getAlgorithm())||key.getEncoded()!=null)throw new IOException();return (SecretKey)key;}
    @Override public byte[] seal(byte[] aad,byte[] plain)throws Exception{if(plain==null||plain.length<1||plain.length>AndroidUIRestorationStore.MAX_PLAIN)throw new IOException();Cipher c=Cipher.getInstance(MODE);c.init(Cipher.ENCRYPT_MODE,key(true));byte[] iv=c.getIV();if(iv==null||iv.length!=12)throw new IOException();c.updateAAD(aad);byte[] encoded=c.doFinal(plain),out=new byte[1+iv.length+encoded.length];out[0]=AndroidUIRestorationStore.SCHEMA;System.arraycopy(iv,0,out,1,iv.length);System.arraycopy(encoded,0,out,13,encoded.length);return out;}
    @Override public byte[] open(byte[] aad,byte[] envelope)throws Exception{if(envelope==null||envelope.length<30||envelope.length>AndroidUIRestorationStore.MAX_PLAIN+29||envelope[0]!=AndroidUIRestorationStore.SCHEMA)throw new IOException();Cipher c=Cipher.getInstance(MODE);c.init(Cipher.DECRYPT_MODE,key(false),new GCMParameterSpec(128,Arrays.copyOfRange(envelope,1,13)));c.updateAAD(aad);return c.doFinal(envelope,13,envelope.length-13);}
    @Override public void destroy()throws Exception{KeyStore ks=keys();if(ks.containsAlias(alias))ks.deleteEntry(alias);if(ks.containsAlias(alias))throw new IOException();}
    private static void privateDirectory(Path dir)throws Exception{try{Files.createDirectory(dir);}catch(FileAlreadyExistsException ignored){}if(!Files.isDirectory(dir,NOFOLLOW_LINKS)||!dir.toRealPath().equals(dir))throw new IOException();}
    /** Future trusted host only: fixed app-private, no-backup directory; never external storage or renderer path. */
    static AndroidUIRestorationStore create(Context context,AndroidUIRestorationStore.Key owner,Supplier<AndroidUIRestorationStore.Authority> source)throws Exception{Path base=context.getNoBackupFilesDir().getCanonicalFile().toPath();if(!Files.isDirectory(base,NOFOLLOW_LINKS))throw new IOException();Path vaults=base.resolve(AndroidUIRestorationStore.DIRECTORY);privateDirectory(vaults);Path dir=vaults.resolve(owner.ownerId());privateDirectory(dir);return new AndroidUIRestorationStore(dir,owner,new AndroidUIRestorationKeyStore(owner),source);}
}