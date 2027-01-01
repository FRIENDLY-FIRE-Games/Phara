#!/usr/bin/env python3
"""Pure project-local final proposal calculator. Requires real inactive stage
path and independently observed installed image IDs. Calculates exact canonical
acceptance/final manifest/root bundle external pins; writes only non-admitting
proposal JSONs. Does not write binding/outer executable, change any live file,
execute Docker/SSH, grant root trust, or open admission.
"""
import argparse,hashlib,json,pathlib,re,stat,sys
HEX=re.compile('[0-9a-f]{64}');IMAGE=re.compile('sha256:[0-9a-f]{64}');MAIN='715d5dff181c740ecda84d293f66adeda2c9697ca86329f542118f49dfdfc8bb';TREE='624d58ca86bc987b7cfb4c7b08e2fe138f2e792e27a17394aa977fcb77e7a8e9';DRIVER='915242025ce57dcea8309a8bb9c9d4914da4a5f80c714e5a577768f9b4f1c440';DRIVER_TREE='3262ce7bfaf97b353b4f6eb3c2c4caff8c85b6cee86561ee50246e9faf89d8a8';P='deploy/schema-guards/paired-73-13-';BIND=P+'operator-binding.py';CLOSED=b'REVIEWED_ACCEPTANCE_SHA256=None';ROOT_MODULES=('operator-binding','operator-stage-binding','operator-launch','operator-root-broker','operator-root-hold','operator-hold-review');RENDERED={'compose.yaml':'61f5d789692a19e34095051ca8bba8364d4f3a4b4a597c965140583cec554d94','compose.messenger.yaml':'6b333162dd723fc2822864d28e6e0932058fbb512725c9781ab71b7cdeeebda2'}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def unique(items):
 d={}
 for k,v in items:need(k not in d,'proposal-duplicate-json');d[k]=v
 return d
def js(b):need(type(b)is bytes and 0<len(b)<=1<<20,'proposal-json-size');return json.loads(b,object_pairs_hook=unique)
def file(p):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_nlink==1 and 0<s.st_size<=1<<20,'proposal-file');return p.read_bytes()
def one(b,old,new):need(b.count(old)==1,'proposal-render-anchor');return b.replace(old,new)
def render(base,messenger):
 base=one(base,b'\n  postgres:\n',b'\n  workspace-postgres:\n');base=one(base,b'      POSTGRES_USER: phara\n      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?Set POSTGRES_PASSWORD}\n',b'      POSTGRES_USER: phara_cluster_admin\n');base=one(base,b'      - postgres-data:/var/lib/postgresql/data\n',b'      - workspace-postgres-data-v2:/var/lib/postgresql/data\n    networks:\n      default:\n        aliases: [postgres]\n');base=one(base,b'      postgres:\n        condition: service_healthy\n',b'      workspace-postgres:\n        condition: service_healthy\n');base=one(base,b'  postgres-data:\n',b'  workspace-postgres-data-v2:\n    external: true\n    name: phara_workspace-postgres-data-v2\n');messenger=one(messenger,b'      postgres:\n        condition: service_healthy\n',b'      workspace-postgres:\n        condition: service_healthy\n');out={'compose.yaml':base,'compose.messenger.yaml':messenger};need({n:sha(b) for n,b in out.items()}==RENDERED,'proposal-exact-rendered-compose');return out

