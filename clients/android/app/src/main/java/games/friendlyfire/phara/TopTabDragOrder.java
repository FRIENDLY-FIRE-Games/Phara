package games.friendlyfire.phara;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;

/** Exact same-strip order and real physical insertion boundary; no hidden/foreign target. */
final class TopTabDragOrder {
    static final class Slot {
        final String id; final int left,right;
        Slot(String id,int left,int right){this.id=id;this.left=left;this.right=right;}
    }
    static final class Target {
        final String before; final int line;
        Target(String before,int line){this.before=before;this.line=line;}
    }
    static List<String> move(List<String> expected,List<String> current,String source,String before){
        if(expected==null||current==null||!expected.equals(current)||current.size()<2||new HashSet<>(current).size()!=current.size()||current.contains(null)||source==null||!current.contains(source)||source.equals(before)||before!=null&&!current.contains(before))return null;
        ArrayList<String> next=new ArrayList<>(current);next.remove(source);next.add(before==null?next.size():next.indexOf(before),source);return next.equals(current)?null:next;
    }
    static Target target(List<String> expected,List<Slot> slots,String source,float x,float y,int left,int top,int right,int bottom){
        if(!Float.isFinite(x)||!Float.isFinite(y)||x<left||x>=right||y<top||y>=bottom||slots==null||expected==null||slots.size()!=expected.size()||expected.contains(null)||new HashSet<>(expected).size()!=expected.size())return null;
        String before=null;int line=0,previousRight=Integer.MIN_VALUE;boolean found=false;
        for(int i=0;i<slots.size();i++){
            Slot s=slots.get(i);if(s==null||!expected.get(i).equals(s.id)||s.right<=s.left||s.left<previousRight)return null;previousRight=s.right;
            if(s.id.equals(source))continue;
            if(!found){line=s.right;if(x<(s.left+(s.right-s.left)/2f)){before=s.id;line=s.left;found=true;}}
        }
        if(line<left||line>right||move(expected,expected,source,before)==null)return null;
        return new Target(before,line);
    }
}
