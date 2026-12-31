#!/usr/bin/env python3
"""Verify same-run, original build-attempt provenance before native publication.

This never publishes, signs, creates tags, or searches artifacts by name. The
protected publisher supplies exact immutable needs outputs and GitHub API
responses from the original attempt and exact artifact IDs.
"""
import hashlib,json,os,pathlib,re,shutil,stat,sys,zipfile

HEX=re.compile(r'[a-f0-9]{64}');COMMIT=re.compile(r'(?:[a-f0-9]{40}|[a-f0-9]{64})');NUM=re.compile(r'[1-9][0-9]*')
MAX=536870912
KINDS=(('WINDOWS','phara-windows','Phara-Setup.exe'),('UNSIGNED','phara-android-unsigned',None),('ANDROID','phara-android','Phara.apk'))
class Refused(ValueError):pass
def need(ok):
    if not ok:raise Refused('native publication provenance refused')
def integer(v):
    need(type(v) is str and NUM.fullmatch(v) and len(v)<=20);return int(v)
def load(path):
    need(path.is_file() and not path.is_symlink() and 0<path.stat().st_size<=1048576)
    def pairs(xs):
        d={}
        for k,v in xs:need(k not in d);d[k]=v
        return d
    return json.loads(path.read_bytes(),object_pairs_hook=pairs)
def digest(path):
    need(path.is_file() and not path.is_symlink() and 0<path.stat().st_size<=MAX)
    h=hashlib.sha256()
    with path.open('rb') as f:
        for part in iter(lambda:f.read(1024*1024),b''):h.update(part)
    return h.hexdigest()

def verify(e,run,jobs,artifacts,main_ref,tag_ref):
    repo=integer(e['GITHUB_REPOSITORY_ID']);run_id=integer(e['GITHUB_RUN_ID']);number=integer(e['GITHUB_RUN_NUMBER']);current=integer(e['GITHUB_RUN_ATTEMPT']);attempt=integer(e['PREPARE_ATTEMPT'])
    sha=e['RELEASE_SHA'];need(COMMIT.fullmatch(sha) and repo==1480755663 and 0<attempt<=current<100)
    need(all(integer(e[k+'_ATTEMPT'])==attempt for k in ('WINDOWS','UNSIGNED','ANDROID')))
    build=integer(e['PHARA_BUILD_NUMBER']);need(build==number*100+attempt and build<=2100000000 and e['PHARA_VERSION']=='1.0.'+str(build))
    for observed,ref in ((main_ref,'refs/heads/main'),(tag_ref,'refs/tags/v'+e['PHARA_VERSION'])):
        need(observed['ref']==ref and observed['object']['type']=='commit' and observed['object']['sha']==sha)
    need(run['id']==run_id and run['run_attempt']==attempt and run['run_number']==number and run['path']=='.github/workflows/native-release-workflow.yml' and run['repository']['id']==repo and run['head_repository']['id']==repo and run['head_branch']=='main' and run['head_sha']==sha and run['event'] in ('workflow_run','workflow_dispatch'))
    need(type(jobs['jobs']) is list and jobs['total_count']==len(jobs['jobs'])<=100)
    for name in ('prepare','windows','android-build','android-sign'):
        rows=[j for j in jobs['jobs'] if j['name']==name];need(len(rows)==1);j=rows[0];need(j['run_id']==run_id and j['head_sha']==sha and j['status']=='completed' and j['conclusion']=='success')
    need(all(HEX.fullmatch(e[k]) for k in ('WINDOWS_FILE_SHA','UNSIGNED_FILE_SHA','ANDROID_FILE_SHA','ANDROID_CERT_SHA')))
    need(e['SIGNED_UNSIGNED_SHA']==e['UNSIGNED_FILE_SHA'] and e['SIGNED_UNSIGNED_ID']==e['UNSIGNED_ARTIFACT_ID'] and e['SIGNED_UNSIGNED_DIGEST']==e['UNSIGNED_ARTIFACT_DIGEST'])
    # The protected signer always checks the stable signing-environment cert.
    # Retry-only reuse additionally requires the explicit public pin to remain
    # identical to the original prepare and signer (no cross-environment guess).
    need(not e['PREPARE_CERT_SHA'] or e['PREPARE_CERT_SHA']==e['ANDROID_CERT_SHA'])
    need(not e['CURRENT_CERT_SHA'] or e['CURRENT_CERT_SHA']==e['ANDROID_CERT_SHA'])
    if attempt<current:need(e['PREPARE_CERT_SHA']==e['ANDROID_CERT_SHA']==e['CURRENT_CERT_SHA'])
    ids=set()
    for key,prefix,_ in KINDS:
        a=artifacts[key];identifier=integer(e[key+'_ARTIFACT_ID']);name=prefix+'-'+str(attempt);pin=e[key+'_ARTIFACT_DIGEST']
        need(identifier not in ids and HEX.fullmatch(pin) and e[key+'_ARTIFACT_NAME']==name);ids.add(identifier)
        wr=a['workflow_run'];need(a['id']==identifier and a['name']==name and a['digest']=='sha256:'+pin and a['expired'] is False and type(a['size_in_bytes']) is int and 0<a['size_in_bytes']<=MAX and wr['id']==run_id and wr['repository_id']==repo and wr['head_repository_id']==repo and wr['head_branch']=='main' and wr['head_sha']==sha)

def extract(path,target,expected_zip,expected_file):
    need(digest(path)==expected_zip and not target.exists() and not target.is_symlink())
    with zipfile.ZipFile(path) as z:
        entries=z.infolist();need(len(entries)==1);item=entries[0]
        need(item.filename==target.name and not item.is_dir() and not stat.S_ISLNK(item.external_attr>>16) and 0<item.file_size<=MAX)
        with z.open(item) as src,target.open('xb') as dst:shutil.copyfileobj(src,dst)
    need(digest(target)==expected_file)

def main():
    need(len(sys.argv)==3);source=pathlib.Path(sys.argv[1]);need(source.is_dir() and not source.is_symlink())
    e=os.environ;artifacts={k:load(source/(k+'.json')) for k,_,_ in KINDS}
    verify(e,load(source/'run.json'),load(source/'jobs.json'),artifacts,load(source/'main.json'),load(source/'tag.json'))
    if sys.argv[2]=='--verify-metadata':return
    release=pathlib.Path(sys.argv[2]);need(not release.exists() and not release.is_symlink());release.mkdir(mode=0o700)
    for key,_,name in KINDS:
        if name:
            # The authenticated outer ZIP digest is definitive; GitHub's
            # reported artifact size is bounded separately, not assumed equal
            # to the exact HTTP archive byte count.
            extract(source/(key+'.zip'),release/name,e[key+'_ARTIFACT_DIGEST'],e[key+'_FILE_SHA'])
    print('Exact original successful native build/sign attempt and both publication archives verified')
if __name__=='__main__':
    try:main()
    except (Refused,OSError,ValueError,TypeError,KeyError,zipfile.BadZipFile):sys.exit('Native publication refused: original attempt, artifact or package identity mismatch')
