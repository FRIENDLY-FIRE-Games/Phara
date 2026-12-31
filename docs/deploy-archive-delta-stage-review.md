# Fixed authenticated staged SSH wrapper review (ordinary hard OFF)

Independent child of hosted-green protocol `56f52528` (run52879506147, real
scratch OCI archive warm84.94% saving) and actual official archived transition
measurement `b23df913` (75.18% total saved bytes). No production workflow edit,
actual producer invocation, SSH connection, credential access, cache install,
ordinary route or deployment changes. `LIVE_STAGE_APPROVED=False` is explicit
and checked before any ordinary `/opt/phara` path access.

## Concrete implementation

- `deploy/archive-delta-stage-review.py`: exact fixed source inventory copied
  from original deployment tar (34 original source files plus protocol and
  stage wrapper); actual registered dynamic paths restricted to current M071
  query/migration/guard namespace and exact registry output. Independent source
  bundle SHA256/length and canonical source manifest per-file SHA256/length bind
  source commit, current receipt digest and randomly generated stage token.
  No arbitrary path in remote argv or tar; max16MiB/128 source entries, regular
  members only, no duplicate/symlink/hardlink/path traversal or extra entries.
  Exact known source files are rehashed again before transfer and finalization,
  inventory and owner0700/0600 checked, actual staged source registry re-run and
  exact list compared. Fixed unique `.release-delta.<32hex>` stage under future
  `/opt/phara`, private lock, 45-minute age bound, canonical phase marker and
  fsync. No direct source or archive substitution. Existing verified archive
  protocol validates current receipt and full reconstructed outer SHA/length
  before verified marker; rechecks again before finalization. Cache unavailability
  can select full-byte cold protocol only before receiver begins. No retry after
  write in same stage. Only exact owned marked stage is cleaned; committing or
  uncertain stage is retained for operator review.
- `deploy/archive-delta-ssh-review.py`: proposed exact producer
  `docker image save | gzip -n --rsyncable` with original archive SHA/length;
  future build must still perform original official artifact ZIP/provenance
  verification and original `derive`. Source pack uses actual clean Git HEAD,
  exact regular blob bytes, existing `schema-maintenance-registry --archive-paths`,
  and already verified official artifact receipt/archives. No new credential
  store: future approved workflow supplies existing protected key and known-host
  *file paths only*. Strict host verification, explicit identities-only/no agent,
  no proxy, no local/forwarded command options, fixed remote `python3 -I -c`
  embedded exact source with only bounded stage identity args, no arbitrary
  remote command or path, no new host ports. Source stage prepare, duplex archive
  transfer and finalization are distinct authenticated operations; sender waits
  verified ACK **and** successful receiver process exit/marker persistence before
  rechecking actual GitHub current main. Production orchestration requires actual
  existing `gh api ... /git/ref/heads/main` check before prepare and immediately
  after transfer; superseded source cannot finalize or fall back. Finalization
  calls existing unchanged `vps.sh` only after future explicit live approval,
  preserving its original deployment lock, schema/memory/backup/daemon/source
  and health gates. Cache promotion after real vps success only, optional cache
  failure cannot substitute or authorize deployment. Prewrite fallback flag true
  only when exact stage cleanup confirmed and source not superseded; caller must
  recheck main before separate original full route. Prepare failure with unknown
  stage cleanup stops. Any finalize-issued failure/uncertain result is terminal,
  no automatic cleanup/redeploy/full upload. Successful deployment with cleanup
  failure is likewise not retried. Bounded exact child processes, control output,
  duplex metadata and timeout; no server or SSH invocation in ordinary use.

## Actual focused local evidence

Existing WSL Ubuntu provides SSH client and `ssh-keygen` but **no sshd**; no
installation, real or ephemeral credential key generation, listener or network
probe was attempted. Actual local POSIX subprocess fixture uses exactly the
same embedded remote program, fixed argv with explicit temporary fixture root,
real anonymous process stdin/stdout pipes and original archive verifier/synthetic
Docker-save fixture. It never uses an SSH connection or executes `vps.sh`; fixture
finalization reports source/archive proof only. Six focused tests green on
native unprivileged WSL filesystem (first3.633s, then after exact inventory and
superseded-source hardening9.752s): cold full/warm zero exact previous pair,
source changed before finalize/after transfer, source tamper/extra file before
transfer, finalize-issued refusal retained, unsafe tar/incorrect outer digest,
strict fixed SSH argv and ordinary hard-OFF. Exact source-only discrepancy in
new inventory insertion corrected before actual tests; no broad old suite.
After a negative teardown ResourceWarning, bounded process cleanup tightened
and only affected test rerun with ResourceWarning promoted: PASS1.231s, no
warning, cleanup0. Source allowlist independently compared with actual current
workflow source tar: exact34 originals plus two review files, 14 actual current
registered dynamic paths. Existing registry returned all14 locally. No actual
keys, remote host or production path used. Temporary source copies and fixture
directories cleaned. Real SSH loopback/actual hosted credential/host-key boundary
still unverified; this is **not** release-ready activation evidence.

## Authorization and next gate

1. Review exact source and immutable candidate. A dedicated isolated actual
   SSH loopback proof must use already available OpenSSH server or separately
   authorized disposable hosted fixture with one ephemeral test-only identity,
   pinned test host key, no external listener/production credentials and exact
   cleanup. Exercise the exact staged wrapper+protocol, wrong host key/identity,
   source tamper, interruption, unsafe cache, superseded current-main check,
   finalization acknowledgment/uncertain stop, cold fallback before writes.
   No install or server config modification on workstation/live host.
2. Prove actual exact committed source tar/registry with actual reviewed
   transition paths (no missing helper), actual new rsyncable official artifact
   with original producer/ZIP receipt and real isolated daemon verify. Existing
   hosted scratch proof and real official archive overlap already archived;
   don't rerun identical suites absent changed source. Actual source packaging
   and SSH process integration are additional distinct gates.
3. Root review proposed producer and ordinary workflow source diff separately.
   Explicit operator authorization for fixed private cache under `/opt/phara`,
   ownership, <=1–2GiB bounded lifecycle, same SSH trust/keys and current-main
   recheck, no new registry/network endpoint. Only then change the hard OFF
   and wire reviewed workflow to actual source/receipt. Never activate by this
   review branch or by a fixture callback. No new migration, backup policy,
   signer or source verifier changes; existing full upload remains cold fallback
   if all prewrite conditions and current authority remain true.
