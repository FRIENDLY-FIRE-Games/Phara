"""CI-only recovery rehearsal using the real encrypted archive implementation."""
import base64
from contextlib import redirect_stdout
from datetime import datetime, timedelta, timezone
import io
import json
import os
import re
from pathlib import Path
import subprocess
import sys
import urllib.request
import time
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import backup

SOURCE = "phara_load_source"
TARGET = "phara"
IMAGE_ID = "A" * 43
TASK_FILE = "B" * 43
COMMENT_FILE = "C" * 43
PNG = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==")
TASK_BYTES = b"Phara recovery attachment\n"


def sql(statement):
    return backup.query(statement)


def fixed_target_guard():
    nonce=os.environ.get("PHARA_FIXED_WORKSPACE_FIXTURE_NONCE","")
    oid=os.environ.get("PHARA_FIXED_WORKSPACE_DB_OID","")
    if (os.environ.get("PGHOST"),os.environ.get("PGPORT"),os.environ.get("PGDATABASE"),os.environ.get("PGUSER"))!=("127.0.0.1","55432",TARGET,"phara") or not re.fullmatch(r"[a-f0-9]{64}",nonce) or not re.fullmatch(r"[1-9][0-9]{0,9}",oid):
        raise RuntimeError("rehearsal requires the dedicated fixed synthetic target")
    marker=f"phara-fixed-fixture:{nonce}:recovery"
    if sql(f"SELECT current_database()='phara' AND current_user='phara' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND oid={oid} AND datdba=current_user::regrole AND shobj_description(oid,'pg_database')='{marker}') AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls)")!="t":
        raise RuntimeError("rehearsal fixed target marker or owner mismatch")

def verify_legacy_rows():
    # Fingerprint legacy columns and data that must survive restore and upgrade.
    tables = [
        ("phara_document_versions", "document_id,version,title,body,author_id,published_at"),
        ("phara_tasks", "id,space_id,number,title,status_id,version,archived,description"),
        ("phara_task_versions", "task_id,version,title,status_id,status,author_id,created_at,number_changes"),
        ("phara_task_documents", "task_id,document_id"),
        ("phara_task_views", "id,name,settings"),
        ("phara_task_number_values", "task_id,field_id,value"),
        ("phara_task_comments", "id,task_id,body,author_id"),
        ("phara_attachment_inventory", "id,size"),
    ]
    return {table: sql(f"SELECT count(*) || ':' || md5(coalesce(string_agg(legacy_row::text, E'\\n' ORDER BY legacy_row::text),'')) "
                       f"FROM (SELECT {columns} FROM {table}) legacy_row")
            for table, columns in tables}


