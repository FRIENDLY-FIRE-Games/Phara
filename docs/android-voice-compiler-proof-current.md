# Android native microphone: current evidence and next isolated gate

Current reviewed production base e18d3d62 still has Android receive-only;
no native SDK dependency, publisher or device/media access is enabled. This
branch copies only inert public provenance files from exact prior handoff
0e4084e713b5954a0bc003125a53a560f3daaa84780a49e25f00fa6aaf7e028a.
No existing normal build, SDK, release or media gate changes.

## Reuse prior evidence instead of repeating failed acquisition

The prior isolated source build already solved the unavailable JitPack
binary at exact official source commit 039a35aefab7747c557242fa216c9ea11743b604.
Source AAR/POM review 6ed8db40 records hosted run 52065634352, two independent
offline source builds with identical AAR member bytes and reproducible
canonical AAR SHA256
5e4c3d687da378339f648e15a08ff1aa1bcf208b2b60fc4d4a15ed44960d874b,
exact private local POM SHA256
b21346260f864d1d7d668b15efc8fac003dccd0f76054f2a6fd03583fd5ee9f5,
and independently reviewed explicit source dependency metadata (395
artifact rows), exact toolchain inventory and original public Apache
source/license. Do not fetch unavailable JitPack binary or substitute
another fork/version. Source evidence stays in the old separately reviewed
branch; no new local SDK or license acceptance is necessary for the next gate.

The SDK inventory from run 52068857776/artifact 17960085396 has pinned
candidateMetadataSha256
5d4d1f3f92e74c9178db1997316045c9bb42ce98ba6f053c7a41029108d5580b;
publication proof subset has 55 strong detached-signature rows and five
separate direct legacy rows. Earlier official Central download failed at
row 25 (Kotlin compiler embeddable 2.3.10). The later handoff identified a
new original JetBrains release asset with exact existing strong pins;
it was prepared but no hosted run confirming that exact route was observed.

Current public original publisher asset metadata was confirmed read-only:
asset ID 598692328, release ID 283076216 (see exact prior route document),
57,669,938 bytes, digest ac6a182785345380b5db5085dbeea3f5f0e925e2e100e54ab059b5787d4f6e40.
This is not proof of actual bytes or of the independent existing signature.

The new workflow only runs on this exact review branch push. It performs
static checks, then tests previously blocked row 25 using the exact newer
official release route, preserving original SHA256/SHA512, pinned Maven
detached signature and original exact Kotlin key fingerprints. Output
only bounded public evidence JSON; temporary compiler and keyring are never
executed, uploaded or used for builds. No blind original mirror retries,
public secret/cookie, user system install, Android SDK license action,
production credentials, SSH or deployment. Actual hosted success required;
this narrow proof is NOT complete SDK provenance. Remaining 54 signature
rows/five direct rows and all wider SDK inventory review remain separately
required (only reuse genuine independent verified evidence).

After this new route succeeds, independently close the exact full SDK
verification metadata/lock, reproduce the reviewed source AAR/POM in
isolated hosted CI, strictly compile the SDK experiment against the
reviewed toolchain, and build a test-only Android APK with exact native
source/account/session permission and single-publisher semantics. Only
real native device/foreground gesture/permission denial-revocation and
two-peer isolated SFU audio proof can authorize a later production mic
activation. Current ordinary receive-only and normal voice transport
remain unchanged.
