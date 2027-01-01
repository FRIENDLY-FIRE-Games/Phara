package games.friendlyfire.phara;
import org.junit.Test;
import static org.junit.Assert.*;
public class TopBarContextPolicyTest {
 @Test public void menuScopeRejectsStaleServerTabAndGeneration(){
  TopBarContextPolicy.Scope opened=new TopBarContextPolicy.Scope("s","t",7,8);
  assertTrue(TopBarContextPolicy.current(opened,new TopBarContextPolicy.Scope("s","t",7,8),true));
  assertFalse(TopBarContextPolicy.current(opened,new TopBarContextPolicy.Scope("other","t",7,8),true));
  assertFalse(TopBarContextPolicy.current(opened,new TopBarContextPolicy.Scope("s","other",7,8),true));
  assertFalse(TopBarContextPolicy.current(opened,new TopBarContextPolicy.Scope("s","t",8,8),true));
  assertFalse(TopBarContextPolicy.current(opened,new TopBarContextPolicy.Scope("s","t",7,9),true));
  assertFalse(TopBarContextPolicy.current(opened,opened,false));
  TopBarContextPolicy.Scope startup=new TopBarContextPolicy.Scope(null,null,0,1);
  assertTrue(TopBarContextPolicy.current(startup,startup,true));
 }
 @Test public void oneRowReservesMenuPlusAndBothTabTouchTargets(){
  int available=TopBarContextPolicy.available(390,44,44);
  assertEquals(302,available);assertEquals(117,TopBarContextPolicy.minimumTabWidth(29,44,44));
  TopTabWidth.Layout wide=TopTabWidth.layout(2,120,117,available,8);
  assertEquals(120,wide.width);assertEquals(248,wide.strip);assertFalse(wide.overflow);
  TopTabWidth.Layout narrow=TopTabWidth.layout(3,120,117,available,8);
  assertEquals(117,narrow.width);assertEquals(302,narrow.strip);assertTrue(narrow.overflow);
  assertEquals(0,TopBarContextPolicy.available(70,44,44));
 }
 @Test public void zeroUnreadUsesFullLabelAndClosePositionDoesNotShift(){
  int tab=120,close=44,badge=29;
  assertEquals(76,TopBarContextPolicy.titleWidth(tab,close,badge,false));
  assertEquals(47,TopBarContextPolicy.titleWidth(tab,close,badge,true));
  assertEquals(76,TopBarContextPolicy.titleWidth(tab,close,badge,true)+badge);
  assertFalse(TopBarContextPolicy.titleClipped(60,TopBarContextPolicy.titleWidth(tab,close,badge,false)));
  assertTrue(TopBarContextPolicy.titleClipped(60,TopBarContextPolicy.titleWidth(tab,close,badge,true)));
  assertFalse(TopBarContextPolicy.titleClipped(47,47));assertFalse(TopBarContextPolicy.titleClipped(47.4f,47));
  assertTrue(TopBarContextPolicy.titleClipped(47.6f,47));
 }
 @Test public void popupFitsActualWindowInsets(){
  assertEquals(360,TopBarContextPolicy.popupWidth(400,8,360));
  assertEquals(284,TopBarContextPolicy.popupWidth(300,8,360));
  assertEquals(0,TopBarContextPolicy.popupWidth(10,8,360));
  assertEquals(448,TopBarContextPolicy.popupHeight(500,44,8,480));
  assertEquals(480,TopBarContextPolicy.popupHeight(800,44,8,480));
  assertEquals(0,TopBarContextPolicy.popupHeight(50,60,8,480));
 }
}
