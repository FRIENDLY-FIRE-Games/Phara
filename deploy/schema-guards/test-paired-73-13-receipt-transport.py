"""Source-only permission transport contract tests: no Docker/DB/host IO."""
import importlib.util,pathlib,types,unittest
from unittest.mock import patch
HERE=pathlib.Path(__file__).resolve().parent
def load(name,file):
    spec=importlib.util.spec_from_file_location(name,HERE/file);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
b=load('receipt_transport','paired-73-13-backup-only.py')
root=load('receipt_root','paired-73-13-outer-root-review.py')
D='a'*64;OLD='sha256:'+'1'*64;TARGET='sha256:'+'2'*64;STAGE='/opt/phara/.release.fixture'
FILE={'path':str(b.receipt_path(STAGE,D)),'sha256':D,'bytes':5972,'device':1,'inode':2}
IMAGES={w:{k:{'tag':'phara-backup:'+('3' if w=='old' else '4')*64,'image':i} for k in ('workspace','messenger')} for w,i in [('old',OLD),('target',TARGET)]}
class Runner:
    def __init__(self):self.calls=[];self.refuse=False;self.user='10001:10001';self.volumes={'/var/lib/postgresql/data':{}}
    def image_pin(self,*a):self.calls.append(('pin',*a))
    def view(self,k,i,key):return self.user if key=='.Config.User' else self.volumes
    def docker(self,*args,**kw):
        self.calls.append(args)
        return b'foreign\n' if self.refuse else b'receipt-adapter-readable\n'
def host(r):return types.SimpleNamespace(host=types.SimpleNamespace(lock=lambda:None),runner=r)
class Tests(unittest.TestCase):
    def test_fixed_transport_path_is_stage_and_digest_bound(self):
        self.assertNotEqual(b.receipt_path(STAGE,D),b.receipt_path(STAGE,'b'*64))
        self.assertNotEqual(b.receipt_path(STAGE,D),b.receipt_path('/opt/phara/.release.another',D))
        self.assertEqual(str(b.receipt_path(STAGE,D)),'/run/phara-paired-receipt-'+b.sha(b.canonical({'stage':STAGE,'sha256':D}))+'/schema-backup-receipt.py')
        for s in ('/tmp/foreign','/opt/phara/.release.fixture/child','/opt/phara/.release...'):
            with self.assertRaises(b.Refused):b.receipt_path(s,D)
    def test_probe_only_exact_no_network_read_only_and_nonsecret(self):
        command=b.receipt_probe_command(FILE,OLD)
        self.assertIn('--read-only',command);self.assertIn('--network',command);self.assertIn('none',command);self.assertIn('10001:10001',command)
        self.assertIn('type=bind,source='+FILE['path']+',target=/opt/phara/schema-backup-receipt.py,readonly',command)
        self.assertNotIn('--env-file',command);self.assertNotIn('-e',command);self.assertNotIn('PGPASSWORD',' '.join(command))
        self.assertEqual(command[-2:],(D,'5972'));self.assertIn('compile(b,str(p)',b.RECEIPT_PROBE)
        for malformed in ({**FILE,'path':'/opt/phara/.release.fixture/deploy/schema-backup-receipt.py'},{**FILE,'sha256':'foreign'},{**FILE,'bytes':0}):
            with self.assertRaises(b.Refused):b.receipt_probe_command(malformed,OLD)
    def test_both_images_and_sticky_refusal_before_any_witness(self):
        r=Runner();h=host(r)
        with patch.object(b,'receipt_identity',return_value=FILE):
            r.refuse=True
            with self.assertRaisesRegex(b.Refused,'readability'):b.preflight_receipt_transport(h,IMAGES)
            self.assertFalse(hasattr(h,'receipt_transport'))
            r.refuse=False
            pin=b.preflight_receipt_transport(h,IMAGES)
            self.assertTrue(b.verify_receipt_preflight(h,IMAGES,pin))
            self.assertEqual(b.verified_receipt(h),FILE)
            probes=[c for c in r.calls if c[0]=='run']
            self.assertEqual(len(probes),3);self.assertIn(OLD,probes[-2]);self.assertIn(TARGET,probes[-1])
            with self.assertRaises(b.Refused):b.preflight_receipt_transport(h,IMAGES)
        with patch.object(b,'receipt_identity',return_value={**FILE,'inode':3}):
            with self.assertRaises(b.Refused):b.verified_receipt(h)
            with self.assertRaises(b.Refused):b.verify_receipt_preflight(h,IMAGES,pin)
    def test_wrong_user_volume_or_pair_never_runs(self):
        for attr,value in [('user','0:0'),('volumes',{'/foreign':{}})]:
            r=Runner();setattr(r,attr,value);h=host(r)
            with patch.object(b,'receipt_identity',return_value=FILE),self.assertRaises(b.Refused):b.preflight_receipt_transport(h,IMAGES)
            self.assertNotIn('run',[c[0] for c in r.calls]);self.assertFalse(hasattr(h,'receipt_transport'))
    def test_source_stage_checksum_namespaces_remain_closed(self):
        self.assertEqual(root.REVIEWED_ROOT_ACCEPTANCE_SHA256,None)
        self.assertEqual(root.REVIEWED_STAGE_MANIFEST_SHA256,None)
        self.assertEqual(root.REVIEWED_ROOT_BUNDLE_SHA256,None)
        self.assertEqual(root.OUTER_REVISION,'receipt1')
        with self.assertRaises(root.Refused):root.gates()
if __name__=='__main__':unittest.main()
