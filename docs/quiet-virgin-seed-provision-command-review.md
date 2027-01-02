# Quiet delivery committed seed provisioning (source review)

After the independently authorized virgin owner/writer admission completes, the
runtime needs the exact same committed seed at both roles. This command uses
the existing committed-ledger readers rather than accepting arbitrary JSON.

* Role-local binary command: `quiet-virgin-seed-provision`, exactly one argument.
* Requires all admission and optional delivery/control modes off, the actual
  running services stopped or held independently (local flags do not prove
  remote process state), and the previously protected role-local pin.
* Inputs: `PHARA_QUIET_VIRGIN_EPOCH_PIN_SHA256` and
  `PHARA_QUIET_VIRGIN_SEED_SHA256`, exact lowercase nonzero canonical hex
  digests from the independently approved pin and actual committed seed.
* Existing exact Workspace 74/Messenger 13 readers verify fresh committed
  ledger state, identities, signature/digests and generation-one evidence.
  Each role uses its own DB credentials and does not receive another role's
  keys. There is no cross-DB atomic operation; runtime independently checks
  the resulting committed map.
* Requires an existing role-local output directory mounted at
  /run/phara-quiet-seed-provision, UID/GID 10001, mode 0700, no links.
  Writes only seed.json, mode 0400. The output is exclusively staged,
  synchronized, atomically published without replacement, and reverified.
  Re-running the identical command against identical committed evidence is
  idempotent. A mismatching or malformed existing file is never overwritten.
* No HTTP listener, no secret/payload stdout, no DB writes, no automatic
  delivery, account invitation or role/key provisioning. Non-Linux fails
  closed. This is not a new interactive approval layer.

After independent comparison of both role results against the actual expected
domain digest, mount each output read-only under the exact runtime seed name:
owner /run/secrets/phara_workspace_alert_seed.json; writer
/run/secrets/phara_quiet_fence_seed.json. The existing runtime startup
validates exact scope, key roles, committed ledger and corresponding seed
digests. The 8444/8445 private TLS deployment remains separate from the
8446 admission network and the existing 8443 Presence endpoint.

No live operation has been run. Existing source verifies all/here audiences
for ordinary authorized human senders (here = online); optional delivery is
still disabled. DND/quiet policy denies prospective optional permits on the
verified owner decision; ordinary presence still excludes persisted DND
and it must not be surfaced until the restart-safe ordinary mode contract
is implemented. Independent incoming account-call invitation delivery is
not implemented; same-room ring permits are not a substitute.