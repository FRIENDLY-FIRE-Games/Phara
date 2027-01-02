#!/usr/bin/env python3
"""Exact a4313 M013 operator candidate. No automatic execution or recovery."""
import copy, fcntl, hashlib, importlib.util, json, os, re, stat, subprocess, sys
from pathlib import Path
ROOT=Path('/opt/phara'); OLD=ROOT/'.release.DiscussionOldA4313'; NEW=ROOT/'.release.DiscussionNewA4313'
PRIVATE=ROOT/'.presence-private-managed'; BACK=PRIVATE/'discussion-controller-before-a4313'; TX=ROOT/'.presence-private.transition'; ENABLED=ROOT/'.presence-private.enabled'; ENV=ROOT/'.messenger.env'
RELEASE='a4313ce1efc8db8183962b00b9167ea1714288ef22536284f0edc28521fc4cd4'; IMAGE='sha256:f956411635fc334175dde465037481cc201a034054eaf706e6d5d1b1338d4679'; RECEIPT='04b5053fbc6da31d15395444ccaea1a2ff8edff488fac07998158656affe6fef'; ORIGINAL_MARKER='426f510bb1dfc39f25cd8718919f2008f9d2a569520cba567b70405094d97a70'; VOICE='8d9b0b1cbcd620496c64dfd7ea8aba56aaa2d7c45d9b2674aa664dd1a3a63cd4'
MANIFEST='a81a78f4c28703790733dd6cc29c909fb83a989c1d72531fdfc64ec8440c6490'; CONTRACT='bafa984667d113e69e9a4a3a08dc9bfd15d16f114b9c5310280d140807947473'; ORIGIN='https://phara.friendlyfire.games'; KEY='PHARA_MESSENGER_DISCUSSIONS_ENABLED'; CHANNEL='PHARA_MESSENGER_CHANNEL_INFO_ENABLED'; HEX=re.compile('[a-f0-9]{64}')
EXTRA={'deploy/voice-regular-managed-contract.py':'1aff569ca1b06155e7c2258045bce571758c3746cf4a24bc390429ca3461832e','deploy/workspace-postgres-topology.py':'d3fdb8a801956cfeaf875d70dd4c8be101ff8424caaf1962223bfc52238993ed','deploy/verify-deploy-images.py':'d208b3948ad26cad411aa0ad6f7e63196f164197814e9a83b20da7ed73b01e24','phara-deploy-identities.json':RECEIPT}
ARCHIVES={'phara-image.tar.gz':{'bytes':38258398,'sha256':'15a8e14a4c16d3e61df11494c2a0545001181ea5ee8329a192366cbfba5b877c'},'phara-backup-image.tar.gz':{'bytes':204627882,'sha256':'3692d8b6e5223981c9fd09c45c4078e33ae7d4dd7ee5eb041f8fc4f199a59705'}}
BACKUP_PINS={'deploy/messenger-backup.compose.yaml':'6089fbe0c84cc759aa93a5bbf571413b392b2cd9c3d4d71b904a6bd10071b5c9','deploy/messenger-backup.py':'9c6d47400743a121634a88591aacf90c2a6c33e41bfedf46ecf6d05a88fb3840','deploy/messenger-backup-storage.py':'9c6d47400743a121634a88591aacf90c2a6c33e41bfedf46ecf6d05a88fb3840','deploy/messenger-backup-common.py':'e71d71cb71100e9990dcede8bab5f1bd8096b5cbcf1a0198882e5f56c0452072'}
class Refused(ValueError):pass
def need(ok):
 if not ok:raise Refused('exact operator refused')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def strict(raw):
 def pairs(xs):
  d={}
  for k,v in xs:need(k not in d);d[k]=v
  return d
 v=json.loads(raw,object_pairs_hook=pairs);need(type(v) is dict and canonical(v)==raw);return v
def directory(p,mode=None):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and s.st_uid==os.geteuid() and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode));return s
def read(p,mode=None,limit=131072):
 directory(p.parent);s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=limit and (mode is None or stat.S_IMODE(s.st_mode)==mode))
 fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
 try:
  a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size));raw=os.read(fd,limit+1);need(len(raw)==s.st_size);return raw
 finally:os.close(fd)
def sync(p):
 fd=os.open(p,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW|os.O_CLOEXEC)
 try:os.fsync(fd)
 finally:os.close(fd)
def create(p,raw,mode=0o600):
 fd=os.open(p,os.O_CREAT|os.O_EXCL|os.O_WRONLY|os.O_NOFOLLOW|os.O_CLOEXEC,mode)
 try:
  os.fchmod(fd,mode)
  with os.fdopen(fd,'wb',closefd=False) as w:w.write(raw);w.flush();os.fsync(fd)
 finally:os.close(fd)
