# Optional messenger text performance/security rehearsal

This is an opt-in **synthetic loopback regression and preliminary measurement**, not production acceptance, a benchmark on the real VPS, or a full Stage I result. The ordinary B–F integration checks still run without the expensive workload.

## Reproduce

Use two new disposable PostgreSQL 17 databases, named exactly `phara_platform_fixture` and `phara_messenger_fixture` on literal `127.0.0.1`, with fixture superuser allowed to create isolated restricted roles. Do not reuse deployed databases or forward these names to a VPS. The same fixture suite verifies that identity and messenger runtime roles cannot read each other's databases. It generates fake accounts/session secrets, no real data, seeds history only with SQL and exercises actual HTTP handlers, identity facade, WebSocket, transactional writes and receipt proofs.

On an isolated Linux runner with Go installed:

```bash
export PHARA_LOCAL_SYNTHETIC=1
export PHARA_TEST_PLATFORM_DATABASE_URL='postgres://phara:fixture@127.0.0.1:5432/phara_platform_fixture?sslmode=disable'
export PHARA_TEST_MESSENGER_DATABASE_URL='postgres://phara:fixture@127.0.0.1:5432/phara_messenger_fixture?sslmode=disable'
bash deploy/load/messenger-text.sh | tee messenger-text.log
```

The script neither creates/drops databases nor launches anything on hosted resources. On CI, use a fresh PostgreSQL service with both disposable DBs, `GITHUB_ACTIONS=true`; invoke the script only explicitly on a chosen runner. On Windows, use the same DSNs for a **dedicated** local fixture and run `$env:PHARA_MESSENGER_LOAD='1'; go test ./cmd/phara -run '^TestPlatformContracts$' -v -count=1 -timeout 8m`. Recreate fixtures before every run.

Settings (bounded in Go):
- `PHARA_MESSENGER_LOAD_MESSAGES`: default 100000, 1000–100000.
- `PHARA_MESSENGER_LOAD_USERS`: default 50, 4–50.
- `PHARA_MESSENGER_LOAD_CYCLES`: default 16 operations per user, 8–80.
- `PHARA_MESSENGER_LOAD_PACE_MS`: default 250 ms think time between operations, 100–2000.

Small smoke uses 1000 messages, 4 accounts, 8 cycles, 250 ms. Full preliminary text rehearsal uses all defaults; no automatic workflow dispatch. Avoid simultaneous guest VM, browser, or other load jobs on a workstation. Windows and Android native verification, independent voice performance, workspace concurrent workload, and network/RSS measurement on target hardware remain separate acceptance stages.

## Actual checks and measurement interpretation

- Seed exactly the chosen total (~60% public, 25% private, 15% direct; non-direct streams contain thread replies). Validate paginated main history (10 successive cursor pages, no duplicate IDs, monotonic order, no thread leakage). No seed write is included in client SEND latency.
- Current private/DM outsider gets 404 for history, search, source context/status, replay/direct detail. Public cross-channel reference resolves to neutral unavailable for outsider, with no protected text/location.
- One active worker per synthetic account; fixed closed-loop think time. Each cycle mixes actual history, new send, exact idempotent retry, phrase search in permitted channels, read with issued receipt proof, reaction, unread, reference context. No silent retries: count all expected vs attempted and errors, including rate-limit/timeout. Validate unique persisted new message IDs. This is measured throughput, not a constant-arrival open-loop saturation test.
- Separate real two-device WS receiver sees 12 committed messages, ACKs actual replay boundary, both IDs/cursors match without duplicates. Publish 3 while devices disconnected; resume against independently created second server using last cursor, verify exactly the missed IDs, no resurrection. Existing B–F suite independently covers membership revoke/rejoin, exact recipient receipts, context revision invalidation, hides/tombstones, moderation, and safe reaction/search ACLs.
- Log one JSON line `MESSENGER_TEXT_LOAD_REPORT`: fixture population, planned/attempted/missed semantic operations, success/error counts, wall time & measured ops/s; per-operation nearest-rank p50/p95/p99/max of **successful** requests and errors separately; WS publisher HTTP latency and server-message-created→receiver-observed (includes persistence time, not falsely claimed exact commit time); response bytes; Go process peak sampled heap/runtime Sys during mixed operation phase, DB logical size, runtime, configured pool concurrency. The Go process contains server and client harness; Go memory is **not** PostgreSQL RSS nor process OS RSS. Record hardware/cgroup CPU/RAM and PG RSS separately when performing true target test.
- Goals in architecture: send p95 <200 ms, local server-created→visible ≤500 ms, history/search p95 ≤500 ms, zero errors/missed/duplicate messages. This harness reports actual values rather than treating preliminary shared-host p95 as hard production promises; correctness/errors fail the test. Only a documented run at 100k/50 plus independent concurrent workspace/voice tests can address full Stage I performance.