def propose(draft,acquisition,closed,receipt_raw,read_source,stage,app_id,backup_id,rendered):
 need(re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',stage) and all(IMAGE.fullmatch(x) for x in (app_id,backup_id)),'proposal-actual-stage-image-ids');need(draft['targetProductCommit']==MAIN and draft['targetProductTree']==TREE and draft['driverSourceCommit']==DRIVER and draft['driverSourceTree']==DRIVER_TREE and all(HEX.fullmatch(v['resultSHA256']) for v in draft['evidence'].values()),'proposal-review-proof-inventory');need(acquisition['status']=='local-only-verified-no-production' and acquisition['targetProductCommit']==MAIN and acquisition['targetProductTree']==TREE and closed['status']=='closed-local-stage-only' and closed['rootTrust']=='NOT_GRANTED' and closed['acceptancePin']=='None' and closed['targetProductCommit']==MAIN and closed['driverSourceCommit']==DRIVER and closed['driverSourceTree']==DRIVER_TREE and closed['targetReceiptSHA256']==acquisition['targetReceiptSHA256']==sha(receipt_raw) and closed['artifact']==acquisition['artifact'],'proposal-closed-acquisition-binding')
 r=js(receipt_raw);need(r['sourceSha']==MAIN and r['artifact']==acquisition['artifact'] and r['format']==2,'proposal-receipt');actual={'app':app_id,'backup':backup_id};images={}
 for k,id in actual.items():
  x=r['images'][k];ident=x['identity']['id'];manifest=x['manifest'];need(id in ({ident} if manifest is None else {ident,manifest['digest']}) and acquisition['images'][k]['configID']==ident and acquisition['images'][k]['archiveSHA256']==x['archiveSha256'],'proposal-installed-id-not-receipt');images[k]={'archiveSHA256':x['archiveSha256'],'configID':ident,'actualInstalledID':id}
 acceptance={**draft,'targetReceiptSHA256':sha(receipt_raw),'artifact':r['artifact'],'images':images};ap=sha(canon(acceptance));entries={n:dict(x) for n,x in closed['entries'].items()};need(len(entries)==127 and len(draft['driverFiles'])==34,'proposal-source-inventory')
 for name,h in draft['driverFiles'].items():need(entries[name]['sha256']==h and entries[name]['origin']=='driver-closed' and sha(read_source(name))==h,'proposal-driver-file-pin')
 prior=read_source(BIND);need(prior.count(CLOSED)==1,'proposal-binding-closed');opened=prior.replace(CLOSED,b"REVIEWED_ACCEPTANCE_SHA256='"+ap.encode('ascii')+b"'");entries[BIND].update(sha256=sha(opened),bytes=len(opened));rendered_bytes={}
 if rendered:
  rendered_bytes=render(read_source('compose.yaml'),read_source('compose.messenger.yaml'))
  for n,b in rendered_bytes.items():entries[n].update(sha256=sha(b),bytes=len(b))
 manifest={**closed,'status':'reviewed-inactive-stage','stagePath':stage,'composeTopology':'rendered-exact' if rendered else 'regular-exact','rootTrust':'EXTERNAL_ROOT_BUNDLE_REQUIRED','acceptancePin':ap,'entries':entries};sp=sha(canon(manifest)+b'\n');files={n+'.py':sha(opened) if n=='operator-binding' else draft['driverFiles'][P+n+'.py'] for n in ROOT_MODULES};files['binding.closed.py']=sha(prior);index={'format':1,'acceptanceSHA256':ap,'stageManifestSHA256':sp,'files':files};rp=sha(canon(index));return acceptance,manifest,index,{'status':'PROPOSED_ONLY_NOT_ADMITTED','outerAcceptanceSHA256':ap,'outerStageManifestSHA256':sp,'outerRootBundleSHA256':rp,'expectedBindingSHA256':sha(opened),'expectedBindingBytes':len(opened),'compose':{n:{'sha256':sha(b),'bytes':len(b)} for n,b in rendered_bytes.items()}}

def main():
 p=argparse.ArgumentParser(description=__doc__);p.add_argument('--acquisition',required=True);p.add_argument('--stage',required=True);p.add_argument('--app-id',required=True);p.add_argument('--backup-id',required=True);p.add_argument('--topology',choices=('regular','rendered'),required=True);a=p.parse_args()
 try:
  here=pathlib.Path(__file__).resolve().parents[2];q=pathlib.Path(a.acquisition).resolve(strict=True);need(q.parent==here/'.maintenance-artifact-quarantine' and re.fullmatch(r'official-[a-zA-Z0-9_]+',q.name),'proposal-local-acquisition-boundary');source=q/'source-stage';need(source.resolve()==source and source.is_dir(),'proposal-source-dir');draft=js(file(here/'docs/paired-73-13-acceptance-template.draft.json'));acq=js(file(q/'acquisition.json'));closed=js(file(q/'stage-manifest.closed.json'));receipt=file(q/'payload/phara-deploy-identities.json')
  def read(n):need(n in closed['entries'] and n.startswith(P) or n in ('compose.yaml','compose.messenger.yaml'),'proposal-source-name');b=file(source/n);need(sha(b)==closed['entries'][n]['sha256'],'proposal-source-sha');return b
  v=propose(draft,acq,closed,receipt,read,a.stage,a.app_id,a.backup_id,a.topology=='rendered');o=q/'final-proposal-NOT-ADMITTED';o.mkdir(mode=0o700)
  for name,raw in zip(('acceptance.proposed.json','stage-manifest.proposed.json','root-bundle.proposed.json','external-pins.proposed.json'),(canon(v[0]),canon(v[1])+b'\n',canon(v[2]),canon(v[3])+b'\n')):
   with (o/name).open('xb') as f:f.write(raw)
  print(canon(v[3]).decode('ascii'))
 except (Refused,OSError,ValueError,TypeError,KeyError) as e:sys.exit('FINAL_PROPOSAL_REFUSED '+str(e) if isinstance(e,Refused) else 'FINAL_PROPOSAL_REFUSED bounded-input-or-state-error')
if __name__=='__main__':main()