def rehearse(work):
    if (os.environ.get("PGHOST"), os.environ.get("PGPORT"), os.environ.get("PGDATABASE")) != ("127.0.0.1", "5432", SOURCE):
        raise RuntimeError("rehearsal requires the CI-only loopback source database")
    assert sql("SELECT max(version) FROM phara_schema_migrations") == "49"
    source, target = work / "source-data", work / "restore-data"
    source.mkdir()
    target.mkdir()
    (source / "attachments").mkdir()
    for name, contents in ((IMAGE_ID, PNG), (TASK_FILE, TASK_BYTES), (COMMENT_FILE, b"")):
        (source / "attachments" / name).write_bytes(contents)
    sql(f"""
        INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size)
        VALUES ('{IMAGE_ID}',1,1,'image/png',{len(PNG)});
        INSERT INTO phara_document_version_images(document_id,version,image_id) VALUES (1,1,'{IMAGE_ID}');
        INSERT INTO phara_task_fields(space_id,kind,name,position,required,hidden,archived,deadline,value_type)
        VALUES (1,'task','Legacy estimate',3,false,false,false,false,'number');
        INSERT INTO phara_task_number_values(task_id,field_id,value)
        SELECT 2,id,12.5 FROM phara_task_fields WHERE space_id=1 AND name='Legacy estimate';
        UPDATE phara_task_versions v SET number_changes=jsonb_build_array(
            jsonb_build_object('id',f.id,'name',f.name,'from',NULL,'to','12.5'))
        FROM phara_task_fields f WHERE v.task_id=2 AND v.version=1 AND f.space_id=1 AND f.name='Legacy estimate';
        INSERT INTO phara_task_views(space_id,name,settings) VALUES
        (1,'Legacy saved view','{{"layout":"table","completion":"","mine":"","unassigned":false,"archived":false,"hiddenColumns":[]}}');
        INSERT INTO phara_task_comments(task_id,author_id,request_id,body,created_at)
        VALUES (2,1,'legacy-comment','Legacy discussion',now());
        INSERT INTO phara_task_attachment_files(id,name,size,preview) VALUES
        ('{TASK_FILE}','legacy.txt',{len(TASK_BYTES)},false),('{COMMENT_FILE}','empty.dat',0,false);
        INSERT INTO phara_task_attachments(task_id,file_id) VALUES(2,'{TASK_FILE}');
        INSERT INTO phara_task_attachments(task_id,comment_id,file_id) VALUES(2,1,'{COMMENT_FILE}');
        INSERT INTO phara_audit_events(occurred_at,actor_id,space_id,action,origin,outcome)
        VALUES(now()-interval '91 days',1,1,'ci.rehearsal.expired','web','success'),
              (now()-interval '90 days 1 hour',1,1,'ci.rehearsal.expired_boundary','web','success'),
              (now()-interval '89 days 23 hours',1,1,'ci.rehearsal.retained_boundary','web','success');
    """)
    expected = verify_legacy_rows()
    assert expected["phara_tasks"].startswith("10000:")
    assert expected["phara_document_versions"].startswith("10000:")

    identity, recipients = work / "identity.txt", work / "recipients.txt"
    subprocess.run(["age-keygen", "-o", str(identity)], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    recipients.write_bytes(subprocess.check_output(["age-keygen", "-y", str(identity)]))
    if (os.environ.get("PHARA_BACKUP_ENDPOINT"), os.environ.get("PHARA_BACKUP_BUCKET")) != (
            "http://127.0.0.1:19090", "phara-ci-fixture"):
        raise RuntimeError("rehearsal requires the CI-only S3 service")
    store = backup.Store()
    # Generate seven distinct daily fixture points through the actual archive/upload path.
    # Only the clock in the exported snapshot is synthetic; hashes, manifests and bytes are real.
    points = []
    original_dump = backup.dump_snapshot
    for days in range(6, -1, -1):
        def dated_snapshot(destination):
            snapshot, images = original_dump(destination)
            if days:
                captured = datetime.fromisoformat(snapshot["capturedAt"]) - timedelta(days=days)
                snapshot["capturedAt"] = captured.isoformat()
            return snapshot, images
        with patch.object(backup, "dump_snapshot", dated_snapshot), redirect_stdout(io.StringIO()) as output:
            backup.create(store, source, recipients)
        point = output.getvalue().strip()
        assert store.marker(point)["schema"] == 49
        points.append(point)
    listed = store.points()
    assert list(listed) == sorted(points, reverse=True)
    assert len({backup.point_time(p).date() for p in points}) == 7
    assert timedelta(0) <= datetime.now(timezone.utc) - backup.point_time(points[-1]) < backup.MAX_AGE
    # An uploaded archive without a verified ready marker must never be selectable.
    incomplete = backup.point_time(points[-1]).strftime(backup.POINT_FORMAT) + "-000000000000"
    incomplete_file = work / "incomplete.age"
    incomplete_file.write_bytes(b"not a completed backup")
    store.upload(incomplete_file, store.uri(incomplete, backup.OBJECT_SUFFIX))
    assert incomplete not in store.points()
    print("PASS S3 API encrypted uploads, seven daily selectable points, fresh RPO and incomplete upload exclusion")

    # Restore the oldest selected point to an independent empty database and volume;
    # the source remains untouched. Measure through ready HTTP verification below.
    point = points[0]
    (work / "restore-start.txt").write_text(str(time.monotonic()))
    os.environ["PGDATABASE"] = TARGET
    os.environ["PGPORT"] = "55432"
    fixed_target_guard()
    backup.restore(store, target, point, str(identity))
    assert sql("SELECT max(version) FROM phara_schema_migrations") == "49"
    assert verify_legacy_rows() == expected
    for name in (IMAGE_ID, TASK_FILE, COMMENT_FILE):
        assert (target / "attachments" / name).read_bytes() == (source / "attachments" / name).read_bytes()
    try:
        backup.restore(store, target, point, str(identity))
    except backup.BackupError as error:
        assert "empty attachment volume" in str(error)
    else:
        raise AssertionError("restore accepted a non-empty target")
    # Keep a pre-upgrade recovery point and verify its data survived migration afterwards.
    (work / "legacy.json").write_text(json.dumps(expected))
    print("PASS encrypted recovery point, legacy data, attachments, non-empty restore guard")


def verify_source(work):
    if (os.environ.get("PGHOST"), os.environ.get("PGPORT"), os.environ.get("PGDATABASE")) != ("127.0.0.1", "5432", SOURCE):
        raise RuntimeError("verification requires the CI-only source database")
    assert sql("SELECT max(version) FROM phara_schema_migrations") == "49"
    assert verify_legacy_rows() == json.loads((work / "legacy.json").read_text())
    print("PASS independent rollback source remains at schema 049 after upgrade")


def verify_migrated(work):
    fixed_target_guard()
    assert sql("SELECT max(version) FROM phara_schema_migrations") == "75"
    assert sql("SELECT count(*) FROM phara_account_profile_details") == "0"
    assert verify_legacy_rows() == json.loads((work / "legacy.json").read_text())
    assert sql("SELECT count(*) FROM phara_account_profiles") == sql("SELECT count(*) FROM phara_accounts WHERE activated_at IS NOT NULL AND id NOT IN (SELECT account_id FROM phara_service_accounts)")
    print("PASS 049-to-075 migration preserves legacy documents, cards, history, fields, views, comments and inventory")


def verify_http(work, origin="http://127.0.0.1:8081"):
    fixture = json.loads((work / "fixture.json").read_text())
    reader = next(user for user in fixture["users"] if user["role"] == "reader" and user["space"] == 1)

    def get(path):
        req = urllib.request.Request(origin + path,
                                     headers={"Cookie": "phara_session=" + reader["token"]})
        with urllib.request.urlopen(req, timeout=15) as response:
            return response.read()

    card = json.loads(get("/api/spaces/1/tasks/2"))
    assert any(v["name"] == "Legacy estimate" and float(v["value"]) == 12.5 for v in card["numberValues"])
    assert card["history"][0]["version"] == 1
    assert card["history"][0]["numberChanges"][0]["to"] == "12.5"
    assert json.loads(get("/api/spaces/1/tasks/9"))["archived"]
    assert json.loads(get("/api/spaces/1/tasks/5"))["documents"][0]["documentId"] == 5
    views = json.loads(get("/api/spaces/1/task-views"))["views"]
    assert any(v["name"] == "Legacy saved view" and not v["settings"].get("fieldFilters") for v in views)
    comments = json.loads(get("/api/spaces/1/tasks/2/comments"))["comments"]
    assert comments[0]["body"] == "Legacy discussion"
    assert get(f"/api/spaces/1/documents/1/images/{IMAGE_ID}") == PNG
    assert get("/api/spaces/1/tasks/2/attachments/1") == TASK_BYTES
    assert get("/api/spaces/1/tasks/2/attachments/2") == b""
    if origin.endswith(":8082"):
        print("PASS actual historical schema-049 release reads recovered document and task data, history, comments and attachments")
    else:
        elapsed = time.monotonic() - float((work / "restore-start.txt").read_text())
        assert 0 < elapsed < 8 * 3600, f"Synthetic recovery exceeded RTO: {elapsed:.1f}s"
        print(f"PASS HTTP reads of restored numeric value, history, archive, link, view, comment and both attachment types; synthetic restoration through HTTP: {elapsed:.1f}s")


def upgrade_request(origin, user, path, method="GET", body=None):
    headers = {"Cookie": "phara_session=" + user["token"], "Origin": origin, "Content-Type": "application/json"}
    req = urllib.request.Request(origin + path, headers=headers, method=method,
                                 data=json.dumps(body).encode() if body is not None else None)
    with urllib.request.urlopen(req, timeout=15) as response:
        return json.load(response)


def save_legacy_draft(work):
    fixture = json.loads((work / "fixture.json").read_text())
    editor = next(user for user in fixture["users"] if user["role"] == "editor" and user["space"] == 1)
    origin = "http://127.0.0.1:8082"
    path = "/api/spaces/1/documents/1807"
    initial = upgrade_request(origin, editor, path)
    assert initial["mode"] == "manual" and initial["draft"] is None
    body = initial["published"]["body"]
    body["content"].append({"type":"paragraph", "content":[{"type":"text", "text":"CI saved in schema-049 release"}]})
    payload = {"title": initial["published"]["title"], "body": body,
               "baseVersion": initial["version"], "generation": initial["generation"], "revision":0}
    saved = upgrade_request(origin, editor, path + "/draft", "PUT", payload)
    assert saved["revision"] == 1
    assert "CI saved in schema-049 release" in json.dumps(upgrade_request(origin, editor, path)["draft"])
    (work / "upgrade-draft.json").write_text(json.dumps({"path":path, "revision":saved["revision"], "version":initial["version"]}))
    print("PASS historical release accepts a real document draft write before upgrade")


def verify_upgrade_write(work):
    fixture = json.loads((work / "fixture.json").read_text())
    editor = next(user for user in fixture["users"] if user["role"] == "editor" and user["space"] == 1)
    reader = next(user for user in fixture["users"] if user["role"] == "reader" and user["space"] == 1)
    origin = "http://127.0.0.1:8081"
    record = json.loads((work / "upgrade-draft.json").read_text())
    path = record["path"]
    current = upgrade_request(origin, editor, path)
    assert current["version"] == record["version"] and current["draft"]["revision"] == record["revision"]
    assert "CI saved in schema-049 release" in json.dumps(current["draft"])
    assert "CI saved in schema-049 release" not in json.dumps(upgrade_request(origin, reader, path)["published"])
    draft = current["draft"]
    draft["body"]["content"].append({"type":"paragraph", "content":[{"type":"text", "text":"CI saved after upgrade"}]})
    payload = {"title":draft["title"], "body":draft["body"], "generation":current["generation"],
               "baseVersion":draft["baseVersion"], "revision":draft["revision"]}
    saved = upgrade_request(origin, editor, path + "/draft", "PUT", payload)
    upgrade_request(origin, editor, path + "/publish", "POST", {"generation":payload["generation"],
                    "baseVersion":payload["baseVersion"], "revision":saved["revision"]})
    published = json.dumps(upgrade_request(origin, reader, path)["published"])
    assert "CI saved in schema-049 release" in published and "CI saved after upgrade" in published
    elapsed = time.monotonic() - float((work / "upgrade-start.txt").read_text())
    assert 0 < elapsed < 1800, f"Synthetic app upgrade exceeded maintenance window: {elapsed:.1f}s"
    print(f"PASS real pre-upgrade draft survived; new release saves and publishes to reader; synthetic maintenance window {elapsed:.1f}s")


if __name__ == "__main__":
    {"restore": rehearse, "verify-source": verify_source, "verify-db": verify_migrated, "verify-http": verify_http,
     "verify-legacy-http": lambda work: verify_http(work, "http://127.0.0.1:8082"),
     "save-legacy-draft": save_legacy_draft, "verify-upgrade-write": verify_upgrade_write}[sys.argv[1]](Path(sys.argv[2]))
