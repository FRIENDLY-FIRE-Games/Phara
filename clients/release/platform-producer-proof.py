#!/usr/bin/env python3
"""Read-only exact selected producer metadata and archive verification."""
import importlib.util,os,pathlib,re,sys
p=pathlib.Path(__file__).with_name('native-publish-provenance.py');spec=importlib.util.spec_from_file_location('paired',p);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
def verify(e,run,jobs,artifact,main_ref,tag_ref, unsigned=None):
    p=e['PHARA_PLATFORM'];m.need(p in ('windows','android'))
    build=m.integer(e['PHARA_BUILD_NUMBER']);m.need(15601<build<=2100000000 and e['PHARA_VERSION']==f'1.0.{build}')
    sha=e['RELEASE_SHA'];repo=m.integer(e['GITHUB_REPOSITORY_ID']);run_id=m.integer(e['GITHUB_RUN_ID']);attempt=m.integer(e['PREPARE_ATTEMPT']);m.need(m.COMMIT.fullmatch(sha) and repo==1480755663 and attempt==m.integer(e['GITHUB_RUN_ATTEMPT'])==m.integer(e['ARTIFACT_ATTEMPT']) and 0<attempt<100)
    for r,ref in ((main_ref,'refs/heads/main'),(tag_ref,f'refs/tags/{p}-v1.0.{build}')):m.need(r['ref']==ref and r['object']['type']=='commit' and r['object']['sha']==sha)
    m.need(run['id']==run_id and run['run_attempt']==attempt and run['path']=='.github/workflows/native-platform-release-workflow.yml' and run['repository']['id']==repo and run['head_repository']['id']==repo and run['head_branch']=='main' and run['head_sha']==sha and run['event']=='workflow_dispatch')
    m.need(jobs['total_count']==len(jobs['jobs'])<=100)
    required=['prepare','native-observe']+(['windows'] if p=='windows' else ['android-build','android-sign'])
    absent=['android-build','android-sign'] if p=='windows' else ['windows']
    for name in required+absent:
        rows=[j for j in jobs['jobs'] if j['name']==name];m.need(len(rows)==1);j=rows[0];m.need(j['run_id']==run_id and j['head_sha']==sha and j['status']=='completed' and j['conclusion']==('success' if name in required else 'skipped'))
    observed=[j for j in jobs['jobs'] if j['name']=='native-observe'][0];steps=[x for x in observed['steps'] if x['name']=='Authenticate native-only compatible server before signing'];m.need(len(steps)==1 and steps[0]['status']=='completed' and steps[0]['conclusion']=='success')
    if p=='android':
        signer=[j for j in jobs['jobs'] if j['name']=='android-sign'][0]
        for name in ('Prepare signer and verify exact unsigned artifact','Sign verified APK using stable protected identity'):
            steps=[x for x in signer['steps'] if x['name']==name];m.need(len(steps)==1 and steps[0]['status']=='completed' and steps[0]['conclusion']=='success')
    def exact(a,key,prefix):
        aid=m.integer(e[key+'_ID']);digest=e[key+'_DIGEST'];name=prefix+'-'+str(attempt);m.need(m.HEX.fullmatch(digest) and m.HEX.fullmatch(e[key+'_SHA']) and e[key+'_NAME']==name and a['id']==aid and a['name']==name and a['digest']=='sha256:'+digest and a['expired'] is False and 0<a['size_in_bytes']<=m.MAX);w=a['workflow_run'];m.need(w['id']==run_id and w['repository_id']==repo and w['head_repository_id']==repo and w['head_branch']=='main' and w['head_sha']==sha)
    exact(artifact,'ARTIFACT','phara-'+p)
    if p=='android':
        m.need(unsigned is not None and m.integer(e['UNSIGNED_ATTEMPT'])==attempt and e['SIGNED_UNSIGNED_SHA']==e['UNSIGNED_SHA'] and e['SIGNED_UNSIGNED_ID']==e['UNSIGNED_ID'] and e['SIGNED_UNSIGNED_DIGEST']==e['UNSIGNED_DIGEST'] and e['UNSIGNED_ID']!=e['ARTIFACT_ID'] and m.HEX.fullmatch(e['ANDROID_CERT_SHA']) and e['EXPECTED_CERT']==e['ANDROID_CERT_SHA']);exact(unsigned,'UNSIGNED','phara-android-unsigned')
    else:m.need(unsigned is None)
def main():
    e=os.environ;stage=pathlib.Path(sys.argv[1]);out=pathlib.Path(sys.argv[2]);unsigned=m.load(stage/'unsigned.json') if e['PHARA_PLATFORM']=='android' else None;verify(e,m.load(stage/'run.json'),m.load(stage/'jobs.json'),m.load(stage/'artifact.json'),m.load(stage/'main.json'),m.load(stage/'tag.json'),unsigned);
    if sys.argv[2]=='--verify-metadata':return
    m.need(not out.exists());out.mkdir(mode=0o700);m.extract(stage/'artifact.zip',out/('Phara-Setup.exe' if e['PHARA_PLATFORM']=='windows' else 'Phara.apk'),e['ARTIFACT_DIGEST'],e['ARTIFACT_SHA']);print('Exact selected platform original producer verified')
if __name__=='__main__':
    try:main()
    except (m.Refused,OSError,ValueError,TypeError,KeyError):sys.exit('Selected platform publication provenance refused')
