"""Hosted Linux TEST ONLY: actual PostgreSQL restore plus external-anchor model.

Uses the exact owned disposable loopback Docker cluster from the existing
proof harness. No production path, service, archive, credential or receipt.
"""
import base64
import importlib.util
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

MODULE = Path(__file__).with_name("client-cache-recovery-anchor-fixture.py")
spec = importlib.util.spec_from_file_location("recovery_anchor_fixture", MODULE)
anchor = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = anchor
spec.loader.exec_module(anchor)

IDENTITY = "phara_cache_recovery_identity_fixture"
MESSENGER = "phara_cache_recovery_messenger_fixture"
RESTORED_IDENTITY = "phara_cache_recovery_identity_restored"
RESTORED_MESSENGER = "phara_cache_recovery_messenger_restored"
CONTROL = "phara_restoration_authority_fixture"
DBS = (IDENTITY, MESSENGER, RESTORED_IDENTITY, RESTORED_MESSENGER, CONTROL)
PORT = "55439"
MAX_DUMP = 16 * 1024 * 1024

# Actual authenticated cipher operation for synthetic text only. No plaintext,
# generated key, sealed envelope or private payload is emitted to CI output.
NODE = r"""
const crypto=require("node:crypto"),fs=require("node:fs");
const c=JSON.parse(fs.readFileSync(0,"utf8"));
const key=Buffer.from(c.key,"base64"),aad=Buffer.from(c.aad,"base64");
let plain;
try {
  if(c.op==="seal"){
    const iv=crypto.randomBytes(12);
    const enc=crypto.createCipheriv("aes-256-gcm",key,iv);
    enc.setAAD(aad);
    const raw=Buffer.from("isolated recovery fixture only","utf8");
    try {
      const sealed=Buffer.concat([enc.update(raw),enc.final()]);
      process.stdout.write(JSON.stringify({iv:iv.toString("base64"),sealed:sealed.toString("base64"),tag:enc.getAuthTag().toString("base64")}));
    } finally {raw.fill(0);}
  } else if(c.op==="open"){
    const dec=crypto.createDecipheriv("aes-256-gcm",key,Buffer.from(c.envelope.iv,"base64"));
    dec.setAAD(aad);
    dec.setAuthTag(Buffer.from(c.envelope.tag,"base64"));
    plain=Buffer.concat([dec.update(Buffer.from(c.envelope.sealed,"base64")),dec.final()]);
    if(!plain.equals(Buffer.from("isolated recovery fixture only","utf8")))throw Error();
    process.stdout.write("synthetic-opened");
  } else throw Error();
} finally {key.fill(0);aad.fill(0);plain?.fill(0);}
"""


def require(ok):
    if not ok:
        raise anchor.Refused("hosted PostgreSQL recovery fixture refused")


def run(args, *, data=None, env=None, timeout=40):
    try:
        p = subprocess.run(args, input=data, stdout=subprocess.PIPE,
                           stderr=subprocess.PIPE, timeout=timeout, env=env, check=False)
    except (OSError, subprocess.SubprocessError):
        raise anchor.Refused("hosted PostgreSQL recovery fixture command refused") from None
    require(p.returncode == 0)
    return p.stdout


def hosted():
    require(sys.platform == "linux" and os.environ.get("GITHUB_ACTIONS") == "true"
            and os.environ.get("RUNNER_ENVIRONMENT") == "github-hosted"
            and os.environ.get("RUNNER_OS") == "Linux"
            and os.environ.get("DOCKER_CONTEXT", "default") in ("", "default")
            and os.environ.get("DOCKER_HOST", "") in ("", "unix:///var/run/docker.sock"))
    require(run(["docker", "context", "inspect", "default", "--format", "{{.Endpoints.docker.Host}}"]).strip() == b"unix:///var/run/docker.sock")


