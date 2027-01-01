"""End-to-end permission and CLI checks against the disposable CI release."""
import hashlib
import json
import os
import re
from pathlib import Path
import secrets
import subprocess
import sys
import time
import urllib.error
import urllib.request

ORIGIN = "http://127.0.0.1:8081"
DB = "phara"
CONTAINER = "phara-workspace-ci"


def raw_sql(statement):
    result = subprocess.run(
        ["docker", "run", "--rm", "-i", "--network", "host", "-e", "PGPASSWORD=fixture",
         "postgres:17.12", "psql", "-XAtq", "-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", DB,
         "--set=ON_ERROR_STOP=1"], input=statement, text=True, capture_output=True, check=True)
    return result.stdout.strip()


_fixed_verified=False
def sql(statement):
    global _fixed_verified
    if not _fixed_verified:
        nonce=os.environ.get("PHARA_FIXED_WORKSPACE_FIXTURE_NONCE","")
        oid=os.environ.get("PHARA_FIXED_WORKSPACE_DB_OID","")
        if os.environ.get("GITHUB_ACTIONS")!="true" or os.environ.get("RUNNER_ENVIRONMENT")!="github-hosted" or not re.fullmatch(r"[a-f0-9]{64}",nonce) or not re.fullmatch(r"[1-9][0-9]{0,9}",oid):
            raise RuntimeError("dedicated fixed Workspace recovery fixture required")
        marker=f"phara-fixed-fixture:{nonce}:recovery"
        if raw_sql(f"SELECT current_database()='phara' AND current_user='phara' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND oid={oid} AND datdba=current_user::regrole AND shobj_description(oid,'pg_database')='{marker}') AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls)")!="t":
            raise RuntimeError("fixed Workspace recovery marker or owner mismatch")
        _fixed_verified=True
    return raw_sql(statement)

def hash_token(token):
    return hashlib.sha256(token.encode()).hexdigest()


def cli(token, *args, status=0, input_data=None):
    result = subprocess.run(
        ["docker", "exec", "-i", "-e", "PHARA_TOKEN", "-e", "PHARA_URL=" + ORIGIN,
         CONTAINER, "/usr/local/bin/phara", *args],
        env={**os.environ, "PHARA_TOKEN": token}, input=input_data,
        text=True, encoding="utf-8", capture_output=True)
    assert result.returncode == status, (args, status, result.returncode, result.stderr)
    return json.loads(result.stdout) if result.stdout.strip() else None


