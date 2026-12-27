#!/usr/bin/env python3
"""One-time hosted verification of the known failed deployment artifact.
Only authenticated archive bytes are read; no Docker, image execution, or VPS.
"""
import hashlib
import importlib.util
import os
from pathlib import Path
import shutil
import stat
import sys
import tempfile
import zipfile

spec = importlib.util.spec_from_file_location('identity', Path(__file__).with_name('verify-deploy-images.py'))
m = importlib.util.module_from_spec(spec); spec.loader.exec_module(m)
COMMIT = 'dd7f8e0c0428c0fb5397fe609fc84cf9de65c7bec5c90f396d6ec9ad724339e8'
ARTIFACT_SHA = '3596ed4a7b84bafa9917b60368916661314a8fbcb138f92b74db148adfae9aca'
EXPECTED = {
    'app': ('sha256:c8f529eefde47fa67a3d1170a6ac2cd6c24a7ccb1d43e0e35e997cf928130142',
            'sha256:901f7fbfc6a876d714e14b0fdc5f1f4b0bd18cdfbec599f3f955b9bf62083b06'),
    'backup': ('sha256:4974b880ab79ef72a54b7ecda7957087878324e3878579a3fc739f9b15583c65',
               'sha256:c3c673a6c70171df7e5386346dabf82caaace16dd3eae915d1d7974164f37e2a'),
}


def main():
    m.require(os.environ.get('RUNNER_ENVIRONMENT') == 'github-hosted' and os.environ.get('CI') == 'true',
              'prior artifact validation is hosted-only')
    root = Path(os.environ['RUNNER_TEMP']).resolve()
    src = Path(sys.argv[1])
    m.require(src.parent.resolve() == root and src.name == 'phara-prior-deploy.zip' and not src.is_symlink(),
              'invalid prior artifact path')
    m.require(m.archive_hash(src) == (ARTIFACT_SHA, 239327205), 'prior artifact digest mismatch')
    with tempfile.TemporaryDirectory(prefix='phara-prior-identity.', dir=root) as tmp:
        stage = Path(tmp)
        with zipfile.ZipFile(src) as archive:
            entries = archive.infolist()
            m.require(len(entries) == 2 and {e.filename for e in entries} == set(m.ARCHIVES.values()) and
                      all(0 < e.file_size <= m.MAX_ARCHIVE and not stat.S_ISLNK(e.external_attr >> 16) and
                          not e.is_dir() for e in entries) and sum(e.file_size for e in entries) <= m.MAX_ARCHIVE,
                      'unexpected prior artifact inventory')
            for entry in entries:
                with archive.open(entry) as inp, (stage / entry.filename).open('xb') as out:
                    shutil.copyfileobj(inp, out, m.CHUNK)
                m.require((stage / entry.filename).stat().st_size == entry.file_size, 'archive extraction size mismatch')
        app, backup = (m.archive_hash(stage / m.ARCHIVES[k])[0] for k in ('app','backup'))
        m.derive(stage, COMMIT, app, backup, '52068672308', '1', '17959816222', ARTIFACT_SHA)
        rows = m.verified_receipt(stage, COMMIT)
        for kind, (config, manifest) in EXPECTED.items():
            row = rows[kind]
            m.require(row['identity']['id'] == config and row['manifest'] is not None and
                      row['manifest']['digest'] == manifest,
                      'actual prior artifact config/manifest does not match observed deployment')
            print(kind + ': exact hosted build config and observed VPS manifest digest matched')
        print('Actual prior deployment archive-to-containerd identity proof PASS')


if __name__ == '__main__':
    main()
