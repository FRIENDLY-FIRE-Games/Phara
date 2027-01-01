#!/usr/bin/env python3
"""Review-only bounded inactive-stage finalizer. No root, no Docker, no service,
SQL/firewall/marker actions and no admission wrapper installation. Exact final
proposal pins are explicit inputs from independent reviewer; execute only after
verified receiver, target image staging, rendered-stage verification and separate
review. This helper changes only one pin-only source byte delta in an inactive
.release child and writes separate canonical data inputs owner-private.
"""
import argparse,hashlib,json,os,pathlib,re,secrets,stat,sys
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[0-9a-f]{64}');P='deploy/schema-guards/paired-73-13-';BIND=P+'operator-binding.py';CLOSED=b'REVIEWED_ACCEPTANCE_SHA256=None';CLOSED_MANIFEST='6549af823884c870c230539283e848d70cdc95542ca8547865ce23ad89edda4f';RENDERED={'compose.yaml':'61f5d789692a19e34095051ca8bba8364d4f3a4b4a597c965140583cec554d94','compose.messenger.yaml':'6b333162dd723fc2822864d28e6e0932058fbb512725c9781ab71b7cdeeebda2'};MAX=1<<20;ARCHIVE_MAX=1<<30
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def unique(items):
 d={}
 for k,v in items:need(k not in d,'inactive-duplicate-json');d[k]=v
 return d
def js(b):need(type(b)is bytes and 0<len(b)<=MAX,'inactive-json-size');return json.loads(b,object_pairs_hook=unique)
def safe(n):return type(n)is str and 0<len(n)<=240 and (n=='.env.messenger.example' or re.fullmatch(r'[A-Za-z0-9_-][A-Za-z0-9_.-]*(?:/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*',n) is not None) and all(x not in ('','.','..') for x in n.split('/')) and not ('\\' in n or ':' in n)
def plan(craw,araw,mraw,stage,acceptance_sha,manifest_sha,prior):
 need(HEX.fullmatch(acceptance_sha) and HEX.fullmatch(manifest_sha) and sha(craw)==CLOSED_MANIFEST and sha(araw)==acceptance_sha and sha(mraw)==manifest_sha,'inactive-external-pins');c=js(craw);a=js(araw);m=js(mraw);need(canon(c)+b'\n'==craw and canon(a)==araw and canon(m)+b'\n'==mraw and c['status']=='closed-local-stage-only' and c['rootTrust']=='NOT_GRANTED' and c['acceptancePin']=='None','inactive-canonical-input');need(re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',stage) and m['stagePath']==stage and m['rootTrust']=='EXTERNAL_ROOT_BUNDLE_REQUIRED' and m['acceptancePin']==acceptance_sha and m['composeTopology']=='rendered-exact' and m['status']=='reviewed-inactive-stage','inactive-final-metadata');need(set(m)==set(c)|{'stagePath'} and all(m[k]==c[k] for k in c if k not in ('status','rootTrust','acceptancePin','composeTopology','entries')),'inactive-only-metadata-delta');need(all(a[k]==c[k] for k in ('targetProductCommit','targetProductTree','driverSourceCommit','driverSourceTree','targetReceiptSHA256','artifact')) and len(a['driverFiles'])==34,'inactive-acceptance-scope')
 old=c['entries'];new=m['entries'];need(set(old)==set(new) and len(old)==127 and all(safe(n) for n in old),'inactive-exact-inventory');need(all(new[n]==old[n] for n in old if n not in set(RENDERED)|{BIND}),'inactive-unauthorized-delta')
 for n in set(RENDERED)|{BIND}:need(set(new[n])==set(old[n]) and all(new[n][k]==old[n][k] for k in old[n] if k not in ('sha256','bytes')),'inactive-delta-field')
 for n,h in RENDERED.items():need(new[n]['sha256']==h and old[n]['sha256']!=h and 0<new[n]['bytes']<=65536,'inactive-rendered-pin')
 need(sha(prior)==old[BIND]['sha256']==a['driverFiles'][BIND] and prior.count(CLOSED)==1,'inactive-closed-binding');after=prior.replace(CLOSED,b"REVIEWED_ACCEPTANCE_SHA256='"+acceptance_sha.encode('ascii')+b"'");need(sha(after)==new[BIND]['sha256'] and len(after)==new[BIND]['bytes'],'inactive-pin-only-delta');expected={**new,BIND:old[BIND]};return after,expected,new

def regular(p,owner,limit):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_uid==owner and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=limit,'inactive-regular-file');return s
def read(p,owner,limit=MAX):
 s=regular(p,owner,limit);fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
 try:
  a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'inactive-file-race');b=os.read(fd,s.st_size+1);need(len(b)==s.st_size,'inactive-read-size');return b
 finally:os.close(fd)
