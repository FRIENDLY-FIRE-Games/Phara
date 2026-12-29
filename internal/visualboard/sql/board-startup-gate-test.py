"""Hosted-only startup seam of the ordinary phara executable. No draft HTTP router."""
import base64, hashlib, http.client, json, os, pathlib, re, secrets, socket, subprocess, sys, time

assert os.environ.get("GITHUB_ACTIONS") == "true" and os.environ.get("RUNNER_ENVIRONMENT") == "github-hosted"
assert len(sys.argv) == 5
work, database, repo, container = pathlib.Path(sys.argv[1]), sys.argv[2], pathlib.Path(sys.argv[3]), sys.argv[4]
assert re.fullmatch(r"/tmp/phara-board-startup\.[A-Za-z0-9]{8}",str(work)) and not work.is_symlink()
assert re.fullmatch(r"phara_board_startup_[0-9a-f]{12}",database) and re.fullmatch(r"[0-9a-f]{64}",container)
assert (work/"socket").is_dir() and (work/"phara").is_file() and not (work/"phara").is_symlink()
origin="https://startup.fixture.invalid"
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0)); port=sock.getsockname()[1]
# Never pass inherited env, accounts, service keys or production DB settings.
env={"PATH":os.environ["PATH"],"HOME":str(work/"home"),"PGHOST":str(work/"socket"),"PGPORT":"55689","PGDATABASE":database,"PGUSER":"phara","PGPASSWORD":"fixture","PGSSLMODE":"disable","PHARA_AUTH_KEY":base64.b64encode(secrets.token_bytes(32)).decode(),"PHARA_BASE_URL":origin,"PHARA_ADDR":f"127.0.0.1:{port}","PHARA_DATA_DIR":str(work/"data"),"PHARA_WEB_DIR":str(repo/"web/dist"),"PHARA_CLIENT_RELEASE_DIR":str(work/"releases"),"PHARA_TASKS_ENABLED":"0"}
flags=("PHARA_VISUAL_BOARD_READ_ENABLED","PHARA_VISUAL_BOARD_COMMENTS_ENABLED","PHARA_VISUAL_BOARD_LIVE_ENABLED")
cap_read={"visualBoardReadEnabled"};cap_comments=cap_read|{"visualBoardCommentsEnabled"};cap_live=cap_comments|{"visualBoardLiveEnabled","visualBoardRootCreateEnabled","visualBoardRootLabelEnabled","visualBoardRootDeleteEnabled","visualBoardConnectorCreateEnabled","visualBoardConnectorMutationEnabled","visualBoardConnectorReanchorEnabled"}
board="10000000-0000-4000-8000-000000000001";a="10000000-0000-4000-8000-000000000002";b="10000000-0000-4000-8000-000000000003";line="10000000-0000-4000-8000-000000000004";client="10000000-0000-4000-8000-000000000005";opid="10000000-0000-4000-8000-000000000006"
token=base64.urlsafe_b64encode(secrets.token_bytes(32)).decode().rstrip("=")
def sql(statement):
    p=subprocess.run(["docker","exec","-i",container,"psql","-XAtq","-v","ON_ERROR_STOP=1","-h","/var/run/postgresql","-p","55689","-U","phara","-d",database],input=statement,text=True,capture_output=True,timeout=12,check=True)
    return p.stdout.strip()
def request(method,path,body=None,authenticated=True):
    c=http.client.HTTPConnection("127.0.0.1",port,timeout=4)
    h={"Host":"startup.fixture.invalid","Origin":origin,"X-Phara-Account":"1"}
    if authenticated:h["Cookie"]="__Host-phara_session="+token
    if body is not None:h["Content-Type"]="application/json";body=json.dumps(body,separators=(",",":"))
    try:
        c.request(method,path,body=body,headers=h);r=c.getresponse();data=r.read();return r.status,data
    finally:c.close()
def must(method,path,status,body=None,authenticated=True):
    actual,raw=request(method,path,body,authenticated);assert actual==status,(method,path,actual,status,raw[:200]);return raw

def start(selected=(),failure=None):
    box=dict(env);box.update({flag:"1" for flag in selected})
    if failure:
        p=subprocess.run([str(work/"phara"),"serve"],env=box,capture_output=True,text=True,timeout=20)
        assert p.returncode!=0 and failure in p.stderr,(failure,p.returncode,p.stderr[-500:]);return None
    p=subprocess.Popen([str(work/"phara"),"serve"],env=box,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE,text=True)
    try:
        limit=time.monotonic()+15
        while time.monotonic()<limit:
            if p.poll() is not None:raise AssertionError(p.stderr.read())
            try:
                if request("GET","/readyz",authenticated=False)==(200,b"ready\n"):
                    assert request("GET","/healthz",authenticated=False)==(200,b"ok\n");return p
            except OSError:pass
            time.sleep(.15)
        raise AssertionError("ordinary executable never became ready")
    except BaseException:
        if p.poll() is None:stop(p)
        raise

def stop(p):
    if p is None:return
    if p.poll() is None:p.terminate()
    try:out=p.communicate(timeout=10)
    except subprocess.TimeoutExpired:p.kill();p.communicate();raise
    assert p.returncode==0,(p.returncode,(out[1] or "")[-500:])

def capabilities(expected):
    data=json.loads(must("GET","/api/auth/session",200));assert {k for k,v in data.items() if k.startswith("visualBoard") and v is True}==expected,data.keys()
    assert {k for k in data if k.startswith("visualBoard")}==expected

def routes_off():
    for method,suffix in [("GET","snapshot"),("GET","presentation"),("GET","policy"),("PUT","policy"),("GET","comments"),("POST","comments"),("POST","live")]:
        raw=must(method,"/api/spaces/1/board/"+suffix,404,{} if method!="GET" else None)
        assert raw==b"404 page not found\n",(method,suffix,raw)

