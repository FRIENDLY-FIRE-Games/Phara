# Synthetic additive rank dump/restore recovery gate

The new fixed `dev-check/rank-recovery/**` scope runs only the PostgreSQL
recovery compatibility fixture, no browser/Node/full CI/native/release work.
It uses the same pinned ephemeral GitHub-hosted runner and reviewed PostgreSQL
17.12/Go image digests, no secret, environment, production endpoint or actual
user data. The shell checks the exact fixture flag, creates two fresh explicitly
named disposable databases, writes a temporary synthetic custom-format pg_dump,
logs only its SHA-256, restores it with actual PostgreSQL pg_restore into the
second database, then removes the temporary archive. No backup is returned,
uploaded or connected to any production or user server.

The Go fixture first runs all historical 67 migrations and actual legacy route
compatibility, installs all three test-only additive rank schemas, persists
non-default rail/tree/Kanban order through actual dormant rank handlers. It
compares deterministic schema/placement/navigation/document/task/history
fingerprints after the real dump/restore. It checks legacy readers still return
title-/number-sorted shapes and restored ranked readers return the actual
persisted non-default order/version, then uses ordinary legacy visibility,
parent and status writers on the restored database to verify restored trigger
functions and unchanged source fingerprint. The source schema also completes
disposable down-rehearsal after the backup test.

This is real synthetic pg_dump/pg_restore proof, distinct from the earlier
additive schema compatibility/rollback retaining data proof. It is not a real
production backup, encryption/restore procedure, historical release binary
startup or live recovery. Those remain explicit pre-activation gates; choose
numbered migrations only after re-fetching main and coordinating concurrent
schema plans. Do not mount ranked handlers, register numbered production
migration, enable feature flag, deploy or publish client releases tonight.
Normal full exact PR checks remain mandatory before the later release batch.
