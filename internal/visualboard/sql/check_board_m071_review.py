#!/usr/bin/env python3
"""Source-only Board M071 package check. Never connects to PostgreSQL."""
import argparse
import hashlib
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[3]
SQL = ROOT / "internal/visualboard/sql"
PROPOSAL = ROOT / "docs/proposed-071-board-r0.sql"
BASE = "7576688995926b73c90c478bb439eff537cca96d62565d2241a15288f3877486"
PRESENCE = "a4e900c8bf913eb949e3512aa5b91b943d7056bad6b183fb578e7107403836d3"
FILES = (
    "schema_draft.sql",
    "presentation_schema_draft.sql",
    "policy_history_schema_draft.sql",
    "comment_schema_draft.sql",
    "runtime_authority_schema_draft.sql",
)
TABLES = {
    "phara_board_policy", "phara_visual_boards", "phara_board_objects", "phara_board_references",
    "phara_board_operations", "phara_board_operation_targets", "phara_board_labels", "phara_board_lines",
    "phara_board_policy_history", "phara_board_comment_state", "phara_board_comment_threads",
    "phara_board_comment_commands", "phara_board_comment_messages", "phara_board_runtime_authority",
}
FUNCTIONS = {
    "phara_board_claim_sequence", "phara_board_require_receipt_targets", "phara_board_presentation_guard",
    "phara_board_policy_history_immutable", "phara_board_runtime_epoch_monotonic",
    "phara_board_require_runtime_authority",
}
TRIGGERS = {
    "phara_board_claim_sequence", "phara_board_require_receipt_targets", "phara_board_presentation_object_guard",
    "phara_board_presentation_line_guard", "phara_board_presentation_label_guard", "phara_board_policy_history_immutable",
    "phara_board_runtime_epoch_monotonic", "phara_board_runtime_objects", "phara_board_runtime_labels",
    "phara_board_runtime_lines", "phara_board_runtime_refs", "phara_board_runtime_receipts",
    "phara_board_runtime_targets", "phara_board_runtime_revision",
}
PRESENCE_TABLES = {
    "phara_presence_review_epoch", "phara_presence_review_catalog", "phara_presence_review_templates",
    "phara_presence_review_choices", "phara_presence_review_activity", "phara_presence_review_leases",
    "phara_presence_review_checkpoint", "phara_presence_review_catalog_actions",
    "phara_presence_review_connection_handles", "phara_presence_review_direct_requests",
    "phara_presence_review_direct_budget",
}


def require(condition, label):
    if not condition:
        raise SystemExit(f"Board M071 source check failed: {label}")


def git(repo, *args):
    return subprocess.check_output(["git", "-C", str(repo), *args])


def sha(data):
    return hashlib.sha256(data).hexdigest()


def read_lf(path):
    return path.read_bytes().replace(b"\r\n", b"\n")


def names(pattern, text):
    return re.findall(pattern, text, re.MULTILINE | re.IGNORECASE)


