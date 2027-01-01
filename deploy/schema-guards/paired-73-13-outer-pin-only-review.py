#!/usr/bin/env python3
"""Local-only outer source pin candidate generator. Requires independently
reviewed exact proposal JSON digest. Does not install, execute or upload the
candidate, alter the closed source, or grant production admission.
"""
import argparse,ast,hashlib,json,pathlib,re,stat,subprocess,sys
HEX=re.compile('[0-9a-f]{64}');SOURCE_COMMIT='82bae4f0319e60811cc0bb3c66ecadb58b1283297fe5c11a46bcc4c6380ddc13';SOURCE_PATH='deploy/schema-guards/paired-73-13-outer-root-review.py';SOURCE_SHA='1df526a62d8f4c937ade8fe32ded0dd63557c454e5791ad1b596086cafb69e17';KEYS={'REVIEWED_ROOT_ACCEPTANCE_SHA256':'outerAcceptanceSHA256','REVIEWED_STAGE_MANIFEST_SHA256':'outerStageManifestSHA256','REVIEWED_ROOT_BUNDLE_SHA256':'outerRootBundleSHA256'}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def unique(items):
 d={}
 for k,v in items:need(k not in d,'pin-duplicate-json');d[k]=v
 return d
def js(b):need(type(b)is bytes and 0<len(b)<=1<<20,'pin-input-size');return json.loads(b,object_pairs_hook=unique)
def file(p):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_nlink==1 and 0<s.st_size<=1<<20,'pin-regular-file');return p.read_bytes()
def verify_proposal(praw,araw,mraw,rraw,expected):
 need(HEX.fullmatch(expected) and sha(praw)==expected,'pin-external-proposal-sha');p=js(praw);a=js(araw);m=js(mraw);r=js(rraw);need(canon(p)+b'\n'==praw and canon(a)==araw and canon(m)+b'\n'==mraw and canon(r)==rraw and p['status']=='PROPOSED_ONLY_NOT_ADMITTED','pin-canonical-proposal');need(all(type(p[k])is str and HEX.fullmatch(p[k]) for k in KEYS.values()) and sha(araw)==p['outerAcceptanceSHA256']==m['acceptancePin']==r['acceptanceSHA256'] and sha(mraw)==p['outerStageManifestSHA256']==r['stageManifestSHA256'] and sha(rraw)==p['outerRootBundleSHA256'] and m['rootTrust']=='EXTERNAL_ROOT_BUNDLE_REQUIRED','pin-proposal-boundary');return p

def pin_only(source,p):
 need(sha(source)==SOURCE_SHA,'pin-reviewed-outer-source');out=source
 for k,v in KEYS.items():
  old=(k+'=None').encode('ascii');new=(k+"='"+p[v]+"'").encode('ascii');need(out.count(old)==1 and HEX.fullmatch(p[v]),'pin-source-occurrence');out=out.replace(old,new)
 recovered=out
 for k,v in KEYS.items():
  new=(k+"='"+p[v]+"'").encode('ascii');old=(k+'=None').encode('ascii');need(recovered.count(new)==1,'pin-reverse-occurrence');recovered=recovered.replace(new,old)
 need(recovered==source and len(out)-len(source)==3*(66-4),'pin-only-reverse-delta');ast.parse(out);return out

def main():
 p=argparse.ArgumentParser(description=__doc__);p.add_argument('--proposal',required=True);p.add_argument('--proposal-pins-sha',required=True);a=p.parse_args()
 try:
  root=pathlib.Path(__file__).resolve().parents[2];q=pathlib.Path(a.proposal).resolve(strict=True);need(q.name=='final-proposal-relocated-NOT-ADMITTED' and q.parent.parent==root/'.maintenance-artifact-quarantine' and re.fullmatch(r'official-[A-Za-z0-9_]+',q.parent.name),'pin-project-local-boundary');proposal=verify_proposal(file(q/'external-pins.proposed.json'),file(q/'acceptance.proposed.json'),file(q/'stage-manifest.proposed.json'),file(q/'root-bundle.proposed.json'),a.proposal_pins_sha);source=subprocess.check_output(['git','-c','safe.directory='+root.as_posix(),'-C',str(root),'show',SOURCE_COMMIT+':'+SOURCE_PATH],stderr=subprocess.DEVNULL,timeout=30);out=pin_only(source,proposal);dest=q/'outer-pin-only.approvalwait1.PROPOSED.py'
  with dest.open('xb') as f:f.write(out)
  print(canon({'status':'LOCAL_OUTER_CANDIDATE_NOT_INSTALLED_OR_EXECUTED','sourceCommit':SOURCE_COMMIT,'sourceSHA256':SOURCE_SHA,'candidateSHA256':sha(out),'candidateBytes':len(out),'exactReplacements':3}).decode('ascii'))
 except (Refused,OSError,ValueError,TypeError,KeyError,subprocess.SubprocessError) as e:sys.exit('OUTER_PIN_PROPOSAL_REFUSED '+str(e) if isinstance(e,Refused) else 'OUTER_PIN_PROPOSAL_REFUSED bounded-input-or-state-error')
if __name__=='__main__':main()
