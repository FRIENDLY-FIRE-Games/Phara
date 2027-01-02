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

/** Dedicated noBackup + non-exportable KeyStore; no shared task keys or files. */
final class AndroidMessengerDiscussionPageStore implements MessengerDiscussionPageBroker.Store {
    private static final String PREFIX="phara-messenger-discussion-page-v1-";
    private final File root;
    AndroidMessengerDiscussionPageStore(Context c)throws IOException{
        File base=c.getNoBackupFilesDir().getCanonicalFile();
        if(!base.isDirectory()||Files.isSymbolicLink(base.toPath()))throw new IOException("discussion-root");
        root=new File(base,"messenger-discussion-page-v1").getAbsoluteFile();if(!root.mkdir()&&!root.isDirectory())throw new IOException("discussion-root");check();
    }
    private void check()throws IOException{if(!root.isDirectory()||!root.getCanonicalFile().equals(root)||Files.isSymbolicLink(root.toPath()))throw new IOException("discussion-root");}
    private File file(String id)throws IOException{
        check();if(id==null||!id.matches("[a-f0-9]{64}"))throw new IOException("discussion-id");
        File f=new File(root,id+".dpc");for(File x:new File[]{f,new File(f.getPath()+".new"),new File(f.getPath()+".bak")})if(Files.isSymbolicLink(x.toPath())||x.exists()&&(!x.isFile()||!x.getCanonicalFile().equals(x)||x.length()>MessengerDiscussionPageCrypto.MAXFILE))throw new IOException("discussion-file");return f;
    }
    private KeyStore ks()throws Exception{KeyStore k=KeyStore.getInstance("AndroidKeyStore");k.load(null);return k;}
    private SecretKey key(String id,boolean create)throws Exception{
        java.security.Key k=ks().getKey(PREFIX+id,null);if(k instanceof SecretKey){if(k.getEncoded()!=null||!"AES".equals(k.getAlgorithm()))throw new IOException();return (SecretKey)k;}
        if(k!=null||!create)return null;
        KeyGenerator g=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore");g.init(new KeyGenParameterSpec.Builder(PREFIX+id,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setRandomizedEncryptionRequired(true).build());SecretKey created=g.generateKey();if(created.getEncoded()!=null)throw new IOException();return created;
    }
    private List<TaskPageRepresentation.Slot> inventory()throws IOException{
        check();File[] entries=root.listFiles();if(entries==null)throw new IOException();Set<String> ids=new HashSet<>();
        for(File f:entries){if(!f.getName().matches("[a-f0-9]{64}\\.dpc(?:\\.new|\\.bak)?"))throw new IOException();String id=f.getName().substring(0,64);file(id);ids.add(id);}
        if(ids.size()>MessengerDiscussionPageCrypto.MAX_RECORDS)throw new IOException();List<TaskPageRepresentation.Slot> result=new ArrayList<>();
        for(String id:ids){File f=file(id);result.add(new TaskPageRepresentation.Slot(id,Math.max(0,Math.max(f.lastModified(),new File(f.getPath()+".bak").lastModified()))));}return result;
    }
    private void removeId(String id)throws Exception{File f=file(id);ks().deleteEntry(PREFIX+id);new AtomicFile(f).delete();}
    @Override public synchronized MessengerDiscussionPageCrypto.Record read(MessengerDiscussionPageCrypto.Scope s){
        try{inventory();SecretKey k=key(s.id(),false);if(k==null)return null;byte[] blob;try(InputStream in=new AtomicFile(file(s.id())).openRead();ByteArrayOutputStream o=new ByteArrayOutputStream()){byte[] b=new byte[8192];int n;while((n=in.read(b))!=-1){if(o.size()+n>MessengerDiscussionPageCrypto.MAXFILE)throw new IOException();o.write(b,0,n);}blob=o.toByteArray();}return MessengerDiscussionPageCrypto.open(s,k,blob);}catch(Exception e){remove(s);return null;}
    }
    @Override public synchronized boolean write(MessengerDiscussionPageCrypto.Scope s,MessengerDiscussionPageCrypto.Record bytes,Runnable current){
        FileOutputStream out=null;AtomicFile atomic=null;
        try{current.run();String id=s.id(),victim=TaskPageRepresentation.eviction(inventory(),id);if(victim!=null){current.run();removeId(victim);}File f=file(id);byte[] sealed=MessengerDiscussionPageCrypto.seal(s,key(id,true),bytes);current.run();atomic=new AtomicFile(f);out=atomic.startWrite();out.write(sealed);current.run();atomic.finishWrite(out);out=null;try{current.run();}catch(Exception e){removeId(id);return false;}return true;}catch(Exception e){if(atomic!=null&&out!=null)atomic.failWrite(out);return false;}
    }
    @Override public synchronized void remove(MessengerDiscussionPageCrypto.Scope s){try{removeId(s.id());}catch(Exception ignored){}}
    @Override public synchronized boolean invalidateAll(){
        try{KeyStore k=ks();for(String alias:Collections.list(k.aliases()))if(alias.matches(PREFIX+"[a-f0-9]{64}"))k.deleteEntry(alias);for(TaskPageRepresentation.Slot slot:inventory())new AtomicFile(file(slot.id)).delete();return true;}catch(Exception e){return false;}
    }
}
