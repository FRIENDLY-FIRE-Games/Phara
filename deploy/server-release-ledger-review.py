"""Source-only server release ledger, not connected to any production controller.

Calls are deliberately split between a verified official build observer and a
future independently accepted deployment observer. No CLI, default file path,
Docker/SSH, tag, publication or native catalogue authority.
"""
import copy
import fcntl
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import stat

_spec = importlib.util.spec_from_file_location("server_release_plan", Path(__file__).with_name("server-release-plan-review.py"))
plan = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(plan)

HEX = re.compile(r"[a-f0-9]{64}")
IMAGE = re.compile(r"sha256:[a-f0-9]{64}")
NAME = "server-release-ledger.json"
MAX = 1 << 20

class Refused(ValueError):
    pass

def need(ok, reason):
    if not ok:
        raise Refused(reason)

def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=True, allow_nan=False).encode("ascii")

def digest(value):
    return hashlib.sha256(canonical(value)).hexdigest()

def hexvalue(value):
    return isinstance(value, str) and HEX.fullmatch(value) is not None

def fields(value, expected, reason):
    need(type(value) is dict and set(value) == set(expected), reason)

def schema(value):
    fields(value, ("workspace", "messenger"), "schema-shape")
    need(all(type(v) is int and 0 < v <= 100000 for v in value.values()), "schema-values")

def imageids(value):
    fields(value, ("app", "backup"), "image-shape")
    need(all(isinstance(v, str) and IMAGE.fullmatch(v) for v in value.values()) and value["app"] != value["backup"], "config-image-IDs")

def version(value):
    try:
        return plan.build(value)
    except (plan.Refused, TypeError):
        raise Refused("version-shape") from None

def legacy_state(observed):
    """Controller must supply independently verified installed SHA-only facts.
    The legacy counter seed is a reservation floor, not a deployed version."""
    fields(observed, ("sourceSHA256", "installedImages", "databaseSchema", "actualHealthSHA256", "markerClearSHA256"), "legacy-observation")
    schema(observed["databaseSchema"])
    imageids(observed["installedImages"])
    need(all(hexvalue(observed[k]) for k in ("sourceSHA256", "actualHealthSHA256", "markerClearSHA256")), "legacy-observation-identity")
    return {"format": 1, "stream": "server", "seed": plan.LEGACY_SEED,
            "legacy": copy.deepcopy(observed), "entries": [], "activeVersion": None}

def validate_build(b):
    fields(b, ("format", "stream", "state", "version", "tag", "previousVersion", "sourceSHA256", "imageReceiptSHA256", "images", "expectedSchema", "officialBuildProofSHA256"), "build-record")
    need(type(b["format"]) is int and b["format"] == 1 and b["stream"] == "server" and b["state"] == "built-not-deployed" and b["tag"] == "server-v"+b["version"], "build-stream")
    need(version(b["version"]) > version(b["previousVersion"]), "non-monotonic-build")
    need(all(hexvalue(b[k]) for k in ("sourceSHA256", "imageReceiptSHA256", "officialBuildProofSHA256")), "build-hashes")
    schema(b["expectedSchema"])
    fields(b["images"], ("app", "backup"), "build-images")
    for item in b["images"].values():
        fields(item, ("configID", "manifestID", "archiveSHA256"), "build-image")
        need(isinstance(item["configID"], str) and IMAGE.fullmatch(item["configID"]) and
             (item["manifestID"] is None or isinstance(item["manifestID"], str) and IMAGE.fullmatch(item["manifestID"]) and item["manifestID"] != item["configID"]) and
             hexvalue(item["archiveSHA256"]), "build-image-identity")
    imageids({k:v["configID"] for k,v in b["images"].items()})

def validate_deployment(b, actual):
    fields(actual, ("sourceSHA256", "metadataSHA256", "imageReceiptSHA256", "installedImages", "databaseSchema",
                    "actualHealthSHA256", "markerClearSHA256", "controllerAcceptanceSHA256"), "deployment-observation")
    need(actual["sourceSHA256"] == b["sourceSHA256"] and actual["metadataSHA256"] == digest(b) and
         actual["imageReceiptSHA256"] == b["imageReceiptSHA256"], "deployment-build-binding")
    imageids(actual["installedImages"])
    # docker inspect container .Image is the config ID, not a tag or manifest.
    need(actual["installedImages"] == {k:v["configID"] for k,v in b["images"].items()}, "deployment-config-identity")
    schema(actual["databaseSchema"])
    need(actual["databaseSchema"] == b["expectedSchema"], "deployment-schema")
    need(all(hexvalue(actual[k]) for k in ("actualHealthSHA256", "markerClearSHA256", "controllerAcceptanceSHA256")), "deployment-proof-identities")

