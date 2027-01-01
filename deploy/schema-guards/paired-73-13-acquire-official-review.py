#!/usr/bin/env python3
"""Local-only official GitHub build artifact acquisition. No SSH, Docker,
production upload, source promotion, acceptance pin or service actions.
Requires independently reviewed exact main/tree/run/attempt/artifact IDs and
receipt SHA OR separately witnessed exact immutable SHA256s of both official ZIPs. Uses only current authenticated GitHub CLI and exact pinned
release verifier source. Outputs a local quarantine, not a deployment stage.
"""
import argparse,hashlib,io,json,os,pathlib,re,shutil,stat,subprocess,sys,tempfile,threading,zipfile
REPO='FRIENDLY-FIRE-Games/Phara'; WORKFLOW='.github/workflows/deploy-vps.yml';VERIFIER='deploy/verify-deploy-images.py';VERIFIER_SHA='d208b3948ad26cad411aa0ad6f7e63196f164197814e9a83b20da7ed73b01e24';HEX=re.compile('[0-9a-f]{64}');DIGEST=re.compile('sha256:[0-9a-f]{64}');MAX=1<<30;META=1<<20;CHUNK=1<<20
FILES={'phara-image.tar.gz','phara-backup-image.tar.gz'};RECEIPT='phara-deploy-identities.json'
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def unique(pairs):
 d={}
 for k,v in pairs:need(k not in d,'duplicate-json');d[k]=v
 return d
def read_json(raw):
 need(type(raw) is bytes and 0<len(raw)<=META,'metadata-size');return json.loads(raw,object_pairs_hook=unique)
def id_ok(x):return type(x) is int and 0<x<10**20
def exact_record(obj,commit,run,repo_id,attempt):
 need(obj.get('id')==run and obj.get('run_attempt')==attempt and obj.get('path')==WORKFLOW and obj.get('head_sha')==commit and obj.get('head_branch')=='main' and obj.get('event') in ('push','workflow_dispatch') and obj.get('status')=='completed' and obj.get('conclusion')=='success' and obj.get('repository',{}).get('id')==repo_id and obj.get('head_repository',{}).get('id')==repo_id,'run-provenance')
def jobs_ok(obj,run,commit):
 jobs=obj.get('jobs');need(type(jobs) is list and obj.get('total_count')==len(jobs)==3 and {j.get('name') for j in jobs}=={'build','deploy','cleanup-deployment-artifact'},'job-inventory')
 for j in jobs:need(j.get('run_id')==run and j.get('head_sha')==commit and j.get('status')=='completed' and j.get('conclusion')==('success' if j['name']=='build' else 'skipped'),'job-hold-or-build')
def artifact_ok(obj,artifact_id,name,run,repo_id,commit,ceiling):
 w=obj.get('workflow_run',{});size=obj.get('size_in_bytes');digest=obj.get('digest');need(obj.get('id')==artifact_id and obj.get('name')==name and obj.get('expired') is False and type(size) is int and 0<size<=ceiling and type(digest) is str and DIGEST.fullmatch(digest) and w.get('id')==run and w.get('repository_id')==repo_id and w.get('head_repository_id')==repo_id and w.get('head_branch')=='main' and w.get('head_sha')==commit,'artifact-provenance');return digest[7:]
def stream(args,out,ceiling,timeout=60):
 # Bounded write and kill timer; stdout may be an untrusted ZIP, never logged.
 h=hashlib.sha256();size=0
 with subprocess.Popen(args,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL) as p:
  timer=threading.Timer(timeout,p.kill);timer.daemon=True;timer.start()
  try:
   while data:=p.stdout.read(CHUNK):
    size+=len(data);need(size<=ceiling,'download-size');h.update(data);out.write(data)
   need(p.wait()==0 and size>0,'download-refused')
  finally:
   timer.cancel()
   if p.poll() is None:p.kill();p.wait()
 return h.hexdigest(),size
def api(path):
 b=io.BytesIO();stream(['gh','api','--hostname','github.com',path,'--allow-escape-sequences'],b,META);return read_json(b.getvalue())
def dl(path,dst,ceiling,pin,expected_size=None):
 with dst.open('xb') as f:
  digest,size=stream(['gh','api','--hostname','github.com',path,'--allow-escape-sequences'],f,ceiling,600);f.flush();os.fsync(f.fileno())
 need(digest==pin and (expected_size is None or size==expected_size),'github-zip-sha-or-size');return size
