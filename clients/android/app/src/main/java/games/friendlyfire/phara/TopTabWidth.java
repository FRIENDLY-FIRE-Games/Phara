package games.friendlyfire.phara;

/** Physical-pixel geometry after density conversion, bounded preference in dp. */
final class TopTabWidth {
    static final int DEFAULT=120;
    static int parse(Object value){if(!(value instanceof Integer)&&!(value instanceof Long))return 0;long width=((Number)value).longValue();return width>=100&&width<=240?(int)width:0;}
    static final class Layout {final int width,strip;final boolean overflow;Layout(int width,int strip,boolean overflow){this.width=width;this.strip=strip;this.overflow=overflow;}}
    static Layout layout(int count,int preferred,int minimum,int available,int padding){
        available=Math.max(0,available);padding=Math.max(0,padding);minimum=Math.max(1,minimum);preferred=Math.max(minimum,preferred);
        if(count<=0)return new Layout(preferred,0,false);
        int width=Math.max(minimum,Math.min(preferred,Math.max(0,available-padding)/count));long content=(long)width*count+padding;
        return new Layout(width,(int)Math.min(content,available),content>available);
    }
}
