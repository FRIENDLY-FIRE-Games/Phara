#!/usr/bin/env python3
"""Actual hosted test-only artifact/attempt fixture. No network client or deploy API."""
import importlib.util
import json
import os
from pathlib import Path
import sys
import time
from datetime import datetime, timezone

HERE=Path(__file__).resolve().parent.parent
def load(name,file):
    s=importlib.util.spec_from_file_location(name,HERE/file);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);return m
r=load('reuse','server-exact-artifact-reuse-review.py')
fixture=load('archives','test-deploy-image-identities.py')
BRANCH='dev-check/release-efficiency-producer-retry-d989'
WORKFLOW='.github/workflows/release-efficiency-producer-retry-fixture.yml'
need=r.need
def env(k):return os.environ[k]
def exact_id(k):
    v=env(k);need(v.isdecimal() and not v.startswith('0') and r.positive(int(v)), 'bad fixture ID');return int(v)
def base():
    need(env('GITHUB_REPOSITORY')==r.REPO and env('GITHUB_REPOSITORY_ID')==str(r.REPO_ID) and env('GITHUB_REF')=='refs/heads/'+BRANCH and env('GITHUB_EVENT_NAME')=='push' and env('RUNNER_ENVIRONMENT')=='github-hosted','isolated fixture only')
    source=env('GITHUB_SHA');tree=env('FIXTURE_TREE');need(r.hexstr(source,r.SHA) and r.hexstr(tree,r.SHA),'bad exact fixture source')
    return source,tree,exact_id('GITHUB_RUN_ID'),exact_id('GITHUB_RUN_ATTEMPT')
def json_file(path):
    need(path.is_file() and not path.is_symlink() and 0<path.stat().st_size<=r.SMALL,'invalid metadata file')
    return r.image.read_json(path.read_bytes())
def out(**values):
    with open(env('GITHUB_OUTPUT'),'a',encoding='utf-8') as f:
        for k,v in values.items():f.write(f'{k}={v}\n')
def make(stage):
    source,tree,run,attempt=base();need(attempt==1,'producer must never execute on later failed-only retry')
    stage.mkdir(mode=0o700,exist_ok=False);fixture.COMMIT=source
    app=fixture.archive(stage/r.image.ARCHIVES['app'],'app','oci');backup=fixture.archive(stage/r.image.ARCHIVES['backup'],'backup','legacy')
    data=r.canonical({'kind':'inert fixture bytes, not a native package','source':source,'tree':tree,'run':run,'attempt':attempt})
    (stage/'fixture-native.bin').write_bytes(data)
    out(app_sha=app,backup_sha=backup,native_sha=r.sha(data),native_size=len(data))
def derive(stage):
    source,tree,run,attempt=base();need(attempt==1,'producer derivation must be original')
    image_id=exact_id('IMAGE_ID');image_digest=env('IMAGE_DIGEST')
    r.image.derive(stage,source,env('APP_SHA'),env('BACKUP_SHA'),str(run),str(attempt),str(image_id),image_digest)
    original=(stage/r.image.RECEIPT).read_bytes()
    native=stage/'fixture-native.bin'
    need(r.sha(native.read_bytes())==env('NATIVE_SHA') and native.stat().st_size==exact_id('NATIVE_SIZE'),'inert native bytes differ')
    receipt={'format':1,'kind':'fixture-native-producer-not-release','source':source,'tree':tree,'run':run,'attempt':attempt,'artifactId':exact_id('NATIVE_ID'),'artifactDigest':env('NATIVE_DIGEST'),'artifactSHA':env('NATIVE_SHA'),'artifactBytes':native.stat().st_size}
    raw=r.canonical(receipt);(stage/'fixture-native-attestation.json').write_bytes(raw)
    out(receipt_sha=r.sha(original),native_receipt_sha=r.sha(raw))
def stamp(v):
    need(isinstance(v,str) and __import__('re').fullmatch(r'\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ',v),'invalid timestamp')
    return datetime.fromisoformat(v.replace('Z','+00:00')).timestamp()