def web(token, path, status=200, method="GET", body=None, origin=ORIGIN):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Cookie"] = "phara_session=" + token
    if origin is not None:
        headers["Origin"] = origin
    req = urllib.request.Request(ORIGIN + path, method=method, headers=headers,
        data=json.dumps(body).encode() if body is not None else None)
    try:
        response = urllib.request.urlopen(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        assert response.code == status, (method, path, response.code, status)
        return json.load(response)


def task_detail_conditional(token, tag=None):
    """Fixed existing disposable task; never print receipts or private body."""
    headers = {"Cookie": "phara_session=" + token, "X-Phara-Task-Detail-Cache": "1"}
    if tag is not None:
        headers["If-None-Match"] = tag
    req = urllib.request.Request(ORIGIN + "/api/spaces/1/tasks/2", headers=headers)
    try:
        response = urllib.request.urlopen(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.code, response.headers.get("ETag"), response.headers.get("Cache-Control"), response.read()


def document_version_conditional(token, tag=None):
    """Fixed existing disposable saved version; no private content in logs."""
    headers = {"Cookie": "phara_session=" + token, "X-Phara-Document-Version-Cache": "1"}
    if tag is not None:
        headers["If-None-Match"] = tag
    req = urllib.request.Request(ORIGIN + "/api/spaces/1/documents/2/versions/1", headers=headers)
    try:
        response = urllib.request.urlopen(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.code, response.headers.get("ETag"), response.headers.get("Cache-Control"), response.read()


def verify_http_security(editor_web, editor_id):
    """Exercise the actual release boundary, never the deployed service."""
    path = "/api/spaces/1/documents/2"
    with urllib.request.urlopen(ORIGIN + "/", timeout=15) as page:
        assert page.headers["X-Content-Type-Options"] == "nosniff"
        assert page.headers["Referrer-Policy"] == "no-referrer"
        policy = page.headers["Content-Security-Policy"]
        for directive in ("default-src 'self'", "base-uri 'none'", "form-action 'self'", "frame-ancestors 'none'"):
            assert directive in policy
    req = urllib.request.Request(ORIGIN + path, headers={"Cookie": "phara_session=" + editor_web})
    with urllib.request.urlopen(req, timeout=15) as response:
        assert response.headers["Cache-Control"] == "no-store"
        assert response.headers["X-Content-Type-Options"] == "nosniff"
        assert not response.headers.get("Access-Control-Allow-Origin")
        initial = json.load(response)
    web(None, path, status=401)
    web(None, path + "/mentions", status=401)
    web(None, "/api/spaces/1/tasks/2", status=401)
    assert initial.get("draft") is None
    payload = {"title": initial["published"]["title"], "body": initial["published"]["body"],
               "baseVersion": initial["version"], "revision": 0, "generation": initial["generation"]}
    title = "CI rejected cross-origin card"
    for origin in (None, "null", "https://untrusted.invalid"):
        assert web(editor_web, path + "/draft", status=403, method="PUT", body=payload, origin=origin)["error"] == "origin"
        assert web(editor_web, "/api/spaces/1/tasks", status=403, method="POST", body={"title":title}, origin=origin)["error"] == "origin"
        web(editor_web, "/api/auth/logout", status=403, method="POST", origin=origin)
    assert web(editor_web, path)["canEdit"]
    web(None, path + "/draft", status=401, method="PUT", body=payload)
    web(None, "/api/spaces/1/tasks", status=401, method="POST", body={"title":title})
    # Reject active content and external image resources even from an authorized author.
    paragraph = lambda children: {"type":"doc", "content":[{"type":"paragraph", "content":children}]}
    bodies = [
        paragraph([{"type":"text","text":"unsafe link","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]),
        {"type":"doc","content":[{"type":"image","attrs":{"src":"https://untrusted.invalid/image.png"}}]},
        {"type":"doc","content":[{"type":"paragraph","attrs":{"onclick":"alert(1)"}}]},
        {"type":"doc","content":[{"type":"script","text":"alert(1)"}]},
    ]
    for body in bodies:
        assert web(editor_web, path + "/draft", status=400, method="PUT", body={**payload,"body":body})["error"] == "document-content"
    huge = paragraph([{"type":"text","text":"x"*(1<<20)}])
    web(editor_web, path + "/draft", status=400, method="PUT", body={**payload,"body":huge})
    after = web(editor_web, path)
    assert after.get("draft") is None and after["version"] == initial["version"]
    assert sql(f"SELECT count(*) FROM phara_document_drafts WHERE document_id=2 AND author_id={editor_id}") == "0"
    assert sql("SELECT count(*) FROM phara_tasks WHERE title='CI rejected cross-origin card'") == "0"
    print("PASS release CSP, no-store, anonymous rejection, CSRF, unsafe document content and body limits; no state change")


def verify_domain_and_leader(owner_web, editor_web, editor, editor_id):
    """Prepare synthetic accounts, then exercise actual owner/administrator/team routes."""
    domain_web, domain_cli = secrets.token_urlsafe(32), secrets.token_urlsafe(32)
    sql(f"""
        INSERT INTO phara_accounts(id,email,activated_at,totp_secret) OVERRIDING SYSTEM VALUE
        VALUES (54,'domain-user@other.test',now(),''),(55,'inactive-user@other.test',NULL,'');
        SELECT setval(pg_get_serial_sequence('phara_accounts','id'),55);
        INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified)
        VALUES (decode('{hash_token(domain_web)}','hex'),54,now()+interval '1 hour',false);
        INSERT INTO phara_cli_connections(account_id,token_hash,expires_at)
        VALUES (54,decode('{hash_token(domain_cli)}','hex'),now()+interval '1 hour');
    """)
    team1, team2 = "/api/auth/teams/1/members", "/api/auth/teams/2/members"
    domains = "/api/spaces/1/domains"
    doc = "/api/spaces/1/documents/2"
    assert sql(f"SELECT is_leader FROM phara_team_members WHERE team_id=1 AND account_id={editor_id}") == "f"
    web(editor_web, team1, status=404)
    # Bootstrap the fixture administrator role only for the actual leader designation.
    sql("UPDATE phara_accounts SET is_first_admin=true WHERE id=1;")
    try:
        assert web(owner_web, team2)
        web(owner_web, team1, method="PUT", body={"email":editor["email"],"leader":True})
    finally:
        sql("UPDATE phara_accounts SET is_first_admin=false WHERE id=1;")
    assert any(member["id"] == editor_id and member["leader"] for member in web(editor_web, team1))
    web(editor_web, team2, status=404)
    web(editor_web, team2, method="PUT", body={"email":"domain-user@other.test"}, status=404)
    web(editor_web, team1, method="PUT", body={"email":"inactive-user@other.test"}, status=404)
    web(editor_web, team1, method="PUT", body={"email":"domain-user@other.test","leader":True}, status=403)
    web(editor_web, team1 + f"/{editor_id}", method="DELETE", status=403)
    web(editor_web, team1, method="PUT", body={"email":"domain-user@other.test"})
    assert any(member["email"] == "domain-user@other.test" and not member["leader"] for member in web(editor_web, team1))
    print("PASS administrator sets leader; leader manages only own team and confirmed non-leader accounts")
    # Team membership without the allowed domain cannot expose documents or tasks.
    web(domain_web, doc, status=404)
    web(domain_web, "/api/spaces/1/tasks/2", status=404)
    cli(domain_cli, "doc", "get", "2", "--json", status=4)
    assert not any(item["documentId"] == 2 for item in
                   cli(domain_cli, "search", "--fixture-id=00002", "--exact", "--json")["results"])
    web(editor_web, domains, method="PUT", body={"domains":["example.test","other.test"]}, status=404)
    web(owner_web, domains, method="PUT", body={"domains":["example.test","other.test"]})
    assert web(domain_web, doc)["canEdit"]
    web(domain_web, "/api/spaces/1/tasks/2")
    assert cli(domain_cli, "doc", "get", "2", "--json")["id"] == 2
    web(domain_web, "/api/spaces/4/documents/6001", status=404)
    cli(domain_cli, "doc", "get", "6001", "--json", status=4)
    # Domain without a granted team must also deny access, including an already-open session.
    web(editor_web, team1 + "/54", method="DELETE")
    web(domain_web, doc, status=404)
    cli(domain_cli, "doc", "get", "2", "--json", status=4)
    web(editor_web, team1, method="PUT", body={"email":"domain-user@other.test"})
    assert web(domain_web, doc)["canEdit"]
    web(owner_web, domains, method="PUT", body={"domains":["example.test"]})
    web(domain_web, doc, status=404)
    web(domain_web, "/api/spaces/1/tasks/2", status=404)
    cli(domain_cli, "doc", "get", "2", "--json", status=4)
    assert not any(item["documentId"] == 2 for item in
                   cli(domain_cli, "search", "--fixture-id=00002", "--exact", "--json")["results"])
    # The leader cannot change the space policy. The owner can, without acquiring read access.
    assert web(owner_web, "/api/spaces/1")["settings"]["domains"] == ["example.test"]
    web(owner_web, doc, status=404)
    # Restore the original fixture leader membership via actual administrative API.
    sql("UPDATE phara_accounts SET is_first_admin=true WHERE id=1;")
    try:
        web(owner_web, team1, method="PUT", body={"email":editor["email"],"leader":False})
    finally:
        sql("UPDATE phara_accounts SET is_first_admin=false WHERE id=1;")
    web(editor_web, team1, status=404)
    print("PASS domain and granted team are both required; scoped domain grant, membership and domain revocation take effect in current web/CLI sessions")



def run(fixture_file):
    if os.environ.get("GITHUB_ACTIONS") != "true":
        raise RuntimeError("permissions rehearsal may only run on the isolated GitHub CI release")
    fixture = json.loads(fixture_file.read_text())
    assert fixture["documents"] == fixture["tasks"] == 10000
    editor, reader = (next(u for u in fixture["users"] if u["role"] == role and u["space"] == 1)
                      for role in ("editor", "reader"))
    editor_id = 1 + int(editor["email"].split("-")[1].split("@")[0])
    reader_id = 1 + int(reader["email"].split("-")[1].split("@")[0])
    editor_web, reader_web = editor["token"], reader["token"]
    owner_web, outsider_web = secrets.token_urlsafe(32), secrets.token_urlsafe(32)
    editor_cli, reader_cli, outsider_cli, service_cli = (secrets.token_urlsafe(32) for _ in range(4))
    # Seed synthetic users and connections only; role mutations below use the actual API.
    sql(f"""
        INSERT INTO phara_accounts(id,email,activated_at,totp_secret) OVERRIDING SYSTEM VALUE
        VALUES (52,'outsider@example.test',now(),''),(53,'service-permissions@example.test',NULL,'');
        SELECT setval(pg_get_serial_sequence('phara_accounts','id'),53);
        INSERT INTO phara_service_accounts(account_id,name) VALUES (53,'Permissions acceptance');
        INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES
        (decode('{hash_token(owner_web)}','hex'),1,now()+interval '1 hour',true),
        (decode('{hash_token(outsider_web)}','hex'),52,now()+interval '1 hour',false);
        INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) VALUES
        ({editor_id},decode('{hash_token(editor_cli)}','hex'),now()+interval '1 hour'),
        ({reader_id},decode('{hash_token(reader_cli)}','hex'),now()+interval '1 hour'),
        (52,decode('{hash_token(outsider_cli)}','hex'),now()+interval '1 hour'),
        (53,decode('{hash_token(service_cli)}','hex'),NULL);
        INSERT INTO phara_team_members(team_id,account_id) VALUES(2,{editor_id});
    """)
    verify_http_security(editor_web, editor_id)
    verify_domain_and_leader(owner_web, editor_web, editor, editor_id)
    assert web(owner_web, "/api/spaces/1")["canManage"]
    web(owner_web, "/api/spaces/1/documents/2", status=404)  # owner is not implicitly a reader
    web(owner_web, "/api/spaces/5/teams/2", method="PUT", body={"role":"reader"})
    # Spaces 1/4/5: shared, editor-team only, reader-team only.
    path = "/api/spaces/1/documents/2"
    assert web(editor_web, path)["canEdit"]
    assert not web(reader_web, path)["canEdit"]
    web(outsider_web, path, status=404)
    web(editor_web, "/api/spaces/4/documents/6001")
    web(reader_web, "/api/spaces/4/documents/6001", status=404)
    web(reader_web, "/api/spaces/5/documents/8001")
    web(outsider_web, "/api/spaces/1/tasks/2", status=404)
    web(reader_web, "/api/spaces/4/tasks/6001", status=404)

    # Backlinks must enforce access on both sides, including hidden source spaces.
    sql("""INSERT INTO phara_document_mentions(source_id,source_version,position,target_id,quote)
        SELECT id,version,99,2,'synthetic cross-space mention' FROM phara_documents WHERE id=6001;""")
    try:
        assert any(m["documentId"] == 6001 and m["position"] == 99 for m in web(editor_web, path + "/mentions"))
        visible = web(reader_web, path + "/mentions")
        assert visible and all(m["documentId"] != 6001 for m in visible)
        web(outsider_web, path + "/mentions", status=404)
        web(owner_web, path + "/mentions", status=404)
        web(editor_web, "/api/spaces/2/documents/2/mentions", status=404)
        web(reader_web, "/api/spaces/4/documents/6001/mentions", status=404)
        assert visible == sorted(visible, key=lambda m: (m["title"], m["documentId"], m["position"]))
    finally:
        sql("DELETE FROM phara_document_mentions WHERE source_id=6001 AND position=99;")
    print("PASS backlinks enforce both target and source space access")

    assert cli(editor_cli, "doc", "get", "2", "--json")["id"] == 2
    assert cli(reader_cli, "task", "get", "2", "--json")["id"] == 2
    cli(outsider_cli, "doc", "get", "2", "--json", status=4)
    cli(reader_cli, "doc", "get", "6001", "--json", status=4)
    cli(reader_cli, "task", "get", "6001", "--json", status=4)
    query = "--fixture-id=06001"
    assert any(item["documentId"] == 6001 for item in cli(editor_cli, "search", query, "--exact", "--json")["results"])
    assert not any(item["documentId"] == 6001 for item in cli(reader_cli, "search", query, "--exact", "--json")["results"])
    print("PASS owner management separate from read; shared and closed spaces; HTTP and CLI access/search")

    draft = cli(editor_cli, "doc", "get", "2", "--draft", "--json")
    marker = "A synthetic private draft from the Phara command line."
    changed = draft["markdown"] + "\n\n" + marker + "\n"
    revision = cli(editor_cli, "doc", "save", "2", "--draft", "--version", draft["version"],
                   "--file", "-", "--json", input_data=changed)["version"]
    assert marker in json.dumps(web(editor_web, path)["draft"])
    assert marker not in json.dumps(web(reader_web, path)["published"])
    cli(editor_cli, "doc", "save", "2", "--draft", "--version", draft["version"],
        "--file", "-", "--json", input_data=changed, status=5)
    cli(editor_cli, "doc", "publish", "2", "--version", revision, "--json")
    assert marker in cli(reader_cli, "doc", "get", "2", "--json")["markdown"]
    assert marker in json.dumps(web(reader_web, path)["published"])
    print("PASS real CLI draft, web visibility, stale version rejection and publication")

    # Complete the revision lifecycle using the actual owner role, not a bypass.
    sql("INSERT INTO phara_team_members(team_id,account_id) VALUES (1,1);")
    history = web(owner_web, path + "/versions")
    assert history["canRestore"] and history["currentVersion"] == 2
    assert not web(editor_web, path + "/versions")["canRestore"]
    assert not web(reader_web, path + "/versions")["canRestore"]
    restore = {"expectedVersion": history["currentVersion"], "expectedGeneration": history["generation"],
               "expectedRevision": history["currentRevision"]}
    route = path + "/versions/1/restore"
    web(editor_web, route, method="POST", body=restore, status=403)
    web(reader_web, route, method="POST", body=restore, status=403)
    web(owner_web, route, method="POST", body={**restore, "expectedVersion":1}, status=409)
    result = web(owner_web, route, method="POST", body=restore)
    assert result["version"] == 3 and marker not in json.dumps(result["published"])
    assert marker in json.dumps(web(reader_web, path + "/versions/2"))
    restored = web(reader_web, path + "/versions")
    assert restored["versions"][0]["restoredFrom"] == 1 and restored["currentVersion"] == 3
    assert sql("""SELECT count(*) FROM (
        (SELECT position,target_id,quote FROM phara_document_mentions WHERE source_id=2 AND source_version=1
         EXCEPT SELECT position,target_id,quote FROM phara_document_mentions WHERE source_id=2 AND source_version=3)
        UNION ALL
        (SELECT position,target_id,quote FROM phara_document_mentions WHERE source_id=2 AND source_version=3
         EXCEPT SELECT position,target_id,quote FROM phara_document_mentions WHERE source_id=2 AND source_version=1)
    ) difference;""") == "0"
    print("PASS privileged version restore, stale version/role rejection, preserved history and mention index")

    # Verify a web draft, explicit publication and grouped audit entries.
    third = "/api/spaces/1/documents/3"
    initial = web(editor_web, third)
    draft_body = initial["published"]["body"]
    content = draft_body["content"]
    payload = {"title":initial["published"]["title"],"baseVersion":initial["version"],"revision":0,
               "generation":initial["generation"]}
    # Avoid a flake when the two autosaves straddle an exact five-minute boundary.
    remaining = 300 - time.time() % 300
    if remaining < 12:
        time.sleep(remaining + .1)
    for count in (1, 2):
        text = f"CI browser autosave {count}"
        body = {**draft_body, "content":content + [{"type":"paragraph","content":[{"type":"text","text":text}]}]}
        payload["revision"] = web(editor_web, third + "/draft", method="PUT",
                                  body={**payload,"body":body})["revision"]
    assert "CI browser autosave 2" not in json.dumps(web(reader_web, third)["published"])
    assert sql(f"""SELECT count(*) FROM phara_audit_events WHERE action='document.autosave'
        AND origin='web' AND object_id=3 AND actor_id={editor_id};""") == "1"
    web(editor_web, third + "/publish", method="POST", body={k:payload[k] for k in ("revision","baseVersion","generation")})
    assert "CI browser autosave 2" in json.dumps(web(reader_web, third)["published"])
    # Grouping is per author as well as document: the second editor's draft gets a separate audit point.
    peer = next(u for u in fixture["users"] if u["role"] == "editor" and u["space"] == 1 and u["email"] != editor["email"])
    peer_id = 1 + int(peer["email"].split("-")[1].split("@")[0])
    peer_current = web(peer["token"], third)
    peer_body = peer_current["published"]["body"]
    peer_payload = {"title":peer_current["published"]["title"],"baseVersion":peer_current["version"],
                    "revision":0,"generation":peer_current["generation"]}
    for step in (1, 2):
        body = {**peer_body,"content":peer_body["content"] + [{"type":"paragraph","content":[{"type":"text","text":f"CI peer autosave {step}"}]}]}
        peer_payload["revision"] = web(peer["token"], third + "/draft", method="PUT",
                                        body={**peer_payload,"body":body})["revision"]
    assert sql(f"""SELECT count(*) || ':' || count(DISTINCT actor_id) || ':' || count(DISTINCT window_start)
        FROM phara_audit_events WHERE action='document.autosave' AND origin='web' AND object_id=3
        AND actor_id IN ({editor_id},{peer_id});""") == "2:2:1"
    events = web(owner_web, "/api/spaces/1/audit")["events"]
    assert all(event.get("spaceId") == 1 for event in events)
    for action, origin, doc_id in (("document.save","cli",2),("document.publish","cli",2),
                                   ("document.restore","web",2),("document.autosave","web",3),
                                   ("document.publish","web",3)):
        assert any(e["action"] == action and e["origin"] == origin and e.get("objectId") == doc_id for e in events), action
    web(owner_web, "/api/audit", status=403)
    web(editor_web, "/api/spaces/1/audit", status=403)
    assert sql("SELECT count(*) FROM phara_audit_events WHERE action='ci.rehearsal.expired';") == "0"
    # A marker just inside the 90-day window remains in storage and is visible in the owner's API.
    kept_id = int(sql("SELECT id FROM phara_audit_events WHERE action='ci.rehearsal.retained_boundary';"))
    assert sql("SELECT count(*) FROM phara_audit_events WHERE action='ci.rehearsal.expired_boundary';") == "0"
    assert any(event["id"] == kept_id for event in web(owner_web, f"/api/spaces/1/audit?before={kept_id+1}")["events"])
    print("PASS web draft/publication, five-minute audit grouping, owner scope and 90-day cleanup")

    service_access = "/api/spaces/1/service-access/53"
    cli(service_cli, "doc", "get", "2", "--json", status=4)
    web(owner_web, service_access, method="PUT", body={"role":"reader"})
    assert cli(service_cli, "doc", "get", "2", "--json")["id"] == 2
    cli(service_cli, "doc", "get", "6001", "--json", status=4)
    cli(service_cli, "doc", "save", "2", "--draft", "--version", revision,
        "--file", "-", "--json", input_data=changed, status=4)
    web(owner_web, service_access, method="DELETE")
    cli(service_cli, "doc", "get", "2", "--json", status=4)
    print("PASS explicit service grant, read-only restriction and revocation without client logout")

    # The editor is a member of both teams. Revoking the editor team leaves only read access.
    def saved_version_audits():
        return int(sql(f"SELECT count(*) FROM phara_audit_events WHERE actor_id={editor_id} AND space_id=1 AND object_kind='document' AND object_id=2 AND related_id=1 AND action='document.version.read' AND origin='web'"))
    before_saved=saved_version_audits()
    status, original_version_tag, control, raw = document_version_conditional(editor_web)
    assert status == 200 and re.fullmatch(r'"phara-document-version-v1-[a-f0-9]{64}"', original_version_tag or "")
    assert control == "no-store" and json.loads(raw)["version"] == 1 and saved_version_audits()==before_saved+1
    assert document_version_conditional(editor_web, original_version_tag) == (304, original_version_tag, "no-store", b"")
    assert saved_version_audits()==before_saved+2
    status, original_task_tag, control, raw = task_detail_conditional(editor_web)
    assert status == 200 and re.fullmatch(r'"phara-task-detail-v1-[a-f0-9]{64}"', original_task_tag or "")
    assert control == "no-store" and json.loads(raw)["id"] == 2
    assert task_detail_conditional(editor_web, original_task_tag) == (304, original_task_tag, "no-store", b"")
    web(owner_web, "/api/spaces/1/teams/1", method="DELETE")
    assert not web(editor_web, path)["canEdit"]
    status, reader_version_tag, control, raw = document_version_conditional(editor_web, original_version_tag)
    assert status == 200 and reader_version_tag != original_version_tag and re.fullmatch(r'"phara-document-version-v1-[a-f0-9]{64}"', reader_version_tag or "")
    assert control == "no-store" and json.loads(raw)["version"] == 1
    assert document_version_conditional(editor_web, reader_version_tag) == (304, reader_version_tag, "no-store", b"")
    status, reader_task_tag, control, raw = task_detail_conditional(editor_web, original_task_tag)
    assert status == 200 and reader_task_tag != original_task_tag and re.fullmatch(r'"phara-task-detail-v1-[a-f0-9]{64}"', reader_task_tag or "")
    assert control == "no-store" and json.loads(raw)["id"] == 2 and json.loads(raw)["assignees"] == []
    assert task_detail_conditional(editor_web, reader_task_tag) == (304, reader_task_tag, "no-store", b"")
    assert cli(editor_cli, "doc", "get", "2", "--json")["id"] == 2
    cli(editor_cli, "doc", "save", "2", "--draft", "--version", revision,
        "--file", "-", "--json", input_data=changed, status=4)
    web(owner_web, "/api/spaces/1/teams/2", method="DELETE")
    web(editor_web, path, status=404)
    status, revoked_tag, control, raw = task_detail_conditional(editor_web, reader_task_tag)
    assert status == 404 and revoked_tag is None and json.loads(raw) == {"error": "library-access"}
    print("PASS actual task-detail 304, same-account role downgrade revalidation, and prior-tag refusal after revoke")
    status, revoked_version_tag, control, raw = document_version_conditional(editor_web, reader_version_tag)
    assert status == 404 and revoked_version_tag is None and json.loads(raw) == {"error": "library-access"}
    print("PASS protected saved-version read audit on 304, same-account downgrade and prior-tag refusal after revoke")
    cli(editor_cli, "doc", "get", "2", "--json", status=4)
    assert web(owner_web, "/api/spaces/1")["canManage"]
    print("PASS access downgrade and full revocation in already authenticated clients")

    # All categories are read through the real admin API, using a cursor for each specific event.
    # Do not rely on the newest 50 entries retaining the earlier CLI login events.
    sql("UPDATE phara_accounts SET is_first_admin=true WHERE id=1;")
    try:
        cases = [
            ("document.read", "web", f"actor_id={editor_id} AND object_id=2"),
            ("document.read", "cli", f"actor_id={editor_id} AND object_id=2"),
            ("document.read", "cli", "actor_id=53 AND object_id=2"),
            ("document.save", "cli", f"actor_id={editor_id} AND object_id=2"),
            ("document.publish", "web", f"actor_id={editor_id} AND object_id=3"),
            ("space.team.grant", "web", "space_id=5"),
            ("space.team.revoke", "web", "space_id=1"),
            ("space.domains", "web", "space_id=1"),
            ("team.member.set", "web", "related_id=1"),
            ("team.member.remove", "web", "related_id=1"),
            ("cli.issue", "cli", "true"),
            ("cli.revoke", "web", "true"),
            ("cli.revoke", "cli", "true"),
            ("space.service.grant", "web", "space_id=1"),
            ("space.service.revoke", "web", "space_id=1"),
        ]
        for action, origin, condition in cases:
            event_id = int(sql(f"SELECT max(id) FROM phara_audit_events WHERE action='{action}' AND origin='{origin}' AND ({condition});"))
            events = web(owner_web, f"/api/audit?before={event_id+1}")["events"]
            event = next(e for e in events if e["id"] == event_id)
            assert event["action"] == action and event["origin"] == origin and event["actorId"] > 0
            if condition.startswith("actor_id=53"):
                assert event["actor"] == "Permissions acceptance"
    finally:
        sql("UPDATE phara_accounts SET is_first_admin=false WHERE id=1;")
    print("PASS audit categories, scoped service identity, per-author grouping and retained/expired boundary markers")
    # The revocation scenario above deliberately removes both space grants. Restore
    # the fixture's original roles through the same owner API before later browser
    # acceptance cases (notably scoped people/avatars); never bypass authorization.
    web(owner_web, "/api/spaces/1/teams/1", method="PUT", body={"role":"editor"})
    web(owner_web, "/api/spaces/1/teams/2", method="PUT", body={"role":"reader"})
    assert web(editor_web, path)["canEdit"]
    assert not web(reader_web, path)["canEdit"]
    assert cli(editor_cli, "doc", "get", "2", "--json")["id"] == 2
    assert cli(reader_cli, "doc", "get", "2", "--json")["id"] == 2
    print("PASS original workspace grants restored for subsequent acceptance cases")


if __name__ == "__main__":
    run(Path(sys.argv[1]))
