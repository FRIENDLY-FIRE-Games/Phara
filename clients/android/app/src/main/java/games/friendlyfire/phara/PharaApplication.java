package games.friendlyfire.phara;

import android.app.Application;
import android.webkit.WebView;

/** Bundled UI must never inherit a service worker or authentication cookie from remote UI. */
public final class PharaApplication extends Application {
    @Override public void onCreate() {
        super.onCreate();
        if(BuildConfig.BUNDLED_UI) WebView.setDataDirectorySuffix("phara-bundled-v1");
    }
}
