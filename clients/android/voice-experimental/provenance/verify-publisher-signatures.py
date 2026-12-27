#!/usr/bin/env python3
"""Hosted-only exact detached signature evidence. Never install or execute a JAR."""
import argparse
import base64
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
# Independently reviewed complete public OpenPGP packets from the exact raw
# keyserver responses pinned in the prior manifests. Only the two observed
# adjacent ASCII armor headers can be reordered, never packet bytes or CRC.
KEYSERVER_PACKET_PINS = {'0e7e86eafe55e701af23898b73e2111c753a86e67d03a73f237896043744ade9': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xA413F67D71BEEC23ADD0CE0ACB43338E060CF9FA',
                                                                      '3a0008c742eebc2e261bd96ccdde34ebc7f70366784bda685189b1433c297758',
                                                                      2774),
 '30aeb102a42f2dec383c4e9e6c1e0d1c4a1f9dc3198dad9011db59e78fdeed66': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x37C5181BF2066135E771E6DCB263D126C8A7E813',
                                                                      '1f7382e1f78fe72d3c1c3bd58020bdb888adb8480f5ad6e616f568cb9b30050a',
                                                                      1195),
 '315b7251452f20310d5ef0ec65e3b237097dcf06ef2c3aa8a337bd138f047dbe': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x1A55F091AD28C07F831FA44D7905DE25C78AD456',
                                                                      '2df0705701d7badc618cea40079bbbe13b903a4dbb90582677bfa470ce3dd32b',
                                                                      2700),
 '3bb5d5537b7969635f2e8eb5ca918c34cdcf4382d5ab06bda7bdeecb8ed13690': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xE7DC75FC24FB3C8DFE8086AD3D5839A2262CBBFB',
                                                                      '7b1b14ddeb670f20d57046b34e199724434df0e109be56c84d3852bcbc31ac6d',
                                                                      10655),
 '3d602f57b31f1c9309780ccd65fcbf2f4421c05507dac126534bda2eddb0b02e': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xEE0CA873074092F806F59B65D364ABAA39A47320',
                                                                      'f69a2ec68203bffb18b67a16864e4270a74cc3ed4e33abfb670b3ab64adc77c2',
                                                                      2281),
 '64500f0cd5ff6d3529f9d471d52d3688b694c755be50cc154c2922931cb66a8e': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x32118CF76C9EC5D918E54967CA80D1F0EB6CA4BA',
                                                                      '5f9a4986c58d8d9c5fa2f9b87467ae67c2d4e59249633f283d9a4f92f8fa4e77',
                                                                      2265),
 '75f1cfbe30e774165b50855b90f01bda1b3cbcaf8a1d28fcef1b3760e405194c': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xFA7929F83AD44C4590F6CC6815C71C0A4E0B8EDD',
                                                                      '939fb54bba4e736f5926bc2115ceb01ab68ffa06e2ec219c1baf8590b9fdcf50',
                                                                      2219),
 '8380f1c7b1e1592b0ea1f0d6ba6ff5f6662dab3c8cd4f0ed74bdd1ea05841509': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x2FBA29D08D2E25EE84C132C30729A0AFF8999A87',
                                                                      '86421beceb6879d6d7cc80d03481c07efb11dab4957675c7a1c096f4bb0982fa',
                                                                      12886),
 '88fdc09c502cbd03955a5f2b6caba4d1cb310e44e9a75d8e02a88a8137de8abf': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x600EA202B1EC682F4A788E5AAC7A514BC9F9BB70',
                                                                      'a4455b84261e4d136b46837ebadeda1426867902327c081166c71bd7ea855c90',
                                                                      2257),
 '9ede0baf335756e4e2990ff493f82f96f42ea08d1073217c5036a7fd99914676': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x47504B76CF89C15C0512D9AFE16AB52D79FD224F',
                                                                      '85905782152bcd2a366f91e8527b8a34495d1245724f4ff6e371b24b93861e77',
                                                                      1230),
 'abdff93da4cc637ff344e2a7b7edbc84b53ff26c7c8148ef89a93c3d5cf47a6c': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xC7BE5BCC9FEC15518CFDA882B0F3710FA64900E7',
                                                                      'ca4c1d174c97f4a7b0eaeaa1e3cdb85ae46c76eb4ffccdab81023be21b4f1334',
                                                                      1185),
 'd7c1e18b167e5d54b39cbf5f242078af317f517f9e6f7596cfddb09d32139f65': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x7440F1F7D27BAC115F953D55EB095DA7D2F6AC0E',
                                                                      '1117177e1b32842dd055bd827cae21d09b2c2fb3f737c9771304a18c06f6d547',
                                                                      1767),
 'db8ec0a2dfc7cc6a35a758fc3d861a5585aff35d1207397322f187b44a7e0b1f': ('https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xBDB5FA4FE719D787FB3D3197F6D4A1D411E9D1AE',
                                                                      '5171155290077a335dd041468b7951ac63049bd3ab6bf8be5b015bb114689f2d',
                                                                      1189)}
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


