# Google legacy direct artifact proof: failure evidence only

Exact hosted dependency-evidence run
[52159587766 / 161289140742](https://github.com/FRIENDLY-FIRE-Games/Phara/actions/runs/52159587766/job/161289140742)
on 0e4084e passed the static tests and the whole signed artifact loop,
including the exact original JetBrains compiler binary and original detached
gpgv verification, before entering directGoogleLegacy. The first failing
response passed status 200, exact original URL and identity encoding. It
had a numeric Content-Length unequal to its pinned byte size. The check
raised before reading any body. The log does not identify which legacy
row, the advertised size, body contents, or response media type. Therefore
this does not establish whether the response was the intended binary,
a transport/provider error, or actually different bytes. No pin change or
reclassification as verified is justified.

The immutable reviewed manifest has these three candidate rows:
- androidx.collection:collection:1.0.0, collection-1.0.0.jar: **39,649 B**.
- androidx.interpolator:interpolator:1.0.0, interpolator-1.0.0.aar: **7,591 B**.
- androidx.versionedparcelable:versionedparcelable:1.1.1,
  versionedparcelable-1.1.1.aar: **30,361 B**.

[Official Google repository documentation](https://developer.android.com/build/remote-repositories)
lists maven.google.com and dl.google.com/dl/android/maven2 as alternative
URLs of the same publisher repository. It does not establish that the
former is a different delivery route for any one of the three exact files,
nor provide their independent strong digests or exact byte-size metadata.
The official checksum text URLs could not be retrieved by the public web
reader. Official Android source text mentions these Maven coordinates but
does not establish that a specific alternate original-publisher download
contains the exact same pinned bytes. An older version unavailable from
the online repository may require Android SDK Manager according to the
official docs; the observed 200 response with a mismatched length does
not prove that case. No binary or HEAD request was performed on the user's
PC, and no new known original-publisher byte route is proven.

The local diagnostics candidate changes no URL, manifest, artifact count,
byte limit, digest, redirect handling or verification requirements. The
new failure line carries only the reviewed public row coordinate, fixed
failure category, expected numeric size, bounded announced numeric size
(or null), status, exact-URL/encoding categories, fixed MIME category, and
byte count read. It refuses a bad Content-Length before any body read or
digest computation, as before. No raw headers, URL, response body, digest
material, user data or unknown external destinations are printed. A
separate mocked test continues to require exact size and **all three**
SHA1/SHA256/SHA512 comparisons and rejects short/too-long/changed bodies.
This is diagnostic preparation only, not a basis for a blind rerun, a
fallback or accepting these legacy rows. The already successful official
compiler route and all existing signature/legacy pins stay intact.
Voice remains disabled until independent complete proof and the other
native/gateway/device acceptance gates are met.
