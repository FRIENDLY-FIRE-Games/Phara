#!/usr/bin/env bash
set -euo pipefail
umask 077
stage=${1:?missing release stage}
version=${2:?missing release version}
root=${3:?missing release directory}
[[ "$version" =~ ^1[.]0[.][1-9][0-9]{0,9}$ ]]
[[ -d "$stage" && -d "$root" ]]
exec 9>"$root/.publish.lock"
flock -x 9
# Authenticate the content of both platform packages and the latest pointer before publication.
python3 -I - "$stage" "$version" "$root" <<'PYTHON'
import base64, hashlib, json, pathlib, sys
stage, version, root = pathlib.Path(sys.argv[1]), sys.argv[2], pathlib.Path(sys.argv[3])
build = int(version.rsplit(".", 1)[1])
assert 0 < build <= 2100000000
def digest(file):
    sha = hashlib.sha256()
    with file.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            sha.update(chunk)
    return sha.hexdigest()
latest = stage / "latest.json"
assert latest.is_file() and latest.stat().st_size <= 16384
catalog = json.loads(latest.read_text())
assert set(catalog) == {"windows", "android"}
for platform, filename in (("windows","Phara-Setup.exe"), ("android","Phara.apk")):
    meta = catalog[platform]
    assert set(meta) == {"platform","version","build","size","sha256","signature"}
    assert meta["platform"] == platform and meta["version"] == version and meta["build"] == build
    assert len(base64.b64decode(meta["signature"], validate=True)) in {256,384,512}
    file = stage / filename
    assert file.is_file() and not file.is_symlink() and 0 < meta["size"] <= 512 * 1024 * 1024
    assert file.stat().st_size == meta["size"] and digest(file) == meta["sha256"]
current = root / "latest.json"
if current.exists():
    old = json.loads(current.read_text())
    assert old["windows"]["build"] == old["android"]["build"] <= build, "cannot roll back client availability"
PYTHON

install -d -m 0755 "$root/builds"
target="$root/builds/$version"
if [[ -e "$target" ]]; then
    # Release versions are immutable. Retry only when all contents match exactly.
    for file in Phara-Setup.exe Phara.apk latest.json; do
        cmp -s "$stage/$file" "$target/$file" || { echo 'release version already exists with different content' >&2; exit 1; }
    done
else
    work=$(mktemp -d "$root/builds/.install.XXXXXXXX")
    trap 'rm -rf -- "$work"' EXIT
    chmod 0755 "$work"
    for file in Phara-Setup.exe Phara.apk latest.json; do install -m 0644 "$stage/$file" "$work/$file"; done
    mv -T -- "$work" "$target"
    trap - EXIT
fi
pointer=$(mktemp "$root/.latest.XXXXXXXX")
trap 'rm -f -- "$pointer"' EXIT
install -m 0644 "$target/latest.json" "$pointer"
mv -f -- "$pointer" "$root/latest.json"
trap - EXIT
echo "Published immutable native release $version"