def validate(state):
    fields(state, ("format", "stream", "seed", "legacy", "entries", "activeVersion"), "ledger-shape")
    need(type(state["format"]) is int and state["format"] == 1 and state["stream"] == "server" and state["seed"] == plan.LEGACY_SEED, "ledger-stream")
    legacy_state(state["legacy"])
    need(type(state["entries"]) is list, "ledger-entries")
    previous = state["seed"]
    active = None
    for entry in state["entries"]:
        fields(entry, ("built", "deployment"), "ledger-entry")
        b = entry["built"]
        validate_build(b)
        need(b["previousVersion"] == previous, "ledger-counter-chain")
        previous = b["version"]
        if entry["deployment"] is not None:
            validate_deployment(b, entry["deployment"])
            active = b["version"]
    need(state["activeVersion"] == active, "ledger-active-pointer")
    need(len(canonical(state)) <= MAX, "ledger-bound")
    return state

def register_built(state, proposed_version, source, receipt_raw, expected_schema, observe_official):
    """A trusted build observer authenticates exact provenance/receipt bytes.
    It returns {sourceSHA256,imageReceiptSHA256,expectedSchema,proofSHA256}.
    This call never changes the active deployment pointer."""
    validate(state)
    schema(expected_schema)
    need(callable(observe_official), "official-observer-required")
    previous = state["entries"][-1]["built"]["version"] if state["entries"] else state["seed"]
    # Existing immutable exact allocation may be retried only at the frontier.
    retry = proposed_version == previous and bool(state["entries"])
    prev = state["entries"][-1]["built"]["previousVersion"] if retry else previous
    try:
        b = plan.prepare(proposed_version, {"stream":"server","version":prev,
            "provenance":"reviewed-legacy-seed" if prev==state["seed"] else "verified-server-release"}, source, receipt_raw)
    except (plan.Refused, ValueError, TypeError, KeyError, AttributeError):
        raise Refused("official-build-metadata-refused") from None
    observed = observe_official(source, receipt_raw, copy.deepcopy(expected_schema))
    fields(observed, ("sourceSHA256","imageReceiptSHA256","expectedSchema","proofSHA256"), "official-build-observation")
    need(observed["sourceSHA256"] == source and observed["imageReceiptSHA256"] == b["imageReceiptSHA256"] and
         observed["expectedSchema"] == expected_schema and hexvalue(observed["proofSHA256"]), "official-build-proof-binding")
    b.update(expectedSchema=copy.deepcopy(expected_schema), officialBuildProofSHA256=observed["proofSHA256"])
    validate_build(b)
    if retry:
        need(b == state["entries"][-1]["built"], "server-version-immutable")
        return copy.deepcopy(state)
    result = copy.deepcopy(state)
    result["entries"].append({"built":b,"deployment":None})
    return validate(result)

def commit_verified(state, selected_version, observe_deployment):
    """ONLY future accepted host/controller observer can produce actual proof.
    No saved plan, candidate/fixture receipt or caller supplied JSON qualifies."""
    validate(state)
    need(callable(observe_deployment) and bool(state["entries"]), "actual-deployment-observer-required")
    b = state["entries"][-1]["built"]
    need(b["version"] == selected_version, "superseded-release-refused")
    actual = observe_deployment(copy.deepcopy(b))
    validate_deployment(b, actual)
    result = copy.deepcopy(state)
    entry = result["entries"][-1]
    if entry["deployment"] is not None:
        # Fresh healthy observation may have a different health/marker witness.
        # Keep the original committed evidence immutable; no pointer write.
        need(result["activeVersion"] == selected_version and entry["deployment"]["controllerAcceptanceSHA256"] == actual["controllerAcceptanceSHA256"], "deployed-record-immutable")
    else:
        entry["deployment"] = copy.deepcopy(actual)
        result["activeVersion"] = selected_version
    return validate(result)

def active_metadata(state):
    """Read-only display projection, not a public route or health oracle."""
    validate(state)
    if state["activeVersion"] is None:
        return {"stream":"server","state":"legacy-sha-only","version":None,
                "sourceSHA256":state["legacy"]["sourceSHA256"],"databaseSchema":state["legacy"]["databaseSchema"]}
    entry = next(e for e in state["entries"] if e["built"]["version"]==state["activeVersion"])
    return {"stream":"server","state":"verified-deployed","version":entry["built"]["version"],
            "plannedTag":entry["built"]["tag"],"publicationState":"not-recorded","sourceSHA256":entry["built"]["sourceSHA256"],
            "databaseSchema":entry["deployment"]["databaseSchema"]}