def replace(p,old,new,mode):
 need(read(p,mode)==old);tmp=p.parent/('.discussion-write-'+os.urandom(16).hex());create(tmp,new,mode)
 try:
  need(read(p,mode)==old);os.replace(tmp,p);sync(p.parent);need(read(p,mode)==new)
 finally:
  if os.path.lexists(tmp):tmp.unlink();sync(tmp.parent)
def remove(p,expected):
 need(read(p,0o600)==expected);p.unlink();sync(p.parent)
def module(p,name,expected):
 need(sha(read(p))==expected);spec=importlib.util.spec_from_file_location(name,p);m=importlib.util.module_from_spec(spec);sys.modules[name]=m;spec.loader.exec_module(m);return m
def archive_inputs(stage,receipt):
 # Metadata proof before importing anything; unchanged official verify-present
 # rehashes both exact archive contents under each stage's verified receipt.
 need(sha(receipt)==RECEIPT);r=json.loads(receipt);need(r['sourceSha']==RELEASE)
 for role,name in (('app','phara-image.tar.gz'),('backup','phara-backup-image.tar.gz')):
  item=r['images'][role];need(item['archiveBytes']==ARCHIVES[name]['bytes'] and item['archiveSha256']==ARCHIVES[name]['sha256'])
 st=directory(stage,0o700);need(st.st_dev==ROOT.lstat().st_dev);result={}
 for name,want in ARCHIVES.items():
  p=stage/name;s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1 and s.st_dev==st.st_dev and s.st_size==want['bytes'])
  result[name]=(s.st_dev,s.st_ino,s.st_size,s.st_mtime_ns,s.st_ctime_ns)
 need(len({v[:2] for v in result.values()})==2);return result
def lock():
 p=ROOT/'.deploy.lock';s=p.lstat();a=os.fstat(9);need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1 and s.st_size==0 and (s.st_dev,s.st_ino)==(a.st_dev,a.st_ino));fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
 fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
 try:
  try:fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
  except BlockingIOError:return
  need(False)
 finally:os.close(fd)
