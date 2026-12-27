"""Hosted-only installed Android WebView acceptance; isolated synthetic HTTPS peers."""
import http.server, json, os, re, ssl, subprocess, threading, time, urllib.parse
import xml.etree.ElementTree as ET

SERIAL = "emulator-5554"
PACKAGE = "games.friendlyfire.phara"
PORTS = (18443, 18444)
PASSWORD = "synthetic-rehearsal-only"
CAPS = ["native-tabs-v1", "native-prepare-leave-v1", "native-session-v1"]
RECORDS = []
LOCK = threading.Lock()


def adb(*args, timeout=30):
    return subprocess.check_output(["adb", "-s", SERIAL, *args], timeout=timeout, text=True, stderr=subprocess.STDOUT).strip()


def require_disposable_emulator():
    if os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted" or os.environ.get("CI") != "true" or os.environ.get("PHARA_REHEARSAL_ACCEPTANCE") != "true":
        raise RuntimeError("hosted rehearsal only")
    if adb("shell", "getprop", "ro.kernel.qemu") != "1" or adb("shell", "getprop", "ro.build.version.sdk") != "33":
        raise RuntimeError("expected disposable API33 emulator")


def fixture(port, name, account, cert, key):
    token = ("A" if account == 7 else "B") * 43
    origin = f"https://127.0.0.1:{port}"
    email = f"{name.lower()}@fixture.example.test"

    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, *_): pass
        def reply(self, body, status=200, cookie=False):
            value = json.dumps(body).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(value)))
            self.send_header("Cache-Control", "no-store")
            if cookie:
                self.send_header("Set-Cookie", f"__Host-phara_session={token}; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=600")
            self.end_headers(); self.wfile.write(value)
        def do_GET(self): self.handle_request()
        def do_POST(self): self.handle_request()
        def handle_request(self):
            route = urllib.parse.urlsplit(self.path).path
            cookie = self.headers.get("Cookie", "")
            request_origin = self.headers.get("Origin", "")
            authenticated = cookie == f"__Host-phara_session={token}"
            foreign_cookie = ("B" if token.startswith("A") else "A") * 43 in cookie
            with LOCK: RECORDS.append((name, route, self.command, authenticated, foreign_cookie, request_origin == origin))
            if route == "/api/client-info": return self.reply({"product":"phara", "protocolVersion":1, "serverName":name, "capabilities":CAPS})
            if route == "/api/auth/registration": return self.reply({"enabled":False})
            if route == "/api/auth/login" and self.command == "POST":
                try:
                    size = int(self.headers.get("Content-Length", "0"))
                    if not 0 < size <= 4096: return self.reply({"error":"size"}, 413)
                    payload = json.loads(self.rfile.read(size))
                except Exception: return self.reply({"error":"body"}, 400)
                if request_origin != origin or payload.get("email") != email or payload.get("password") != PASSWORD: return self.reply({"error":"auth"}, 403)
                return self.reply({"totpRequired":False}, cookie=True)
            if route == "/api/auth/session":
                if not authenticated: return self.reply({"error":"auth"}, 401)
                return self.reply({"accountId":account,"email":email,"admin":False,"tasksEnabled":False})
            if route in ("/api/spaces", "/api/teams"): return self.reply([])
            if route == "/api/content-notifications": return self.reply({"unread":0})
            if route == "/api/platform/services": return self.reply({"services":[]})
            if route.startswith("/api/"): return self.reply({"error":"fixture-unhandled"}, 404)
            if route == "/" and name == "Alpha":
                self.send_response(204); self.end_headers(); return
            if route == "/" and name == "Beta":
                value=b"<script>window.remoteExecutable=true</script>"
                self.send_response(200); self.send_header("Content-Type","text/html");self.send_header("Content-Length",str(len(value)));self.end_headers();self.wfile.write(value);return
            return self.reply({"error":"unexpected-remote-asset"}, 404)
    server = http.server.ThreadingHTTPServer(("127.0.0.1", port), Handler)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); context.load_cert_chain(cert,key)
    server.socket=context.wrap_socket(server.socket,server_side=True)
    threading.Thread(target=server.serve_forever,daemon=True).start(); return server


def nodes():
    adb("shell","uiautomator","dump","/sdcard/phara-rehearsal.xml",timeout=20)
    return list(ET.fromstring(adb("exec-out","cat","/sdcard/phara-rehearsal.xml")).iter("node"))


def wait_for(predicate, label, timeout=35):
    deadline=time.monotonic()+timeout
    while time.monotonic()<deadline:
        try: value=predicate()
        except (subprocess.CalledProcessError,subprocess.TimeoutExpired,ET.ParseError): value=None
        if value is not None and value is not False and value != []: return value
        time.sleep(0.5)
    raise RuntimeError("Android acceptance timeout: "+label)


