#!/usr/bin/env python3
import copy,hashlib,importlib.util,pathlib,stat,tempfile,unittest,zipfile
spec=importlib.util.spec_from_file_location('native_publish_provenance',pathlib.Path(__file__).with_name('native-publish-provenance.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
SHA='a'*64;CERT='b'*64;REPO=1480755663;RUN=123;NUMBER=136;ATTEMPT=1

class Provenance(unittest.TestCase):
    def fixture(self):
        env={'GITHUB_REPOSITORY_ID':str(REPO),'GITHUB_RUN_ID':str(RUN),'GITHUB_RUN_NUMBER':str(NUMBER),'GITHUB_RUN_ATTEMPT':'2','PREPARE_ATTEMPT':'1','WINDOWS_ATTEMPT':'1','UNSIGNED_ATTEMPT':'1','ANDROID_ATTEMPT':'1','RELEASE_SHA':SHA,'PHARA_BUILD_NUMBER':'13601','PHARA_VERSION':'1.0.13601','WINDOWS_FILE_SHA':'c'*64,'ANDROID_FILE_SHA':'d'*64,'UNSIGNED_FILE_SHA':'e'*64,'SIGNED_UNSIGNED_SHA':'e'*64,'SIGNED_UNSIGNED_ID':'2','SIGNED_UNSIGNED_DIGEST':'2'*64,'ANDROID_CERT_SHA':CERT,'CURRENT_CERT_SHA':CERT,'PREPARE_CERT_SHA':CERT}
        run={'id':RUN,'run_attempt':ATTEMPT,'run_number':NUMBER,'path':'.github/workflows/native-release-workflow.yml','repository':{'id':REPO},'head_repository':{'id':REPO},'head_branch':'main','head_sha':SHA,'event':'workflow_run'}
        jobs={'total_count':4,'jobs':[{'name':name,'run_id':RUN,'head_sha':SHA,'status':'completed','conclusion':'success'} for name in ('prepare','windows','android-build','android-sign')]}
        artifacts={}
        for i,(key,prefix,_) in enumerate(m.KINDS,1):
            env[key+'_ARTIFACT_ID']=str(i);env[key+'_ARTIFACT_NAME']=prefix+'-1';env[key+'_ARTIFACT_DIGEST']=str(i)*64
            artifacts[key]={'id':i,'name':prefix+'-1','digest':'sha256:'+str(i)*64,'expired':False,'size_in_bytes':123,'workflow_run':{'id':RUN,'repository_id':REPO,'head_repository_id':REPO,'head_branch':'main','head_sha':SHA}}
        return env,run,jobs,artifacts,{'ref':'refs/heads/main','object':{'type':'commit','sha':SHA}},{'ref':'refs/tags/v1.0.13601','object':{'type':'commit','sha':SHA}}
    def test_exact_original_attempt_accepts_publish_only_retry(self):
        e,r,j,a,head,tag=self.fixture();m.verify(e,r,j,a,head,tag)
        e['GITHUB_RUN_ATTEMPT']='1';e['CURRENT_CERT_SHA']='';e['PREPARE_CERT_SHA']='';m.verify(e,r,j,a,head,tag)
    def test_mixed_attempt_or_version_and_unsigned_link_refuse(self):
        for key,bad in {'PREPARE_ATTEMPT':'2','WINDOWS_ATTEMPT':'2','UNSIGNED_ATTEMPT':'2','ANDROID_ATTEMPT':'2','GITHUB_RUN_ATTEMPT':'99','PHARA_BUILD_NUMBER':'13602','PHARA_VERSION':'1.0.13602','WINDOWS_ARTIFACT_NAME':'phara-windows-2','SIGNED_UNSIGNED_ID':'3','SIGNED_UNSIGNED_DIGEST':'a'*64,'SIGNED_UNSIGNED_SHA':'a'*64,'ANDROID_CERT_SHA':'f'*64,'CURRENT_CERT_SHA':'','PREPARE_CERT_SHA':''}.items():
            with self.subTest(key=key):
                e,r,j,a,head,tag=self.fixture();e[key]=bad
                # Later publish-only attempt 99 is valid; the original remains 1.
                if key=='GITHUB_RUN_ATTEMPT':m.verify(e,r,j,a,head,tag);continue
                with self.assertRaises(m.Refused):m.verify(e,r,j,a,head,tag)
    def test_wrong_run_job_or_artifact_metadata_refuses(self):
        for key,value in {'id':RUN+1,'run_attempt':2,'run_number':NUMBER+1,'head_branch':'foreign','head_sha':'f'*64,'path':'other','event':'pull_request','repository':{'id':1}}.items():
            e,r,j,a,head,tag=self.fixture();r[key]=value
            with self.subTest(run=key),self.assertRaises(m.Refused):m.verify(e,r,j,a,head,tag)
        for mode in ('missing','duplicate','failed','wrongsha','wrongrun'):
            e,r,j,a,head,tag=self.fixture()
            if mode=='missing':j['jobs'].pop();j['total_count']-=1
            elif mode=='duplicate':j['jobs'].append(copy.deepcopy(j['jobs'][0]));j['total_count']+=1
            elif mode=='failed':j['jobs'][0]['conclusion']='failure'
            elif mode=='wrongsha':j['jobs'][0]['head_sha']='f'*64
            else:j['jobs'][0]['run_id']=RUN+1
            with self.subTest(job=mode),self.assertRaises(m.Refused):m.verify(e,r,j,a,head,tag)
        for key,change in [('id',99),('name','phara-windows-2'),('digest','sha256:'+'f'*64),('expired',True),('size_in_bytes',0),('workflow_run',{'id':RUN+1,'repository_id':REPO,'head_repository_id':REPO,'head_branch':'main','head_sha':SHA})]:
            e,r,j,a,head,tag=self.fixture();a['WINDOWS'][key]=change
            with self.subTest(artifact=key),self.assertRaises(m.Refused):m.verify(e,r,j,a,head,tag)
    def test_stale_main_wrong_owner_tag_or_annotated_tag_refuse(self):
        for which,key,bad in (('head','sha','c'*64),('tag','sha','d'*64),('tag','type','tag')):
            e,r,j,a,head,tag=self.fixture();(head if which=='head' else tag)['object'][key]=bad
            with self.subTest(which=which,key=key),self.assertRaises(m.Refused):m.verify(e,r,j,a,head,tag)
        e,r,j,a,head,tag=self.fixture();tag['ref']='refs/tags/v1.0.13602'
        with self.assertRaises(m.Refused):m.verify(e,r,j,a,head,tag)
    def test_strict_archive_digest_and_member_checks(self):
        with tempfile.TemporaryDirectory() as d:
            root=pathlib.Path(d);path=root/'artifact.zip';target=root/'Phara.apk';value=b'exact signed package'
            for i,mode in enumerate(('ok','wrongzip','wrongfile','wrongname','duplicates','symlink')):
                with zipfile.ZipFile(path,'w') as z:
                    item=zipfile.ZipInfo('wrong.apk' if mode=='wrongname' else target.name)
                    if mode=='symlink':item.create_system=3;item.external_attr=(stat.S_IFLNK|0o777)<<16
                    z.writestr(item,value)
                    if mode=='duplicates':z.writestr('extra',b'x')
                zsha=hashlib.sha256(path.read_bytes()).hexdigest();fsha=hashlib.sha256(value).hexdigest()
                if mode=='ok':m.extract(path,target,zsha,fsha);self.assertEqual(target.read_bytes(),value);target.unlink()
                else:
                    with self.subTest(mode=mode),self.assertRaises(m.Refused):m.extract(path,target,'0'*64 if mode=='wrongzip' else zsha,'0'*64 if mode=='wrongfile' else fsha)
                    if target.exists():target.unlink()
if __name__=='__main__':unittest.main()
