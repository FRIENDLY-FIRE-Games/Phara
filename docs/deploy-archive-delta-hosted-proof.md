# Archive delta POSIX proof and dedicated hosted real-archive gate

Frozen protocol `0e8a9d1f6e301d335ef786d8e740063794ab424d04f133a076f9aa436dcc4133`
unchanged. Actual official archive measurement `b23df913` remains independent.
No production listener, cache installation, workflow activation or release.

## Genuine POSIX evidence (local existing Ubuntu WSL, no Docker)

The previously skipped private cache fixture ran as unprivileged UID1000,
Python3.10.12 on the native WSL temporary ext2/ext3 filesystem, not the Windows
NTFS mount. Copied and compared the exact frozen protocol, test and original
verifier files (SHA256 respectively
`33206eb485e1e3ecafdde4761c8dbea18b09ce0380bd13dd0fed8a16252d296b`,
`a94a68207508e234a897ee6f7645df247b3455192cb96157d86cc80476ee9809`,
`d208b3948ad26cad411aa0ad6f7e63196f164197814e9a83b20da7ed73b01e24`).
`test_private_cache_cold_warm_and_unsafe_inventory` PASS0.735s, genuine
owner/mode private directory/file, cache rollover, stale/mode/hardlink/
fixed-name symlink, interrupted inventory rejection; exact cleanup0.

Added narrow `test_private_cache_contention_and_lock_nofollow`, actual separate
unprivileged child process tries Linux nonblocking flock while actual owner
lock held and must fail; separate descriptor in same process also denied,
release/reacquire works. Wrong mode/hardlink/lock-file symlink refused, symlink
target unchanged. Initial new test child string had a SyntaxError before the
kernel assertion; corrected only fixture quoting. Exact single corrected test
PASS0.056s, cleanup0. No broad repeat of nine portable tests. Foreign UID
creation was not attempted (unprivileged); source explicitly checks actual
owner UID on every cache file/directory and lock. No Docker or external
network activity in WSL.

## Hosted review-only source (not pushed or invoked)

`.github/workflows/archive-delta-hosted-review.yml` is scoped only to a push
of the literal review branch `review/deploy-archive-delta-hosted` in the same
Phara repo. No main/PR/scheduled trigger. **Do not push unless root explicitly
reviews this exact SHA and approves the single focused hosted run**: pushing
this named branch would trigger it. `contents: read`, pinned checkout exact
event SHA with persisted credentials disabled, actual source rechecked, no
production secrets, upload, publish, deployment or CI gates changed.

The dedicated `deploy/test-archive-delta-docker-review.py` will use an
unprivileged ephemeral GitHub-hosted Linux runner, existing Docker daemon and
GNU gzip, no registry/pull/external image or network build, all images built
`FROM scratch` with random synthetic exact private fixture tags checked absent
first. No container execution; shared2MiB random bytes + changed synthetic
layer produce two *real* old/new image pairs. actual Docker image save through
`gzip -n --rsyncable`; unchanged original verifier derives exact archive/OCI
manifest and current receipt then checks cold whole transfer / warm changed
pair through actual duplex protocol, exact outer bytes, actual daemon
missing-pair imports, identity and zero-reload reuse, existing divergent tag
refusal. Actual corrupt/interrupt frames denied and no receiver archive
retained. Synthetic cache promotion only after successful original daemon
verifier, not a real release. Require genuine nonzero reuse in changed pair;
no skipping this predicate. Owned exact tag/temp cleanup, no global prune or
system daemon configuration, per-command and job deadlines. No alternate
remote host/context accepted, no real app data or credential path.

Only source syntax/YAML inspected locally, not actual hosted/daemon result.
If the runner lacks real OCI descriptors, `--rsyncable` or sufficient exact
chunk overlap, stop on the explicit failed gate; no fake or bypass. Existing
ordinary cross-store/CI checks may still run later on the integrated release;
this focused job is not a replacement. No actual SSH wrapper, producer or
ordinary workflow change in this candidate; after genuine hosted proof the
next step is fixed authenticated stage/SSH integration as already described
in `deploy-archive-delta-protocol-review.md`, before any production activation.
