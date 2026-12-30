package games.friendlyfire.phara;
import org.junit.Test;
import static org.junit.Assert.*;
public class TopTabWidthTest {
 @Test public void boundedDpPreferenceAndEqualPhysicalGeometry(){
  assertEquals(120,TopTabWidth.DEFAULT);assertEquals(100,TopTabWidth.parse(100));assertEquals(240,TopTabWidth.parse(240L));assertEquals(0,TopTabWidth.parse(99));assertEquals(0,TopTabWidth.parse(241));assertEquals(0,TopTabWidth.parse("120"));assertEquals(0,TopTabWidth.parse(120.0));
  TopTabWidth.Layout wide=TopTabWidth.layout(2,240,220,900,16);assertEquals(240,wide.width);assertEquals(496,wide.strip);assertFalse(wide.overflow);
  TopTabWidth.Layout shrink=TopTabWidth.layout(3,360,220,760,16);assertEquals(248,shrink.width);assertEquals(760,shrink.strip);assertFalse(shrink.overflow);
  TopTabWidth.Layout overflow=TopTabWidth.layout(3,240,220,640,16);assertEquals(220,overflow.width);assertEquals(640,overflow.strip);assertTrue(overflow.overflow);
  TopTabWidth.Layout physical=TopTabWidth.layout(1,200,230,500,16);assertEquals(230,physical.width);assertEquals(246,physical.strip);assertFalse(physical.overflow);
 }
}