class PG:
    def __init__(self, cid, cluster):
        hosted()
        require(re.fullmatch(r"[a-f0-9]{64}", cid) is not None
                and re.fullmatch(r"phara-cache-proof-[a-f0-9]{24}", cluster) is not None)
        self.cid, self.cluster = cid, cluster
        self.nonce = cluster.removeprefix("phara-cache-proof-")
        self.owned()
        self.verify(CONTROL)

    def owned(self):
        actual = run(["docker", "--context", "default", "container", "inspect", "-f",
                      '{{index .Config.Labels "phara.cache-proof"}}:{{.Name}}:{{.HostConfig.NetworkMode}}',
                      self.cid]).strip().decode("ascii")
        require(actual == f"{self.nonce}:/{self.cluster}:host")

    def pg(self, command, db, *options, data=None, timeout=40):
        require(db in DBS)
        self.owned()
        return run(["docker", "--context", "default", "exec", "-i", "-e", "PGPASSWORD=fixture", self.cid, command,
                    "-h", "127.0.0.1", "-p", PORT, "-U", "phara_fixture", "-d", db, *options],
                   data=data, timeout=timeout)

    def sql(self, db, sql):
        return self.pg("psql", db, "-X", "-v", "ON_ERROR_STOP=1", "-Atq", "-c", sql).strip().decode("utf8")

    def verify(self, db, *, empty=False):
        query = (f"SELECT current_database()='{db}' AND inet_server_addr()=inet '127.0.0.1' "
                 f"AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()={PORT} "
                 f"AND current_setting('cluster_name')='{self.cluster}' "
                 "AND current_setting('listen_addresses')='127.0.0.1'")
        if empty:
            query += " AND NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public')"
        require(self.sql(db, query) == "t")

    def create(self, db):
        require(db in DBS and db != CONTROL)
        self.verify(CONTROL)
        require(self.sql(CONTROL, f"SELECT NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='{db}')") == "t")
        # No drop, no reuse. Exact new synthetic target only.
        require(self.sql(CONTROL, f"CREATE DATABASE {db}") == "")
        self.verify(db, empty=True)

    def dump(self, db):
        require(db in (IDENTITY, MESSENGER))
        self.verify(db)
        raw = self.pg("pg_dump", db, "--format=custom", "--no-owner", "--no-acl", timeout=60)
        require(0 < len(raw) <= MAX_DUMP and raw.startswith(b"PGDMP"))
        return raw

    def restore(self, source, target, raw):
        require((source, target) in ((IDENTITY, RESTORED_IDENTITY), (MESSENGER, RESTORED_MESSENGER))
                and 0 < len(raw) <= MAX_DUMP and raw.startswith(b"PGDMP"))
        self.verify(source)
        self.create(target)
        self.verify(target, empty=True)
        self.pg("pg_restore", target, "--single-transaction", "--exit-on-error", "--no-owner", "--no-acl",
                data=raw, timeout=60)
        self.verify(target)

    def dsn(self, name):
        require(name in DBS and name != CONTROL)
        self.verify(name)
        return f"postgres://phara_fixture:fixture@127.0.0.1:{PORT}/{name}?sslmode=disable"

    def session(self, phase, id_db, msg_db):
        require((phase, id_db, msg_db) in (("seed", IDENTITY, MESSENGER), ("revoke", RESTORED_IDENTITY, RESTORED_MESSENGER)))
        env = dict(os.environ, PHARA_TEST_CACHE_RECOVERY_PG="1", PHARA_TEST_CACHE_RECOVERY_PHASE=phase,
                   PHARA_TEST_CACHE_RECOVERY_IDENTITY_URL=self.dsn(id_db),
                   PHARA_TEST_CACHE_RECOVERY_MESSENGER_URL=self.dsn(msg_db),
                   PHARA_TEST_RESTORATION_AUTHORITY_CLUSTER=self.cluster)
        result = run(["go", "test", "./internal/messenger", "-run", "^TestCacheRecoveryPGSessionFixture$", "-count=1", "-timeout", "45s", "-v"],
                     env=env, timeout=110).decode("utf8")
        marker = ("cache-recovery-pg-session: actual migrated identity + messenger + old cookie/ticket admitted"
                  if phase == "seed" else "cache-recovery-pg-session: restored old cookie/ticket observed; old session revoked by actual introspection + Messenger outbox; fresh session accepted")
        require(marker in result and "--- PASS: TestCacheRecoveryPGSessionFixture" in result)
        print(marker, flush=True)

    def bootstrap(self, id_db, msg_db):
        for db in (id_db, msg_db):
            self.create(db)
        env = dict(os.environ, DATABASE_URL=self.dsn(id_db))
        run(["go", "run", "./cmd/phara", "migrate"], env=env, timeout=90)
        self.session("seed", id_db, msg_db)
        for db in (id_db, msg_db):
            self.verify(db)
            self.sql(db, """CREATE TABLE public.cache_recovery_echo_fixture (
                singleton boolean PRIMARY KEY CHECK(singleton), service text NOT NULL CHECK(service IN('workspace','messenger')),
                scope uuid NOT NULL, incarnation uuid NOT NULL, generation bigint NOT NULL CHECK(generation BETWEEN 1 AND 9007199254740991),
                lineage uuid NOT NULL)""")

    @staticmethod
    def echo_fields(e):
        require(e.service in ("workspace", "messenger") and all(anchor.valid_id(i) for i in (e.scope, e.incarnation, e.lineage))
                and type(e.generation) is int and 1 <= e.generation <= anchor.MAX_GENERATION)
        return (f"'{e.service}','{e.scope}'::uuid,'{e.incarnation}'::uuid,{e.generation},'{e.lineage}'::uuid")

    def bind(self, db, intended, previous=None):
        require(db != CONTROL)
        self.verify(db)
        fields = self.echo_fields(intended)
        if previous is None:
            self.sql(db, f"INSERT INTO public.cache_recovery_echo_fixture VALUES(true,{fields})")
        else:
            before = self.echo_fields(previous)
            result = self.sql(db, "WITH changed AS (UPDATE public.cache_recovery_echo_fixture "
                              f"SET (service,scope,incarnation,generation,lineage)=({fields}) "
                              f"WHERE singleton AND (service,scope,incarnation,generation,lineage)=({before}) RETURNING singleton) "
                              "SELECT count(*) FROM changed")
            require(result == "1")
        require(self.echo(db) == intended)

    def echo(self, db):
        require(db != CONTROL)
        self.verify(db)
        raw = self.sql(db, "SELECT json_build_array(service,scope::text,incarnation::text,generation,lineage::text)::text FROM public.cache_recovery_echo_fixture WHERE singleton")
        return anchor.Echo(*json.loads(raw))

    def pair(self, id_db, msg_db):
        return self.echo(id_db), self.echo(msg_db)


