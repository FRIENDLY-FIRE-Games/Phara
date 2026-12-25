package games.friendlyfire.phara;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.media.projection.MediaProjectionManager;
import android.os.Build;

/** Candidate used only by trusted native call UI after real authenticated publisher readiness. Never invoked by WebView. */
final class VoiceMediaConsent {
    static final int REQUEST_MICROPHONE=7811,REQUEST_CAMERA=7812,REQUEST_PROJECTION=7813;
    private final Activity host;
    private final VoiceMediaAdmission admission;
    private VoiceMediaAdmission.Request pending;
    VoiceMediaConsent(Activity host,VoiceMediaAdmission admission){this.host=host;this.admission=admission;}
    VoiceMediaAdmission.Grant begin(VoiceMediaAdmission.Scope scope,VoiceMediaAdmission.Kind kind,boolean explicitNativeAction){
        if(host.isFinishing()||host.isDestroyed()||pending!=null)return null;
        VoiceMediaAdmission.Request request=admission.begin(scope,kind,explicitNativeAction);if(request==null)return null;
        try {
            if(kind==VoiceMediaAdmission.Kind.PROJECTION){
                // On API 33+, require visible notification permission obtained via separate explicit user action.
                if(Build.VERSION.SDK_INT>=33&&host.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)!=PackageManager.PERMISSION_GRANTED){admission.invalidate();return null;}
                pending=request;MediaProjectionManager manager=host.getSystemService(MediaProjectionManager.class);host.startActivityForResult(manager.createScreenCaptureIntent(),REQUEST_PROJECTION);return null;
            }
            String permission=permission(kind);
            if(host.checkSelfPermission(permission)==PackageManager.PERMISSION_GRANTED)return admission.consume(request.nonce(),scope,kind,true);
            pending=request;host.requestPermissions(new String[]{permission},code(kind));return null;
        }catch(RuntimeException e){invalidate();return null;}
    }
    VoiceMediaAdmission.Grant permissionResult(int requestCode,String[] permissions,int[] results){
        VoiceMediaAdmission.Request request=pending;if(request==null||request.kind()==VoiceMediaAdmission.Kind.PROJECTION||code(request.kind())!=requestCode)return null;
        pending=null;String permission=permission(request.kind());boolean granted=permissions!=null&&permissions.length==1&&permission.equals(permissions[0])&&results!=null&&results.length==1&&results[0]==PackageManager.PERMISSION_GRANTED&&host.checkSelfPermission(permission)==PackageManager.PERMISSION_GRANTED;
        return admission.consume(request.nonce(),request.scope(),request.kind(),granted);
    }
    VoiceMediaAdmission.Grant projectionResult(int requestCode,int resultCode,Intent data){
        VoiceMediaAdmission.Request request=pending;if(request==null||request.kind()!=VoiceMediaAdmission.Kind.PROJECTION||requestCode!=REQUEST_PROJECTION)return null;
        pending=null;return admission.consume(request.nonce(),request.scope(),request.kind(),resultCode==Activity.RESULT_OK&&data!=null);
    }
    void invalidate(){pending=null;admission.invalidate();}
    private static String permission(VoiceMediaAdmission.Kind kind){return kind==VoiceMediaAdmission.Kind.MICROPHONE?Manifest.permission.RECORD_AUDIO:Manifest.permission.CAMERA;}
    private static int code(VoiceMediaAdmission.Kind kind){return kind==VoiceMediaAdmission.Kind.MICROPHONE?REQUEST_MICROPHONE:REQUEST_CAMERA;}
}