def extract(path,expected,out,ceiling):
 with zipfile.ZipFile(path) as z:
  items=z.infolist();need(len(items)==len(expected) and {x.filename for x in items}==expected,'zip-member-set');total=0
  for x in items:
   ftype=stat.S_IFMT(x.external_attr>>16);need(not x.is_dir() and ftype in (0,stat.S_IFREG) and not x.flag_bits&1 and x.compress_type in (zipfile.ZIP_STORED,zipfile.ZIP_DEFLATED) and 0<x.file_size<=ceiling and 0<x.compress_size<=ceiling,'zip-member-type-or-size');total+=x.file_size;need(total<=ceiling,'zip-expanded-total');n=0
   with z.open(x) as src,(out/x.filename).open('xb') as dst:
    while chunk:=src.read(CHUNK):
     n+=len(chunk);need(n<=x.file_size and n<=ceiling,'zip-expansion');dst.write(chunk)
    need(n==x.file_size,'zip-member-size');dst.flush();os.fsync(dst.fileno())
def git_bytes(root,*args,ceiling=META):
 b=io.BytesIO();stream(['git','-c','safe.directory='+root.as_posix(),'-C',str(root),*args],b,ceiling);return b.getvalue()
def workflow_hold(raw):
 t=raw.decode('utf-8');need(t.count('\n  deploy:\n')==1 and t.count('\n  cleanup-deployment-artifact:\n')==1 and t.count('\n  build:\n')==1,'workflow-jobs');b=t.index('\n  build:\n');d=t.index('\n  deploy:\n');c=t.index('\n  cleanup-deployment-artifact:\n');need(b<d<c,'workflow-order');held=[t[d:c],t[c:]];need(all(re.findall(r'^    if:.*$',part,re.M)==['    if: ${{ false }}'] for part in held),'workflow-literal-hold');need(re.findall(r'^    if:.*$',t[b:d],re.M)==["    if: github.repository == 'FRIENDLY-FIRE-Games/Phara' && github.ref == 'refs/heads/main'"],'workflow-main-build');need(t[b:d].count('retention-days: 3')==2 and 'maintenance-receipt-upload' in t[b:d],'workflow-receipt-retention')
def receipt_metadata(value,commit,run,attempt,image_id,image_digest):
 need(type(value) is dict and set(value)=={'format','sourceSha','artifact','images'} and value['format']==2 and value['sourceSha']==commit and value['artifact']=={'run':str(run),'buildAttempt':str(attempt),'id':str(image_id),'sha256':image_digest} and set(value['images'])=={'app','backup'},'receipt-provenance')
 for v in value['images'].values():need(type(v.get('archiveSha256')) is str and HEX.fullmatch(v['archiveSha256']),'receipt-archive-sha')
def receipt_anchor(expected,known_image,known_receipt,image_digest,receipt_digest):
    # Either the independently observed summary hash or exact separately
    # witnessed immutable artifact ZIP pair; never caller-supplied raw JSON.
    need(expected is None or HEX.fullmatch(expected),'summary-receipt-sha');need((known_image is None)==(known_receipt is None),'zip-pair-incomplete')
    if known_image is not None:need(HEX.fullmatch(known_image) and HEX.fullmatch(known_receipt) and known_image==image_digest and known_receipt==receipt_digest,'witnessed-zip-pair-drift')
    need(expected is not None or known_image is not None,'no-independent-receipt-anchor')
    return 'summary-sha' if expected is not None else 'authenticated-zip-pair-and-independent-rederive'
def local_quarantine_parent(root,release_quarantine):
 # Explicit grouped build location, no arbitrary destination and no live host.
 # Existing earlier reviewed acquisition location remains compatible.
 if release_quarantine:
  need(root.as_posix().casefold()=='d:/phara','explicit-phara-project-release-root');return root/'.release'
 return root/'.maintenance-artifact-quarantine'
