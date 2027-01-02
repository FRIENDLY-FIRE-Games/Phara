package games.friendlyfire.phara;

import java.nio.file.*;
import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.util.*;
import javax.crypto.SecretKey;
import javax.crypto.spec.SecretKeySpec;

/** Standalone JDK synthetic fixture; no Android runtime or real KeyStore. */
public final class TaskPageCacheSyntheticReview {
    private static final String ORIGIN="https://fixture.invalid:8443",INSTANCE="11111111-1111-4111-8111-111111111111",PROFILE="phara-22222222-2222-4222-8222-222222222222",TAB="33333333-3333-4333-8333-333333333333",COOKIE="__Host-phara_session="+"A".repeat(43);
    private static final byte[] BODY="{\"role\":\"reader\",\"tasks\":[{\"title\":\"Synthetic task\"}]}".getBytes(StandardCharsets.UTF_8);
    private static void require(boolean value,String what){if(!value)throw new AssertionError(what);}
    private static TaskPageRepresentation.Scope scope(String origin,long account,long space){return new TaskPageRepresentation.Scope(origin,INSTANCE,PROFILE,account,space);}
    private static final TaskPageLiveBroker.Validator VALIDATOR=new TaskPageLiveBroker.Validator(){public String memberRole(byte[] bytes){if(!Arrays.equals(bytes,BODY))throw new IllegalArgumentException();return "reader";}public String currentServerScope(byte[] bytes,long account){if(account!=7||!Arrays.equals(bytes,new byte[]{7}))throw new IllegalArgumentException();return INSTANCE;}};
    private static final class SyntheticFiles implements TaskPageRepresentation.Store {
        final Path root;final Map<String,SecretKey> keys=new HashMap<>();final Map<String,Long> lru=new HashMap<>();long tick;
        SyntheticFiles(Path root){this.root=root;}
        Path file(TaskPageRepresentation.Scope scope){return root.resolve(scope.id()+".pcc");}
        public TaskPageRepresentation.Record read(TaskPageRepresentation.Scope s){try{return TaskPageRepresentation.open(s,keys.get(s.id()),Files.readAllBytes(file(s)));}catch(Exception e){return null;}}
        public boolean write(TaskPageRepresentation.Scope s,TaskPageRepresentation.Record r,Runnable current){Path stage=null;try{current.run();List<TaskPageRepresentation.Slot> slots=new ArrayList<>();lru.forEach((id,at)->slots.add(new TaskPageRepresentation.Slot(id,at)));String victim=TaskPageRepresentation.eviction(slots,s.id());if(victim!=null){Files.delete(root.resolve(victim+".pcc"));keys.remove(victim);lru.remove(victim);}SecretKey key=keys.computeIfAbsent(s.id(),id->{byte[] bytes=new byte[32];new SecureRandom().nextBytes(bytes);return new SecretKeySpec(bytes,"AES");});stage=Files.createTempFile(root,"sealed-",".tmp");Files.write(stage,TaskPageRepresentation.seal(s,key,r));current.run();Files.move(stage,file(s),StandardCopyOption.ATOMIC_MOVE,StandardCopyOption.REPLACE_EXISTING);lru.put(s.id(),++tick);current.run();return true;}catch(Exception e){return false;}finally{try{if(stage!=null)Files.deleteIfExists(stage);}catch(Exception e){throw new AssertionError(e);}}}
        public void remove(TaskPageRepresentation.Scope s){try{Files.deleteIfExists(file(s));keys.remove(s.id());lru.remove(s.id());}catch(Exception e){throw new AssertionError(e);}}
        public void touch(TaskPageRepresentation.Scope s,Runnable current){current.run();lru.put(s.id(),++tick);}
    }
    private static final class Host implements TaskPageLiveBroker.Host {
        final Object identity=new Object();long generation;String cookie=COOKIE;String origin=ORIGIN;long space=7;
        public TaskPageLiveBroker.Binding capture(){return new TaskPageLiveBroker.Binding(origin,PROFILE,TAB,origin+"/?space="+space,7,space,generation,identity);}
        public String cookie(TaskPageLiveBroker.Binding b){return cookie;}
    }
    public static void run(Path root) throws Exception {
        TaskPageRepresentation.Scope s=scope(ORIGIN,7,7),other=scope("https://fixture.invalid:8444",7,7);require(!s.id().equals(other.id()),"port scope");require(!s.id().equals(scope(ORIGIN,8,7).id()),"account scope");require(!s.id().equals(scope(ORIGIN,7,8).id()),"space scope");
        TaskPageRepresentation.Record record=new TaskPageRepresentation.Record(TaskPageRepresentation.exactTag(s,"reader",BODY),BODY);byte[] keyBytes=new byte[32];new SecureRandom().nextBytes(keyBytes);SecretKey key=new SecretKeySpec(keyBytes,"AES");byte[] sealed=TaskPageRepresentation.seal(s,key,record),sealed2=TaskPageRepresentation.seal(s,key,record);require(!Arrays.equals(Arrays.copyOfRange(sealed,4,16),Arrays.copyOfRange(sealed2,4,16)),"fresh nonce");require(!new String(sealed,StandardCharsets.ISO_8859_1).contains("Synthetic task"),"no plaintext");require(Arrays.equals(TaskPageRepresentation.open(s,key,sealed).body,BODY),"actual crypto roundtrip");try{TaskPageRepresentation.open(other,key,sealed);throw new AssertionError("cross AAD");}catch(java.security.GeneralSecurityException expected){}sealed[sealed.length-1]^=1;try{TaskPageRepresentation.open(s,key,sealed);throw new AssertionError("tamper");}catch(java.security.GeneralSecurityException expected){}
        SyntheticFiles store=new SyntheticFiles(root);Host host=new Host();int[] full={0},matched={0};boolean[] deny={false},stale={false},malformed={false},offline={false};TaskPageLiveBroker.Transport transport=(binding,cookie,session,opt,old)->{require(COOKIE.equals(cookie),"exact cookie");if(offline[0])throw new IllegalStateException("offline");if(session)return new TaskPageLiveBroker.Reply(200,null,null,new byte[]{7});if(stale[0])host.generation++;if(deny[0])return new TaskPageLiveBroker.Reply(403,null,null,null);String tag=TaskPageRepresentation.exactTag(s,"reader",BODY);if(opt&&malformed[0])return new TaskPageLiveBroker.Reply(304,"\"phara-task-page-v1-"+"a".repeat(64)+"\"","no-store",null);if(tag.equals(old)){matched[0]++;return new TaskPageLiveBroker.Reply(304,tag,"no-store",null);}full[0]++;byte[] body=Arrays.copyOf(BODY,BODY.length+1);body[BODY.length]='\n';return new TaskPageLiveBroker.Reply(200,opt?tag:null,"no-store",body);};
        TaskPageLiveBroker b=new TaskPageLiveBroker(host,VALIDATOR,transport,store);require(!b.read().reused&&full[0]==1,"live full persisted");require(new TaskPageLiveBroker(host,VALIDATOR,transport,store).read().reused&&matched[0]==1,"live restart 304");offline[0]=true;require(b.read()==null,"offline denied");offline[0]=false;stale[0]=true;require(b.read()==null,"stale denied");stale[0]=false;malformed[0]=true;require(!b.read().reused&&store.read(s)==null,"wrong 304 ordinary fallback");malformed[0]=false;require(!b.read().reused,"fresh full");deny[0]=true;require(b.read()==null&&store.read(s)==null,"denied purge");deny[0]=false;
        for(int i=1;i<=8;i++){TaskPageRepresentation.Scope each=scope(ORIGIN,7,i);require(store.write(each,new TaskPageRepresentation.Record(TaskPageRepresentation.exactTag(each,"reader",BODY),BODY),()->{}),"bounded write");}store.touch(s,()->{});TaskPageRepresentation.Scope ninth=scope(ORIGIN,7,9);require(store.write(ninth,new TaskPageRepresentation.Record(TaskPageRepresentation.exactTag(ninth,"reader",BODY),BODY),()->{}),"LRU new write");require(store.lru.size()==8&&store.read(s)!=null&&store.read(scope(ORIGIN,7,1))==null,"LRU complete eviction");require(!TaskPageLiveBroker.APPROVED,"default off");
        System.out.println("PASS scoped AEAD/nonce/tamper + actual synthetic atomic files, live 200/304 restart, denial/stale/offline/fallback and LRU cap");
    }
    public static void main(String[] args) throws Exception {if(args.length!=1)throw new IllegalArgumentException("explicit scratch parent");Path parent=Path.of(args[0]).toRealPath();Path root=Files.createTempDirectory(parent,"android-task-cache-test-");try{run(root);}finally{if(!root.toRealPath().getParent().equals(parent))throw new IllegalStateException();try(java.util.stream.Stream<Path> files=Files.walk(root)){for(Path p:files.sorted(Comparator.reverseOrder()).toArray(Path[]::new))Files.delete(p);}}}
}
