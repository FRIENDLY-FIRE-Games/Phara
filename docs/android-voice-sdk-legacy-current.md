# Preserve exact SDK signature evidence; only five legacy rows remain

Run53118524519 at exact 24cf91d0 passed first, middle, last proof jobs;
legacy job164488235765 failed in its production-independent direct evidence
step, generic refusal without HTTP or redirect category. Actual completed
signature JSON archives retained and verified independently:
- first job164488236006 artifact18393595880, ZIP SHA256 d855dec60c21c4ed2d110bc627e215910e24f21a913994ebac3f66b78e3b0efc, JSON SHA256 3d05cffa6f9737bc0237bb853ae08086f27e3523419c7e06bcee64fb4899fab3
- middle job164488235954 artifact18392358397, ZIP SHA256 3f3b0d92bc238a41bdfe04046e93ffabdf344f92f0b5709e23721a854cbc4a74, JSON SHA256 e0445eed6ee321ab552a8a29c3f1a10c2fb18b52e82b513910c3560da423daf8
- last job164488235956 artifact18393211581, ZIP SHA256 adfe4b6b8fe5a57822dc8ee18e59c090ad74cb4d124f8bbf275940a5037dedb8, JSON SHA256 483c8298f3ce8198931a213de4cdd090aacd7f0947ab5769d7b68d2010d9369a.

Only public JSON evidence stored under pinned-sdk-signatures. Each exact
ZIP SHA, sole expected member, all 55 rows without gap/duplicate, exact
artifact SHA256/SHA512, signer, primary, digest algorithm and carried
original compiler evidence checked. No signed rows need fetching again.

Prior handoff commit14a1b2f0 documents earlier exact failure
52159587766/161289140742: HTTP200 exact Google original URL, identity
encoding, but advertised length differed from pinned size, refused before
body read. Current failure is consistent but does not prove same cause.
That prior unexecuted patch is transplanted, unchanged exact coordinates,
checksums, byte limits, URL handling, and refusal behavior; only redacted
bounded diagnostics introduced. No alternate source/pin correction is
justified yet. Official Google documentation identifies maven.google.com
and dl.google.com/dl/android/maven2 as official repository addresses;
neither establishes different exact binary bytes for these three rows.

This review branch tests only five direct legacy rows separately, fail-fast
false. Each successful row uploads its own verified public JSON. A failing
row emits only fixed refusal/size/MIME categories and can be separately
reviewed rather than refetching completed signature or legacy evidence.
No downloaded artifact executes, no provider/repository or hash scope
broadens, no SDK install/licenses/production/native microphone action.
Other independent inventory review and strict compile/real mic acceptance
remain gated.
