package games.friendlyfire.phara.rehearsalprobe;

import android.app.Activity;
import android.app.Instrumentation;
import android.content.pm.PackageInfo;
import android.os.Bundle;
import android.webkit.WebView;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;

/** Dedicated offline synthetic APK. Never included in the Phara app. */
public final class ProviderProbe extends Instrumentation {
    @Override public void onCreate(Bundle arguments) { super.onCreate(arguments); start(); }
    @Override public void onStart() {
        Bundle result = new Bundle();
        result.putString("phara_probe", "unavailable");
        try {
            runOnMainSync(() -> {
                PackageInfo provider = WebViewCompat.getCurrentWebViewPackage(getTargetContext());
                if (provider == null || !"com.google.android.webview".equals(provider.packageName)
                        || provider.versionName == null || !provider.versionName.matches("[0-9]+(\\.[0-9]+){3}")) {
                    result.putString("phara_probe", "unexpected-provider"); return;
                }
                result.putString("provider", provider.packageName);
                result.putString("version", provider.versionName);
                if (!WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)) {
                    result.putString("phara_probe", "multi-profile-unsupported"); return;
                }
                WebView alpha = null, beta = null;
                try {
                    alpha = new WebView(getTargetContext());
                    beta = new WebView(getTargetContext());
                    WebViewCompat.setProfile(alpha, "fixture-alpha");
                    WebViewCompat.setProfile(beta, "fixture-beta");
                    boolean distinct = "fixture-alpha".equals(WebViewCompat.getProfile(alpha).getName())
                            && "fixture-beta".equals(WebViewCompat.getProfile(beta).getName());
                    result.putString("phara_probe", distinct ? "multi-profile-supported" : "profile-identity-mismatch");
                } finally {
                    if (alpha != null) alpha.destroy();
                    if (beta != null) beta.destroy();
                }
            });
        } catch (Throwable ignored) {
            // Fixed enum only: no arbitrary exception contents or app data.
            result.putString("phara_probe", "probe-failed");
        }
        finish("multi-profile-supported".equals(result.getString("phara_probe")) ? Activity.RESULT_OK : Activity.RESULT_CANCELED, result);
    }
}
