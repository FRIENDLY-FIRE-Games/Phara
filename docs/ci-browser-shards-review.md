# Review-only CI browser shard benchmark

Reviewed exact main: `0198dcf5e3de006b0dd4fa4a4fd0231f0ee423008d4e2914dad2fde641c4a3b1`. Exact `.github/workflows/ci.yml` SHA-256: `13e2b923e916226a1c454d0a46f1c07f33a93279a07e3780ac5aef542249b714`. Current main PR CI and all existing required checks remain untouched. This is not a release workflow; nothing under `.github/workflows` was added or changed.

## Benchmark template and coverage

`docs/ci-browser-shards-benchmark.yml` is intentionally inactive. Generated from the existing CI source by `deploy/load/ci-browser-shards-review.mjs` (without configuration or third-party YAML dependencies). A fixed baseline digest rejects silent workflow changes. The test reconstructs the original recovery/browser step byte-for-byte from `prefix + foundation + tasks`, checks 43 exact disjoint invocations, and asserts the resulting template bytes match the checked-in inactive template. No browser scripts or assertions are modified. Run `node --test deploy/load/ci-browser-shards-review.test.mjs`; set `PHARA_REVIEW_BASH` to an installed Bash to additionally perform syntax-only validation of every generated multiline run script.

| Foundation (24, original order) | Tasks (19, original order) |
|---|---|
| `run.mjs --smoke`, `client-updates.mjs`, `sidebar-navigation.mjs`, `workspace-remembered-space-view.mjs`, `ui-polish.mjs`, `workspace-session.mjs`, `native-shell.mjs`, `service-launcher.mjs`, `messenger-navigation.mjs`, `messenger-chat.mjs`, `messenger-receipts.mjs`, `messenger-actions.mjs`, `messenger-actions-component.mjs`, `messenger-voice-ui.mjs`, `messenger-attachments-ui.mjs`, `collaboration.mjs`, `editor.mjs`, `shared-rich-editor.mjs`, `publication.mjs`, `document-person-mentions.mjs`, `document-folders-search.mjs`, `document-tree.mjs`, `editor-media-links.mjs`, `collaborative-history.mjs` | `task-workflow.mjs`, `task-hierarchy-browser.mjs`, `task-description-mentions.mjs`, `task-rich-mentions.mjs`, `task-timeline.mjs`, `task-dock.mjs`, `task-copy-attachments.mjs`, `task-choice-fields.mjs`, `task-bulk-browser.mjs`, `cli-login.mjs`, `task-fields-views.mjs`, `space-links.mjs`, `task-notifications-deadlines.mjs`, `collaboration-recovery.mjs`, `permissions.py`, `service-credentials.mjs`, `emoji-picker.mjs`, `profile-identity.mjs`, `profile-details.mjs` |

The split is a contiguous boundary before `task-workflow.mjs`, maintaining order within each shard. Static review found that task acceptance resolves its linked document by original seeded title, creates its own tasks, and later permission tests use exact seeded IDs/roles; the shared scripts' fixture guards verify current DB owner, random nonce and OID. However, **independence and pass parity are not claimed** until both shards actually pass from their fresh fixtures alongside the unchanged full serial CI on the same candidate. Underlying cumulative fixture mutations are possible; any dependency discovered must be made explicit or keep dependent tests together, not weakening assertions or forging state.

Each matrix VM is a separate GitHub-hosted Ubuntu runner. Each builds the exact candidate from its checkout, verifies the image label equals `GITHUB_SHA` and verifies the local immutable image ID before/after the browser run. Each creates its own isolated service containers (same numeric loopback ports on different VMs), marker, nonce, auth key, data directory, S3 mock, CLI keyring, historical schema-049 release, exact encrypted restore+migration and rollback check. All restore/migration/attachment-recovery statements and browser setup are duplicated verbatim, not skipped. There is no cross-job fixture transfer, credential reuse, production settings, token upload, privileged workflow artifact, or shared DB. The benchmark has only read permissions, no release capability, and an `always()` fail-closed summary requiring the entire matrix success. Job names intentionally differ from `checks`; they are not branch protection signals. The original security, native, ACL, migration, voice and account checks still run normally.