def exact_names(found, expected, label):
    require(set(found) == expected and len(found) == len(expected), label)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--presence-worktree", type=Path, required=True)
    args = parser.parse_args()
    require(git(args.presence_worktree, "rev-parse", PRESENCE).decode().strip() == PRESENCE,
            "exact Presence reference")
    presence = git(args.presence_worktree, "show", f"{PRESENCE}:docs/proposed-070-presence-status.sql")
    exact_names(names(r"^CREATE (?:UNLOGGED )?TABLE (\w+)", presence.decode()), PRESENCE_TABLES,
                "Presence exact M070 relation inventory")
    exact_names(names(r"^CREATE UNLOGGED TABLE (\w+)", presence.decode()),
                {"phara_presence_review_activity", "phara_presence_review_leases", "phara_presence_review_connection_handles"},
                "Presence exact unlogged relations")
    proposal = read_lf(PROPOSAL)
    inputs = []
    last = -1
    for name in FILES:
        path = f"internal/visualboard/sql/{name}"
        raw = git(ROOT, "show", f"{BASE}:{path}")
        require(raw == read_lf(SQL / name), f"unchanged source {name}")
        blob = git(ROOT, "rev-parse", f"{BASE}:{path}").decode().strip()
        head = f"-- BEGIN EXACT REVIEW INPUT {name} blob={blob} sha256(LF)={sha(raw)}\n".encode()
        tail = f"-- END EXACT REVIEW INPUT {name}\n".encode()
        require(proposal.count(head) == 1 and proposal.count(tail) == 1, f"exact tagged block {name}")
        start = proposal.index(head)
        stop = proposal.index(tail)
        require(start > last and proposal[start + len(head):stop] == raw, f"exact block order/bytes {name}")
        last = stop
        inputs.append(raw)
        print(f"{name} {sha(raw)}")
    ddl = b"\n".join(inputs).decode()
    exact_names(names(r"^CREATE TABLE (\w+)", ddl), TABLES, "exact Board table inventory")
    exact_names(names(r"^CREATE FUNCTION (\w+)\(", ddl), FUNCTIONS, "exact Board function inventory")
    exact_names(names(r"^CREATE (?:CONSTRAINT )?TRIGGER (\w+)", ddl), TRIGGERS, "exact Board trigger inventory")
    exact_names(names(r"^REVOKE EXECUTE ON FUNCTION (\w+)\(\) FROM PUBLIC;", ddl), FUNCTIONS,
                "original trigger PUBLIC revokes")
    require("CREATE DOMAIN phara_board_uuid AS uuid" in ddl, "exact Board domain")
    require(not (TABLES & PRESENCE_TABLES), "Board/Presence namespace separation")
    text = proposal.decode()
    require("generate_series(1,70)" in text and "SET LOCAL search_path=public,pg_catalog;" in text,
            "exact predecessor and search path guard")
    require(not names(r"^\s*INSERT\s+INTO\s+(?:public\.)?phara_schema_migrations", text),
            "proposal never registers ledger")
    catalog = read_lf(SQL / "board_m071_catalog_review.query").decode()
    acl = read_lf(SQL / "board_m071_owner_acl_review.query").decode()
    restore = read_lf(SQL / "board_m071_restore_acl_review.sql").decode()
    for item in TABLES | FUNCTIONS:
        require(f"'{item}'" in catalog and f"'{item}'" in acl, f"catalog/ACL manifest {item}")
    for item in TRIGGERS:
        require(f"'{item}'" in catalog, f"trigger manifest {item}")
    exact_names(names(r"^REVOKE EXECUTE ON FUNCTION public\.(\w+)\(\) FROM PUBLIC;", restore),
                FUNCTIONS, "exact restore function revoke set")
    require("generate_series(1,71)" in restore and "isolated-m071-recovery-only" in restore and
            "NOT IN(0,owner_oid)" in restore, "restore review gate")
    require("$1::integer IN(70,71)" in acl and "has_function_privilege" in acl and
            "has_any_column_privilege" in acl, "exact predecessor/final ACL and effective checks")
    require("THEN encode(sha256" in catalog and "ELSE NULL END" in catalog, "catalog mismatch fails closed")
    require(not (ROOT / "cmd/phara/migrations/071_visual_board.sql").exists(), "no registered migration")
    require("const schemaVersion = 69" in (ROOT / "cmd/phara/migrate_voice_owner_default.go").read_text(),
            "unchanged current schema version")
    require("const visualBoardRegisteredSchema int = 0" in (ROOT / "internal/auth/board_runtime_read.go").read_text(),
            "managed activation still disabled")
    print(f"Presence proposal SHA256 {sha(presence)}")
    print(f"Board M071 proposal SHA256 {sha(proposal)}")
    for f in ("board_m071_catalog_review.query", "board_m071_owner_acl_review.query", "board_m071_restore_acl_review.sql"):
        print(f"{f} SHA256 {sha(read_lf(SQL / f))}")
    print("M071 SOURCE PACKAGE CHECK PASS (no SQL executed; no catalog pin calculated)")


if __name__ == "__main__":
    main()
