"""Account lifecycle acceptance on a fresh synthetic CI instance and local mail sink."""
import base64
import email
import email.policy
import hashlib
import hmac
import http.cookiejar
import json
import os
import queue
import re
import secrets
import shutil
import socketserver
import struct
import subprocess
import threading
import time
import urllib.error
import urllib.request

ORIGIN = "http://127.0.0.1:8082"
MAIL = queue.Queue()
ADMIN = "admin@example.test"
EMPLOYEE = "employee@example.test"
INVITED = "manual@outside.test"
PASSWORD = "Synthetic-Phara-Password-1!"
NEW_PASSWORD = "Synthetic-Phara-Password-2!"
NAME = "phara-accounts-ci"


class MailSink(socketserver.StreamRequestHandler):
    def handle(self):
        def reply(line):
            self.wfile.write(line + b"\r\n")
        reply(b"220 phara-ci.test ESMTP")
        while raw := self.rfile.readline():
            command = raw.strip().upper()
            if command.startswith((b"EHLO ", b"HELO ")):
                reply(b"250 phara-ci.test")
            elif command.startswith((b"MAIL FROM:", b"RCPT TO:")):
                reply(b"250 OK")
            elif command == b"DATA":
                reply(b"354 end with dot")
                lines = []
                while data := self.rfile.readline():
                    if data in (b".\r\n", b".\n"):
                        break
                    lines.append(data[1:] if data.startswith(b"..") else data)
                MAIL.put(email.message_from_bytes(b"".join(lines), policy=email.policy.default))
                reply(b"250 queued")
            elif command == b"QUIT":
                reply(b"221 bye")
                return
            else:
                reply(b"502 unsupported command")


def token_from_mail(recipient, action):
    message = MAIL.get(timeout=15)
    assert str(message["To"]) == recipient
    found = re.search(re.escape(ORIGIN + "/#" + action + "=") + r"([A-Za-z0-9_-]{43})", message.get_content())
    assert found, "expected synthetic activation or recovery link"
    return found.group(1)


def browser():
    jar = http.cookiejar.CookieJar()
    client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    client.jar = jar
    return client


def session_cookie(client, seconds):
    cookie = next(c for c in client.jar if c.name == "phara_session")
    assert abs(cookie.expires - time.time() - seconds) < 15, "unexpected cookie lifetime"
    return cookie


def assert_server_expiry(client, seconds):
    cookie = session_cookie(client, seconds)
    digest = hashlib.sha256(cookie.value.encode()).hexdigest()
    expiry = subprocess.check_output(["docker", "run", "--rm", "--network", "host", "-e", "PGPASSWORD=fixture",
        "postgres:17.12", "psql", "-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara", "-Atqc",
        f"SELECT extract(epoch from expires_at)::bigint FROM phara_web_sessions WHERE token_hash=decode('{digest}','hex')"],
        text=True).strip()
    assert abs(int(expiry) - cookie.expires) <= 3, "cookie and server expiry must agree"
    return cookie.expires


def remember_browser(admin):
    executable = shutil.which("google-chrome") or shutil.which("chromium")
    subprocess.run(["node", "deploy/load/remember-me.mjs"], input=json.dumps({
        "email": EMPLOYEE, "password": PASSWORD,
        "adminToken": next(c.value for c in admin.jar if c.name == "phara_session"),
        "executablePath": executable}), text=True, check=True)



