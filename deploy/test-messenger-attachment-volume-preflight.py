"""Exercise the exact embedded host metadata parsers without Docker."""
import contextlib
import io
import json
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

source = (Path(__file__).parent / 'messenger-vps.sh').read_text(encoding='utf-8')
stat_parser = source.split('python3 -I - "$db_stat" "$probe_stat" <<\'PYTHON\'\n', 1)[1].split('\nPYTHON', 1)[0]
anchor_parser = source.split('"$image_id" "$image_ref" <<\'PYTHON\' || return 1\n', 1)[1].split('\nPYTHON', 1)[0]
reserve = (1 << 30) + 2 * (8 << 20) * 4


class Metadata(unittest.TestCase):
    def run_parser(self, parser, args, expected=None):
        output = io.StringIO(); errors = io.StringIO()
        with patch.object(sys, 'argv', ['fixture', *args]), contextlib.redirect_stdout(output), contextlib.redirect_stderr(errors):
            if expected:
                with self.assertRaises(SystemExit) as caught:
                    exec(compile(parser, 'embedded-parser', 'exec'), {})
                self.assertEqual(caught.exception.code, 1)
            else:
                exec(compile(parser, 'embedded-parser', 'exec'), {})
        self.assertEqual(output.getvalue(), '')
        self.assertEqual(errors.getvalue(), f'Attachment preflight: {expected}\n' if expected else '')

    def test_numeric_directory_device_reserve(self):
        db = '2049 41c0\n.'
        self.run_parser(stat_parser, [db, f'2049 {reserve}\n.'])
        for left, right, reason in (
            ('2049 a1ff\n.', f'2049 {reserve}\n.', 'db-root-directory'),
            (db, f'2050 {reserve}\n.', 'common-device'),
            (db, f'2049 {reserve-1}\n.', 'free-reserve'),
            (db, '2049 18446744073709551616\n.', 'stat-output'),
            (db, f'2049 {reserve}\nextra\n.', 'stat-output'),
            (db, f'2049 {reserve}.', 'stat-output'),
        ):
            with self.subTest(reason=reason):
                self.run_parser(stat_parser, [left, right], reason)

    def test_anchor_identity_and_mount(self):
        id = 'a' * 64; image = 'sha256:' + 'b' * 64
        name = 'phara_messenger-postgres-data'; path = '/var/lib/docker/volumes/' + name + '/_data'
        target = '/var/lib/postgresql/data'; ref = 'postgres:17.12'; service = 'messenger-postgres'
        row = dict(Type='volume', Driver='local', Name=name, Source=path, Destination=target, RW=True)
        fields = [id, 'phara', service, True, image, ref, [row]]
        args = [id, service, name, target, 'true', path, image, ref]
        def check(values, error=None):
            self.run_parser(anchor_parser, [' '.join(json.dumps(value) for value in values), *args], error)
        check(fields)
        for index, value, reason in ((1,'foreign','anchor-identity'),(3,False,'anchor-identity'),(4,'other','anchor-image-identity'),(5,'other','anchor-image-identity'),(6,[{**row,'RW':False}],'anchor-mount-identity'),(6,[{**row,'Name':'other'}],'anchor-mount-identity'),(6,[row,row],'anchor-mount-identity')):
            altered = fields.copy(); altered[index] = value
            check(altered, reason)


if __name__ == '__main__':
    unittest.main()
