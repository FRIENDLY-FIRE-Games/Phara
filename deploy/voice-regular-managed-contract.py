#!/usr/bin/env python3
"""Pure managed regular-voice release transaction contract.

No CLI, Docker, file I/O, network, subprocess or activation. The ordinary
release guard remains unchanged until the locked executor is reviewed.
"""
from dataclasses import dataclass, replace
from enum import Enum
import json
import re

MAX_RECORD_BYTES = 32768
RELEASE = re.compile(r"[a-f0-9]{64}")
IMAGE = re.compile(r"sha256:[a-f0-9]{64}")
ID = re.compile(r"[a-f0-9]{64}")
ANCHORS = frozenset(("app", "platform", "postgres", "messenger-postgres", "caddy"))


class Refused(ValueError):
    pass


def require(ok):
    if not ok:
        raise Refused("managed voice transition refused")


def _unique(items):
    result = {}
    for key, value in items:
        require(key not in result)
        result[key] = value
    return result


def _decode(raw):
    require(type(raw) is bytes and 0 < len(raw) <= MAX_RECORD_BYTES)
    try:
        record = json.loads(raw, object_pairs_hook=_unique)
        require(type(record) is dict)
        require(raw == json.dumps(record, sort_keys=True, separators=(",", ":"), ensure_ascii=True).encode("ascii"))
        return record
    except (ValueError, UnicodeError, TypeError):
        raise Refused("invalid canonical marker") from None


def _id(value, pattern):
    return type(value) is str and pattern.fullmatch(value) is not None


def _name(value):
    return type(value) is str and re.fullmatch(r"[a-zA-Z0-9_.-]{1,128}", value) is not None


def _mounts(items):
    require(type(items) is list and len(items) <= 32)
    result = []
    destinations = set()
    for m in items:
        require(type(m) is list and len(m) == 5)
        typ, name, source, target, rw = m
        require(typ in ("bind", "volume") and type(name) is str and
                type(source) is str and type(target) is str and
                type(rw) is bool and source.startswith("/") and target.startswith("/") and
                len(source) <= 512 and len(target) <= 512 and
                not any(c in source + target for c in ("\x00", "\r", "\n")) and
                target not in destinations)
        destinations.add(target)
        require((typ == "bind" and name == "") or (typ == "volume" and _name(name)))
        result.append(tuple(m))
    return tuple(sorted(result))


@dataclass(frozen=True)
class Anchor:
    service: str
    container: str
    image: str
    mounts: tuple
    networks: tuple
    ports: tuple


@dataclass(frozen=True)
class Enabled:
    release: str
    image: str
    messenger: str
    messenger_mounts: tuple
    anchors: tuple
    schema: tuple


def parse_enabled_marker(raw):
    """Parse exactly the existing private runner's canonical enabled record.

    This is syntax admission only, not authority to stop containers. Current
    live immutable IDs, labels, mounts and readiness must be verified by the
    executor under the same deployment lock.
    """
    r = _decode(raw)
    base = {"release", "image", "messenger", "messengerMounts", "anchors"}
    require(set(r) in (base, base | {"schema"}))
    pin = r.get("schema", {"workspace": 69, "messenger": 9})
    require(type(pin) is dict and set(pin) == {"workspace", "messenger"} and
            all(type(n) is int and 1 <= n <= 1024 for n in pin.values()))
    require(_id(r["release"], RELEASE) and _id(r["image"], IMAGE) and _id(r["messenger"], ID))
    anchors = r["anchors"]
    require(type(anchors) is dict and set(anchors) == ANCHORS)
    result = []
    for service in sorted(anchors):
        a = anchors[service]
        require(type(a) is dict and set(a) == {"id", "image", "mounts", "networks", "ports"})
        require(_id(a["id"], ID) and _id(a["image"], IMAGE))
        networks = a["networks"]
        require(type(networks) is list and 0 < len(networks) <= 8 and
                all(_name(n) for n in networks) and networks == sorted(set(networks)))
        # Only Caddy may own public ports. Preserve its exact original bindings
        # and verify current values separately; this record cannot authorize
        # arbitrary targets or command execution.
        ports = a["ports"]
        require(type(ports) is dict and (service == "caddy" or not ports))
        if service == "caddy":
            require(set(ports) <= {"80/tcp", "443/tcp"})
            for entries in ports.values():
                require(type(entries) is list and 1 <= len(entries) <= 2)
                for entry in entries:
                    require(type(entry) is dict and set(entry) == {"HostIp", "HostPort"} and
                            type(entry["HostIp"]) is str and len(entry["HostIp"]) <= 64 and
                            type(entry["HostPort"]) is str and re.fullmatch(r"[0-9]{1,5}", entry["HostPort"]))
        bindings = tuple((target, tuple(sorted((entry["HostIp"], entry["HostPort"]) for entry in values))) for target, values in sorted(ports.items()))
        result.append(Anchor(service, a["id"], a["image"], _mounts(a["mounts"]), tuple(networks), bindings))
    require(len({a.container for a in result} | {r["messenger"]}) == len(result) + 1)
    return Enabled(r["release"], r["image"], r["messenger"], _mounts(r["messengerMounts"]), tuple(result), tuple(sorted(pin.items())))


