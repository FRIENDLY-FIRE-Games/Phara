# Disposable voice pilot executor (test-only)

Sequential follow-up to reviewed deployment interlock d2d571aa (#176); no
production activation path. The code only runs the fixed disposable hosted
fixture and is not included in the production tar allowlist/compose.

- `node deploy/load/messenger-media-pilot-executor.mjs --check` prints exact
  deterministic preparation/activation/rollback plan and exits without Docker,
  file writes, credentials or network. Actual entry rejects every other argument
  except `--fixture-run`, only under Linux GitHub-hosted CI, exact unique
  /tmp/phara-pilot-ci.* directory, project phara-pilot-ci-* and inherited flock FD.
- Uses previously validated pinned HAProxy/Caddy/LiveKit/Node fixture images,
  strictly internal networks, no published host ports/permissions or real DDNS,
  test-only keys/cert/CA. Baseline Caddy occupies synthetic front IP's TCP443.
  A scoped fixture-only override moves it to private exact backend and lets mux
  take the same internal front TCP443; proves HTTPS identity and restricted
  TURN/TLS anonymous allocation using prior real ingress probe.
- Capture baseline exact Caddy image, canonical fixture Caddyfile digest/mounts,
  no published ports, private volume creation identity and content sentinels.
  Before changing config, own transition marker under lock; if any stage fails,
  rollback marker, stop only TURN/SFU and mux, restore original Caddyfile bytes
  and original-only front mapping. Check identical image/mount/volume metadata
  and live TLS original front plus two volume sentinel contents. Clear only
  exact fixture markers after all baseline proofs. No removal of volume data
  during rollback; explicit outer hosted teardown disposes only its unique
  synthetic project/volumes after test.
- Mock tests exercise deterministic order and all preflight/activation/rollback
  operation failures. On any rollback failure do not proceed/clear markers. Actual
  hosted workflow runs both successful activation+rollback and deliberately
  failed post-TLS gate+rollback; disposable Docker proof required.
- Existing #167 synthetic real audio and #176 deployment interlock remain separate
  accepted gates. No production Caddy interruption, WAN, capacity, backup,
  DNS, production certificate, credentials, actual voice flag/admission or
  device test by this branch. True production executor is intentionally not
  present; next separate review must handle integration under marker/lock,
  canary admission, certificate renewal, real public IP/ports, backup and
  external testing per deployment review.

Local: deterministic plan and eight Node tests (including existing rollback
planner) pass. Shell and JS syntax checks pass. Local Docker Desktop daemon
unavailable; run the new hosted `Disposable voice pilot executor` only from
reviewed draft. No activation/deployment is authorized.