subprocess.run([str(work/"phara"),"migrate"],env=env,timeout=45,check=True,capture_output=True)
assert sql("SELECT max(version) FROM phara_schema_migrations;")=="67"
assert sql("SELECT to_regclass('phara_visual_boards') IS NULL;")=="t"
sql("INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('startup-fixture@example.test',now(),''); INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic startup gate',1); INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('"+hashlib.sha256(token.encode()).hexdigest()+"','hex'),1,now()+interval '1 hour',true);")
p=start()
try:capabilities(set());routes_off()
finally:stop(p)
assert sql("SELECT to_regclass('phara_visual_boards') IS NULL;")=="t"
start(flags[:1],"visual board read schema unavailable")
start(flags[1:2],"visual board comments schema unavailable")
start(flags[2:],"visual board live schema unavailable")
print("PASS ordinary schema67 executable default OFF, no Board DDL/routes/capabilities; missing/dependent flags fail startup")
# Apply exact review SQL to this disposable database only, no ledger insert and
# no numbered production migration. Seed current native objects before epoch.
for filename in ("schema_draft.sql","presentation_schema_draft.sql","policy_history_schema_draft.sql","comment_schema_draft.sql","runtime_authority_schema_draft.sql"):
    sql((repo/"internal/visualboard/sql"/filename).read_text(encoding="utf-8"))
sql(f"INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_comment,allow_edit) VALUES(1,true,true,true,true); INSERT INTO phara_visual_boards(id,space_id,revision) VALUES('{board}',1,1); INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation) VALUES('{board}','{a}','sticky',1,0,0,100,60,0),('{board}','{b}','shape',1,300,0,100,60,0);")
def epoch():return sql("SELECT epoch FROM phara_board_runtime_authority;")
assert epoch()=="0" and sql("SELECT max(version) FROM phara_schema_migrations;")=="67"
p=start()
try:capabilities(set());routes_off()
finally:stop(p)
assert epoch()=="0"
p=start(flags[:1])
try:
    capabilities(cap_read)
    # Management-only ownership is not Board membership; positively prove the
    # actual ordinary route denies it, then grant this synthetic account the
    # exact matching domain/team editor role and verify current access.
    raw=must("GET","/api/spaces/1/board/snapshot?limit=32",404);assert json.loads(raw)=={"error":"board"}
    assert sql("SELECT count(*) FROM phara_space_member_access WHERE space_id=1 AND account_id=1;")=="0"
    sql("INSERT INTO phara_teams(name) VALUES('Synthetic Board editors'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1); INSERT INTO phara_space_domains(space_id,domain) VALUES(1,'example.test'); INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(1,1,'editor');")
    assert sql("SELECT role FROM phara_space_member_access WHERE space_id=1 AND account_id=1;")=="editor"
    must("GET","/api/spaces/1/board/snapshot?limit=32",200);must("POST","/api/spaces/1/board/live",404,{})
    print("PASS ordinary read route denies management-only owner and admits exact current matching team/domain membership")
finally:stop(p)
assert epoch()=="0"
p=start(flags[:2])
try:
    capabilities(cap_comments);must("GET","/api/spaces/1/board/policy",200);must("POST","/api/spaces/1/board/live",404,{})
finally:stop(p)
assert epoch()=="0"
sql("ALTER TABLE phara_board_lines DISABLE TRIGGER phara_board_runtime_lines;")
start(flags,"visual board live schema unavailable")
assert epoch()=="0"
sql("ALTER TABLE phara_board_lines ENABLE TRIGGER phara_board_runtime_lines;")
print("PASS synthetic review schema remains OFF, separate read/comments capabilities, disabled runtime trigger refuses startup without epoch claim")
path="/api/spaces/1/board/live"
outer={"boardId":board,"generation":1,"clientId":client}
operation={"protocol":1,"boardId":board,"generation":1,"baseSeq":1,"clientId":client,"opId":opid,"lineId":line,"fromObjectId":a,"fromSide":"right","fromExpectedRevision":1,"toObjectId":b,"toSide":"left","toExpectedRevision":1,"color":"sky","arrow":True}
def command(action, fields, status=200):
    time.sleep(.07) # actual live server minimum interval; do not bypass rate guard
    raw=must("POST",path,status,{"action":action,**outer,**fields});return json.loads(raw)
def join():
    joined=command("join",{});return {"connection":joined["connection"],"participant":joined["participant"]}
p=start(flags)
try:
    assert epoch()=="1";capabilities(cap_live)
    peer=join();grant=command("acquire",{**peer,"seq":1,"targets":[a,b]})["grant"]
    receipt=command("connector-create",{**peer,"fence":grant["fence"],"connectorOperation":operation})["ack"]
    assert receipt=={"opId":opid,"generation":1,"seq":2,"targets":[{"id":line,"revision":1,"action":"created"}]},receipt
    assert sql(f"SELECT count(*) FROM phara_board_lines WHERE id='{line}' AND revision=1 AND deleted_at IS NULL;")=="1"
finally:stop(p)
p=start()
try:capabilities(set());routes_off();assert epoch()=="1"
finally:stop(p)
p=start(flags)
try:
    assert epoch()=="2";capabilities(cap_live);peer=join()
    retry=command("connector-create",{**peer,"fence":0,"connectorOperation":operation})["ack"];assert retry==receipt
finally:stop(p)
assert sql("SELECT count(*) FROM phara_board_operations;")=="1" and sql("SELECT max(version) FROM phara_schema_migrations;")=="67" and epoch()=="2"
print("PASS actual ordinary executable synthetic opt-in: current line receipt, flag-off unregistered routes, epoch takeover and exact retry after restart; schema ledger unchanged")
