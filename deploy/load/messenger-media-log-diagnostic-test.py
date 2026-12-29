"""Synthetic unit test: fixed labels only, no raw matching content."""
import importlib.util
import json
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("diag", Path(__file__).with_name("messenger-media-log-diagnostic.py"))
diag = importlib.util.module_from_spec(spec)
spec.loader.exec_module(diag)

class LogDiagnosticTest(unittest.TestCase):
    def test_exact_category_only(self):
        token = "-fixture_secret_" + "X"*27
        lines = [
            "caddy-1 | "+json.dumps({"request":{"headers":{"Cookie":["phara_session="+token]}}}),
            "caddy-1 | "+json.dumps({"request":{"headers":{"Authorization":["Bearer "+token]}}}),
            "caddy-1 | "+json.dumps({"resp_headers":{"Set-Cookie":["session="+token]}}),
            "caddy-1 | "+json.dumps({"request":{"uri":"/fixture?key="+token}}),
            "caddy-1 | "+json.dumps({"msg":"fixed "+token}),
            "caddy-1 | "+json.dumps({"untrusted-"+token:token}),
            "caddy-1 | malformed "+token,
            "caddy-1 | "+json.dumps({"request":{"headers":{"Cookie":["unmatched"]}}}),
        ]
        counts = diag.classify(lines, [token])
        self.assertEqual(counts, {"request_cookie":1,"request_authorization":1,"response_cookie":1,"gateway_header":0,"uri":1,"message":1,"other_json":1,"non_json":1})
        self.assertNotIn(token, json.dumps(counts))
        self.assertNotIn("untrusted", json.dumps(counts))
    def test_explicit_header_filter(self):
        config = Path(__file__).parents[1].joinpath("Caddyfile.messenger").read_text(encoding="utf-8")
        for field in ("request>headers>Cookie","request>headers>Authorization","request>headers>Proxy-Authorization","resp_headers>Set-Cookie","response>headers>Set-Cookie","request>headers>X-Phara-Capability","request>headers>X-Phara-Gateway-Key","request>headers>X-Forwarded-Uri"):
            self.assertIn(field+" delete", config)

if __name__ == "__main__":
    unittest.main()
