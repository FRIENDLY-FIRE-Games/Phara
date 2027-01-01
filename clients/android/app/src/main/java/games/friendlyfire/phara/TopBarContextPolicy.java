package games.friendlyfire.phara;

/** Native-only menu scope and geometry. No guest media or navigation authority. */
final class TopBarContextPolicy {
    record Scope(String server,String tab,long generation,long selection) {}
    static boolean current(Scope opened,Scope now,boolean interactive){
        return interactive&&opened!=null&&opened.equals(now);
    }
    static int available(int total,int leading,int trailing){
        return (int)Math.max(0L,(long)Math.max(0,total)-Math.max(0,leading)-Math.max(0,trailing));
    }
    static int minimumTabWidth(int badge,int labelTarget,int closeTarget){
        return (int)Math.min(Integer.MAX_VALUE,(long)Math.max(0,badge)+Math.max(0,labelTarget)+Math.max(0,closeTarget));
    }
    static int titleWidth(int tab,int close,int badge,boolean unread){
        return available(tab,0,Math.max(0,close)+(unread?Math.max(0,badge):0));
    }
    static boolean titleClipped(float actualWidth,int available){
        return Float.isFinite(actualWidth)&&actualWidth>Math.max(0,available)+.5f;
    }
    static int popupWidth(int visibleWidth,int margin,int preferred){
        return Math.max(0,Math.min(preferred,available(visibleWidth,margin,margin)));
    }
    static int popupHeight(int visibleBottom,int anchorBottom,int margin,int preferred){
        long room=Math.max(0L,(long)visibleBottom-anchorBottom-Math.max(0,margin));
        return (int)Math.min(Math.max(0,preferred),room);
    }
}
