#!/usr/bin/env python3
"""Hosted-only exact detached signature evidence. Never install or execute a JAR."""
import argparse
import hashlib
import json
import os
import pathlib
import re
import subprocess
import sys
import urllib.parse
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent
# This is a fixed *candidate* proof inventory, not Gradle approval metadata.
ARTIFACT_ROOT = "https://repo.maven.apache.org/maven2/"
MANIFEST_SHA256 = "209c16d1ec24bc58eedcff8c650f6cf6a33a5f19d37a3eee8841839b41796053"
ALLOWED_KEYS = {
    "kotlin": ("2FBA29D08D2E25EE84C132C30729A0AFF8999A87", "6F538074CCEBF35F28AF9B066A0975F8B1127B83", "https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x2FBA29D08D2E25EE84C132C30729A0AFF8999A87"),
    "jacoco": ("A413F67D71BEEC23ADD0CE0ACB43338E060CF9FA", "A413F67D71BEEC23ADD0CE0ACB43338E060CF9FA", "https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xA413F67D71BEEC23ADD0CE0ACB43338E060CF9FA"),
    "commons": ("CE8075A251547BEE249BC151A2115AE15F6B8B72", "CE8075A251547BEE249BC151A2115AE15F6B8B72", "https://downloads.apache.org/commons/KEYS"),
}
GROUP_COUNTS = {"kotlin": 30, "jacoco": 4, "commons": 1}
BAD_SIG = {"BADSIG", "ERRSIG", "NO_PUBKEY", "EXPKEYSIG", "REVKEYSIG", "EXPSIG", "KEYREVOKED", "SIGEXPIRED", "KEYEXPIRED", "FAILURE", "NODATA"}


def require(value, message):
    if not value:
        raise ValueError(message)


def strong(value, n):
    return isinstance(value, str) and re.fullmatch(rf"[a-f0-9]{{{n}}}", value) is not None


def validate_manifest(manifest):
    require(manifest.get("schema") == 1 and manifest.get("candidateRun") == 52055976444 and manifest.get("candidateArtifact") == 17954865806, "unexpected candidate provenance")
    require(manifest.get("candidateMetadataSha256") == "bf3aecbf39a05fb44b12d362ad08e404feda1c6147b23e0c3cb840d5d98b5f08", "candidate metadata identity drift")
    keys = manifest.get("keys", {})
    require(set(keys) == set(ALLOWED_KEYS), "unexpected signer set")
    for name, value in keys.items():
        require((value.get("primary"), value.get("signer"), value.get("keyUrl")) == ALLOWED_KEYS[name] and strong(value.get("keySha256"),64), "unreviewed signer/key source")
    records = manifest.get("artifacts", [])
    require(len(records) == 35, "wrong exact artifact count")
    counts = dict.fromkeys(ALLOWED_KEYS, 0)
    urls = set();total = 0
    for row in records:
        g,n,v,f = (row[k] for k in ("group","name","version","file"))
        require(all(isinstance(x,str) and re.fullmatch(r"[A-Za-z0-9._+-]+",x) and ".." not in x for x in (g,n,v,f)) and f.startswith(f"{n}-{v}") and f.endswith(".jar"), "unsafe artifact coordinate")
        expected = ARTIFACT_ROOT + f"{g.replace('.', '/')}/{n}/{v}/{f}"
        require(row["url"] == expected and expected not in urls, "artifact path/duplicate drift")
        urls.add(expected)
        owner = row["key"]
        require(owner in ALLOWED_KEYS and (g,n,v) == ({"kotlin":("org.jetbrains.kotlin",n,v),"jacoco":("org.jacoco",n,"0.8.8"),"commons":("org.apache.commons","commons-compress","1.20")}[owner]) and (owner != "kotlin" or v in ("1.7.10","1.9.25")), "unexpected artifact/signer scope")
        require(strong(row["sha256"],64) and strong(row["sha512"],128) and strong(row["signatureSha256"],64), "missing fixed strong digest")
        require(type(row["size"]) is int and 0 < row["size"] <= 100*1024*1024 and type(row["signatureSize"]) is int and 0 < row["signatureSize"] <= 16384 and row["hashAlgorithm"] in (8,9,10), "artifact bounds/weak signature digest")
        counts[owner]+=1;total+=row["size"]
    require(counts == GROUP_COUNTS and total <= 384*1024*1024, "proof inventory scope/budget")
    return records


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise ValueError("unexpected redirect")


def fetch(url, dest, sha256, *, size=None, sha512=None, cap):
    # URLs are derived and exact-matched above. TLS verification remains default.
    parsed = urllib.parse.urlsplit(url)
    require(parsed.scheme == "https" and parsed.hostname in ("repo.maven.apache.org","keyserver.ubuntu.com","downloads.apache.org") and parsed.port in (None,443) and not parsed.username and not parsed.password and not parsed.fragment, "unsafe proof URL")
    opener = urllib.request.build_opener(NoRedirect())
    h256=hashlib.sha256();h512=hashlib.sha512();total=0
    req=urllib.request.Request(url,headers={"User-Agent":"Phara-hosted-public-provenance-proof","Accept-Encoding":"identity"})
    with opener.open(req,timeout=60) as response, dest.open("xb") as stream:
        require(response.status == 200 and response.geturl() == url and response.headers.get("Content-Encoding","identity") == "identity", "unexpected proof response")
        header=response.headers.get("Content-Length")
        if header is not None:
            require(int(header) <= cap and (size is None or int(header)==size), "proof content length mismatch")
        while chunk:=response.read(64*1024):
            total+=len(chunk)
            require(total <= cap and (size is None or total <= size), "proof size cap")
            h256.update(chunk);h512.update(chunk);stream.write(chunk)
    require(h256.hexdigest()==sha256 and (sha512 is None or h512.hexdigest()==sha512) and (size is None or total==size), "proof digest/size mismatch")


