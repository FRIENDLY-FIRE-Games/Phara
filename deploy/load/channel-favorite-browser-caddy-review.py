#!/usr/bin/env python3
"""Derive review-only loopback Caddy config from the exact production gateway.
No content/identity policy edits; only isolated listener/upstream addressing.
Output to stdout; caller owns a run-specific local fixture config file.
"""
from pathlib import Path
from sys import stdout

source = Path(__file__).resolve().parents[1] / "Caddyfile.messenger"
config = source.read_text(encoding="utf-8")
for original, loopback, expected_count in (
    ("platform:8080", "127.0.0.1:19082", 2),
    ("messenger:8080", "127.0.0.1:19083", 1),
    ("app:8080", "127.0.0.1:19084", 1),
    ("{$PHARA_SITE} {", "{$PHARA_SITE} {\n    bind 127.0.0.1", 1),
):
    if config.count(original) != expected_count:
        raise SystemExit("unexpected current Caddyfile gateway shape: " + original)
    config = config.replace(original, loopback)
for required in (
    "request_header -X-Phara-Capability",
    "request_header -X-Phara-Gateway-Key",
    "respond @internal 404",
    "uri /internal/platform/ticket",
    "header_up X-Phara-Gateway-Key {$PHARA_GATEWAY_KEY}",
    "copy_headers X-Phara-Capability",
    "header_down -X-Phara-Capability",
):
    if config.count(required) != 1:
        raise SystemExit("missing exact gateway authority rule")
stdout.write(config)
