# Exact Kotlin compiler original-publisher release route (review draft)

The previous hosted SDK dependency-evidence job [52078533777/161029509404](https://github.com/FRIENDLY-FIRE-Games/Phara/actions/runs/52078533777/job/161029509404)
on commit 367dca8 returned an HTTPS 301 from row 25, other host and different
path, after the static test and manifest validation succeeded. The original
Maven Central canonical host and explicit official alternate both failed,
including a Range retrieval. The redirect was correctly not followed.
[Sonatype documents only two supported TLS endpoints](https://central.sonatype.org/faq/ssl/).
No further blind retry, insecure mirror or acceptance relaxation is justified.

## Newly established exact publisher evidence

The following sources are original publisher or official service metadata;
only public text/JSON metadata was retrieved for this review, not binaries.

- [JetBrains Kotlin 2.3.10 release](https://github.com/JetBrains/kotlin/releases/tag/v2.3.10)
  and its [expanded asset list](https://github.com/JetBrains/kotlin/releases/expanded_assets/v2.3.10)
  explicitly publish **kotlin-compiler-embeddable-2.3.10.jar**, with SHA256
  ac6a182785345380b5db5085dbeea3f5f0e925e2e100e54ab059b5787d4f6e40,
  exactly the original pinned Maven artifact. This is the original publisher's
  release distribution, not a third-party mirror or a standalone compiler zip.
- [Official repository metadata](https://api.github.com/repos/JetBrains/kotlin)
  identifies public repo ID 3432266. [Official release metadata](https://api.github.com/repos/JetBrains/kotlin/releases/tags/v2.3.10)
  identifies release ID 283076216, tag v2.3.10, target 2.3.0, author
  KotlinBuild ID 11723187, not draft/prerelease. The release is mutable.
- [Exact asset metadata](https://api.github.com/repos/JetBrains/kotlin/releases/assets/598692328)
  identifies asset ID 598692328, uploaded by woainikk ID 32216159, state uploaded,
  MIME application/java-archive, exact size **57,669,938 bytes**, matching the
  reviewed SHA256 above; browser link is exactly
  https://github.com/JetBrains/kotlin/releases/download/v2.3.10/kotlin-compiler-embeddable-2.3.10.jar.
  The asset was uploaded on 2026-09-29 and is part of the 2.3.10 release.
  The original pinned SHA512 and detached signature remain independently
  required; the GitHub metadata digest alone is not a signature.
- [Official GitHub release assets REST documentation](https://docs.github.com/en/rest/releases/assets?apiVersion=2022-11-28)
  specifies requesting the numeric asset with application/octet-stream and
  documents either HTTP 200 direct or HTTP 302 redirect (public assets do
  not require authentication). [Official hosted-runner documentation](https://docs.github.com/en/actions/reference/runners/github-hosted-runners#communication-requirements-for-github-hosted-runners)
  explicitly identifies release-assets.githubusercontent.com for release
  downloads.

## Exact isolated hosted candidate, not an accepted artifact

Only reviewed row 25 may use this new numeric original publisher asset
endpoint. Fetch bounded release JSON from the fixed numeric release URL,
without redirects/authentication, and verify exact release ID/tag/author,
repository URL and asset ID, uploader, MIME/size/digest/state/browser URL.
No unknown asset discovered dynamically, no version or dependency pin change.

For the numeric binary asset request, use normal TLS verification and exact
HTTPS endpoint, no credentials. Accept direct 200 binary or at most one
302 from that exact API URL to the **documented GitHub release asset host**
and only the /github-production-release-asset/3432266/<opaque UUID> path
namespace corresponding to the exact public repo ID. Require a bounded
ASCII signed read-only HTTPS object query and exact compiler filename;
deny userinfo, explicit ports, fragments, other hosts, other repo IDs,
ambiguous headers, unknown path patterns, malformed queries and every
subsequent hop. The transient signed location/opaque asset identifier is
provided by the authenticated pinned REST response, not stored, printed or
accepted from arbitrary external input. Actual current redirect response
has not been observed without requesting the binary; the narrow path
predicate is fail-closed if service format differs. No alternate CDN or
automatic fallback is included. The hosted-only full stream requires status
200, exact binary MIME, identity encoding and exact Content-Length,
bounded writes, SHA256 and original SHA512, and deletes its own incomplete
file on failure. Existing independently pinned **689-byte Maven Central
detached .asc** and original full Kotlin primary/subkey fingerprints,
strong signature digest and existing gpgv status validation remain
mandatory after download; no execution of the bytes. Other 54 publisher
rows and five legacy direct byte-proof rows are unchanged. Output evidence
records only the exact public release/asset IDs and transport metadata, no
transient signed URL, binaries or keyring.

Static mock tests check metadata, exact coordinate routing, single official
redirect constraints, direct and redirected full stream, incorrect HTTP /
MIME / size / encoding / digest and cleanup; all pass. Existing signature
tests and manifest validation pass. No binary request, CI rerun, user PC
dependency download, VPN/firewall/proxy settings, SDK/voice activation or
production modification was performed. Actual hosted success is still
required; if the official asset cannot be fetched or original independent
signature cannot be verified, keep the experiment blocked and fail closed.
