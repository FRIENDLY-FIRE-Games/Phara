package games.friendlyfire.phara;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/** Internal Stop notification, exact one-use projection nonce. Never accepts credentials. */
public final class VoiceSdkStopReceiver extends BroadcastReceiver {
    static final String ACTION="games.friendlyfire.phara.EXPERIMENT_STOP_SCREEN";
    private static String nonce;
    private static Runnable stop;
    static synchronized boolean arm(String id,Runnable action){if(!ServerAddress.validId(id)||action==null||nonce!=null)return false;nonce=id;stop=action;return true;}
    static synchronized void clear(String id){if(id!=null&&id.equals(nonce)){nonce=null;stop=null;}}
    static boolean dispatch(String id){Runnable action;synchronized(VoiceSdkStopReceiver.class){if(id==null||!id.equals(nonce))return false;action=stop;nonce=null;stop=null;}if(action!=null)action.run();return true;}
    @Override public void onReceive(Context context,Intent intent){if(intent!=null&&ACTION.equals(intent.getAction()))dispatch(intent.getStringExtra("nonce"));}
}
