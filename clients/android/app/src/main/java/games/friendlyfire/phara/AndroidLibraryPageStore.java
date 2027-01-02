package games.friendlyfire.phara;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;
import java.io.*;
import java.nio.file.Files;
import java.security.KeyStore;
import java.util.*;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;

/** Dedicated no-backup, app-private AndroidKeyStore cache. Independent bounded library namespace. */
final class AndroidLibraryPageStore implements LibraryPageRepresentation.Store {
    private static final String PREFIX="phara-library-page-v1-";
    private final File root;
    AndroidLibraryPageStore(Context context) throws IOException {
        File base=context.getNoBackupFilesDir().getCanonicalFile();if(!base.isDirectory()||Files.isSymbolicLink(base.toPath()))throw new IOException("cache-dir");root=new File(base,"library-page-representation-v1").getAbsoluteFile();if(!root.mkdir()&&!root.isDirectory())throw new IOException("cache-dir");checkRoot();
    }
    private void checkRoot() throws IOException {if(!root.isDirectory()||Files.isSymbolicLink(root.toPath())||!root.getCanonicalFile().equals(root))throw new IOException("cache-dir");}
    private File file(String id) throws IOException {if(id==null||!id.matches("[a-f0-9]{64}"))throw new IOException("cache-key");checkRoot();File f=new File(root,id+".pcc");for(File x:new File[]{f,new File(f.getPath()+".new"),new File(f.getPath()+".bak")})if(Files.isSymbolicLink(x.toPath())||x.exists()&&(!x.isFile()||!x.getCanonicalFile().equals(x)||x.length()>LibraryPageRepresentation.MAX_FILE))throw new IOException("cache-file");return f;}
    private KeyStore keyStore() throws Exception {KeyStore ks=KeyStore.getInstance("AndroidKeyStore");ks.load(null);return ks;}
    private SecretKey key(String id,boolean create) throws Exception {
        String alias=PREFIX+id;KeyStore ks=keyStore();java.security.Key key=ks.getKey(alias,null);
        if(key instanceof SecretKey){if(key.getEncoded()!=null||!"AES".equals(key.getAlgorithm()))throw new IllegalStateException("cache-key");return (SecretKey)key;}
        if(key!=null||!create)return null;
        KeyGenerator g=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore");g.init(new KeyGenParameterSpec.Builder(alias,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setRandomizedEncryptionRequired(true).build());SecretKey created=g.generateKey();if(created.getEncoded()!=null)throw new IllegalStateException("cache-key");return created;
    }
    private List<LibraryPageRepresentation.Slot> inventory() throws IOException {
        checkRoot();File[] entries=root.listFiles();if(entries==null)throw new IOException("cache-dir");Set<String> ids=new HashSet<>();for(File f:entries){String name=f.getName();if(!name.matches("[a-f0-9]{64}\\.pcc(?:\\.new|\\.bak)?"))throw new IOException("cache-file");String id=name.substring(0,64);file(id);ids.add(id);}
        if(ids.size()>LibraryPageRepresentation.MAX_RECORDS)throw new IOException("cache-quota");List<LibraryPageRepresentation.Slot> result=new ArrayList<>();for(String id:ids){File f=file(id);result.add(new LibraryPageRepresentation.Slot(id,Math.max(0,Math.max(f.lastModified(),new File(f.getPath()+".bak").lastModified()))));}return result;
    }
    private void removeId(String id) throws Exception {File f=file(id);KeyStore ks=keyStore();ks.deleteEntry(PREFIX+id);new AtomicFile(f).delete();}
    @Override public synchronized LibraryPageRepresentation.Record read(LibraryPageRepresentation.Scope scope){try{inventory();File f=file(scope.id());SecretKey key=key(scope.id(),false);if(key==null)return null;AtomicFile a=new AtomicFile(f);byte[] bytes;try(FileInputStream in=a.openRead();ByteArrayOutputStream out=new ByteArrayOutputStream()){byte[] chunk=new byte[8192];int n;while((n=in.read(chunk))!=-1){if(out.size()+n>LibraryPageRepresentation.MAX_FILE)throw new IOException("cache-file");out.write(chunk,0,n);}bytes=out.toByteArray();}return LibraryPageRepresentation.open(scope,key,bytes);}catch(Exception denied){return null;}}
    @Override public synchronized boolean write(LibraryPageRepresentation.Scope scope,LibraryPageRepresentation.Record record,Runnable current){AtomicFile a=null;FileOutputStream stream=null;try{current.run();String id=scope.id();String victim=LibraryPageRepresentation.eviction(inventory(),id);if(victim!=null){current.run();removeId(victim);}File f=file(id);SecretKey key=key(id,true);byte[] bytes=LibraryPageRepresentation.seal(scope,key,record);if(bytes.length>LibraryPageRepresentation.MAX_FILE)return false;current.run();a=new AtomicFile(f);stream=a.startWrite();stream.write(bytes);current.run();a.finishWrite(stream);stream=null;try{current.run();}catch(Exception stale){removeId(id);return false;}return true;}catch(Exception denied){if(a!=null&&stream!=null)a.failWrite(stream);return false;}}
    @Override public synchronized void touch(LibraryPageRepresentation.Scope scope,Runnable current){try{current.run();File f=file(scope.id());if(f.isFile())f.setLastModified(System.currentTimeMillis());current.run();}catch(Exception ignored){}}
    /** Conservative bounded purge across all opaque slots on logout/profile deletion. */
    @Override public synchronized boolean invalidateAll(){try{KeyStore ks=keyStore();for(String alias:java.util.Collections.list(ks.aliases()))if(alias.matches(PREFIX+"[a-f0-9]{64}"))ks.deleteEntry(alias);for(LibraryPageRepresentation.Slot slot:inventory())new AtomicFile(file(slot.id)).delete();return true;}catch(Exception denied){return false;}}
    @Override public synchronized void remove(LibraryPageRepresentation.Scope scope){try{inventory();removeId(scope.id());}catch(Exception ignored){/* no local data release */}}
}