def actual_run(row,source,run,attempt):
    need(row['id']==run and row['run_attempt']==attempt and row['path']==WORKFLOW and r.exact_repo(row['repository']) and r.exact_repo(row['head_repository']) and row['head_branch']==BRANCH and row['head_sha']==source and row['event']=='push','actual fixture run metadata differs')
def rows(page):
    jobs=page['jobs'];need(page['total_count']==len(jobs)<=100 and len({j['name'] for j in jobs})==len(jobs),'ambiguous actual job page');return jobs
def find(jobs,name):
    matches=[j for j in jobs if j['name']==name];need(len(matches)==1,'required actual job missing');return matches[0]
def execution(job):
    start,end=stamp(job['started_at']),stamp(job['completed_at'])
    need(r.positive(job['runner_id']) and start<=end and job['status']=='completed','actual execution incomplete')
    seen=set();steps=[]
    for s in job.get('steps',[]):
        n=s['number'];need(r.positive(n) and n not in seen and s['status']=='completed' and isinstance(s['conclusion'],str),'invalid actual step');seen.add(n)
        a,b=s['started_at'],s['completed_at'];need((a is None)==(b is None),'partial actual step interval')
        if a is not None:a,b=stamp(a),stamp(b);need(start<=a<=b<=end,'step outside actual execution')
        else:need(s['conclusion']!='success','successful step without times')
        steps.append((n,s['name'],s['status'],s['conclusion'],a,b))
    need(0<len(steps)<=100,'actual step inventory incomplete')
    return (job['runner_id'],start,end,job['status'],job['conclusion'],sorted(steps))
def actual_job(j,source,run,attempt,meta,required,conclusion):
    need(j['run_id']==run and j['run_attempt']==attempt and j['head_sha']==source and r.positive(j['id']) and j['conclusion']==conclusion,'wrong actual job')
    e=execution(j);need(stamp(meta['run_started_at'])<=e[1]<=e[2]<=time.time()+5,'job outside original actual run')
    for name,want in required:
        matches=[s for s in j['steps'] if s['name']==name];need(len(matches)==1 and matches[0]['conclusion']==want,'required actual step result differs')
    return e
def artifact(row,source,run,id,digest,name,maxsize):
    w=row['workflow_run'];need(row['id']==id and row['name']==name and row['digest']=='sha256:'+digest and row['expired'] is False and r.positive(row['size_in_bytes']) and row['size_in_bytes']<=maxsize and w['id']==run and w['repository_id']==r.REPO_ID and w['head_repository_id']==r.REPO_ID and w['head_branch']==BRANCH and w['head_sha']==source,'actual fixture artifact metadata differs')
