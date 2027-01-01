package games.friendlyfire.phara;

import android.graphics.Canvas;
import android.graphics.ColorFilter;
import android.graphics.Paint;
import android.graphics.PixelFormat;
import android.graphics.Rect;
import android.graphics.RectF;
import android.graphics.drawable.Drawable;

/** Fixed 24-unit native glyphs, centered independently of font metrics. */
final class TopBarIcon extends Drawable {
    static final int MENU=0,SERVER=1,DOWN=2,UP=3;
    private final int kind,color,size;
    private int alpha=255;
    private final Paint paint=new Paint(Paint.ANTI_ALIAS_FLAG);
    TopBarIcon(int kind,int color,int size){this.kind=kind;this.color=color;this.size=size;}
    @Override public int getIntrinsicWidth(){return size;}
    @Override public int getIntrinsicHeight(){return size;}
    @Override public void draw(Canvas canvas){
        Rect b=getBounds();if(b.isEmpty())return;
        float scale=Math.min(b.width(),b.height())/24f,side=24f*scale;
        int saved=canvas.save();canvas.translate(b.left+(b.width()-side)/2f,b.top+(b.height()-side)/2f);canvas.scale(scale,scale);
        paint.setColor(color);paint.setAlpha(alpha);
        if(kind==MENU){
            paint.setStyle(Paint.Style.FILL);for(int y=6;y<=18;y+=6)canvas.drawCircle(12,y,1.8f,paint);
        }else if(kind==SERVER){
            paint.setStrokeWidth(1.7f);paint.setStrokeCap(Paint.Cap.ROUND);paint.setStyle(Paint.Style.STROKE);
            for(int y=4;y<=14;y+=10){
                canvas.drawRoundRect(new RectF(3,y,21,y+6),1.25f,1.25f,paint);
                canvas.drawLine(7,y+3,14,y+3,paint);canvas.drawPoint(18,y+3,paint);
            }
        }else{
            paint.setStyle(Paint.Style.STROKE);paint.setStrokeWidth(1.8f);paint.setStrokeCap(Paint.Cap.ROUND);
            float y=kind==UP?14:10,tip=kind==UP?10:14;canvas.drawLine(7,y,12,tip,paint);canvas.drawLine(12,tip,17,y,paint);
        }
        canvas.restoreToCount(saved);
    }
    @Override public void setAlpha(int alpha){this.alpha=alpha;invalidateSelf();}
    @Override public void setColorFilter(ColorFilter filter){paint.setColorFilter(filter);invalidateSelf();}
    @Override public int getOpacity(){return PixelFormat.TRANSLUCENT;}
}