class Phase(str, Enum):
    OLD_ENABLED = "old-enabled"
    DRAINING = "draining"
    DEPLOYING_TEXT = "deploying-text"
    NEW_TEXT_READY = "new-text-ready"
    REAPPLYING = "reapplying"
    NEW_ENABLED = "new-enabled"
    RECOVERY_REQUIRED = "recovery-required"


class Event(str, Enum):
    PRESTOP_VERIFIED = "prestop-verified"
    OLD_VOICE_DRAINED = "old-voice-drained"
    TEXT_COMMITTED_READY = "text-committed-ready"
    NEW_CONFIG_VERIFIED = "new-config-verified"
    NEW_VOICE_READY = "new-voice-ready"
    FAILURE = "failure"


@dataclass(frozen=True)
class Transaction:
    origin_release: str
    origin_image: str
    target_release: str
    target_image: str
    phase: Phase = Phase.OLD_ENABLED
    text_committed: bool = False


def begin(old, target_release, target_image):
    require(isinstance(old, Enabled) and _id(target_release, RELEASE) and _id(target_image, IMAGE)
            and target_release != old.release and target_image != old.image)
    return Transaction(old.release, old.image, target_release, target_image)


def transition(tx, event):
    """Advance only on an independently verified executor observation.

    Events are not proof. The locked executor must obtain actual exact local
    evidence, and persist the marker before each destructive boundary.
    """
    require(isinstance(tx, Transaction) and isinstance(event, Event))
    if event == Event.FAILURE:
        require(tx.phase not in (Phase.NEW_ENABLED, Phase.RECOVERY_REQUIRED))
        # Before drain even begins, the old enabled marker remains untouched.
        return tx if tx.phase == Phase.OLD_ENABLED else replace(tx, phase=Phase.RECOVERY_REQUIRED)
    next_phase = {
        (Phase.OLD_ENABLED, Event.PRESTOP_VERIFIED): Phase.DRAINING,
        (Phase.DRAINING, Event.OLD_VOICE_DRAINED): Phase.DEPLOYING_TEXT,
        (Phase.DEPLOYING_TEXT, Event.TEXT_COMMITTED_READY): Phase.NEW_TEXT_READY,
        (Phase.NEW_TEXT_READY, Event.NEW_CONFIG_VERIFIED): Phase.REAPPLYING,
        (Phase.REAPPLYING, Event.NEW_VOICE_READY): Phase.NEW_ENABLED,
    }.get((tx.phase, event))
    require(next_phase is not None)
    return replace(tx, phase=next_phase, text_committed=tx.text_committed or event == Event.TEXT_COMMITTED_READY)


def recovery_mode(tx):
    """Never infer committed success from a failed cutover.

    Before exact text commit, the executor must verify current schema and
    recover the old baseline; after commit, only the new baseline is eligible.
    No automatic re-enable; a sticky marker is cleared only after local
    restoration proof and deliberate resume.
    """
    require(tx.phase == Phase.RECOVERY_REQUIRED)
    return "new-text-baseline" if tx.text_committed else "old-text-baseline"
