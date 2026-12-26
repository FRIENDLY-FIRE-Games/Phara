package games.friendlyfire.phara;

import android.Manifest;
import android.app.Activity;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.hardware.display.DisplayManager;
import android.hardware.display.VirtualDisplay;
import android.media.projection.MediaProjection;
import android.media.projection.MediaProjectionManager;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.SystemClock;
import android.view.Surface;
import android.view.WindowManager;
import android.graphics.Rect;

/** Non-exported projection candidate. No production caller/publisher exists: no OS prompt or capture is started. */
public final class VoiceProjectionService extends Service {
    private static final String CHANNEL="phara_voice_projection", START="phara.projection.start", STOP="phara.projection.stop";
    private static final int NOTICE=7831;
    /** Only an in-process trusted native publisher may implement this contract. The WebView never receives the Surface or consent data. */
    interface Publisher {
        boolean connected(VoiceMediaAdmission.Scope scope);
        Surface createVideoSurface(int width,int height);
        Surface resizeVideoSurface(int width,int height);
        void stopped();
    }
    private record Pending(VoiceMediaAdmission admission,VoiceMediaAdmission.Request request,Intent consent,Publisher publisher,long deadline) {}
    private static final VoiceProjectionMailbox<Pending> mailbox=new VoiceProjectionMailbox<>();
    private record Active(VoiceMediaAdmission admission,VoiceMediaAdmission.Request request,Publisher publisher) {}
    /** Called only by trusted native Activity after a fresh, accepted OS result. No intent extras carry raw consent or channel credentials. */
    static synchronized boolean start(Activity activity,VoiceMediaAdmission admission,VoiceMediaAdmission.Grant grant,int result,Intent consent,Publisher publisher){
        long now=SystemClock.elapsedRealtime();
        VoiceMediaAdmission.Request request=grant==null?null:grant.request;
        if(!mailbox.available(now)||admission==null||request==null||request.kind()!=VoiceMediaAdmission.Kind.PROJECTION||result!=Activity.RESULT_OK||consent==null||publisher==null||!admission.valid(request)||activity.isFinishing()||activity.isDestroyed())return false;
        try{if(!publisher.connected(request.scope()))return false;}catch(RuntimeException e){return false;}
        if(Build.VERSION.SDK_INT>=33&&activity.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED)return false;
        if(!grant.claim(admission))return false;
        Pending pending=new Pending(admission,request,consent,publisher,now+10_000L);if(!mailbox.offer(request.scope(),request.nonce(),pending,now,pending.deadline()))return false;
        try{activity.startForegroundService(new Intent(activity,VoiceProjectionService.class).setAction(START).putExtra("nonce",request.nonce()));return true;}catch(RuntimeException e){mailbox.cancel(request.nonce());return false;}
    }
    static void invalidate(Context context,String origin,String tab){if(mailbox.invalidate(origin,tab))context.stopService(new Intent(context,VoiceProjectionService.class));}
    private Active owned;
    private MediaProjection projection;
    private VirtualDisplay display;
    private Surface surface;
    private final Handler handler=new Handler(Looper.getMainLooper());
    private boolean closing;
    private final Runnable verify=new Runnable(){@Override public void run(){if(!current()){finish();return;}handler.postDelayed(this,2000);}};
    private final MediaProjection.Callback callback=new MediaProjection.Callback(){
        @Override public void onStop(){finish();}
        @Override public void onCapturedContentResize(int width,int height){if(Build.VERSION.SDK_INT<34||closing)return;try{if(!current()||!dimensions(width,height)||display==null)throw new IllegalStateException();Surface next=owned.publisher().resizeVideoSurface(width,height);if(next==null||!next.isValid())throw new IllegalStateException();display.resize(width,height,getResources().getDisplayMetrics().densityDpi);display.setSurface(next);if(surface!=next&&surface!=null)surface.release();surface=next;}catch(RuntimeException e){finish();}}
    };
    @Override public IBinder onBind(Intent intent){return null;}
    @Override public int onStartCommand(Intent intent,int flags,int startId){
        if(intent==null){finish();return START_NOT_STICKY;}
        if(STOP.equals(intent.getAction())){if(owned==null||owned.request().nonce().equals(intent.getStringExtra("nonce")))finish();return START_NOT_STICKY;}
        if(!START.equals(intent.getAction())||owned!=null){if(owned==null)finish();return START_NOT_STICKY;}
        Pending accepted=mailbox.take(intent.getStringExtra("nonce"),SystemClock.elapsedRealtime());if(accepted!=null)owned=new Active(accepted.admission(),accepted.request(),accepted.publisher());if(owned==null||!current()){finish();return START_NOT_STICKY;}
        try {
            NotificationManager notifications=getSystemService(NotificationManager.class);notifications.createNotificationChannel(new NotificationChannel(CHANNEL,"Phara screen sharing",NotificationManager.IMPORTANCE_LOW));
            PendingIntent stop=PendingIntent.getService(this,NOTICE,new Intent(this,VoiceProjectionService.class).setAction(STOP).putExtra("nonce",owned.request().nonce()),PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_CANCEL_CURRENT);
            Notification notice=new Notification.Builder(this,CHANNEL).setContentTitle("Phara: screen sharing").setContentText("Screen video is being shared. Stop at any time.").setSmallIcon(android.R.drawable.ic_menu_camera).setOngoing(true).setOnlyAlertOnce(true).addAction(new Notification.Action.Builder(null,"Stop",stop).build()).build();
            if(Build.VERSION.SDK_INT>=29)startForeground(NOTICE,notice,ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION);else startForeground(NOTICE,notice);
            if(!current())throw new IllegalStateException();
            MediaProjectionManager manager=getSystemService(MediaProjectionManager.class);projection=manager.getMediaProjection(Activity.RESULT_OK,accepted.consent());if(projection==null)throw new IllegalStateException();
            projection.registerCallback(callback,handler); // Required before createVirtualDisplay on target 34+.
            WindowManager wm=getSystemService(WindowManager.class);int width,height;if(Build.VERSION.SDK_INT>=30){Rect size=wm.getMaximumWindowMetrics().getBounds();width=size.width();height=size.height();}else{width=getResources().getDisplayMetrics().widthPixels;height=getResources().getDisplayMetrics().heightPixels;}
            if(!dimensions(width,height)||!current())throw new IllegalStateException();surface=owned.publisher().createVideoSurface(width,height);if(surface==null||!surface.isValid())throw new IllegalStateException();
            display=projection.createVirtualDisplay("Phara screen video",width,height,getResources().getDisplayMetrics().densityDpi,DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,surface,null,handler);if(display==null)throw new IllegalStateException();
            handler.postDelayed(verify,2000);
        }catch(RuntimeException error){finish();}
        return START_NOT_STICKY;
    }
    private static boolean dimensions(int width,int height){return width>0&&height>0&&width<=8192&&height<=8192&&(long)width*height<=16_777_216L;}
    private boolean current(){try{return !closing&&owned!=null&&owned.admission().valid(owned.request())&&owned.publisher().connected(owned.request().scope());}catch(RuntimeException e){return false;}}
    private void finish(){if(closing)return;closing=true;handler.removeCallbacksAndMessages(null);if(display!=null){try{display.release();}catch(RuntimeException ignored){}display=null;}if(surface!=null){try{surface.release();}catch(RuntimeException ignored){}surface=null;}if(projection!=null){try{projection.unregisterCallback(callback);}catch(RuntimeException ignored){}try{projection.stop();}catch(RuntimeException ignored){}projection=null;}if(owned!=null){try{owned.publisher().stopped();}catch(RuntimeException ignored){}mailbox.complete(owned.request().scope());owned=null;}stopForeground(STOP_FOREGROUND_REMOVE);stopSelf();}
    @Override public void onDestroy(){finish();super.onDestroy();}
}