def tap(node):
    bounds=re.fullmatch(r"\[(\d+),(\d+)\]\[(\d+),(\d+)\]",node.attrib["bounds"])
    if not bounds: raise RuntimeError("missing visible bounds")
    x1,y1,x2,y2=map(int,bounds.groups())
    if x2<=x1 or y2<=y1: raise RuntimeError("invisible control")
    adb("shell","input","tap",str((x1+x2)//2),str((y1+y2)//2))


def find(predicate,label): return wait_for(lambda:next((node for node in nodes() if predicate(node)),None),label)


def text_is(*values):
    expected={value.casefold() for value in values}
    return lambda n: n.get("text", "").casefold() in expected or n.get("content-desc", "").casefold() in expected


def record(name,route,method="GET",authenticated=None):
    with LOCK:
        return any(r[0]==name and r[1]==route and r[2]==method and (authenticated is None or r[3]==authenticated) for r in RECORDS)


def enter(node,value):
    if not re.fullmatch(r"[A-Za-z0-9@._:/-]+",value): raise RuntimeError("fixture text must be shell-safe")
    tap(node); adb("shell","input","text",value)


def dismiss_keyboard():
    if "mInputShown=true" in adb("shell","dumpsys","input_method"): adb("shell","input","keyevent","4")


def add_server(name,port,first):
    if first: tap(find(text_is("Добавить сервер"),"initial chooser"))
    else:
        tap(find(text_is("Выбрать сервер"),"server selector")); tap(find(text_is("+ Добавить сервер"),"add second server"))
    enter(find(lambda n:n.get("class")=="android.widget.EditText","server address"),f"https://127.0.0.1:{port}")
    dismiss_keyboard();tap(find(text_is("Проверить"),"verify server"));wait_for(lambda:record(name,"/api/client-info"),"TLS server probe")
    tap(find(text_is("Подключиться"),"confirmed server"))
    wait_for(lambda:record(name,"/api/auth/session",authenticated=False),"unauthenticated bundled UI")


def login(name):
    def fields():
        return [n for n in nodes() if n.get("class")=="android.widget.EditText" and n.get("enabled")=="true"]
    def login_fields():
        controls=fields()
        return controls if len(controls)>=2 else None
    controls=wait_for(login_fields,"local login controls")
    enter(controls[0],name.lower()+"@fixture.example.test"); dismiss_keyboard()
    controls=wait_for(login_fields,"password control"); enter(controls[1],PASSWORD);dismiss_keyboard()
    tap(find(text_is("Продолжить"),"submit local login"));wait_for(lambda:record(name,"/api/auth/login","POST"),"actual login request")
    wait_for(lambda:record(name,"/api/auth/session",authenticated=True),"authenticated HttpOnly cookie")
    wait_for(lambda:not any(text_is("Продолжить")(n) for n in nodes()),"signed-in screen")


def main():
    require_disposable_emulator()
    servers=[fixture(PORTS[0],"Alpha",7,os.environ["FIXTURE_CERT"],os.environ["FIXTURE_KEY"]),fixture(PORTS[1],"Beta",8,os.environ["FIXTURE_CERT"],os.environ["FIXTURE_KEY"])]
    try:
        for port in PORTS: adb("reverse",f"tcp:{port}",f"tcp:{port}")
        adb("shell","am","start","-W","-n",PACKAGE+"/.MainActivity")
        add_server("Alpha",PORTS[0],True);login("Alpha")
        add_server("Beta",PORTS[1],False);login("Beta")
        with LOCK:
            assert all(not r[4] for r in RECORDS),"cross-port cookie leakage"
            assert all(r[1].startswith("/api/") for r in RECORDS),"remote UI asset was fetched"
            assert all(r[5] for r in RECORDS if r[1]=="/api/auth/login"),"CSRF origin mismatch"
            before=len(RECORDS)
        adb("shell","input","keyevent","3");time.sleep(1);adb("shell","am","force-stop",PACKAGE)
        adb("shell","am","start","-W","-n",PACKAGE+"/.MainActivity")
        wait_for(lambda:any(r[0]=="Beta" and r[1]=="/api/auth/session" and r[3] for r in RECORDS[before:]),"isolated remembered session after relaunch")
        print("PASS installed Android bundled UI, two TLS ports, login/Origin/HttpOnly cookie isolation, no remote UI assets and relaunch")
    finally:
        for port in PORTS:
            try: adb("reverse","--remove",f"tcp:{port}")
            except Exception: pass
        for server in servers: server.shutdown();server.server_close()

if __name__=="__main__": main()
