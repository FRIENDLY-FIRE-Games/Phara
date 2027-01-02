package games.friendlyfire.phara;

import static org.junit.Assert.*;

import java.io.IOException;
import org.junit.Rule;
import org.junit.Test;
import org.junit.rules.TemporaryFolder;

public final class CalendarStoreTest {
    @Rule public TemporaryFolder temp=new TemporaryFolder();
    private static final long WEEK=7L*24*3600*1000;
    private long now=1_000_000_000L;
    private CalendarStore.Answer answer=CalendarStore.Answer.account(7,"scope",30L*24*3600);
    private String cookie="session-a";
    private Runnable during=()->{};
    private final CalendarStore.Page page=new CalendarStore.Page(){
        @Override public String origin(){return "https://phara.example";}
        @Override public String profile(){return "profile-1";}
        @Override public String cookie(){return cookie;}
    };
    private static final CalendarStore.Cipher CIPHER=new CalendarStore.Cipher(){
        private byte[] flip(byte[] value){byte[] result=value.clone();for(int i=0;i<result.length;i++)result[i]^=0x5a;return result;}
        @Override public byte[] seal(String id,byte[] plain){return flip(plain);}
        @Override public byte[] open(String id,byte[] sealed){return flip(sealed);}
        @Override public void forget(String id){}
    };

    private CalendarStore store(){
        return new CalendarStore(temp.getRoot(),CIPHER,(origin,asked)->{during.run();return answer;},()->now);
    }

    @Test public void copyRequiresLiveSessionAndRejectsAbsentCookie() throws Exception {
        CalendarStore store=store();
        assertTrue(store.open(page).online);
        assertEquals(1,store.save(page,7,0,"события"));
        answer=null;cookie=null;now+=WEEK-1;
        assertNull(store().open(page));
        assertThrows(IOException.class,()->store.load(page,7));
        assertThrows(IOException.class,()->store.save(page,7,1,"no"));
        answer=CalendarStore.Answer.account(7,"scope",3600);cookie="session-a";
        CalendarStore.Copy copy=store.open(page);
        assertTrue(copy.online);assertEquals("события",copy.data);assertEquals(1,copy.revision);
        answer=null;
        now+=1;
        assertNull(store.open(page));
        assertThrows(IOException.class,()->store.load(page,7));
    }

    @Test public void refusalLocksUntilTheSameAccountIsConfirmed() throws Exception {
        CalendarStore store=store();
        store.open(page);store.save(page,7,0,"unsent");
        answer=CalendarStore.Answer.denied();
        assertNull(store.open(page));
        answer=null;
        assertNull(store.open(page));
        answer=CalendarStore.Answer.account(7,"scope",3600);
        assertEquals("unsent",store.open(page).data);
    }

    @Test public void anotherSessionOrAccountGetsNothing() throws Exception {
        CalendarStore store=store();
        store.open(page);store.save(page,7,0,"private");
        answer=null;cookie="session-b";
        assertNull(store.open(page));
        assertThrows(IOException.class,()->store.load(page,7));
        answer=CalendarStore.Answer.account(8,"scope",3600);
        assertNull(store.open(page));
        assertThrows(IOException.class,()->store.load(page,8));
        answer=CalendarStore.Answer.account(7,"scope",3600);
        assertEquals("private",store.open(page).data);
    }

    @Test public void directReadsAndWritesNeedCurrentServer() throws Exception {
        CalendarStore store=store();store.open(page);store.save(page,7,0,"pending");
        for(CalendarStore.Answer denied:new CalendarStore.Answer[]{null,CalendarStore.Answer.denied(),CalendarStore.Answer.unsupported(),CalendarStore.Answer.account(8,"scope",3600),CalendarStore.Answer.account(7,"different",3600)}){
            answer=denied;assertThrows(IOException.class,()->store.load(page,7));assertThrows(IOException.class,()->store.save(page,7,1,"no"));
        }
        answer=CalendarStore.Answer.account(7,"scope",3600);assertEquals("pending",store.open(page).data);
    }

    @Test public void staleWritesAreRefusedAndPurgeRemovesTheCopy() throws Exception {
        CalendarStore store=store();
        store.open(page);
        assertEquals(1,store.save(page,7,0,"first"));
        assertEquals(-1,store.save(page,7,0,"second"));
        during=()->cookie="session-b";
        assertThrows(IOException.class,()->store.open(page));
        during=()->store.purge(page.origin(),page.profile());
        assertThrows(IOException.class,()->store.open(page));
        during=()->{};answer=null;
        assertNull(store.open(page));
    }
}
