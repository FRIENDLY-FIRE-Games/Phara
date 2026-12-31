package games.friendlyfire.phara;

import org.junit.Test;
import java.util.Arrays;
import java.util.List;
import static org.junit.Assert.*;

public class TopTabDragOrderTest {
    private final List<String> ids=Arrays.asList("a","b","c");
    private final List<TopTabDragOrder.Slot> slots=Arrays.asList(new TopTabDragOrder.Slot("a",0,100),new TopTabDragOrder.Slot("b",100,200),new TopTabDragOrder.Slot("c",200,300));
    @Test public void actualInsertionOnlyForChangedOrder(){
        assertNull(TopTabDragOrder.target(ids,slots,"b",160,20,0,0,300,44));
        TopTabDragOrder.Target first=TopTabDragOrder.target(ids,slots,"b",10,20,0,0,300,44);assertNotNull(first);assertEquals("a",first.before);assertEquals(0,first.line);assertEquals(Arrays.asList("b","a","c"),TopTabDragOrder.move(ids,ids,"b",first.before));
        TopTabDragOrder.Target last=TopTabDragOrder.target(ids,slots,"a",280,20,0,0,300,44);assertNotNull(last);assertNull(last.before);assertEquals(300,last.line);assertEquals(Arrays.asList("b","c","a"),TopTabDragOrder.move(ids,ids,"a",last.before));
        assertNull(TopTabDragOrder.target(ids,slots,"a",300,20,0,0,300,44));assertNull(TopTabDragOrder.target(ids,slots,"a",280,45,0,0,300,44));assertNull(TopTabDragOrder.target(ids,slots,"a",280,20,0,0,290,44));
    }
    @Test public void staleMalformedAndHiddenTargetsFailClosed(){
        assertNull(TopTabDragOrder.move(ids,Arrays.asList("b","a","c"),"a",null));assertNull(TopTabDragOrder.move(ids,ids,"a","foreign"));assertNull(TopTabDragOrder.move(ids,ids,"foreign",null));assertNull(TopTabDragOrder.move(ids,ids,"a","a"));assertNull(TopTabDragOrder.move(ids,ids,"a","b"));assertNull(TopTabDragOrder.move(Arrays.asList("a","a"),Arrays.asList("a","a"),"a",null));
        assertNull(TopTabDragOrder.target(ids,slots.subList(0,2),"a",180,20,0,0,300,44));assertNull(TopTabDragOrder.target(ids,slots,"a",Float.NaN,20,0,0,300,44));assertNull(TopTabDragOrder.target(ids,slots,"b",10,20,5,0,300,44));
    }
}
