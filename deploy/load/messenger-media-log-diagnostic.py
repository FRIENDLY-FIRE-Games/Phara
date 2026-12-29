"""Synthetic fixture-only log match classification; no log line or token output."""
import json
import os
import sys
from pathlib import Path

CATEGORIES = ("request_cookie", "request_authorization", "response_cookie",
              "gateway_header", "uri", "message", "other_json", "non_json")


def _category(path):
    if path[:2] == ("request", "headers") and len(path) >= 3:
        if path[2] == "cookie":
            return "request_cookie"
        if path[2] in ("authorization", "proxy-authorization"):
            return "request_authorization"
        if path[2] in ("x-phara-capability", "x-phara-gateway-key", "x-forwarded-uri"):
            return "gateway_header"
    if (path[:2] == ("response", "headers") and len(path) >= 3 and path[2] == "set-cookie") or (
            len(path) >= 2 and path[0] == "resp_headers" and path[1] == "set-cookie"):
        return "response_cookie"
    if path[:2] == ("request", "uri") or path[:1] == ("uri",):
        return "uri"
    if path[:1] in (("msg",), ("message",), ("error",)):
        return "message"
    return "other_json"


def classify(lines, tokens):
    """Count only fixed categories, at most once per matching line/category."""
    counts = dict.fromkeys(CATEGORIES, 0)
    tokens = tuple(x for x in tokens if type(x) is str and 0 < len(x) <= 256)
    if not tokens:
        raise ValueError("missing synthetic match inputs")
    def matches(value):
        return any(token in value for token in tokens)
    def walk(value, path, found, depth=0):
        if depth > 32:
            return
        if isinstance(value, str):
            if matches(value):
                found.add(_category(path))
        elif isinstance(value, list):
            for item in value:
                walk(item, path, found, depth+1)
        elif isinstance(value, dict):
            for key, item in value.items():
                if matches(key):
                    found.add("other_json")
                walk(item, (*path, key.lower()), found, depth+1)
    for line in lines:
        if not matches(line):
            continue
        found = set()
        # Compose prefixes logs with a fixed service label and '|'. Do not
        # print or return arbitrary labels, raw JSON, keys, values or lines.
        payload = line.partition("|")[2].strip() if "|" in line and not line.lstrip().startswith("{") else line.strip()
        try:
            walk(json.loads(payload), (), found)
            if not found:
                found.add("other_json")
        except (ValueError, RecursionError):
            found.add("non_json")
        for category in found:
            counts[category] = min(counts[category]+1, 10000)
    return counts


def main():
    if len(sys.argv) != 3 or os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted" or os.environ.get("PHARA_MEDIA_COMPOSE_FIXTURE") != "1":
        return 2
    try:
        session_tokens = json.loads(os.environ["PHARA_MEDIA_TOKENS_JSON"])
        if not isinstance(session_tokens, list) or not 3 <= len(session_tokens) <= 9 or not all(type(x) is str and len(x)==43 for x in session_tokens):
            return 2
        tokens = [*session_tokens, os.environ.get("PHARA_VOICE_SFU_SECRET",""), os.environ.get("PHARA_GATEWAY_KEY","")]
        result = {}
        for label, path in zip(("caddy", "service"), sys.argv[1:]):
            with Path(path).open(encoding="utf-8", errors="replace") as stream:
                result[label] = classify(stream, tokens)
        print("MESSENGER_MEDIA_SECRET_LOG_LOCATIONS "+json.dumps(result, separators=(",", ":"), sort_keys=True))
    except (OSError, ValueError, TypeError, KeyError):
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