class Operator:
 def __init__(self):
  need(sys.platform=='linux' and os.geteuid()>0 and Path.cwd()==ROOT);directory(ROOT);directory(PRIVATE,0o700);lock()
  review=ROOT/'.discussion-controller-review-a4313';need(Path(__file__).resolve()==review/'operator-review.py');directory(review,0o700);raw=read(review/'manifest.json');need(sha(raw)==MANIFEST);self.m=json.loads(raw);need(self.m['baseRelease']==RELEASE)
  self.c=module(review/'transition-review.py','discussion_review_contract',CONTRACT)
  for stage,pins in ((OLD,self.m['oldSourceMap']),(NEW,self.m['newSourceMap'])):
   directory(stage,0o700)
   for name,h in {**pins,**EXTRA}.items():need(sha(read(stage/name,0o600 if name=='phara-deploy-identities.json' else None))==h)
  self.archives=self.stage_archives();self.old=self.host(OLD,self.m['oldSourceMap']);self.new=self.host(NEW,self.m['newSourceMap'])
  oldtarget=self.old.target();newtarget=self.new.target();need(oldtarget['sources']==self.m['oldSourceMap'] and newtarget['sources']==self.m['newSourceMap'] and oldtarget['image']==newtarget['image']==IMAGE)
  need(self.stage_archives()==self.archives)
  need(sha(read(ROOT/'.voice-regular.enabled',0o600))==VOICE)
  self.voice=self.old.read_voice();need(sha(self.voice)==VOICE)
 def stage_archives(self):
  actual={str(stage):archive_inputs(stage,read(stage/'phara-deploy-identities.json',0o600)) for stage in (OLD,NEW)}
  need(len({v[:2] for rows in actual.values() for v in rows.values()})==4);return actual
 def host(self,stage,pins):
  # Hash all importable stage inputs before any trusted code evaluation.
  return module(stage/'deploy/presence-private-managed-adapter.py','discussion_adapter_'+stage.name,pins['deploy/presence-private-managed-adapter.py']).Host(str(stage),RELEASE,ORIGIN,RECEIPT)
 def sources(self):return {p:sha(read(ROOT/p)) for p in self.m['oldSourceMap']}
 def flags(self,h,ident,value):
  fmt='{{range .Config.Env}}{{if or (eq (index (split . "=") 0) "'+KEY+'") (eq (index (split . "=") 0) "'+CHANNEL+'")}}{{println .}}{{end}}{{end}}'
  rows=[r for r in h.v.docker('container','inspect','--format',fmt,ident).stdout.decode('ascii').splitlines() if r]
  need(sorted(rows)==sorted([KEY+'='+value,CHANNEL+'=true']))
 def rendered(self,h,value,run=False):
  plan=h.t._compose_recreate_plan(RELEASE,str(ROOT),True);cmd=plan['commands'][1];need(cmd[0]=='/usr/bin/docker' and cmd[-1]=='messenger' and cmd[-11:]==['up','-d','--wait','--wait-timeout','90','--no-deps','--force-recreate','--no-build','--pull','never','messenger'])
  env=dict(h.v.DIRECT);env['PHARA_IMAGE']=plan['image'];env[CHANNEL]=h.v.channel_info_setting();env[KEY]=value;need(env[CHANNEL]=='true')
  if run:need(h.v.discussion_setting()==value)
  else:cmd=cmd[:cmd.index('up')]+['config','--format','json']
  p=subprocess.run(cmd,cwd=ROOT,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=170 if run else 60);need(p.returncode==0 and len(p.stdout)<=2097152 and len(p.stderr)<=2097152)
  if not run:return json.loads(p.stdout,object_pairs_hook=h.t.unique)
 def backup_status(self):
  for p,d in BACKUP_PINS.items():need(sha(read(ROOT/p))==d)
  # Run only existing reviewed status path; stdout/stderr are never exposed.
  cmd=['/bin/bash','-c','set -euo pipefail; source "$1"; messenger_mode; [[ "$MESSENGER_MODE" == enabled ]]; messenger_compose_setup; messenger_backup_run status','discussion-backup-status',str(OLD/'deploy/messenger-vps.sh')]
  p=subprocess.run(cmd,cwd=ROOT,env=self.old.v.DIRECT,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=180);need(p.returncode==0 and len(p.stdout)<=131072 and len(p.stderr)<=131072)
 def current_plan(self):
  lock();need(self.old.markers()==['enabled'] and not os.path.lexists(BACK) and self.sources()==self.m['oldSourceMap'])
  rawmarker=read(ENABLED,0o600);need(sha(rawmarker)==ORIGINAL_MARKER);old=self.old.inspect_current(already=True);need(old==strict(rawmarker) and old['image']==IMAGE);self.flags(self.old,old['anchors']['messenger']['id'],'false')
  raw=read(ENV,0o600,16384);desired=self.c.edit(raw);off=self.rendered(self.old,'false');on=self.rendered(self.new,'true');self.c.render_pair(off,on);self.backup_status()
  # Lock, marker, source and exact env bytes checked once more after backup status.
  lock();need(read(ENABLED,0o600)==rawmarker and self.sources()==self.m['oldSourceMap'] and read(ENV,0o600)==raw and self.old.read_voice()==self.voice)
  need(self.stage_archives()==self.archives)
  modes={p:stat.S_IMODE((ROOT/p).lstat().st_mode) for p in self.m['files']};need(all(v in (0o600,0o644,0o700,0o755) for v in modes.values()))
  return {'kind':'discussion-controller-and-feature-a4313-v1','release':RELEASE,'image':IMAGE,'receipt':RECEIPT,'manifest':MANIFEST,'old':old,'sourceModes':modes,'oldMarkerSHA':ORIGINAL_MARKER,'oldEnvSHA':sha(raw),'newEnvSHA':sha(desired),'renderOffSHA':sha(canonical(off)),'renderOnSHA':sha(canonical(on)),'backupStatusVerified':True,'archives':ARCHIVES}
 def protected(self,plan):
  need(read(TX,0o600)==canonical(plan));directory(BACK,0o700);need(read(BACK/'plan.json',0o600)==canonical(plan));orig=read(BACK/'env',0o600,16384);need(sha(orig)==plan['oldEnvSHA'] and sha(self.c.edit(orig))==plan['newEnvSHA']);need(sha(read(BACK/'old-marker',0o600))==plan['oldMarkerSHA']);
  for p in self.m['files']:need(sha(read(BACK/Path(p).name,0o600))==self.m['files'][p]['old'])
  return orig
 def write_backup(self,plan,raw):
  create(TX,canonical(plan));sync(ROOT);os.mkdir(BACK,0o700);sync(PRIVATE)
  create(BACK/'plan.json',canonical(plan));create(BACK/'env',raw);create(BACK/'old-marker',read(ENABLED,0o600))
  for p,v in self.m['files'].items():
   old=read(ROOT/p,plan['sourceModes'][p]);need(sha(old)==v['old']);create(BACK/Path(p).name,old)
  sync(BACK);need(self.protected(plan)==raw)
 def verify_actual(self,plan,value,require_new):
  lock();raw=self.protected(plan);need(self.sources()==self.m['newSourceMap'] and self.new.v.discussion_setting()==value and read(ENV,0o600)==(self.c.edit(raw) if value=='true' else raw))
  actual,e=self.new.collect(plan['old'],True,RELEASE);self.new.t.active_marker(self.new.t.canonical(actual),self.voice,actual,e,self.new.raw_env());self.c.reanchor(plan['old'],actual,self.m,True,require_new)
  self.flags(self.new,actual['anchors']['messenger']['id'],value);need(self.new.read_voice()==self.voice);self.new.render_guard(RELEASE,ROOT,actual);need(sha(canonical(self.rendered(self.new,value)))==plan['renderOnSHA' if value=='true' else 'renderOffSHA'])
  return actual
 def finish(self,plan,actual):
  # Marker may still be original or already exactly committed by a prior
  # interrupted cleanup. A different marker remains a sticky refusal.
  lock();raw=self.protected(plan);before=read(ENABLED,0o600);candidate=canonical(actual);need(sha(before)==plan['oldMarkerSHA'] or before==candidate)
  if before!=candidate:replace(ENABLED,before,candidate,0o600)
  need(read(ENABLED,0o600)==candidate and read(TX,0o600)==canonical(plan) and self.new.read_voice()==self.voice)
  # Exact files only. Any interrupted cleanup retains transition for manual
  # review; never offer automatic recovery based on a partial backup.
  expected={'plan.json':canonical(plan),'env':raw,'old-marker':canonical(plan['old'])}
  for p,v in self.m['files'].items():expected[Path(p).name]=read(OLD/p);need(sha(expected[Path(p).name])==v['old'])
  need(set(q.name for q in BACK.iterdir())==set(expected))
  for name,data in expected.items():remove(BACK/name,data)
  BACK.rmdir();sync(PRIVATE);remove(TX,canonical(plan));need(self.new.markers()==['enabled'] and read(ENABLED,0o600)==candidate)
 def activate(self,approval):
  plan=self.current_plan();need(sha(canonical(plan))==approval);raw=read(ENV,0o600);need(sha(raw)==plan['oldEnvSHA']);self.write_backup(plan,raw)
  for p,v in sorted(self.m['files'].items()):
   old=read(BACK/Path(p).name,0o600);new=read(NEW/p);need(sha(old)==v['old'] and sha(new)==v['new']);replace(ROOT/p,old,new,plan['sourceModes'][p])
  need(self.sources()==self.m['newSourceMap']);replace(ENV,raw,self.c.edit(raw),0o600)
  need(sha(canonical(self.rendered(self.new,'true')))==plan['renderOnSHA']);self.rendered(self.new,'true',run=True)
  self.finish(plan,self.verify_actual(plan,'true',True))
 def rollback(self,approval):
  lock();need(self.new.markers()==['enabled','transition']);plan=strict(read(TX,0o600));need(sha(canonical(plan))==approval and plan['kind']=='discussion-controller-and-feature-a4313-v1' and plan['release']==RELEASE and plan['image']==IMAGE and plan['receipt']==RECEIPT and plan['manifest']==MANIFEST and plan['oldMarkerSHA']==ORIGINAL_MARKER and plan['archives']==ARCHIVES)
  orig=self.protected(plan);current=read(ENV,0o600);need(current in (orig,self.c.edit(orig)));need(self.sources()==self.m['newSourceMap'])
  # Only independently healthy same-image state, complete source promotion,
  # exact original or known current re-anchored marker, never unknown state.
  value='true' if current!=orig else 'false';actual,e=self.new.collect(plan['old'],True,RELEASE);changed=actual['anchors']['messenger']['id']!=plan['old']['anchors']['messenger']['id'];self.c.reanchor(plan['old'],actual,self.m,True,changed);self.new.t.active_marker(canonical(actual),self.voice,actual,e,self.new.raw_env());self.flags(self.new,actual['anchors']['messenger']['id'],value);need(read(ENABLED,0o600)==canonical(plan['old']))
  if current!=orig:replace(ENV,current,orig,0o600)
  need(sha(canonical(self.rendered(self.new,'false')))==plan['renderOffSHA']);self.rendered(self.new,'false',run=True);final=self.verify_actual(plan,'false',True);self.c.reanchor(actual,final,self.m,False,True);self.finish(plan,final)
def main():
 need(len(sys.argv) in (2,3) and sys.argv[1] in ('inspect','activate','rollback'));action=sys.argv[1];op=Operator()
 if action=='inspect':need(len(sys.argv)==2);print('DISCUSSION_PLAN_SHA256',sha(canonical(op.current_plan())),flush=True)
 else:need(len(sys.argv)==3 and HEX.fullmatch(sys.argv[2]));getattr(op,action)(sys.argv[2]);print('DISCUSSION_'+action.upper()+'_VERIFIED',flush=True)
if __name__=='__main__':
 try:main()
 except Exception:sys.exit('DISCUSSION_OPERATOR_REFUSED_OR_INCOMPLETE; preserve state, no automatic retry')