## Recorded small smoke (not full target)

Local isolated PG17, Windows host, 24 logical CPUs, Go 1.27.5, 4-connection messenger pool, 32 MiB PG shared buffers. Explicit 1000 seeded messages / 4 accounts / 8 cycles / 250 ms think time. Restricted-role B–F + load suite passed in 9.65 seconds (load subtest 2.34 seconds); mixed phase 2.036 s, 32/32 semantic operations and 4 ticket requests, zero errors/missed/duplicate IDs, 17.68 mixed requests/s. Validated 500 paginated rows, 4 unique persisted sends, 12/12 actual created IDs on each of two devices, 3/3 after offline/reconnect to second server. Server ACK was verified before reconnect. Sampled mixed phase peak Go heap 8,123,800 bytes (runtime Sys 30,796,024 bytes); DB size 11,007,667 bytes.

Successful-operation p95 (ms; only four mixed samples per kind, 24 WS live arrivals): send 5.48, retry 3.14, history 10.61, search 4.18, read 7.73, reaction 3.43, unread 1.53, context 4.08, WS server-created→receive 6.54. These are smoke observations only, not representative throughput or target-scale latency. Full 100k/50 and workspace/voice concurrent performance are still unmeasured.

## Recorded target-population local rehearsal (100k / 50)

Actual isolated run completed at implementation tree `44ba6d33ed5b67d4cdd770c1ea0cab645ce63a85a6bf70e4e0b7fe8d397173cc`. Full machine-readable observations: [messenger-text-load-100k-report.json](messenger-text-load-100k-report.json).

Host Windows (AMD Ryzen 7 8840HX, 24 logical CPUs); 20.63 GiB available before start, no active competing sandbox/VM/DB. Go 1.27.5, `GOMAXPROCS=4`, messenger DB pool 4, PG17 with 32 MiB shared buffers, 35 max connections, work_mem 2 MiB / maintenance_work_mem 32 MiB, parallel workers and parallel gather disabled. These are software resource limits, not a dedicated OS CPU quota. Two fresh restricted-role databases, same-host HTTP/WS; fixture stopped and port closed after run. No production data, service, network or remote action.

Full B–F integration + load fixture **PASS** in 19.45 s (load subtest 12.05 s including 5.91 s seed). Exactly 100,000 seeded messages and 50 authenticated actors, 16 semantic operations each, 250 ms think time; **800/800 planned semantic attempts**, 50 ticket requests, 0 errors, 0 missed, 0 duplicate new IDs, 100 persisted sends + 100 exact idempotent retries. Mixed phase 5.1437 s, 165.25 requests/s including ticket requests (155.53 semantic operations/s). Verified 500 ordered main-history rows without thread/duplicate leakage, private/DM source ACL negative cases, no exposed private reference metadata, actual WS 12/12 messages on both live devices + 3/3 after offline/reconnect to a fresh server with persisted ACK. No WS errors. Fixture DB logical size 120,379,059 B; peak sampled mixed-phase Go heap 14,040,856 B and runtime Sys 36,227,320 B (not PG or OS RSS).

Successful request latency (milliseconds, nearest-rank percentiles):

| Operation | N | p50 | p95 | p99 |
|---|---:|---:|---:|---:|
| Send | 100 | 6.24 | 15.14 | 17.31 |
| Exact retry | 100 | 2.08 | 4.39 | 5.22 |
| History | 100 | 16.20 | 67.46 | 70.07 |
| Search | 100 | 150.72 | 285.71 | 292.08 |
| Read receipts | 100 | 4.85 | 33.48 | 64.38 |
| Reaction | 100 | 1.05 | 5.22 | 6.31 |
| Unread | 100 | 221.83 | 321.02 | 340.42 |
| Context | 100 | 2.23 | 257.44 | 280.88 |
| Ticket | 50 | 5.67 | 8.28 | 68.00 |
| WS publication HTTP (separate burst) | 15 | 3.85 | 8.83 | 8.83 |
| WS server-created → live receive | 24 | 3.48 | 5.18 | 7.11 |
| WS server-created → replay receive | 3 | 5.25 | 7.84 | 7.84 |

The initial local performance budgets for send (<200 ms p95), history/search (≤500 ms p95), created-to-observed WS (≤500 ms p95) and correctness were met **in this finite text-only run**. Unread/search/context are the highest mixed p95 values and should be first profiling targets if later deployment/network/concurrent tests show regression; this result does not identify their precise bottleneck. A 5.14 s closed-loop burst is not prolonged saturation testing, and the WS stage is a separate burst rather than media or mixed CPU contention. Full Stage I still requires the integrated release with target deployment-equivalent network, concurrent workspace and voice, resource/restore/native acceptance, and fresh CI on the actual candidate. No production SLA or media latency implied.
