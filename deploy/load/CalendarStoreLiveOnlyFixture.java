package games.friendlyfire.phara;

import java.io.File;
import java.io.IOException;

/** Test-only pure Java store authorization (not AndroidKeyStore/provider proof). */
public final class CalendarStoreLiveOnlyFixture {
    private static void need(boolean b){if(!b)throw new AssertionError();}
    private static void deny(Work work)throws Exception{try{work.run();throw new AssertionError();}catch(IOException expected){}}
    private interface Work{void run()throws Exception;}
    public static void main(String[] args)throws Exception{
        File base=new File(args[0]);need(base.isDirectory()&&base.list().length==0);
        final String[] cookie={"synthetic-a"};final CalendarStore.Answer[] answer={CalendarStore.Answer.account(7,"scope",3600)};
        CalendarStore.Page page=new CalendarStore.Page(){public String origin(){return "https://synthetic.example";}public String profile(){return "synthetic-profile";}public String cookie(){return cookie[0];}};
        CalendarStore.Cipher mock=new CalendarStore.Cipher(){public byte[] seal(String id,byte[] plain){return plain.clone();}public byte[] open(String id,byte[] data){return data.clone();}public void forget(String id){}};
        CalendarStore store=new CalendarStore(base,mock,(o,c)->answer[0],()->1800000000000L);
        need(store.open(page).online&&store.save(page,7,0,"synthetic-pending")==1);
        cookie[0]=null;need(store.open(page)==null);deny(()->store.load(page,7));deny(()->store.save(page,7,1,"new"));
        cookie[0]="synthetic-a";
        for(CalendarStore.Answer a:new CalendarStore.Answer[]{null,CalendarStore.Answer.denied(),CalendarStore.Answer.unsupported(),CalendarStore.Answer.account(8,"scope",3600),CalendarStore.Answer.account(7,"foreign",3600)}){answer[0]=a;need(store.open(page)==null);deny(()->store.load(page,7));deny(()->store.save(page,7,1,"new"));}
        answer[0]=CalendarStore.Answer.account(7,"scope",3600);need(store.open(page).data.equals("synthetic-pending"));need(store.purge(page.origin(),page.profile()));deny(()->store.load(page,7));
        System.out.println("PASS pure Java Calendar live authorization and pending-data preservation; no Android runtime or offline claim");
    }
}
