# Focused development checks (opt-in, never release approval)

Intermediate changes that already passed local model/browser tests can run a
single named hosted test without creating a pull request. The first fixed scope
is `dev-check/kanban-rank/**`; it only runs the real Kanban auth HTTP + isolated
PostgreSQL + Playwright browser fixture. Push an exact reviewed commit to that
branch namespace in the existing authorized repository. This repository is
public; branches and runs are public too. Never put private data, credentials,
real account material, actual server information, or local notes in a branch.

The workflow triggers only on pushes to that scoped namespace and only for the
original repository. It uses ephemeral GitHub-hosted Ubuntu 24.04, read-only
contents, a pinned checkout and Node action, exact Node version, locked npm
packages, reviewed Playwright Chromium version and pinned Go image digest.
PostgreSQL is the already reviewed exact 17.12 fixture release. The resolved
image digest is logged for reproducibility. No arbitrary dispatch inputs,
self-hosted machines, repository/production secrets, environment, publish,
deploy, artifact handoff, signing credentials or production endpoints. It
creates a fresh disposable database and a loopback-only synthetic HTTP host.
The focused job name is distinct from protected `checks` and `dependencies`.
No protected required check, branch rule, release or deploy workflow is changed.

This path intentionally does **not** substitute for final combined PR checks.
Collect coherent related changes on an integration branch, retain the exact
focused head/test evidence, and then open a normal PR. The full exact PR CI,
required `checks` and `dependencies`, relevant native/media/settings checks
and ordinary release gates remain mandatory. A later source change invalidates
prior focused evidence for affected behavior; run only the specific check again
until integration. Never set or simulate required check statuses.

`dev-check/cross-rank/**` runs only the changed real tree + Kanban cross-container fixtures and combined schema compatibility gate on the same isolated pinned setup. No PR is needed. Future fixed Board, quiet-state, Windows or Android jobs require separate
review of their existing test harness, pinned inputs and isolation before adding
an allowlisted namespace/job. Do not copy all full workflows into this file or
accept shell/command strings as user input. Do not open a PR on the dev-check
branch merely to trigger focused checks; that would correctly trigger normal
PR CI and duplicate work.
