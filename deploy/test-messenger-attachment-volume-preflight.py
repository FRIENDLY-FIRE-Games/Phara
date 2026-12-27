"""Exercise the exact embedded container probe without Docker or host mounts."""
import contextlib
import io
import os
import stat
import sys
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

source = (Path(__file__).parent / 'messenger-vps.sh').read_text(encoding='utf-8')
probe = source.split("operation=$(cat <<'PYTHON'\n", 1)[1].split('\nPYTHON', 1)[0]
targets = ('/var/lib/postgresql/data', '/run/phara-volume-probe')
paths = tuple('/var/lib/docker/volumes/' + name + '/_data' for name in (
    'phara_messenger-postgres-data', 'phara_messenger-attachment-space-probe'))
reserve = (1 << 30) + 2 * (8 << 20) * 4


class Probe(unittest.TestCase):
    def run_probe(self, *, roots=paths, devices=(1, 1), read_only=True,
                  extra='', space=reserve, fs_read_only=True, link=False):
        rows = [f'{i+10} 1 0:{dev} {root} {target} '
                f'{"ro" if read_only else "rw"},relatime - ext4 /dev/fixture rw\n'
                for i, (dev, root, target) in enumerate(zip(devices, roots, targets))]
        if extra:
            rows.append(extra)
        content = io.StringIO(''.join(rows))
        def read_mountinfo(path, **_):
            self.assertEqual(path, '/proc/self/mountinfo')
            return content
        def lstat(path):
            return SimpleNamespace(st_mode=stat.S_IFDIR, st_dev=devices[targets.index(path)])
        def realpath(path):
            self.assertIn(path, targets)
            return '/unexpected' if link else path
        def statvfs(path):
            self.assertEqual(path, targets[1])
            return SimpleNamespace(f_flag=1 if fs_read_only else 0,
                                   f_bavail=space, f_frsize=1)
        output = io.StringIO()
        with patch.object(sys, 'argv', ['probe', *paths]), patch('builtins.open', read_mountinfo), \
             patch.object(os, 'lstat', lstat), patch.object(os.path, 'realpath', realpath), \
             patch.object(os, 'statvfs', statvfs, create=True), patch.object(os, 'ST_RDONLY', 1, create=True), \
             patch.object(os, 'major', lambda n: 0, create=True), patch.object(os, 'minor', lambda n: n, create=True), \
             contextlib.redirect_stdout(output):
            try:
                exec(compile(probe, 'embedded-probe', 'exec'), {})
            except SystemExit as error:
                self.assertEqual(error.code, 1)
                self.assertEqual(output.getvalue(), '')
                return False
        self.assertEqual(output.getvalue(), 'verified\n')
        return True

    def test_exact_reserve_and_ro(self):
        self.assertTrue(self.run_probe())

    def test_reject_foreign_roots(self):
        for roots in (('/outside' + paths[0], paths[1]), ('/volumes/' + paths[0].split('/volumes/')[1], paths[1])):
            with self.subTest(roots=roots):
                self.assertFalse(self.run_probe(roots=roots))
        self.assertFalse(self.run_probe(link=True))

    def test_reject_other_mounts_devices_and_rw(self):
        self.assertFalse(self.run_probe(devices=(1, 2)))
        self.assertFalse(self.run_probe(read_only=False))
        self.assertFalse(self.run_probe(fs_read_only=False))
        self.assertFalse(self.run_probe(extra=f'19 10 0:1 / {targets[0]}/sub ro - ext4 /dev/fixture rw\n'))
        self.assertFalse(self.run_probe(extra=f'19 10 0:1 / {targets[0]} ro - ext4 /dev/fixture rw\n'))

    def test_reject_insufficient_reserve(self):
        self.assertFalse(self.run_probe(space=reserve-1))


if __name__ == '__main__':
    unittest.main()