class CipherProbe:
    def __init__(self, root):
        self.root = root
        self.key = base64.b64encode(os.urandom(32)).decode("ascii")
        self.decrypt_count = 0

    def call(self, operation, record, envelope=None):
        payload = json.dumps({"op": operation, "key": self.key,
                              "aad": base64.b64encode(record.encode()).decode("ascii"),
                              "envelope": envelope}).encode("ascii")
        return run(["node", "-e", NODE], data=payload, timeout=10)

    def seal(self, record):
        return json.loads(self.call("seal", record))

    def open(self, record, envelope, witness, echoes_reader):
        # The independent witness is *synthetic*. No renderer-supplied witness
        # can become production authority. Exact record lineage is mandatory.
        def matching():
            observed = witness()
            return observed if type(observed) is anchor.Anchor and observed == record else None
        if not anchor.admit(self.root, echoes_reader, matching):
            return False
        self.decrypt_count += 1
        require(self.call("open", record, envelope) == b"synthetic-opened")
        return anchor.admit(self.root, echoes_reader, matching)


def reject(call):
    try:
        call()
    except anchor.Refused:
        return
    raise anchor.Refused("stale activation accepted")


def execute(pg):
    print("cache-recovery-pg-phase=bootstrap", flush=True)
    pg.bootstrap(IDENTITY, MESSENGER)
    with tempfile.TemporaryDirectory(prefix="phara-recovery-fixture-") as directory:
        root = Path(directory)
        probe = CipherProbe(root)
        # Exact same logical scope as the migrated identity and Messenger DBs.
        scope = pg.sql(IDENTITY, "SELECT server_scope::text FROM phara_platform_config WHERE singleton")
        require(anchor.valid_id(scope))
        with anchor.LockedFixture(root, genesis=True) as lock:
            pending = lock.bootstrap(scope, anchor.fresh())
            ws, ms = anchor.echoes(pending)
            pg.bind(IDENTITY, ws)
            pg.bind(MESSENGER, ms)
            first = lock.activate(pending, pg.pair(IDENTITY, MESSENGER))
        witness = first
        read_witness = lambda: witness
        old_envelope = probe.seal(first)
        initial_pair = lambda: pg.pair(IDENTITY, MESSENGER)
        require(probe.open(first, old_envelope, read_witness, initial_pair) and probe.decrypt_count == 1)
        # Real custom-format archives of exactly two disposable synthetic DBs,
        # kept only in process memory; no production backup utility is invoked.
        print("cache-recovery-pg-phase=actual-synthetic-dump", flush=True)
        old_id, old_ms = pg.dump(IDENTITY), pg.dump(MESSENGER)
        with anchor.LockedFixture(root) as lock:
            pending = lock.begin(first)
            # Restore isolated targets under the same held recovery fence. No
            # old DB is dropped or reused; this does not change public routing.
            print("cache-recovery-pg-phase=identity-restore", flush=True)
            pg.restore(IDENTITY, RESTORED_IDENTITY, old_id)
            stale_ws = pg.echo(RESTORED_IDENTITY)
            require(stale_ws == anchor.echoes(first)[0])
            next_ws, next_ms = anchor.echoes(pending)
            # One restored old database plus a forward-bound counterpart is
            # deliberately mixed. Never accept either stale or partial echo.
            pg.bind(RESTORED_IDENTITY, next_ws, stale_ws)
            reject(lambda: lock.activate(pending, pg.pair(RESTORED_IDENTITY, MESSENGER)))
            print("cache-recovery-pg-phase=messenger-restore", flush=True)
            pg.restore(MESSENGER, RESTORED_MESSENGER, old_ms)
            require(pg.echo(RESTORED_MESSENGER) == anchor.echoes(first)[1])
            reject(lambda: lock.activate(pending, pg.pair(IDENTITY, RESTORED_MESSENGER)))
            reject(lambda: lock.activate(pending, pg.pair(RESTORED_IDENTITY, RESTORED_MESSENGER)))
            require(not probe.open(first, old_envelope, read_witness, lambda: pg.pair(IDENTITY, RESTORED_MESSENGER))
                    and probe.decrypt_count == 1)
            # Actual restored cookie/signed ticket was present; revoke and
            # require actual current auth, outbox delivery, and fresh login.
            print("cache-recovery-pg-phase=actual-session-fence", flush=True)
            pg.session("revoke", RESTORED_IDENTITY, RESTORED_MESSENGER)
            pg.bind(RESTORED_MESSENGER, next_ms, anchor.echoes(first)[1])
            latest = lock.activate(pending, pg.pair(RESTORED_IDENTITY, RESTORED_MESSENGER))
        current = lambda: pg.pair(RESTORED_IDENTITY, RESTORED_MESSENGER)
        new_envelope = probe.seal(latest)
        # Active local anchor is not enough: independent synthetic witness has
        # not advanced yet. No decryption operation may begin.
        require(not probe.open(latest, new_envelope, read_witness, current) and probe.decrypt_count == 1)
        witness = latest
        for stale in (lambda: pg.pair(IDENTITY, RESTORED_MESSENGER),
                      lambda: pg.pair(RESTORED_IDENTITY, MESSENGER), initial_pair):
            require(not probe.open(latest, new_envelope, read_witness, stale) and probe.decrypt_count == 1)
        require(not probe.open(first, old_envelope, read_witness, current) and probe.decrypt_count == 1)
        # After trusted synthetic current witness, exact fresh envelope can be
        # opened. Post-decrypt authority is again checked before success.
        require(probe.open(latest, new_envelope, read_witness, current) and probe.decrypt_count == 2)
        witness_calls = 0

        def lost_after_unwrap():
            nonlocal witness_calls
            witness_calls += 1
            return latest if witness_calls <= 2 else None
        require(not probe.open(latest, new_envelope, lost_after_unwrap, current) and probe.decrypt_count == 3)
        print("cache-recovery-pg-anchor: PASS actual two PG dumps/restores; stale/mixed echoes and old record denied; actual session revocation; fresh synthetic witness gates AES-GCM before/after", flush=True)


if __name__ == "__main__":
    try:
        require(len(sys.argv) == 3)
        execute(PG(sys.argv[1], sys.argv[2]))
    except Exception:
        # Fixed marker; never print database data, payloads, keys or subprocess stderr.
        print("cache-recovery-pg-anchor: FAIL (redacted)", file=sys.stderr)
        sys.exit(1)
