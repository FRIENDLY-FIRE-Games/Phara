# Android SDK dependency complement (metadata and evidence only)

Exact row25 original compiler proof now passed hosted run 53117637884,
job164485446657, public evidence ZIP artifact18392192910 SHA256
362c1f9fec14220b6148d3bb578d6cf49df2d052ecc4581006ca53dc27f09660.
The exact JSON entry was downloaded and ZIP hash verified independently
without retrieving the compiler binary. Its raw SHA256
78733040ba530ad6c70b9160cd82321d696107570fc14aed9f6cad956a4a2074
matches the carried evidence and reviewed manifest row25, exact compiler
size/SHA256/SHA512, original signature pin, signer and primary, and digest
algorithm 10. Actual terminal signature/digest proof was explicit. This
compiler row must not be downloaded or verified a second time.

Preserved prior SDK inventory ZIP artifact17960085396 from run52068857776
before its Jan3 expiry. Exact ZIP SHA256
1a97b4f0ed4ce7a55da5d004148d88b545630c147b379f2e5e1b878dbf07dfa5
and all four member names, byte digests independently checked. Files are
stored under provenance/pinned-sdk-inventory, NOT active Gradle paths.
625 artifacts/361 components, each with exact strong SHA256+SHA512 fields,
but generated inventory is not independently reviewed verification policy.
The separately verified source AAR/POM/toolchain pins remain preserved.

No exact artifact/hash/signature tuple overlaps the older 35 AudioSwitch
source signature rows and this SDK 55-item subset. Previous full SDK proof
failed before it could publish complete row evidence. Therefore cannot
safely count its earlier rows without separate retained evidence. The
complement verifies 54 remaining detached signatures and five direct
official legacy rows, preserving every existing hash, signer, endpoint
and rejection rule. Row25 is carried only after exact file and semantic
verification. Fixed shards:
- first: indices 0–18
- middle: 19–37, including ONLY the already verified compiler proof at 25,
  not a new binary request
- last: 38–54
- legacy: two official direct Maven and three existing approved Google
  byte proofs; no claim of publisher signatures.

The isolated review branch workflow executes these shards independently,
fail-fast false, uploads public JSON only, and allows rerunning only a
failed shard. No compiler execution, Gradle/SDK install, license acceptance,
production credential, signing or Android device/media. Each artifact must
be matched to exact protected review run/job/attempt/commit and hash, then
the four shards checked for complete nonoverlapping exact coverage before
any later independent SDK policy review. This workflow does not activate
dependency verification XML or lock; other 565 inventory rows also need
their prior independently reviewed provenance records confirmed, not
assumed valid from dual hashes alone. Full strict source AAR reproduction,
SDK compilation, packaged native host lifecycle and real native mic/SFU
acceptance remain later separate gates. Ordinary receive-only unchanged.