def request(client, path, body=None, status=200, method=None):
    req = urllib.request.Request(ORIGIN + path, method=method or ("POST" if body is not None else "GET"),
        data=json.dumps(body).encode() if body is not None else None,
        headers={"Origin": ORIGIN, "Content-Type": "application/json"})
    try:
        response = client.open(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        result = json.load(response)
        assert response.code == status, (path, response.code, status, result.get("error"))
        return result


def code(secret, step):
    key = base64.b32decode(secret + "=" * (-len(secret) % 8))
    digest = hmac.new(key, struct.pack(">Q", step), hashlib.sha1).digest()
    n = digest[-1] & 15
    return f"{(struct.unpack('>I', digest[n:n+4])[0] & 0x7fffffff) % 1000000:06d}"


def login(client, address, password, status=200):
    return request(client, "/api/auth/login", {"email": address, "password": password}, status=status)


def activate_employee(recipient):
    token = token_from_mail(recipient, "activate")
    info = request(browser(), "/api/auth/activation", {"token": token})
    assert info["email"] == recipient and not info["totpRequired"]
    data = {"token": token, "password": PASSWORD, "code": ""}
    request(browser(), "/api/auth/activate", data)
    request(browser(), "/api/auth/activate", data, status=400)
    client = browser()
    assert not login(client, recipient, PASSWORD)["totpRequired"]
    assert request(client, "/api/auth/session")["email"] == recipient
    return client


def reset_privileged(client, address, secret, last_step):
    request(browser(), "/api/auth/password-reset", {"email": address}, status=202)
    token = token_from_mail(address, "password-recovery")
    payload = {"token": token, "password": NEW_PASSWORD, "confirmation": NEW_PASSWORD}
    request(browser(), "/api/auth/password-reset/complete", payload)
    request(browser(), "/api/auth/password-reset/complete", payload, status=400)
    request(client, "/api/auth/session", status=401)
    login(browser(), address, PASSWORD, status=401)
    replacement = browser()
    assert login(replacement, address, NEW_PASSWORD)["totpRequired"]
    request(replacement, "/api/auth/session", status=401)
    request(replacement, "/api/auth/totp", {"code": code(secret, last_step)}, status=401)
    # A previously accepted future-window code must not become reusable after reset.
    # Wait until a new code is within the normal +/- one-step verification window.
    time.sleep(max(0, last_step * 30 + .2 - time.time()))
    fresh = max(last_step + 1, int(time.time()) // 30)
    request(replacement, "/api/auth/totp", {"code": code(secret, fresh)})
    assert request(replacement, "/api/auth/session")["email"] == address
    return replacement


def run():
    if os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("RUNNER_ENVIRONMENT")!="github-hosted":
        raise RuntimeError("account acceptance requires the disposable GitHub CI runner")
    nonce=os.environ.get("PHARA_FIXED_WORKSPACE_FIXTURE_NONCE","")
    oid=os.environ.get("PHARA_FIXED_WORKSPACE_DB_OID","")
    if not re.fullmatch(r"[a-f0-9]{64}",nonce) or not re.fullmatch(r"[1-9][0-9]{0,9}",oid):
        raise RuntimeError("account acceptance requires the dedicated fixed synthetic target")
    marker=f"phara-fixed-fixture:{nonce}:accounts"
    exact=subprocess.check_output(["docker","run","--rm","--network","host","-e","PGPASSWORD=fixture","postgres:17.12","psql","-XAtq","-v","ON_ERROR_STOP=1","-h","127.0.0.1","-p","55432","-U","phara","-d","phara","-c",f"SELECT current_database()='phara' AND current_user='phara' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND oid={oid} AND datdba=current_user::regrole AND shobj_description(oid,'pg_database')='{marker}') AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls) AND to_regclass('public.phara_schema_migrations') IS NULL"],text=True).strip()
    if exact!="t":raise RuntimeError("fixed account fixture marker or owner mismatch")
    env = {**os.environ,
        "DATABASE_URL": "postgres://phara:fixture@127.0.0.1:55432/phara?sslmode=disable",
        "PHARA_AUTH_KEY": base64.b64encode(secrets.token_bytes(32)).decode(),
        "PHARA_BASE_URL": ORIGIN, "PHARA_ADDR": "127.0.0.1:8082",
        "PHARA_SMTP_ADDRESS": "127.0.0.1:2525", "PHARA_SMTP_MODE": "loopback",
        "PHARA_SMTP_FROM": "no-reply@example.test", "PHARA_SMTP_USER": "", "PHARA_SMTP_PASSWORD": ""}
    flags = sum((["-e", key] for key in ("DATABASE_URL", "PHARA_AUTH_KEY", "PHARA_BASE_URL",
        "PHARA_ADDR", "PHARA_SMTP_ADDRESS", "PHARA_SMTP_MODE", "PHARA_SMTP_FROM",
        "PHARA_SMTP_USER", "PHARA_SMTP_PASSWORD")), [])

    def phara(*args, detached=False):
        docker_args = ["-d", "--name", NAME] if detached else ["--rm"]
        # Only the existing guarded fresh disposable account fixture migration
        # receives exact grouped interlock pins; normal serve/admin calls do not.
        approval = ["-e", "PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3", "-e", "PHARA_WORKSPACE_M070_APPROVAL=86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675", "-e", "PHARA_WORKSPACE_M071_APPROVAL=41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01", "-e", "PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02", "-e", "PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78", "-e", "PHARA_WORKSPACE_M074_APPROVAL=f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149", "-e", "PHARA_WORKSPACE_M075_APPROVAL=608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df"] if args == ("migrate",) and not detached else []
        subprocess.run(["docker", "run", *docker_args, "--network", "host", *flags, *approval, "phara:ci", *args],
                       env=env, check=True)

    with socketserver.ThreadingTCPServer(("127.0.0.1", 2525), MailSink) as smtp:
        smtp.daemon_threads = True
        threading.Thread(target=smtp.serve_forever, daemon=True).start()
        try:
            phara("migrate")
            phara("serve", detached=True)
            for _ in range(60):
                try:
                    with urllib.request.urlopen(ORIGIN + "/readyz", timeout=1) as r:
                        if r.status == 200:
                            break
                except (OSError, urllib.error.URLError):
                    time.sleep(.5)
            else:
                raise RuntimeError("synthetic authentication server not ready")

            phara("admin", "init", ADMIN)
            token = token_from_mail(ADMIN, "activate")
            admin = browser()
            info = request(admin, "/api/auth/activation", {"token": token})
            assert info["totpRequired"] and info["email"] == ADMIN
            secret = info["secret"]
            step = int(time.time()) // 30
            activation_code = code(secret, step)
            request(admin, "/api/auth/activate", {"token": token, "password": PASSWORD, "code": activation_code})
            request(admin, "/api/auth/activation", {"token": token}, status=400)
            assert request(admin, "/api/auth/login", {"email": ADMIN, "password": PASSWORD, "rememberMe": True})["totpRequired"]
            request(admin, "/api/auth/session", status=401)
            request(admin, "/api/auth/totp", {"code": activation_code}, status=401)
            request(admin, "/api/auth/totp", {"code": code(secret, step + 1)})
            assert request(admin, "/api/auth/session")["admin"]
            assert_server_expiry(admin, 30 * 86400)
            assert request(admin, "/api/auth/admin/session-settings") == {"rememberDays": 30}
            print("PASS first admin email, activation, mandatory TOTP, remembered session and replay rejection")

            assert not request(admin, "/api/auth/registration")["enabled"]
            request(admin, "/api/auth/admin/registration-domains", {"domains":["example.test"]}, method="PUT")
            assert request(admin, "/api/auth/registration")["enabled"]
            request(browser(), "/api/auth/register", {"email":"blocked@outside.test"}, status=202)
            request(browser(), "/api/auth/register", {"email":EMPLOYEE}, status=202)
            employee = activate_employee(EMPLOYEE)
            assert_server_expiry(employee, 12 * 3600)
            request(employee, "/api/auth/admin/session-settings", status=403)
            request(employee, "/api/auth/admin/session-settings", {"rememberDays": 5}, method="PUT", status=403)
            request(admin, "/api/auth/admin/session-settings", {"rememberDays": 0}, method="PUT", status=400)
            request(admin, "/api/auth/admin/session-settings", {"rememberDays": 366}, method="PUT", status=400)
            remembered = browser()
            request(remembered, "/api/auth/login", {"email": EMPLOYEE, "password": PASSWORD, "rememberMe": True})
            initial_expiry = assert_server_expiry(remembered, 30 * 86400)
            remember_browser(admin)
            assert request(admin, "/api/auth/admin/session-settings") == {"rememberDays": 7}
            configured = browser()
            request(configured, "/api/auth/login", {"email": EMPLOYEE, "password": PASSWORD, "rememberMe": True})
            assert_server_expiry(configured, 7 * 86400)
            old_token = next(c.value for c in configured.jar if c.name == "phara_session")
            request(configured, "/api/auth/logout", {})
            request(configured, "/api/auth/session", status=401)
            replay = browser()
            replay.addheaders = [("Cookie", "phara_session=" + old_token)]
            request(replay, "/api/auth/session", status=401)
            assert next(c.expires for c in remembered.jar if c.name == "phara_session") == initial_expiry
            print("PASS remember me default, admin-only settings, bounds, UI, custom expiry and logout")
            assert MAIL.empty()
            request(admin, "/api/auth/admin/invite", {"email":INVITED})
            invited = activate_employee(INVITED)
            print("PASS permitted self-registration, blocked domain and manual invitation with one-use links")

            space = request(admin, "/api/spaces", {"name":"Synthetic ownership"}, status=201)["id"]
            request(admin, f"/api/spaces/{space}/owner", {"email":INVITED}, method="PUT")
            request(invited, "/api/auth/session", status=401)
            invited = browser()
            assert login(invited, INVITED, PASSWORD)["totpEnrollmentRequired"]
            request(admin, "/api/auth/admin/owner-totp", {"email":INVITED, "identityConfirmed":True})
            owner_recovery = token_from_mail(INVITED, "totp-recovery")
            owner_payload = {"token":owner_recovery,"password":PASSWORD}
            owner_secret = request(browser(), "/api/auth/totp-recovery/prepare", owner_payload)["secret"]
            owner_step = int(time.time()) // 30
            request(browser(), "/api/auth/totp-recovery/complete",
                    {**owner_payload,"code":code(owner_secret, owner_step)})
            assert login(invited, INVITED, PASSWORD)["totpRequired"]
            request(invited, "/api/auth/totp", {"code":code(owner_secret, owner_step+1)})
            assert request(invited, f"/api/spaces/{space}")["canManage"]
            print("PASS space ownership requires TOTP and admin-initiated owner recovery")

            request(browser(), "/api/auth/password-reset", {"email":EMPLOYEE}, status=202)
            reset_token = token_from_mail(EMPLOYEE, "password-recovery")
            reset = {"token":reset_token, "password":NEW_PASSWORD, "confirmation":NEW_PASSWORD}
            request(browser(), "/api/auth/password-reset/complete", reset)
            request(employee, "/api/auth/session", status=401)
            request(remembered, "/api/auth/session", status=401)
            login(browser(), EMPLOYEE, PASSWORD, status=401)
            replacement = browser()
            assert not login(replacement, EMPLOYEE, NEW_PASSWORD)["totpRequired"]
            request(browser(), "/api/auth/password-reset/complete", reset, status=400)
            print("PASS password reset, old credential/session revocation and one-time recovery token")

            phara("admin", "recover-totp", ADMIN)
            recovery = token_from_mail(ADMIN, "totp-recovery")
            payload = {"token":recovery, "password":PASSWORD}
            new_secret = request(browser(), "/api/auth/totp-recovery/prepare", payload)["secret"]
            assert new_secret != secret
            recovery_step = int(time.time()) // 30
            complete = {**payload, "code":code(new_secret, recovery_step)}
            request(browser(), "/api/auth/totp-recovery/complete", complete)
            request(admin, "/api/auth/session", status=401)
            request(browser(), "/api/auth/totp-recovery/prepare", payload, status=400)
            admin = browser()
            assert login(admin, ADMIN, PASSWORD)["totpRequired"]
            request(admin, "/api/auth/totp", {"code":code(new_secret, recovery_step+1)})
            assert request(admin, "/api/auth/session")["admin"]
            print("PASS console TOTP recovery and login with replacement secret")
            invited = reset_privileged(invited, INVITED, owner_secret, owner_step+1)
            assert request(invited, f"/api/spaces/{space}")["canManage"]
            admin = reset_privileged(admin, ADMIN, new_secret, recovery_step+1)
            assert request(admin, "/api/auth/session")["admin"]
            print("PASS password reset preserves mandatory TOTP for space owner and administrator; old sessions, passwords and replay rejected")
            events = request(admin, "/api/audit")["events"]
            assert any(event["action"] == "account.activate" for event in events)
            assert any(event["action"] == "login" and event["outcome"] == "denied" for event in events)
            assert any(event["action"] == "login" and event["outcome"] == "success" for event in events)
            assert any(event["action"] == "space.owner" for event in events)
            assert any(event["action"] == "settings.remember-me" for event in events)
            assert len({event["objectId"] for event in events if event["action"] == "password_changed"}) == 3
            print("PASS administrator server audit of activation, denied login and ownership")
        finally:
            subprocess.run(["docker", "rm", "-f", NAME], check=False, stdout=subprocess.DEVNULL)
            smtp.shutdown()


if __name__ == "__main__":
    run()