class ProofRedirect(ValueError):
    """Only fixed categories/equality flags; never store the raw Location."""
    def __init__(self, source_url, destination_url, status):
        super().__init__("unexpected redirect")
        known_hosts={"repo.maven.apache.org","repo1.maven.org","central.sonatype.com","search.maven.org","repo.maven.org","dl.google.com","keyserver.ubuntu.com","downloads.apache.org"}
        self.diagnostic={"httpStatus":status if type(status) is int and 300<=status<=399 else None,"destinationScheme":"other","destinationHost":"other","sameScheme":False,"sameHost":False,"samePath":False}
        try:
            src=urllib.parse.urlsplit(source_url);dst=urllib.parse.urlsplit(destination_url)
            self.diagnostic.update(destinationScheme=dst.scheme if dst.scheme in {"http","https"} else "other",destinationHost=dst.hostname if dst.hostname in known_hosts else "other",sameScheme=bool(src.scheme and src.scheme==dst.scheme),sameHost=bool(src.hostname and src.hostname==dst.hostname),samePath=src.path==dst.path)
        except (ValueError,TypeError):
            pass


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise ProofRedirect(req.full_url,newurl,code)


def verify_keyserver_armor(raw, original_sha256, packet_sha256, packet_size):
    begin=b"-----BEGIN PGP PUBLIC KEY BLOCK-----\n"
    first=b"Comment: Hostname: \nVersion: Hockeypuck 2.2\n\n"
    second=b"Version: Hockeypuck 2.2\nComment: Hostname: \n\n"
    ending=b"-----END PGP PUBLIC KEY BLOCK-----\n"
    require(raw.startswith(begin+first) or raw.startswith(begin+second), "unreviewed key armor headers")
    header=first if raw.startswith(begin+first) else second
    alternate=second if header==first else first
    remainder=raw[len(begin+header):]
    require(raw.endswith(ending), "invalid key armor ending")
    # Preserve the original raw pin. Only swap the two known adjacent headers
    # if doing so reconstructs the exact prior reviewed whole response.
    normalized=raw if hashlib.sha256(raw).hexdigest()==original_sha256 else begin+alternate+remainder
    require(hashlib.sha256(normalized).hexdigest()==original_sha256, "reviewed raw key bytes drift")
    lines=remainder[:-len(ending)].splitlines()
    require(len(lines)>=2 and re.fullmatch(rb"=[A-Za-z0-9+/]{4}",lines[-1]), "invalid public key armor CRC")
    body=lines[:-1]
    require(all(re.fullmatch(rb"[A-Za-z0-9+/]{1,76}={0,2}",line) for line in body), "invalid key armor base64")
    packets=base64.b64decode(b"".join(body),validate=True)
    require(len(packets)==packet_size and hashlib.sha256(packets).hexdigest()==packet_sha256, "reviewed public key packet drift")
    crc=0xB704CE
    for byte in packets:
        crc ^= byte << 16
        for _ in range(8):
            crc <<= 1
            if crc & 0x1000000:
                crc ^= 0x1864CFB
    require((crc & 0xFFFFFF).to_bytes(3,"big")==base64.b64decode(lines[-1][1:],validate=True), "invalid public key armor checksum")
    return normalized


