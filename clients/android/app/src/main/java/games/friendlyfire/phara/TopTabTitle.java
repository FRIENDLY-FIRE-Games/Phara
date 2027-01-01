package games.friendlyfire.phara;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.LinearGradient;
import android.graphics.Paint;
import android.graphics.PorterDuff;
import android.graphics.PorterDuffXfermode;
import android.graphics.Shader;
import android.text.Layout;
import android.widget.Button;
import android.view.View;

/** Fade only the actually clipped title at its own trailing edge, never
 * the adjacent badge/close controls. The label is measured by LinearLayout. */
final class TopTabTitle extends Button {
    private final int fadePixels;
    private final Paint mask=new Paint(Paint.ANTI_ALIAS_FLAG);
    TopTabTitle(Context context,int fadePixels){super(context);this.fadePixels=Math.max(1,fadePixels);}
    @Override protected void onDraw(Canvas canvas){
        Layout text=getLayout();int available=Math.max(0,getWidth()-getCompoundPaddingLeft()-getCompoundPaddingRight());
        if(text==null||text.getLineCount()==0||available==0||!TopBarContextPolicy.titleClipped(text.getLineWidth(0),available)){super.onDraw(canvas);return;}
        boolean rtl=getLayoutDirection()==View.LAYOUT_DIRECTION_RTL;
        float edge=rtl?getCompoundPaddingLeft():getWidth()-getCompoundPaddingRight(),fade=Math.min(fadePixels,available);
        float start=rtl?edge:edge-fade,end=rtl?edge+fade:edge;
        int layer=canvas.saveLayer(0,0,getWidth(),getHeight(),null);
        super.onDraw(canvas);
        mask.setShader(new LinearGradient(start,0,end,0,rtl?0x00ffffff:0xffffffff,rtl?0xffffffff:0x00ffffff,Shader.TileMode.CLAMP));
        mask.setXfermode(new PorterDuffXfermode(PorterDuff.Mode.DST_IN));
        canvas.drawRect(start,0,end,getHeight(),mask);
        mask.setXfermode(null);mask.setShader(null);canvas.restoreToCount(layer);
    }
}
