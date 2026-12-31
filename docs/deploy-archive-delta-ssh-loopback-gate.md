# Dedicated hosted genuine SSH loopback gate (source only)

Independent review child of `d7adda93` (actual committed source bundle and
local process stage proof) with the stage/protocol source unchanged. Local
Ubuntu WSL has SSH client but no `sshd`; do not install or start anything there.
No test keys generated, no listener, no real SSH/production access in this turn.

## Exact hosted candidate scope

`.github/workflows/archive-delta-ssh-loopback-review.yml` is push-triggered
**only** for literal `review/deploy-archive-delta-ssh-loopback` in the same
Phara repo. No main/PR/scheduled trigger. Read-only contents permission, exact
event SHA checkout with pinned action/no persisted credentials, exact named
branch and actual clean source verified. **Pushing this named branch triggers
one focused job; do not push before separate root review/authorization.** No
production secrets/env, artifacts, release, deployment or normal CI edits.

`deploy/test-archive-delta-ssh-loopback-review.py` explicitly requires the
existing hosted runner `/usr/sbin/sshd`, `ssh`, `ssh-keygen`, unprivileged user,
and actual existing privilege/runtime paths. No package install, sudo, account
changes, system SSH config edits or alternative server. Ephemeral synthetic
Ed25519 host/client/denied test identities generated only inside the actual
future runner's private owner0700 temp under its existing home directory
(StrictModes-safe ancestry, exact UID/mode), never production keys. Fixture
separate native `/tmp/phara-archive-stage-fixture-*` root for existing hard-OFF
stage's fixture-only branch. Fixed temporary sshd config with exact loopback
IPv4 high port, only exact current runner account/public-key auth, strict modes,
no password/PAM fallback, no agent/port forwarding/PTY, no external listener,
no persistent service. Actual `sshd -t` and `-T` resolved policy checks before
start. Exact owned process socket inode inspected to prove only
`127.0.0.1:<highport>` listener, not a generic network scan. Known-host pin
constructed directly from ephemeral host public key, no trust-on-first-use or
outside DNS/network. If existing unprivileged sshd or account/StrictModes/
privilege separation paths cannot support this fixture, explicit BLOCKED; do
not create system directories, change account state or weaken auth.

Uses actual `SshTransport` SSH argv and fixed embedded source/receipt manifest
stage commands. Only synthetic fixture subclass appends explicit private root
and daemon config `SetEnv PHARA_ARCHIVE_STAGE_FIXTURE=1`; ordinary argv and hard
OFF unchanged. Actual clean Git source bundle/14 registered dynamic paths and
synthetic original verifier receipt, no real artifact/server access. Explicit
wrong host known-key and denied client identity must fail before stage creation.
Actual cold full and warm zero-byte same exact verified pair over SSH, source
and current receipt/full SHA verification, actual receiver EOF/marker/ACK and
successfully exited process required. Real interrupted/corrupt transfer denies
and removes exact owned stage without finalizing; unsafe cache cold fallback
before writes, superseded current-main check denies finalize/fallback, staged
source tamper exact prewrite cleanup, finalize-issued refusal terminal stage
retained and explicit fixture cleanup. `vps.sh` live invocation remains hard
OFF; synthetic final proof only. Exact daemon process termination, synthetic
key directory and stage/fixture cleanup required. No Docker or previous broad
protocol/OCI run repeated in this focused SSH gate.

Local validation only: Python AST and YAML exact branch/read-only checks;
actual hosted SSH proof **not run**. If the existing runner account is locked,
sshd missing/unprivileged preflight fails, or actual host-key/privacy checks fail,
stop and diagnose. Do not retry a failed hosted job without a concrete reviewed
source-only correction and root coordination. This is not a production
workflow or authorization to install private cache/enable ordinary stage.