def verify(stage):
    source,tree,run,attempt=base();need(attempt in (1,2) and exact_id('PRODUCER_ATTEMPT')==1,'exact two-attempt fixture only')
    original=json_file(stage/'original-run.json');current=json_file(stage/'current-run.json')
    actual_run(original,source,run,1);actual_run(current,source,run,attempt)
    need(current['status']=='in_progress','current fixture run not in progress')
    old=rows(json_file(stage/'original-jobs.json'));new=rows(json_file(stage/'current-jobs.json'))
    producer=find(old,'fixture-producer')
    e=actual_job(producer,source,run,1,original,[(s,'success') for s in ('Create inert fixture archive pair and package','Upload original synthetic image artifact','Upload original synthetic native artifact','Derive original exact receipts','Upload original image receipt','Upload original native attestation')],'success')
    if attempt==1:
        need(original['status']=='in_progress' and find(new,'fixture-producer')['id']==producer['id'],'first producer not original execution')
    else:
        need(original['status']=='completed' and original['conclusion']=='failure' and stamp(original['updated_at'])<=stamp(current['run_started_at']),'first actual run not terminal intended failure')
        prior=find(old,'fixture-consumer')
        actual_job(prior,source,run,1,original,[('Verify original immutable artifacts and attempt provenance','success'),('Intentional first attempt failure after verified artifact','failure')],'failure')
        copy=find(new,'fixture-producer')
        need(copy['run_id']==run and copy['head_sha']==source and execution(copy)==e,'later producer copy execution differs')
        if copy['run_attempt']==1:
            need(copy['id']==producer['id'] and copy['created_at']==producer['created_at'],'original producer record changed')
            print('PASS actual later attempt reports exact original producer execution record')
        else:
            need(copy['run_attempt']==2 and copy['id']!=producer['id'] and stamp(current['run_started_at'])<=stamp(copy['created_at'])<=time.time()+5 and e[2]<stamp(current['run_started_at']),'later producer is not an authenticated copied execution')
            print('PASS actual later attempt reports synthetic job record with identical original execution evidence')
        consumer=find(new,'fixture-consumer')
        need(consumer['id']!=prior['id'] and consumer['run_attempt']==2 and consumer['head_sha']==source and consumer['run_id']==run and stamp(consumer['started_at'])>=stamp(current['run_started_at']),'later consumer did not actually execute')
    ids={k:exact_id(k+'_ID') for k in ('IMAGE','RECEIPT','NATIVE','NATIVE_RECEIPT')};need(len(set(ids.values()))==4,'duplicate artifact IDs')
    for k,name,maximum in [('IMAGE','fixture-image-1',r.MAX),('RECEIPT','fixture-image-receipt-1',r.SMALL),('NATIVE','fixture-native-1',r.SMALL),('NATIVE_RECEIPT','fixture-native-attestation-1',r.SMALL)]:
        artifact(json_file(stage/(k.lower()+'.json')),source,run,ids[k],env(k+'_DIGEST'),name,maximum)
    derived=stage/'independent';derived.mkdir()
    with r.zip_members(stage/'image.zip',env('IMAGE_DIGEST'),list(r.image.ARCHIVES.values()),r.MAX) as z:
        for name in r.image.ARCHIVES.values():
            with z.open(name) as a,(derived/name).open('xb') as b:__import__('shutil').copyfileobj(a,b,1<<20)
    with r.zip_members(stage/'receipt.zip',env('RECEIPT_DIGEST'),[r.image.RECEIPT],r.SMALL) as z:raw=z.read(r.image.RECEIPT)
    need(r.sha(raw)==env('RECEIPT_SHA'),'original actual receipt bytes differ')
    r.image.derive(derived,source,env('APP_SHA'),env('BACKUP_SHA'),str(run),'1',str(ids['IMAGE']),env('IMAGE_DIGEST'))
    need((derived/r.image.RECEIPT).read_bytes()==raw,'independently derived actual receipt differs')
    with r.zip_members(stage/'native.zip',env('NATIVE_DIGEST'),['fixture-native.bin'],r.SMALL) as z:package=z.read('fixture-native.bin')
    with r.zip_members(stage/'native_receipt.zip',env('NATIVE_RECEIPT_DIGEST'),['fixture-native-attestation.json'],r.SMALL) as z:attested=z.read('fixture-native-attestation.json')
    expected={'format':1,'kind':'fixture-native-producer-not-release','source':source,'tree':tree,'run':run,'attempt':1,'artifactId':ids['NATIVE'],'artifactDigest':env('NATIVE_DIGEST'),'artifactSHA':env('NATIVE_SHA'),'artifactBytes':exact_id('NATIVE_SIZE')}
    need(r.sha(package)==env('NATIVE_SHA') and len(package)==expected['artifactBytes'] and r.sha(attested)==env('NATIVE_RECEIPT_SHA') and attested==r.canonical(expected),'actual inert package/attestation differs')
    print(f'PASS attempt {attempt}: actual four artifact API records and ZIP digests, independently derived original OCI/legacy receipt, exact inert native bytes and producer attestation (NOT a release)')
if __name__=='__main__':
    command,stage=sys.argv[1:];{'make':make,'derive':derive,'verify':verify}[command](Path(stage))