def acquire(a):
 need(all(HEX.fullmatch(x) for x in (a.commit,a.tree)) and all(id_ok(x) for x in (a.run,a.attempt,a.image_id,a.receipt_id)) and a.image_id!=a.receipt_id,'arguments');root=pathlib.Path(a.project).resolve(strict=True);need(root.is_dir(),'project-boundary');need(git_bytes(root,'rev-parse','--show-toplevel').decode().strip().replace('\\','/').lower()==root.as_posix().lower(),'project-not-checkout');need(git_bytes(root,'rev-parse',a.commit+'^{tree}').decode().strip()==a.tree,'product-tree');workflow_hold(git_bytes(root,'show',a.commit+':'+WORKFLOW));verifier=git_bytes(root,'show',a.commit+':'+VERIFIER);need(sha(verifier)==VERIFIER_SHA,'verifier-source-pin')
 repo=api('repos/'+REPO);repo_id=repo['id'];need(id_ok(repo_id) and repo['full_name']==REPO,'repo-provenance');prefix='repos/'+REPO;need(api(prefix+'/git/ref/heads/main')['object']['sha']==a.commit,'main-changed');path=prefix+'/actions/runs/'+str(a.run)+'/attempts/'+str(a.attempt);exact_record(api(path),a.commit,a.run,repo_id,a.attempt);jobs_ok(api(path+'/jobs?per_page=100'),a.run,a.commit)
 def art(id,name,limit):
  value=api(prefix+'/actions/artifacts/'+str(id));return artifact_ok(value,id,name,a.run,repo_id,a.commit,limit),value['size_in_bytes']
 image_digest,image_size=art(a.image_id,'phara-deploy-'+str(a.attempt),MAX);receipt_digest,receipt_size=art(a.receipt_id,'phara-maintenance-receipt-'+str(a.attempt),META);anchor=receipt_anchor(a.receipt_sha,a.image_zip_sha,a.receipt_zip_sha,image_digest,receipt_digest)
 # Fresh project-local quarantine, never a production /opt/phara path.
 parent=local_quarantine_parent(root,getattr(a,'release_quarantine',False));parent.mkdir(mode=0o700,exist_ok=True);need(parent.resolve()==parent and not parent.is_symlink() and parent.is_dir(),'quarantine-root');dest=pathlib.Path(tempfile.mkdtemp(prefix='official-',dir=parent));need(dest.parent==parent and shutil.disk_usage(dest).free>=3*MAX,'quarantine-capacity');payload=dest/'payload';payload.mkdir(mode=0o700);print('LOCAL_QUARANTINE',dest.name,flush=True)
 dl(prefix+'/actions/artifacts/'+str(a.receipt_id)+'/zip',dest/'receipt.zip',META,receipt_digest,receipt_size);extract(dest/'receipt.zip',{RECEIPT},dest,META)
 raw=(dest/RECEIPT).read_bytes();actual_receipt_sha=sha(raw);need(a.receipt_sha is None or actual_receipt_sha==a.receipt_sha,'receipt-log-sha');receipt=read_json(raw);receipt_metadata(receipt,a.commit,a.run,a.attempt,a.image_id,image_digest);dl(prefix+'/actions/artifacts/'+str(a.image_id)+'/zip',dest/'images.zip',MAX,image_digest,image_size);extract(dest/'images.zip',FILES,payload,MAX);v=dest/'verify-deploy-images.py';v.write_bytes(verifier);need(sha(v.read_bytes())==VERIFIER_SHA,'verifier-local-pin')
 cmd=[sys.executable,'-I','-B',str(v),'derive',str(payload),a.commit,receipt['images']['app']['archiveSha256'],receipt['images']['backup']['archiveSha256'],str(a.run),str(a.attempt),str(a.image_id),image_digest];result=subprocess.run(cmd,stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,timeout=900);need(result.returncode==0 and (payload/RECEIPT).read_bytes()==raw,'independent-rederive');need(api(prefix+'/git/ref/heads/main')['object']['sha']==a.commit,'main-changed-after-acquisition')
 out={'status':'local-only-verified-no-production','targetProductCommit':a.commit,'targetProductTree':a.tree,'targetReceiptSHA256':actual_receipt_sha,'receiptAnchor':anchor,'artifact':receipt['artifact'],'receiptArtifact':{'id':a.receipt_id,'sha256':receipt_digest},'images':{k:{'archiveSHA256':v['archiveSha256'],'configID':v['identity']['id'],'actualInstalledID':None,'manifest':v['manifest']} for k,v in receipt['images'].items()}}
 with (dest/'acquisition.json').open('x',encoding='ascii',newline='\n') as f:json.dump(out,f,sort_keys=True,separators=(',',':'));f.write('\n');f.flush();os.fsync(f.fileno())
 print(json.dumps(out,sort_keys=True,separators=(',',':')))
 return out
def main():
 p=argparse.ArgumentParser(description=__doc__);p.add_argument('--project',required=True);p.add_argument('--commit',required=True);p.add_argument('--tree',required=True);p.add_argument('--run',type=int,required=True);p.add_argument('--attempt',type=int,required=True);p.add_argument('--image-id',type=int,required=True);p.add_argument('--receipt-id',type=int,required=True);p.add_argument('--receipt-sha');p.add_argument('--image-zip-sha');p.add_argument('--receipt-zip-sha');p.add_argument('--release-quarantine',action='store_true');a=p.parse_args()
 try:acquire(a)
 except (Refused,OSError,ValueError,TypeError,KeyError,subprocess.SubprocessError,zipfile.BadZipFile) as e:sys.exit('OFFICIAL_ACQUISITION_REFUSED '+str(e) if isinstance(e,Refused) else 'OFFICIAL_ACQUISITION_REFUSED bounded-input-or-tool-error')
if __name__=='__main__':main()
