# Hosted-only WebView provider compatibility probe

This standalone synthetic debug APK is **not part of Phara**, uses the same AGP and AndroidX WebKit 1.14.0, has no Internet permission or production secrets and never loads a URL. It tests the provider actually selected by official Google APIs API33 x86_64, calls `WebViewFeature.isFeatureSupported(MULTI_PROFILE)`, constructs two WebViews with distinct profile identities, then destroys them. Exact current provider/version from `dumpsys webviewupdate` must match instrumentation. No production APK, app signing keys, emulator trust certificates or CA configuration are involved; a pass is not bundled TLS acceptance.

Stacked PR #170 follow-up hosted Linux job invocation (no environment, repository secrets, production deployment, or personal device): `PHARA_REHEARSAL_PROVIDER_PROBE=true bash clients/android/provider-probe/run-hosted.sh` with standard GitHub-hosted CI env. It uses official Android SDK image and pinned Gradle distribution, exact hosted KVM ACL restore, one sole disposable emulator, and fails closed if provider/SDK/identity mismatch. Unit-only local test: `python -B clients/android/provider-probe/verify-result-test.py`.

Chrome/WebView 109.0.5414.123 upstream [provider feature list](https://github.com/chromium/chromium/blob/109.0.5414.123/android_webview/support_library/java/src/org/chromium/support_lib_glue/SupportLibWebViewChromiumFactory.java) lacks MULTI_PROFILE; [123.0.6312.106](https://github.com/chromium/chromium/blob/123.0.6312.106/android_webview/support_library/java/src/org/chromium/support_lib_glue/SupportLibWebViewChromiumFactory.java) advertises it. The exact runtime feature check is still required; an OS or version alone is not proof.

TLS remains separate: [Android Conscrypt documentation](https://source.android.com/docs/core/ota/modular-system/conscrypt) confirms API34+ stores trusted roots in the Conscrypt APEX and system partition. [Android 15 SystemCertificateSource](https://github.com/aosp-mirror/platform_frameworks_base/blob/android-15.0.0_r1/core/java/android/security/net/config/SystemCertificateSource.java) selects the nonempty APEX directory by default. Copying a test CA only into `/system/etc/security/cacerts` is therefore not sufficient proof on API35. No officially documented root-CA insertion mechanism for an unmodified production APK on these newer images was established here. An app debug trust overlay is deliberately not used: it would test a different APK. Do not mount over APEX, set verification-bypass properties, change SELinux, inject a trust manager, alter production app or claim TLS pass. The separate bundled acceptance remains blocked until an approved official-compatible provider and a reviewed genuine system-trust fixture with valid-chain, wrong-host and untrusted-chain proof exist.

## Independent public-trust fixture proposal (not implemented)

API35 and Windows installed tests should eventually run on a separate approved
non-production fixture service with ordinary publicly trusted TLS, removing any
need to import a CA into the host/device. Before provisioning or requesting any
certificate, Roman should approve the isolated hostname(s), hosting/account and
cost/expiry/cleanup, who may access them, and a distinct synthetic account or
synthetic API fixture configuration. Do not reuse the production Phara host,
real user data, passwords, production signing/release credentials, production
DNS, or the user's workstation trust store. No external endpoint, certificate,
DNS, device permission or new hosting has been requested or created in this PR.

Use two distinct exact HTTPS origins with publicly trusted, host-correct TLS;
for negative tests use dedicated wrong-SAN/foreign and untrusted-chain hosts
with no real data, and verify the exact app never sends authentication to them.
The service must implement synthetic /api/client-info, auth/session/registration,
strict Origin and same-origin cookie checks, authenticated range/download,
redirect/WSS and remote UI/static trap assertions. Keep server-side request
records bounded to synthetic status/route booleans. Use immutable SHA and test
APK/NSIS installer identity, unchanged release app network configuration and
separate disposable hosted profiles. Only successful normal TLS, isolation and
negative-host/chain tests can satisfy the hosted fixture gate; separate Roman-
authorized signed app/device real login, update and rollback remain required.
No API-only production switch is authorized by this probe or plan.