def fetch(url, dest, sha256, *, size=None, sha512=None, cap, key_packets=None):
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
    if key_packets is not None:
        require(parsed.hostname=="keyserver.ubuntu.com" and KEYSERVER_PACKET_PINS.get(sha256)==key_packets and key_packets[0]==url and size is None and sha512 is None and cap==2*1024*1024, "unreviewed key packet verification scope")
        normalized=verify_keyserver_armor(dest.read_bytes(),sha256,key_packets[1],key_packets[2])
        if normalized != dest.read_bytes():
            dest.write_bytes(normalized)
    else:
        require(h256.hexdigest()==sha256 and (sha512 is None or h512.hexdigest()==sha512) and (size is None or total==size), "proof digest/size mismatch")


def command(args, *, binary=False):
    return subprocess.check_output(args,stderr=subprocess.PIPE,timeout=60,text=not binary)


def keyring(name, key, work):
    directory = work / name;directory.mkdir(mode=0o700)
    home = directory / "gnupg";home.mkdir(mode=0o700)
    keyfile = directory / "public-key.asc"
    packets=KEYSERVER_PACKET_PINS.get(key["keySha256"])
    if urllib.parse.urlsplit(key["keyUrl"]).hostname=="keyserver.ubuntu.com":
        require(packets is not None and packets[0]==key["keyUrl"], "missing reviewed key packet pin")
    else:
        require(packets is None, "unexpected key packet verification")
    fetch(key["keyUrl"],keyfile,key["keySha256"],cap=2*1024*1024,key_packets=packets)
    base=["gpg","--no-options","--homedir",str(home),"--batch","--no-auto-key-retrieve"]
    # Import public keys in a disposable preparation keyring; export ONLY exact approved primary.
    command([*base,"--import",str(keyfile)],binary=True)
    listing=command([*base,"--with-colons","--list-keys",key["primary"]],binary=True)
    validate_key_listing(listing,key)
    narrow=directory/"exact-key.gpg"
    narrow.write_bytes(command([*base,"--export",key["primary"]],binary=True))
    require(narrow.stat().st_size>0, "empty exact keyring")
    return directory,narrow


def validate_key_listing(listing,key):
    # GnuPG colon listings can carry arbitrary public UID octets. Interpret
    # only documented protocol fields as ASCII, never decode/display UIDs.
    require(isinstance(listing,bytes), "binary key listing required")
    primary=None;signer=None;kind=None
    for line in listing.splitlines():
        fields=line.split(b":")
        if fields[0] in (b"pub",b"sub"):
            require(kind is None and len(fields)>11, "malformed public key listing")
            kind=fields[0];capabilities=fields[11].decode("ascii");validity=fields[1].decode("ascii")
        elif fields[0]==b"fpr":
            require(kind is not None and len(fields)>9, "malformed public key fingerprint record")
            fingerprint=fields[9].decode("ascii")
            require(re.fullmatch(r"[A-F0-9]{40}",fingerprint) is not None, "invalid public key fingerprint")
            if kind==b"pub":
                require(primary is None, "more than one exported primary")
                primary=fingerprint
            if fingerprint==key["signer"]:
                require(signer is None and "s" in capabilities and validity not in {"r","e","d","i"}, "signing key unusable")
                signer=fingerprint
            kind=None
    require(kind is None and primary==key["primary"] and signer==key["signer"], "public signing key fingerprint mismatch")


def validate_status(status,key,row):
    # GOODSIG includes the opaque user ID, which is not an authenticity input.
    # Keep raw status bytes, fail on known BAD status tags, decode only VALIDSIG.
    if isinstance(status,str):
        status=status.encode("utf-8")
    require(isinstance(status,bytes), "binary signature status required")
    records=[line.removeprefix(b"[GNUPG:] ").split() for line in status.splitlines() if line.startswith(b"[GNUPG:] ")]
    bad={item.encode("ascii") for item in BAD_SIG}
    require(not any(r and r[0] in bad for r in records), "bad/expired/revoked signature status")
    valid=[r for r in records if r and r[0]==b"VALIDSIG"]
    require(len(valid)==1 and len(valid[0]) in (10,11), "exact single signature required")
    fields=[value.decode("ascii") for value in valid[0]];primary=fields[10] if len(fields)==11 else fields[1]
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
        status=command(["gpgv","--homedir",str(verification_home),"--keyring",str(narrow),"--status-fd","1",str(sig),str(target)],binary=True)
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
