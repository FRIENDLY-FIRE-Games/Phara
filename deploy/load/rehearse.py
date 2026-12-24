"""CI-only recovery rehearsal using the real encrypted archive implementation."""
import base64
from contextlib import contextmanager, redirect_stdout
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import urllib.request

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import backup

SOURCE = "phara_load_source"
TARGET = "phara_load_fixture"
IMAGE_ID = "A" * 43
TASK_FILE = "B" * 43
COMMENT_FILE = "C" * 43
PNG = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==")
TASK_BYTES = b"Phara recovery attachment\n"


class LocalStore(backup.Store):
    """Use a temporary local directory; never contact S3 in CI."""

    def __init__(self, path):
        self.path = path
        path.mkdir()

    def uri(self, point, suffix):
        backup.point_time(point)
        return self.path / (point + suffix)

    def upload(self, path, uri):
        shutil.copyfile(path, uri)

    @contextmanager
    def download(self, uri):
        with uri.open("rb") as stream:
            yield stream


def sql(statement):
    return backup.query(statement)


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
    if (os.environ.get("PGHOST"), os.environ.get("PGDATABASE")) != ("127.0.0.1", SOURCE):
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
    store = LocalStore(work / "objects")
    with redirect_stdout(io.StringIO()) as output:
        backup.create(store, source, recipients)
    point = output.getvalue().strip()
    assert store.marker(point)["schema"] == 49

    # Restore to a separate, empty database and volume; the source is preserved.
    os.environ["PGDATABASE"] = TARGET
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
    if (os.environ.get("PGHOST"), os.environ.get("PGDATABASE")) != ("127.0.0.1", SOURCE):
        raise RuntimeError("verification requires the CI-only source database")
    assert sql("SELECT max(version) FROM phara_schema_migrations") == "49"
    assert verify_legacy_rows() == json.loads((work / "legacy.json").read_text())
    print("PASS independent rollback source remains at schema 049 after upgrade")


def verify_migrated(work):
    if (os.environ.get("PGHOST"), os.environ.get("PGDATABASE")) != ("127.0.0.1", TARGET):
        raise RuntimeError("verification requires the CI-only upgraded restore database")
    assert sql("SELECT max(version) FROM phara_schema_migrations") == "52"
    assert verify_legacy_rows() == json.loads((work / "legacy.json").read_text())
    print("PASS 049-to-052 migration preserves legacy documents, cards, history, fields, views, comments and inventory")


def verify_http(work):
    fixture = json.loads((work / "fixture.json").read_text())
    reader = next(user for user in fixture["users"] if user["role"] == "reader" and user["space"] == 1)

    def get(path):
        req = urllib.request.Request("http://127.0.0.1:8081" + path,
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
    print("PASS HTTP reads of restored numeric value, history, archive, link, view, comment and both attachment types")


if __name__ == "__main__":
    {"restore": rehearse, "verify-source": verify_source, "verify-db": verify_migrated, "verify-http": verify_http}[sys.argv[1]](Path(sys.argv[2]))
