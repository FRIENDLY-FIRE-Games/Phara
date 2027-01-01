# Exact Google-owned archived AndroidX route (review candidate)

Run53119008288 proved both Maven direct rows and refused all three Google
legacy rows before reading their response bodies. Exact immutable public
evidence retained, independently checked against ZIP SHA and full manifest
row:
- maven-0 job164489777261/artifact18393675615 ZIP SHA256
  13f6e75e1f80ac6c0733a35063dfd94fa62eaa49941a61f2be53d5dcb4474fe6;
  JSON SHA256 7f7471fcb938a915265996d5df7d9cacc74d0025d34b0d55517cb6eb784df6cb.
- maven-1 job164489776943/artifact18393044902 ZIP SHA256
  4c6b2af1e9499d6ef380fcc647e2071d8fd811683457fd04b06909cd29ccc27a;
  JSON SHA256 f8d64dd94923dbc0697b7483f9c2c4bda474a9826416c7a24e4c717d0dedd5bc.

Google direct canonical HTTP200 archive MIME, identity, exact URL:
collection expected 39649 bytes, announced 41692; interpolator expected
7591, announced 7669; versionedparcelable expected 30361, announced
31061. All bodyBytesRead=0. No new body digest or proof of intended bytes.
No pin change or repeat canonical download.

A legitimate new Google-owned source exists, not a third-party mirror:
https://android.googlesource.com/platform/prebuilts/tools/ at exact
commit d5d0c0ade8932afe0a3f93e3e524cd56de7037ae. Public fixed-commit
Gitiles tree metadata for common/m2/repository paths and adjacent
original published SHA1 text sidecar were fetched without requesting
artifact bytes. Exact directory and artifact/sidecar Git object ids
are recorded in verify-sdk-google-gitiles.py. All three SHA1 values
exactly match original pinned Google SHA1; no new SHA values accepted.

History check: official Studio4.1/4.2/2021.1.1 tags retain these same
available artifact blob ids; don't blindly retry those identical objects.
Separate Android10/11/12 release Maven archive had no exact version
directories; Android10 contains only alpha/beta for these groups.
Public HEAD of the new fixed-commit TEXT transport returned 200 text/plain
for all three, with no length for collection/versionedparcelable.
Interpolator HEAD announced 10228 encoded bytes (old pin needs 10124,
plus at most two final newline bytes), so that row may still refuse
before body. HEAD does not establish actual GET body. This is a new
original archive transport test using exact pinned sidecar and blob
metadata, not a retry of the failed canonical Maven artifact. If exact
original bytes unavailable through this route, stop rather than loosening
the byte cap or re-labeling current publisher bytes as previously reviewed.

Review-only workflow separately tests three Google rows, never refetches
55 signed/2 direct Maven rows. Fixed HTTPS host+repository+commit+path;
no alternate redirects, environment proxy, credentials, or cache. Verify
exact tree membership/mode/IDs; bound and strictly decode canonical Gitiles
base64; actual sidecar Git blob ID and pinned SHA1; actual artifact
original exact size, Git blob ID, SHA1/SHA256/SHA512. No dependency
substitution or install/execute; no user machine binary downloads, license
acceptance, ordinary APK, production or mic activation. Only public proof
JSON uploaded. Remaining independent metadata review, strict compile and
real native device/foreground two-peer media proof stay gated.