class LedgerStore:
    """Atomic private file, only for a caller with trusted open directory FDs.

    A future controller must already hold its original deployment mutex.
    This adapter rechecks its exact FD inode under that lock; never creates a
    substitute deployment lock. No production path or CLI is defined.
    """
    def __init__(self, directory_fd, lock_fd, lock_directory_fd, lock_name, owner_uid):
        need(type(owner_uid) is int and owner_uid >= 0 and isinstance(lock_name,str) and re.fullmatch(r"[a-zA-Z0-9_.-]+",lock_name), "store-input")
        self.directory_fd=directory_fd
        self.lock_fd=lock_fd
        self.lock_directory_fd=lock_directory_fd
        self.lock_name=lock_name
        self.owner_uid=owner_uid
        self.guard()
    def guard(self):
        directory=os.fstat(self.directory_fd)
        need(stat.S_ISDIR(directory.st_mode) and directory.st_uid==self.owner_uid and stat.S_IMODE(directory.st_mode)==0o700, "private-ledger-directory")
        held=os.fstat(self.lock_fd)
        actual=os.stat(self.lock_name,dir_fd=self.lock_directory_fd,follow_symlinks=False)
        need(stat.S_ISREG(held.st_mode) and stat.S_ISREG(actual.st_mode) and held.st_nlink==actual.st_nlink==1 and
             not stat.S_IMODE(held.st_mode)&0o022 and (held.st_dev,held.st_ino)==(actual.st_dev,actual.st_ino), "existing-lock-identity")
        fcntl.flock(self.lock_fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
    def read(self):
        self.guard()
        try:
            fd=os.open(NAME,os.O_RDONLY|os.O_NOFOLLOW|os.O_NONBLOCK,dir_fd=self.directory_fd)
        except FileNotFoundError:
            return None
        with os.fdopen(fd,"rb") as stream:
            meta=os.fstat(stream.fileno())
            need(stat.S_ISREG(meta.st_mode) and meta.st_nlink==1 and meta.st_uid==self.owner_uid and stat.S_IMODE(meta.st_mode)==0o600 and 0<meta.st_size<=MAX, "unsafe-ledger-file")
            raw=stream.read(MAX+1)
            need(len(raw)==meta.st_size, "ledger-size-drift")
        try:
            state=json.loads(raw,object_pairs_hook=plan.unique)
            need(raw==canonical(state),"noncanonical-ledger")
            return validate(state)
        except (ValueError,TypeError,KeyError,AttributeError):
            raise Refused("invalid-ledger") from None
    def bootstrap(self, observe_legacy):
        need(callable(observe_legacy),"legacy-observer-required")
        self.guard()
        need(self.read() is None,"legacy-already-adopted")
        result=legacy_state(observe_legacy())
        self._write_transition(None,result)
        return result
    def allocate(self, proposed_version, source, receipt_raw, expected_schema, observe_official):
        current=self.read()
        need(current is not None,"legacy-bootstrapping-required")
        result=register_built(current,proposed_version,source,receipt_raw,expected_schema,observe_official)
        self._write_transition(current,result)
        return result
    def activate(self, selected_version, observe_deployment):
        current=self.read()
        need(current is not None,"legacy-bootstrapping-required")
        result=commit_verified(current,selected_version,observe_deployment)
        self._write_transition(current,result)
        return result
    def _write_transition(self, expected, result):
        self.guard()
        need(self.read()==expected,"ledger-pointer-drift")
        validate(result)
        if expected is not None:
            validate(expected)
            # Do not accept arbitrary history rewrites through storage.
            need(result["legacy"]==expected["legacy"] and result["seed"]==expected["seed"], "legacy-record-immutable")
            prior=expected["entries"]; after=result["entries"]
            if result==expected:
                return
            append=len(after)==len(prior)+1 and after[:-1]==prior and after[-1]["deployment"] is None and result["activeVersion"]==expected["activeVersion"]
            promote=bool(prior) and len(after)==len(prior) and after[:-1]==prior[:-1] and after[-1]["built"]==prior[-1]["built"] and prior[-1]["deployment"] is None and after[-1]["deployment"] is not None and result["activeVersion"]==after[-1]["built"]["version"]
            need(append or promote,"unsupported-ledger-transition")
        else:
            need(result["entries"]==[] and result["activeVersion"] is None,"legacy-bootstrap-only")
        raw=canonical(result)
        tmp=".server-release-"+secrets.token_hex(16)+".next"
        fd=os.open(tmp,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600,dir_fd=self.directory_fd)
        try:
            with os.fdopen(fd,"wb") as stream:
                info=os.fstat(stream.fileno())
                need(info.st_uid==self.owner_uid and info.st_nlink==1,"ledger-temp-owner")
                os.fchmod(stream.fileno(),0o600)
                stream.write(raw);stream.flush();os.fsync(stream.fileno())
            self.guard()
            need(self.read()==expected,"ledger-pointer-drift")
            os.replace(tmp,NAME,src_dir_fd=self.directory_fd,dst_dir_fd=self.directory_fd)
            os.fsync(self.directory_fd)
            need(self.read()==result,"ledger-commit-verification")
        finally:
            try:os.unlink(tmp,dir_fd=self.directory_fd)
            except FileNotFoundError:pass
