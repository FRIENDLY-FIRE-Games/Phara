#!/usr/bin/env python3
"""Synthetic immutable producer/consumer metadata and actual bounded archive derivation."""
import copy
import importlib.util
import itertools
from pathlib import Path
import tempfile
import unittest
import zipfile

HERE = Path(__file__).parent
def load(name, file):
    s = importlib.util.spec_from_file_location(name, HERE / file)
    m = importlib.util.module_from_spec(s)
    s.loader.exec_module(m)
    return m

r = load('reuse', 'server-exact-artifact-reuse-review.py')
fixture = load('fixture', 'test-deploy-image-identities.py')
SOURCE, TREE = 'a' * 64, 'b' * 64
fixture.COMMIT = SOURCE
REPO = {'id': r.REPO_ID, 'full_name': r.REPO}
def pack(path, entries):
    with zipfile.ZipFile(path, 'w', compression=zipfile.ZIP_STORED) as z:
        for name, raw in entries:
            z.writestr(name, raw)
    return r.sha(path.read_bytes())
def step(name):
    return {'name': name, 'status': 'completed', 'conclusion': 'success'}
def job(name, run, attempt, names, conclusion='success'):
    return {'id': run * 10 + (1 if name == 'build' else 2), 'name':name,'run_id':run,'run_attempt':attempt,
            'head_sha':SOURCE,'status':'completed','conclusion':conclusion,'steps':[step(n) for n in names]}
def run(run_id, attempt, event):
    return {'id':run_id,'run_attempt':attempt,'path':r.WORKFLOW,'repository':dict(REPO),'head_repository':dict(REPO),
            'head_branch':'main','head_sha':SOURCE,'event':event,'status':'completed','conclusion':'success'}
def artifact(artifact_id, digest, run_id, name, size):
    return {'id':artifact_id,'digest':'sha256:'+digest,'name':name,'expired':False,'size_in_bytes':size,
            'workflow_run':{'id':run_id,'repository_id':r.REPO_ID,'head_repository_id':r.REPO_ID,'head_branch':'main','head_sha':SOURCE}}

class IO:
    def __init__(self):
        self.current=SOURCE;self.headsha=SOURCE;self.tree_sha=TREE
        self.signed={'sha':SOURCE,'tree':{'sha':TREE},'verification':{'verified':True,'reason':'valid'}}
        self.runs={10:run(10,1,'push'),20:run(20,2,'workflow_dispatch')}
        self.pages={10:{'total_count':2,'jobs':[job('build',10,1,('Build release (no deployment credentials)','Build-only exact official artifact receipt (no deployment credentials)')),job('deploy',10,1,(), 'skipped')]},
                    20:{'total_count':1,'jobs':[job('deploy',20,2,('Verify exact post-maintenance 74/13 controller sources before SSH','Verify original producer artifact on a fresh runner','Deploy over SSH','Check public HTTPS','Upload exact deployment consumption receipt'))]}}
        self.artifacts={}
    def main(self):return self.current
    def head(self):return self.headsha
    def tree(self,source):return self.tree_sha
    def commit(self,source):return self.signed
    def run_attempt(self,i,a):return self.runs[i]
    def jobs(self,i,a):return self.pages[i]
    def artifact(self,i):return self.artifacts[i]

