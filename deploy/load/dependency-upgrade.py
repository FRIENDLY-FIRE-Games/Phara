"""Read and publish across isolated PostgreSQL and TLS proxy patch updates."""
import json
import os
from pathlib import Path
import ssl
import sys
import urllib.request

ORIGIN = "https://localhost:18443"
PATH = "/api/spaces/1/documents/2"
PHASES = ("before", "postgres", "proxy")


def run(work, phase):
    if os.environ.get("GITHUB_ACTIONS") != "true" or phase not in PHASES:
        raise RuntimeError("dependency update rehearsal requires the CI-only fixture")
    fixture = json.loads((work / "fixture.json").read_text())
    assert fixture["documents"] == fixture["tasks"] == 10000
    editor = next(u for u in fixture["users"] if u["role"] == "editor" and u["space"] == 1)
    reader = next(u for u in fixture["users"] if u["role"] == "reader" and u["space"] == 1)
    context = ssl.create_default_context(cafile=str(work / "root.crt"))

    def web(user, path, method="GET", body=None):
        req = urllib.request.Request(ORIGIN + path, method=method, headers={
            "Cookie": "__Host-phara_session=" + user["token"], "Origin":ORIGIN,
            "Content-Type":"application/json"}, data=json.dumps(body).encode() if body is not None else None)
        with urllib.request.urlopen(req, context=context, timeout=15) as response:
            return json.load(response)

    prior = PHASES[:PHASES.index(phase)]
    current = web(editor, PATH)
    assert current["mode"] == "manual" and current["draft"] is None
    assert current["canEdit"] and current["published"]
    existing = json.dumps(current["published"])
    for previous in prior:
        assert "CI dependency maintenance " + previous in existing
    assert web(reader, "/api/spaces/1/tasks/2")["id"] == 2
    body = current["published"]["body"]
    body["content"].append({"type":"paragraph", "content":[{"type":"text", "text":"CI dependency maintenance " + phase}]})
    payload = {"title":current["published"]["title"], "body":body,
               "baseVersion":current["version"], "generation":current["generation"], "revision":0}
    saved = web(editor, PATH + "/draft", "PUT", payload)
    web(editor, PATH + "/publish", "POST", {"baseVersion":payload["baseVersion"],
        "generation":payload["generation"], "revision":saved["revision"]})
    result = web(reader, PATH)
    assert result["version"] == current["version"] + 1 and not result["canEdit"]
    for previous in (*prior, phase):
        assert "CI dependency maintenance " + previous in json.dumps(result["published"])
    history = web(reader, PATH + "/versions")
    assert history["currentVersion"] == result["version"]
    assert {version["version"] for version in history["versions"]}.issuperset(range(1, result["version"] + 1))
    print("PASS verified HTTPS read, saved draft, publication, retained previous versions and task read: " + phase)


if __name__ == "__main__":
    run(Path(sys.argv[1]), sys.argv[2])