def filehash(p,owner,expected):
 s=regular(p,owner,ARCHIVE_MAX);need(s.st_size==expected['bytes'] and stat.S_IMODE(s.st_mode)==int(expected['mode'],8),'inactive-file-mode-size');fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW);h=hashlib.sha256();n=0
 try:
  a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'inactive-file-race')
  while chunk:=os.read(fd,1<<20):n+=len(chunk);need(n<=s.st_size,'inactive-read-size');h.update(chunk)
  need(n==s.st_size and h.hexdigest()==expected['sha256'],'inactive-member-pin')
 finally:os.close(fd)
def verify(stage,owner,entries):
 s=stage.lstat();need(stage.resolve()==stage and stat.S_ISDIR(s.st_mode) and s.st_uid==owner and stat.S_IMODE(s.st_mode)==0o700,'inactive-stage-root');seen=set()
 for base,dirs,files in os.walk(stage,followlinks=False):
  for n in dirs:
   p=pathlib.Path(base)/n;s=p.lstat();need(p.resolve()==p and stat.S_ISDIR(s.st_mode) and s.st_uid==owner and not s.st_mode&0o022,'inactive-stage-dir')
  for n in files:
   p=pathlib.Path(base)/n;rel=p.relative_to(stage).as_posix();need(rel in entries and rel not in seen,'inactive-stage-extra');filehash(p,owner,entries[rel]);seen.add(rel)
 need(seen==set(entries),'inactive-stage-missing')
def syncdir(p):
 fd=os.open(p,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
 try:os.fsync(fd)
 finally:os.close(fd)
def write(p,b):
 fd=os.open(p,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
 try:
  with os.fdopen(fd,'wb',closefd=False) as f:f.write(b);f.flush();os.fsync(fd)
 finally:os.close(fd)
def finalize(stage,cpath,apath,mpath,acceptance_sha,manifest_sha):
 import fcntl,pwd
 owner=os.geteuid();need(sys.platform=='linux' and sys.flags.isolated and owner>0 and pwd.getpwuid(owner).pw_name=='phara-deploy' and pathlib.Path.cwd()==ROOT and ROOT.resolve()==ROOT and ROOT.stat().st_uid==owner and stage.parent==ROOT and stage.resolve()==stage,'inactive-owner-boundary');lp=ROOT/'.deploy.lock';s=lp.lstat();need(lp.resolve(strict=True)==lp and stat.S_ISREG(s.st_mode) and not lp.is_symlink() and s.st_uid==owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600,'inactive-original-lock');lock=os.open(lp,os.O_RDWR|os.O_NOFOLLOW)
 try:
  a=os.fstat(lock);need((a.st_dev,a.st_ino)==(s.st_dev,s.st_ino),'inactive-lock-inode');fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
  c=read(cpath,owner);a=read(apath,owner);m=read(mpath,owner);p=stage/BIND;prior=read(p,owner);after,expected,final=plan(c,a,m,str(stage),acceptance_sha,manifest_sha,prior);verify(stage,owner,expected)
  # Exact separately authenticated canonical data, outside stage. Existing
  # controller/marker/env/runtime files untouched, no cleanup on failure.
  dest=ROOT/('.paired-input-'+secrets.token_hex(16));os.mkdir(dest,0o700);write(dest/'acceptance.json',a);write(dest/'stage-manifest.json',m);syncdir(dest);syncdir(ROOT)
  tmp=p.parent/('.paired-binding-'+secrets.token_hex(16));write(tmp,after);need(read(p,owner)==prior and sha(read(tmp,owner))==final[BIND]['sha256'],'inactive-before-binding-replace');os.replace(tmp,p);syncdir(p.parent);filehash(p,owner,final[BIND]);verify(stage,owner,final);need(read(dest/'acceptance.json',owner)==a and read(dest/'stage-manifest.json',owner)==m,'inactive-input-readback');return {'status':'inactive-final-stage-only-no-root-trust','stage':str(stage),'acceptanceInput':str(dest/'acceptance.json'),'stageManifestInput':str(dest/'stage-manifest.json'),'acceptanceSHA256':acceptance_sha,'stageManifestSHA256':manifest_sha,'bindingSHA256':final[BIND]['sha256']}
 finally:os.close(lock)
def main():
 p=argparse.ArgumentParser(description=__doc__);p.add_argument('--stage',required=True);p.add_argument('--closed-manifest',required=True);p.add_argument('--acceptance',required=True);p.add_argument('--manifest',required=True);p.add_argument('--acceptance-sha',required=True);p.add_argument('--manifest-sha',required=True);a=p.parse_args()
 try:print(canon(finalize(pathlib.Path(a.stage),pathlib.Path(a.closed_manifest),pathlib.Path(a.acceptance),pathlib.Path(a.manifest),a.acceptance_sha,a.manifest_sha)).decode('ascii'))
 except (Refused,OSError,ValueError,TypeError,KeyError) as e:sys.exit('INACTIVE_FINALIZE_REFUSED '+str(e) if isinstance(e,Refused) else 'INACTIVE_FINALIZE_REFUSED bounded-input-or-state-error')
if __name__=='__main__':main()
