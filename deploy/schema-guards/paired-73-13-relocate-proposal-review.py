#!/usr/bin/env python3
"""Local-only exact proposal relocation after reserved archive-delta stage name
was safely refused. Does not rename, copy, load, or mutate any live stage.
Acceptance and pin-only binding stay byte-exact; only stagePath and derived
outer stage/root-bundle pins change. Preserve old proposal/root artifacts.
"""
import hashlib,json,pathlib,re,stat,sys
OLD='/opt/phara/.release.f6c53b2699c954a07766f23f8911dee7';NEW='/opt/phara/.release.reviewf6c53b2699c954a07766f23f8911dee7';A='951e70c62c97e857f53bdb93c568d137868283d3031cc45070ce7cfd2dbe4882';S='e84b9cf21679ef4dd09742bed8c71fc6da18faf3fd5f57a958bd2254bbc4c519';R='15077f9bada33a5a8f6cab94297edef4d2edf737e0390e73b5e13ae7fb9a9538';B='b798f63ef0d0459759562eb1af0eadfde0ae05460f1abd5d7a4ec61ca3241fbb'
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def unique(items):
 d={}
 for k,v in items:need(k not in d,'relocate-duplicate-json');d[k]=v
 return d
def js(b):return json.loads(b,object_pairs_hook=unique)
def read(p):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and 0<s.st_size<=1<<20,'relocate-regular');return p.read_bytes()
def relocate(araw,sraw,rraw,praw):
 need(sha(araw)==A and sha(sraw)==S and sha(rraw)==R,'relocate-old-proposal-pins');a=js(araw);m=js(sraw);r=js(rraw);p=js(praw);need(canon(a)==araw and canon(m)+b'\n'==sraw and canon(r)==rraw and canon(p)+b'\n'==praw and m['stagePath']==OLD and m['acceptancePin']==A and r['acceptanceSHA256']==A and r['stageManifestSHA256']==S and p['outerAcceptanceSHA256']==A and p['outerStageManifestSHA256']==S and p['outerRootBundleSHA256']==R and p['expectedBindingSHA256']==B and p['status']=='PROPOSED_ONLY_NOT_ADMITTED','relocate-exact-old');need(re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',NEW) and re.fullmatch(r'/opt/phara/\.release\.[a-f0-9]{32}',NEW) is None,'relocate-ordinary-stage-name');new={**m,'stagePath':NEW};nraw=canon(new)+b'\n';sp=sha(nraw);ri={**r,'stageManifestSHA256':sp};rr=canon(ri);rp=sha(rr);pn={**p,'outerStageManifestSHA256':sp,'outerRootBundleSHA256':rp};need(new['entries']==m['entries'] and ri['files']==r['files'] and pn['expectedBindingSHA256']==B,'relocate-only-stage-path');return araw,nraw,rr,canon(pn)+b'\n',pn

def main():
 root=pathlib.Path(__file__).resolve().parents[2];q=root/'.maintenance-artifact-quarantine'/'official-dfb9s17m';old=q/'final-proposal-NOT-ADMITTED';new=q/'final-proposal-relocated-NOT-ADMITTED';names=('acceptance.proposed.json','stage-manifest.proposed.json','root-bundle.proposed.json','external-pins.proposed.json');out=relocate(*(read(old/n) for n in names));new.mkdir(mode=0o700)
 for n,b in zip(names,out[:4]):
  with (new/n).open('xb') as f:f.write(b)
 print(canon(out[4]).decode('ascii'))
if __name__=='__main__':
 try:main()
 except (Refused,OSError,ValueError,TypeError,KeyError) as e:sys.exit('RELOCATE_PROPOSAL_REFUSED '+str(e) if isinstance(e,Refused) else 'RELOCATE_PROPOSAL_REFUSED bounded-input-error')
