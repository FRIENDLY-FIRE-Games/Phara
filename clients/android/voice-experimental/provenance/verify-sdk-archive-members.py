#!/usr/bin/env python3
"""Independent hosted-only Android SDK archive-member evidence; never extract or run code."""
import hashlib
import json
import os
import pathlib
import sys
import urllib.request
import zipfile

ROOT = pathlib.Path(__file__).resolve().parent
PINS = {
    'platform-31_r01.zip': (56475526, 'ca5bcaa565cb37e9d287051d6dd0e49a5426ec29', {
        'android.jar': 'd53c940da56e816deb259c3b43b667b43d82d8615029ee10fa5bff641ef0123d',
        'source.properties': '8499d2938ab61a76fe153933e0c088ce8141ca805c92c20ecd3acd90b61a62e9',
    }),
    'build-tools_r30.0.3-linux.zip': (53134793, '2076ea81b5a2fc298ef7bf85d666f496b928c7f1', {
        'aapt2': 'e6fa8d811d05f71f585667cf947773464fb731d1739904eaf4996a7c42f3b240',
        'aidl': '2f04c4a70c46854587a3407b3082c813fc1838943f668ceddef6fc9623cb6ed2',
        'source.properties': '615acc6b54a12b078860cd6c0f3d40da05c05b93824ee6ea808c7f5ec2638b52',
        'zipalign': '54761471b7e93650b7f0e6c0fe49e104849a6c87db7c76fe004fb5183b88cf59',
    }),
}
BASE = 'https://dl.google.com/android/repository/'


def require(condition, message):
    if not condition:
        raise ValueError(message)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        raise ValueError('unexpected archive redirect')


def sha256_stream(stream, limit):
    h = hashlib.sha256(); size = 0
    while chunk := stream.read(65536):
        size += len(chunk); require(size <= limit, 'member cap'); h.update(chunk)
    return size, h.hexdigest()


def verify_members(path, members):
    matched = {}
    with zipfile.ZipFile(path) as archive:
        infos = archive.infolist()
        require(len(infos) <= 100000, 'archive inventory cap')
        names = [entry.filename for entry in infos]
        require(len(names) == len(set(names)), 'duplicate archive member')
        for entry in infos:
            name = entry.filename
            require(not name.startswith('/') and '\\' not in name and '..' not in name.split('/') and not entry.flag_bits & 1, 'unsafe archive path')
            parts = name.split('/')
            if len(parts) != 2 or parts[1] not in members:
                continue
            leaf = parts[1]
            require(leaf not in matched and not entry.is_dir() and entry.external_attr >> 16 & 0o170000 in (0, 0o100000), 'ambiguous/nonregular target member')
            with archive.open(entry) as source:
                size, digest = sha256_stream(source, 128*1024*1024)
            require(size == entry.file_size and digest == members[leaf], 'target member digest differs from hosted inventory')
            matched[leaf] = {'path': name, 'size': size, 'sha256': digest}
    require(set(matched) == set(members), 'missing exact target member')
    require(len({x['path'].split('/')[0] for x in matched.values()}) == 1, 'unexpected package root')
    return matched


def proof(output):
    require(sys.platform.startswith('linux') and os.environ.get('GITHUB_ACTIONS') == 'true' and os.environ.get('RUNNER_ENVIRONMENT') == 'github-hosted', 'hosted-only archive proof')
    directory = pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True) / 'phara-google-sdk-proof'
    directory.mkdir(mode=0o700)
    results = []
    for name, (size, sha1, members) in PINS.items():
        url = BASE + name; path = directory / name
        opener = urllib.request.build_opener(NoRedirect())
        request = urllib.request.Request(url, headers={'Accept-Encoding':'identity'})
        h1=hashlib.sha1(); h256=hashlib.sha256(); total=0
        with opener.open(request,timeout=60) as response, path.open('xb') as target:
            require(response.status == 200 and response.geturl() == url and response.headers.get('Content-Encoding','identity') == 'identity', 'unexpected official archive response')
            header=response.headers.get('Content-Length')
            require(header is None or int(header)==size, 'unexpected official archive length')
            while chunk := response.read(65536):
                total += len(chunk); require(total<=size,'archive size cap'); h1.update(chunk); h256.update(chunk); target.write(chunk)
        require(total==size and h1.hexdigest()==sha1,'official package size/checksum mismatch')
        results.append({'url':url,'size':size,'publisherSha1':sha1,'actualSha256':h256.hexdigest(),'members':verify_members(path,members)})
        path.unlink()
    require(not output.exists(), 'fresh evidence required')
    output.write_text(json.dumps({'schema':1,'repositoryMetadata':'https://dl.google.com/android/repository/repository2-1.xml','candidateToolchainSha256':'1fee8bf17890004b082d1b702babbcd6283f07fc7da9d45ca96eaf056ed8bca3','packages':results},indent=2,sort_keys=True)+'\n')
    print('Six exact official SDK archive members matched independent hosted inventory; no executable invoked')


if __name__ == '__main__':
    if sys.argv[1:] == ['--validate-only']:
        require(len(PINS)==2 and sum(len(x[2]) for x in PINS.values())==6,'unexpected pin inventory')
        print('Exact SDK proof inventory validated; no downloads')
    else:
        require(len(sys.argv)==2,'evidence output path required')
        proof(pathlib.Path(sys.argv[1]))
