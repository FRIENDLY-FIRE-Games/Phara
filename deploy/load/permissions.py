"""End-to-end permission and CLI checks against the disposable CI release."""
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import urllib.error
import urllib.request

ORIGIN = "http://127.0.0.1:8081"
DB = "phara_load_fixture"
CONTAINER = "phara-workspace-ci"


def sql(statement):
    result = subprocess.run(
        ["docker", "run", "--rm", "-i", "--network", "host", "-e", "PGPASSWORD=fixture",
         "postgres:17.12", "psql", "-XAtq", "-h", "127.0.0.1", "-U", "phara", "-d", DB,
         "--set=ON_ERROR_STOP=1"], input=statement, text=True, capture_output=True, check=True)
    return result.stdout.strip()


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


def web(token, path, status=200, method="GET", body=None):
    req = urllib.request.Request(ORIGIN + path, method=method,
        headers={"Cookie": "phara_session=" + token, "Origin": ORIGIN, "Content-Type": "application/json"},
        data=json.dumps(body).encode() if body is not None else None)
    try:
        response = urllib.request.urlopen(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        assert response.code == status, (method, path, response.code, status)
        return json.load(response)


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
    web(owner_web, "/api/spaces/1/teams/1", method="DELETE")
    assert not web(editor_web, path)["canEdit"]
    assert cli(editor_cli, "doc", "get", "2", "--json")["id"] == 2
    cli(editor_cli, "doc", "save", "2", "--draft", "--version", revision,
        "--file", "-", "--json", input_data=changed, status=4)
    web(owner_web, "/api/spaces/1/teams/2", method="DELETE")
    web(editor_web, path, status=404)
    cli(editor_cli, "doc", "get", "2", "--json", status=4)
    assert web(owner_web, "/api/spaces/1")["canManage"]
    print("PASS access downgrade and full revocation in already authenticated clients")


if __name__ == "__main__":
    run(Path(sys.argv[1]))