## Measured estimate and economic tradeoff

The prior successful run [53079071851, checks job 164364235713](https://github.com/FRIENDLY-FIRE-Games/Phara/actions/runs/53079071851/job/164364235713) took 812s (13m32s excluding queue). From the timestamped logs, startup/checkout was ~17s; exact candidate build ~48s; preceding core including Go and Compose reached the recovery step at ~270s. Recovery/setup until the browser scenarios was ~103s. `collaborative-history` last completion at 03:08:09.73 puts the contiguous split ~237s after start of browser scenarios; remainder ~188s. Total existing browser/recovery stage ~529s. These are one observed sample, not a guarantee.

If a later approved implementation runs core and two shards concurrently, estimates before queue and overhead: core ~284s; foundation ~17+48+103+237+2=407s; tasks ~17+48+103+188+2=358s. Critical path could fall to ~6m47s (roughly 6m45s shorter than 13m32s) at cost of ~4 additional aggregate runner-minutes: 284+407+358=1049s vs 812s. Actual extra recovery, dependency downloads, scheduling and fixture variance may make this slower. The inactive benchmark independently measures the two shard durations; repeat against several exact commits and compare full original CI before proposing activation. For quota efficiency, batching compatible changes in one CI is still best.

No cross-job image reuse is implemented: independent builds preserve exact source provenance and avoid image tar transfer, already only ~48s on the measured runner. A future unprivileged same-run build producer could authenticate the artifact digest, candidate SHA, workflow run/attempt, exact image ID/config and size before `docker load`, never consume a privileged or earlier run artifact, reject missing/mismatched image, and keep source tests; benchmark transfer time against the 48s baseline first. It would create a common sequential dependency and may erase the savings.

## Conditions for any later protection-preserving activation

1. Run benchmark as a separately authorized manual, non-required job from exact reviewed source; do not activate it during current releases. Keep original full CI and compare every test pass including negative ACL/CSRF, migration/recovery, voice and browser state. Any fixture/order dependence or mismatch is a blocker; fix isolation rather than remove assertions. Record per-job wall and billed minutes; rerun exact source to estimate variance.
2. Only after independent hosted evidence and explicit review, refactor the original workflow's existing `checks` implementation into `core` (unchanged deployment synthetic/identity tests, exact build/full web unit+TS, Go/vet, Compose/drag, independently allocated account-registration/recovery) plus `browser-shards` (matrix above, no filters or skip). Keep separate original `containerd-image-identity` and all other required checks intact. Core should not reuse any shard DB; all jobs verify source commit, hosted fixture and fail closed. Keep full tests for all changes, including CSS/HTML. Do not edit branch protection to drop a current required check.
3. Preserve the existing workflow name and required check context `checks` by placing an explicit `checks` aggregate job at the existing ID/name. Conceptual future-only gate:

```yaml
checks:
  name: checks
  if: ${{ always() }}
  needs: [core, browser-shards]
  runs-on: ubuntu-24.04
  steps:
    - name: Require every original gate and every browser shard
      env:
        CORE: ${{ needs.core.result }}
        SHARDS: ${{ needs.browser-shards.result }}
      run: test "$CORE" = success && test "$SHARDS" = success
```

This illustrative gate is not active. Verify GitHub's exact required-check identity on an isolated PR and simulate success, failure, missing/skipped, and canceled shards; no `continue-on-error`, no path filters, no nullable outputs treated as success, no privileged artifact or production access. Failure/absence of the aggregator cannot grant merge. Keep current gate until the new aggregate's protection semantics and complete exact test inventory are demonstrated on hosted runners, and review any future change in CI source separately.