class ReuseTests(unittest.TestCase):
    def setUp(self):
        temp=tempfile.TemporaryDirectory(dir=HERE.parent);self.addCleanup(temp.cleanup);self.root=Path(temp.name);self.counter=itertools.count()
        self.io=IO();original=self.root/'original';original.mkdir()
        app=fixture.archive(original/r.image.ARCHIVES['app'],'app','oci');backup=fixture.archive(original/r.image.ARCHIVES['backup'],'backup','legacy')
        self.imagezip=self.root/'pair.zip'
        imagehash=pack(self.imagezip,[(n,(original/n).read_bytes()) for n in r.image.ARCHIVES.values()])
        r.image.derive(original,SOURCE,app,backup,'10','1','100',imagehash)
        raw=(original/r.image.RECEIPT).read_bytes()
        self.receiptzip=self.root/'receipt.zip';rho=pack(self.receiptzip,[(r.image.RECEIPT,raw)])
        self.pin={'source':SOURCE,'tree':TREE,'run':10,'attempt':1,'artifactId':100,'artifactSHA256':imagehash,
                  'receiptId':101,'receiptArtifactSHA256':rho,'receiptSHA256':r.sha(raw)}
        self.io.artifacts[100]=artifact(100,imagehash,10,'phara-deploy-1',self.imagezip.stat().st_size)
        self.io.artifacts[101]=artifact(101,rho,10,'phara-maintenance-receipt-1',self.receiptzip.stat().st_size)
    def stage(self):return self.root/f"stage-{next(self.counter)}"
    def produce(self, io=None, pin=None, **kw):
        return r.producer(pin or self.pin,io or self.io,kw.get('archive_zip',self.imagezip),kw.get('receipt_zip',self.receiptzip),self.stage())
    def deploy_proof(self):
        admission=self.produce()
        expected={'format':1,'kind':'server-deployment-consumption','source':SOURCE,'tree':TREE,'producerAdmissionSHA256':r.sha(r.canonical(admission)),
                  'producerRun':10,'producerAttempt':1,'imageArtifactId':100,'imageArtifactSHA256':self.pin['artifactSHA256'],
                  'imageReceiptSHA256':self.pin['receiptSHA256'],'deployRun':20,'deployAttempt':2}
        raw=r.canonical(expected);path=self.root/'consumption.zip';digest=pack(path,[('phara-deploy-consumption.json',raw)])
        pin={'run':20,'attempt':2,'artifactId':200,'artifactSHA256':digest,'receiptSHA256':r.sha(raw)}
        self.io.artifacts[200]=artifact(200,digest,20,'phara-deploy-consumption-2',path.stat().st_size)
        return pin,path,expected
    def consume(self,pin,path,io=None):
        return r.consumption(self.pin,pin,io or self.io,self.imagezip,self.receiptzip,self.stage(),path)
    def test_exact_build_only_producer_and_separate_deployment(self):
        a=self.produce();self.assertEqual(a['producerJob'],101);self.assertEqual(a['transferMode'],'full')
        pin,path,expected=self.deploy_proof();self.assertEqual(self.consume(pin,path),expected)
    def test_main_head_tree_signature_drift(self):
        for k,v in [('current','c'*64),('headsha','c'*64),('tree_sha','c'*64)]:
            io=copy.deepcopy(self.io);setattr(io,k,v)
            with self.subTest(k=k),self.assertRaises(ValueError):self.produce(io)
        io=copy.deepcopy(self.io);io.signed['verification']['verified']=False
        with self.assertRaises(ValueError):self.produce(io)
    def test_final_main_drift_and_invalid_explicit_pin(self):
        io=copy.deepcopy(self.io);calls=iter((SOURCE,'c'*64));io.main=lambda:next(calls)
        with self.assertRaisesRegex(ValueError,'current main or tree drift'):self.produce(io)
        for change in ({'attempt':True},{'artifactId':101},{'source':'f'*64},{'receiptSHA256':'f'*64},{'extra':1}):
            with self.subTest(change=change),self.assertRaises(ValueError):self.produce(pin={**self.pin,**change})
    def test_original_run_identity(self):
        for k,v in [('id',11),('run_attempt',2),('path','other.yml'),('head_branch','feature'),('head_sha','c'*64),('event','workflow_dispatch'),('repository',{'id':1}),('head_repository',{'id':1}),('conclusion','failure')]:
            io=copy.deepcopy(self.io);io.runs[10][k]=v
            with self.subTest(k=k),self.assertRaises(ValueError):self.produce(io)
    def test_missing_duplicate_or_failed_producer_job_and_steps(self):
        for field in ('run_attempt','head_sha','conclusion'):
            io=copy.deepcopy(self.io);io.pages[10]['jobs'][0][field]='wrong'
            with self.subTest(field=field),self.assertRaises(ValueError):self.produce(io)
        io=copy.deepcopy(self.io);io.pages[10]['jobs'].append(copy.deepcopy(io.pages[10]['jobs'][0]));io.pages[10]['total_count']=3
        with self.assertRaises(ValueError):self.produce(io)
        io=copy.deepcopy(self.io);io.pages[10]['jobs'][0]['steps'][0]['conclusion']='skipped'
        with self.assertRaises(ValueError):self.produce(io)
        io=copy.deepcopy(self.io);io.pages[10]['jobs'][0]['steps'].append(copy.deepcopy(io.pages[10]['jobs'][0]['steps'][0]))
        with self.assertRaises(ValueError):self.produce(io)
        io=copy.deepcopy(self.io);io.pages[10]['jobs'][1]['conclusion']='success'
        with self.assertRaises(ValueError):self.produce(io)
    def test_artifact_metadata_wrong_id_digest_run_repo_head_name_or_expiry(self):
        for id in (100,101):
            for k,v in [('id',999),('name','wrong'),('digest','sha256:'+'f'*64),('expired',True),('size_in_bytes',0)]:
                io=copy.deepcopy(self.io);io.artifacts[id][k]=v
                with self.subTest(id=id,k=k),self.assertRaises(ValueError):self.produce(io)
            for k,v in [('id',99),('repository_id',2),('head_repository_id',2),('head_branch','feature'),('head_sha','f'*64)]:
                io=copy.deepcopy(self.io);io.artifacts[id]['workflow_run'][k]=v
                with self.subTest(id=id,w=k),self.assertRaises(ValueError):self.produce(io)
    def test_bytes_and_zip_extra_or_symlink(self):
        bad=self.root/'bad.zip';bad.write_bytes(self.imagezip.read_bytes()+b'x')
        with self.assertRaises(ValueError):self.produce(archive_zip=bad)
        bad=self.root/'extra.zip';digest=pack(bad,[('unexpected',b'a')])
        io=copy.deepcopy(self.io);pin={**self.pin,'artifactSHA256':digest};io.artifacts[100]=artifact(100,digest,10,'phara-deploy-1',bad.stat().st_size)
        # Exact receipt identity no longer matches even before extraction.
        with self.assertRaises(ValueError):self.produce(io,pin,archive_zip=bad)
        symlink=self.root/'symlink.zip'
        with zipfile.ZipFile(symlink,'w') as z:
            e=zipfile.ZipInfo('file');e.create_system=3;e.external_attr=0o120777<<16;z.writestr(e,b'target')
        with self.assertRaises(ValueError):r.zip_members(symlink,r.sha(symlink.read_bytes()),['file'],r.SMALL)
        duplicate=self.root/'duplicate.zip'
        with zipfile.ZipFile(duplicate,'w') as z:z.writestr('a',b'a');z.writestr('nested/a',b'a')
        with self.assertRaises(ValueError):r.zip_members(duplicate,r.sha(duplicate.read_bytes()),['a'],r.SMALL)
    def test_derived_image_receipt_must_match_exact_bytes(self):
        with zipfile.ZipFile(self.receiptzip) as z: raw=z.read(r.image.RECEIPT)
        record=r.image.read_json(raw);record['images']['app']['identity']['user']='root'
        forged=r.canonical(record);path=self.root/'forged.zip';digest=pack(path,[(r.image.RECEIPT,forged)])
        io=copy.deepcopy(self.io);pin={**self.pin,'receiptArtifactSHA256':digest,'receiptSHA256':r.sha(forged)};io.artifacts[101]=artifact(101,digest,10,'phara-maintenance-receipt-1',path.stat().st_size)
        with self.assertRaisesRegex(ValueError,'derived receipt differs'):self.produce(io,pin,receipt_zip=path)
    def test_build_only_cannot_masquerade_as_deploy_or_missing_consumption(self):
        pin,path,expected=self.deploy_proof()
        with self.assertRaises(ValueError):self.consume({**pin,'run':10,'attempt':1},path)
        io=copy.deepcopy(self.io);io.runs[20]['event']='push'
        with self.assertRaises(ValueError):self.consume(pin,path,io)
        io=copy.deepcopy(self.io);io.pages[20]['jobs'][0]['conclusion']='skipped'
        with self.assertRaises(ValueError):self.consume(pin,path,io)
        io=copy.deepcopy(self.io);io.pages[20]['jobs'][0]['steps'][-1]['conclusion']='skipped'
        with self.assertRaises(ValueError):self.consume(pin,path,io)
        wrong=r.canonical({**expected,'producerRun':11});z=self.root/'wrong-consumption.zip';digest=pack(z,[('phara-deploy-consumption.json',wrong)])
        io=copy.deepcopy(self.io);io.artifacts[200]=artifact(200,digest,20,'phara-deploy-consumption-2',z.stat().st_size)
        with self.assertRaises(ValueError):self.consume({**pin,'artifactSHA256':digest,'receiptSHA256':r.sha(wrong)},z,io)

if __name__ == '__main__':
    unittest.main()
