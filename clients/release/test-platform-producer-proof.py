import importlib.util,pathlib,unittest,copy
P=pathlib.Path(__file__).with_name('platform-producer-proof.py');s=importlib.util.spec_from_file_location('proof',P);M=importlib.util.module_from_spec(s);s.loader.exec_module(M)
SHA='a'*64;REPO=1480755663;RUN=99;ATT=1

def fixture(platform):
    e={'PHARA_PLATFORM':platform,'PHARA_BUILD_NUMBER':'15602','PHARA_VERSION':'1.0.15602','RELEASE_SHA':SHA,'GITHUB_REPOSITORY_ID':str(REPO),'GITHUB_RUN_ID':str(RUN),'PREPARE_ATTEMPT':'1','GITHUB_RUN_ATTEMPT':'1','ARTIFACT_ATTEMPT':'1','ARTIFACT_ID':'123','ARTIFACT_DIGEST':'b'*64,'ARTIFACT_SHA':'c'*64,'ARTIFACT_NAME':'phara-'+platform+'-1'}
    r={'id':RUN,'run_attempt':1,'path':'.github/workflows/native-platform-release-workflow.yml','repository':{'id':REPO},'head_repository':{'id':REPO},'head_branch':'main','head_sha':SHA,'event':'workflow_dispatch'}
    rows=[]
    for name in ('prepare','native-observe','windows','android-build','android-sign'):
        steps=['Authenticate native-only compatible server before signing'] if name=='native-observe' else ['Prepare signer and verify exact unsigned artifact','Sign verified APK using stable protected identity'] if name=='android-sign' else []
        rows.append({'name':name,'run_id':RUN,'head_sha':SHA,'status':'completed','conclusion':'success' if name in ('prepare','native-observe',platform) or platform=='android' and name in ('android-build','android-sign') else 'skipped','steps':[{'name':x,'status':'completed','conclusion':'success'} for x in steps]})
    jobs={'total_count':len(rows),'jobs':rows}
    def artifact(prefix,identifier,digest):return {'id':identifier,'name':prefix+'-1','digest':'sha256:'+digest,'expired':False,'size_in_bytes':40,'workflow_run':{'id':RUN,'repository_id':REPO,'head_repository_id':REPO,'head_branch':'main','head_sha':SHA}}
    unsigned=None
    if platform=='android':
        e.update(UNSIGNED_ATTEMPT='1',UNSIGNED_SHA='d'*64,UNSIGNED_ID='124',UNSIGNED_DIGEST='e'*64,UNSIGNED_NAME='phara-android-unsigned-1',SIGNED_UNSIGNED_SHA='d'*64,SIGNED_UNSIGNED_ID='124',SIGNED_UNSIGNED_DIGEST='e'*64,ANDROID_CERT_SHA='f'*64,EXPECTED_CERT='f'*64)
        unsigned=artifact('phara-android-unsigned',124,'e'*64)
    main={'ref':'refs/heads/main','object':{'type':'commit','sha':SHA}};tag={'ref':'refs/tags/'+platform+'-v1.0.15602','object':{'type':'commit','sha':SHA}}
    return [e,r,jobs,artifact('phara-'+platform,123,'b'*64),main,tag,unsigned]
class Tests(unittest.TestCase):
    def test_exact_selected(self):
        for p in ('windows','android'):M.verify(*fixture(p))
    def test_sibling_execution_wrong_tag_and_wrong_observation_rejected(self):
        for p in ('windows','android'):
            for mutate in (lambda f:f[2]['jobs'][2 if p=='android' else 3].update(conclusion='success'),lambda f:f[5].update(ref='refs/tags/v1.0.15602'),lambda f:f[2]['jobs'][1]['steps'][0].update(conclusion='skipped'),lambda f:f[3].update(digest='sha256:'+'f'*64),lambda f:f[1].update(event='workflow_run')):
                f=fixture(p);mutate(f)
                with self.assertRaises((ValueError,KeyError)):M.verify(*f)
    def test_android_signed_unsigned_immutable_identity(self):
        f=fixture('android');f[0]['SIGNED_UNSIGNED_ID']='125'
        with self.assertRaises(ValueError):M.verify(*f)
if __name__=='__main__':unittest.main()
