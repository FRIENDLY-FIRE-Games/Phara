#!/usr/bin/env python3
"""Exact post-refusal read-only root diagnostic. Never launch/fork, lock,
install, delete, write, import mutable stage code, call Docker or driver.
Reports bounded phase/class/file/function/line and root scratch existence.
"""
import hashlib,json,os,pathlib,pwd,re,stat,sys,types
WRAPPER=pathlib.Path('/root/phara-paired-73-13-outer.py');WRAPPER_SHA='87e5a1c35aabf5a7e8300daa435219d6130a43fcf4fd3634ef5675c21572ee95';STAGE=pathlib.Path('/opt/phara/.release.f6c53b2699c954a07766f23f8911dee7');INPUT=pathlib.Path('/opt/phara/.paired-input-00558167a4b4ffecdd622b62f47d3c93');SCRATCH=pathlib.Path('/root/phara-paired-73-13-951e70c62c97e857f53bdb93');MAX=1<<20
phase='start'
def report(**k):print(json.dumps(k,sort_keys=True,separators=(',',':')),flush=True)
def need(ok,r):
 if not ok:raise RuntimeError(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def read_root(p):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==0 and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=MAX,'trusted-file-metadata');fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
 try:
  x=os.fstat(fd);need((x.st_dev,x.st_ino,x.st_size)==(s.st_dev,s.st_ino,s.st_size),'trusted-file-race');b=os.read(fd,s.st_size+1);need(len(b)==s.st_size,'trusted-file-size');return b
 finally:os.close(fd)
def diag():
 global phase
 need(sys.platform=='linux' and os.geteuid()==0 and sys.flags.isolated,'root-isolated-only');phase='scratch-existence';exists=os.path.lexists(SCRATCH);report(phase=phase,exists=exists)
 phase='wrapper-source';raw=read_root(WRAPPER);need(sha(raw)==WRAPPER_SHA,'exact-wrapper-sha');m=types.ModuleType('actual_verified_outer_readonly');m.__file__=str(WRAPPER);sys.modules[m.__name__]=m;exec(compile(raw,str(WRAPPER),'exec'),m.__dict__);m.gates();need(m.TRUST_PARENT==pathlib.Path('/root') and SCRATCH==m.TRUST_PARENT/(m.ROOT_PREFIX+m.REVIEWED_ROOT_ACCEPTANCE_SHA256[:24]),'scratch-path');report(phase=phase,status='PASS')
 phase='acceptance-and-manifest';owner=pwd.getpwnam('phara-deploy').pw_uid;a_raw=m.read_file(INPUT/'acceptance.json',owner);s_raw=m.read_file(INPUT/'stage-manifest.json',owner);a=m.acceptance_shape(a_raw);manifest=m.stage_shape(s_raw,STAGE,a);entries=manifest['entries'];report(phase=phase,status='PASS')
 phase='actual-stage-hashes';m.verify_stage(STAGE,owner,entries);report(phase=phase,status='PASS')
 def read_stage(n):
  need(m.safe(n) and n in entries and entries[n]['bytes']<=MAX,'stage-read-path');b=m.read_file(STAGE/n,owner,expected=entries[n]['bytes']);need(sha(b)==entries[n]['sha256'],'stage-read-sha');return b
 phase='exact-root-bundle-plan';members,index=m.root_bundle(a,read_stage);report(phase=phase,status='PASS')
 if not exists:report(phase='complete',status='ROOT_SCRATCH_ABSENT_BEFORE_COPY');return
 phase='root-scratch-inventory';m.exact_dir(SCRATCH,0);expected={**members,'root-bundle.json':m.canon(index),'acceptance.json':a_raw,'stage-manifest.json':s_raw};actual={n.name for n in SCRATCH.iterdir()};report(phase=phase,expectedCount=len(expected),actualCount=len(actual),exactNames=actual==set(expected));need(actual==set(expected),'scratch-incomplete-or-extra');
 for n,b in expected.items():need(read_root(SCRATCH/n)==b,'scratch-exact-bytes')
 report(phase=phase,status='PASS')
 phase='root-pure-acceptance-binding';mods={}
 for role,name in m.ROOT_MODULES.items():
  if role not in ('binding','stage_binding'):continue
  n=name+'.py';b=read_root(SCRATCH/n);need(sha(b)==index['files'][n],'scratch-root-module-pin');mods[role]=m.load_bytes(role,b,SCRATCH/n)
 proof=mods['stage_binding'].verify_acceptance(a,read_root(SCRATCH/'binding.closed.py'),read_stage,read_stage('phara-deploy-identities.json'));need(proof['acceptanceSHA256']==m.REVIEWED_ROOT_ACCEPTANCE_SHA256,'acceptance-proof');mods['binding'].acceptance_gate(a);report(phase=phase,status='PASS')
 phase='complete';report(phase=phase,status='ROOT_PRELAUNCH_READONLY_PASS',scratchExists=True,driverNotRun=True,lockNotTaken=True,writes=False)
def main():
 try:diag()
 except Exception as e:
  frames=[];tb=e.__traceback__
  while tb:
   f=tb.tb_frame;name=pathlib.Path(f.f_code.co_filename).name;func=f.f_code.co_name
   if re.fullmatch(r'[A-Za-z0-9_.-]{1,120}',name) and re.fullmatch(r'[A-Za-z0-9_<>]{1,80}',func):frames.append({'file':name,'function':func,'line':tb.tb_lineno})
   tb=tb.tb_next
  kind=type(e).__name__;report(phase=phase,status='READONLY_REFUSED',errorClass=kind if re.fullmatch(r'[A-Za-z0-9_]{1,80}',kind) else 'Other',frames=frames[-6:]);sys.exit(1)
if __name__=='__main__':main()