def command(args, *, binary=False):
    return subprocess.check_output(args,stderr=subprocess.PIPE,timeout=60,text=not binary)


def keyring(name, key, work):
    directory = work / name;directory.mkdir(mode=0o700)
    home = directory / "gnupg";home.mkdir(mode=0o700)
    keyfile = directory / "public-key.asc"
    fetch(key["keyUrl"],keyfile,key["keySha256"],cap=2*1024*1024)
    base=["gpg","--no-options","--homedir",str(home),"--batch","--no-auto-key-retrieve"]
    # Import public keys in a disposable preparation keyring; export ONLY exact approved primary.
    command([*base,"--import",str(keyfile)])
    listing=command([*base,"--with-colons","--list-keys",key["primary"]])
    primary=None;kind=None;signer=None
    for line in listing.splitlines():
        fields=line.split(":")
        if fields[0] in ("pub","sub"):
            kind=fields[0];capabilities=fields[11];validity=fields[1]
        if fields[0]=="fpr":
            fingerprint=fields[9]
            if kind=="pub":
                require(primary is None, "more than one exported primary")
                primary=fingerprint
            if fingerprint==key["signer"]:
                require("s" in capabilities and validity not in {"r","e","d","i"}, "signing key unusable")
                signer=fingerprint
    require(primary==key["primary"] and signer==key["signer"], "public signing key fingerprint mismatch")
    narrow=directory/"exact-key.gpg"
    narrow.write_bytes(command([*base,"--export",key["primary"]],binary=True))
    require(narrow.stat().st_size>0, "empty exact keyring")
    return directory,narrow


def validate_status(status,key,row):
    records=[line.removeprefix("[GNUPG:] ").split() for line in status.splitlines() if line.startswith("[GNUPG:] ")]
    require(not any(r and r[0] in BAD_SIG for r in records), "bad/expired/revoked signature status")
    valid=[r for r in records if r and r[0]=="VALIDSIG"]
    require(len(valid)==1 and len(valid[0]) in (10,11), "exact single signature required")
    fields=valid[0];primary=fields[10] if len(fields)==11 else fields[1]
    require(fields[1]==key["signer"] and primary==key["primary"] and fields[8]==str(row["hashAlgorithm"]) and fields[8] in ("8","9","10") and fields[9]=="00", "signature signer/primary/algorithm mismatch")
    return {"signer":fields[1],"primary":primary,"digestAlgorithm":int(fields[8]),"signatureTimestamp":fields[3]}


def proof(manifest, output):
    require(sys.platform.startswith("linux") and os.environ.get("RUNNER_ENVIRONMENT")=="github-hosted" and os.environ.get("GITHUB_ACTIONS")=="true", "hosted isolated proof only")
    temp=pathlib.Path(os.environ["RUNNER_TEMP"]).resolve(strict=True)
    work=temp/"phara-voice-signature-proof";work.mkdir(mode=0o700)
    records=validate_manifest(manifest);keys=manifest["keys"]
    rings={name:keyring(name,key,work) for name,key in keys.items()}
    evidence=[]
    for i,row in enumerate(records):
        name=row["key"];key=keys[name];directory,narrow=rings[name]
        target=work/f"artifact-{i}.jar";sig=work/f"artifact-{i}.asc"
        fetch(row["url"],target,row["sha256"],size=row["size"],sha512=row["sha512"],cap=row["size"])
        fetch(row["url"]+".asc",sig,row["signatureSha256"],size=row["signatureSize"],cap=row["signatureSize"])
        verification_home=directory/"verify-home"
        verification_home.mkdir(mode=0o700,exist_ok=True)
        status=command(["gpgv","--homedir",str(verification_home),"--keyring",str(narrow),"--status-fd","1",str(sig),str(target)])
        evidence.append({**row,**validate_status(status,key,row),"verified":True})
        target.unlink();sig.unlink()
    require(len(evidence)==35, "incomplete exact proof")
    # The only uploaded output is this evidence JSON. No downloaded binaries or keyrings.
    output.write_text(json.dumps({"schema":1,"candidateMetadataSha256":manifest["candidateMetadataSha256"],"artifactProofs":evidence},sort_keys=True,indent=2)+"\n",encoding="utf-8")
    print("35 exact public artifact detached signatures verified; independent review still required, no SDK build")


def load_manifest():
    raw = (ROOT / "signature-proof-candidate.json").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == MANIFEST_SHA256, "exact reviewed candidate proof manifest drift")
    result = json.loads(raw)
    validate_manifest(result)
    return result


def main():
    parser=argparse.ArgumentParser();parser.add_argument("--validate-only",action="store_true");parser.add_argument("--output",type=pathlib.Path);args=parser.parse_args()
    manifest=load_manifest()
    if args.validate_only:
        print("Exact hosted proof manifest guard passed; no downloads")
    else:
        require(args.output is not None and not args.output.exists(),"fresh evidence output required")
        proof(manifest,args.output)


if __name__=="__main__":
    main()
