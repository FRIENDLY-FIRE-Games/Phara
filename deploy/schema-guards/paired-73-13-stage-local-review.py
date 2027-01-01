#!/usr/bin/env python3
"""Create closed, project-local source stage manifest from exact Git blobs and
existing acquisition payload. No second large download, image copy, SSH,
production upload, root trust, activation, or acceptance pin.
"""
import argparse,ast,hashlib,json,os,pathlib,re,stat,subprocess,sys
MAIN='715d5dff181c740ecda84d293f66adeda2c9697ca86329f542118f49dfdfc8bb';TREE='624d58ca86bc987b7cfb4c7b08e2fe138f2e792e27a17394aa977fcb77e7a8e9';DRIVER='915242025ce57dcea8309a8bb9c9d4914da4a5f80c714e5a577768f9b4f1c440';DRIVER_TREE='3262ce7bfaf97b353b4f6eb3c2c4caff8c85b6cee86561ee50246e9faf89d8a8';P='deploy/schema-guards/paired-73-13-';STAGE=P+'operator-stage-binding.py';BIND=P+'operator-binding.py';CLOSED=b'REVIEWED_ACCEPTANCE_SHA256=None';HEX=re.compile('[0-9a-f]{64}');MAX=1<<20;ARCHIVE_MAX=1<<30
BASE=set('''compose.yaml deploy/Caddyfile deploy/vps.sh deploy/prune-phara-images.py deploy/verify-deploy-images.py compose.messenger.yaml deploy/workspace-postgres-topology.py deploy/Caddyfile.messenger deploy/provision-platform.sh deploy/verify-platform.sh deploy/provision-messenger.sh deploy/messenger-vps.sh deploy/voice-pilot-guard.sh compose.voice-regular-direct.yaml compose.presence-private.review.yaml deploy/presence-private-managed-contract.py deploy/presence-private-managed-transition.py deploy/presence-private-managed-adapter.py deploy/voice-regular-managed-executor.py deploy/voice-regular-managed-contract.py deploy/voice-regular-ddns-runtime.py deploy/release-schema-gate.py deploy/schema-backup-receipt.py deploy/schema-maintenance-registry.py deploy/schema-maintenance-source.py deploy/schema-maintenance-runner.py deploy/release-schema-transition-review.py .env.messenger.example deploy/backup.py deploy/messenger-backup.py deploy/messenger-backup.compose.yaml deploy/messenger-backup.env.example deploy/workspace-local-backup.py deploy/workspace-local-backup.compose.yaml deploy/systemd/phara-messenger-backup.service deploy/systemd/phara-messenger-backup.timer deploy/systemd/phara-messenger-backup-status.service deploy/systemd/phara-messenger-backup-status.timer'''.split())
PAYLOAD={'phara-image.tar.gz':'app','phara-backup-image.tar.gz':'backup','phara-deploy-identities.json':None}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def canonical(v):return (json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True)+'\n').encode('ascii')
def unique(items):
 d={}
 for k,v in items:need(k not in d,'duplicate-json');d[k]=v
 return d
def js(raw):need(type(raw)is bytes and 0<len(raw)<=MAX,'json-size');return json.loads(raw,object_pairs_hook=unique)
def safe(n):
 return type(n)is str and 0<len(n)<=240 and (n in BASE or re.fullmatch(r'internal/(?:schema[0-9]+/sql/|messenger/migrations/|workspace/migrations/)[a-zA-Z0-9_.-]+\.(?:sql|query)',n) or re.fullmatch(r'internal/(?:schema[0-9]+|messenger|presence)/[a-zA-Z0-9_]+\.go',n) or re.fullmatch(r'cmd/phara/migrations/[0-9]{3}_[a-z0-9_]+\.sql',n) or re.fullmatch(r'deploy/schema-guards/m[0-9]+(?:-m[0-9]+){1,2}-backup-compatibility\.json',n) or re.fullmatch(r'deploy/schema-guards/paired-73-13-(?:[a-z0-9-]+(?:\.py|\.json|\.compose\.yaml)|promoted-controller/(?:release-schema-gate\.py|presence-private-managed-transition\.py|voice-regular-managed-executor\.py|messenger-vps\.sh))',n)) is not None
class Git:
 def __init__(self,root):self.root=root;self.cmd=['git','-c','safe.directory='+root.as_posix(),'-C',str(root)];need(self.run('rev-parse','--show-toplevel').decode().strip().replace('\\','/').lower()==root.as_posix().lower(),'git-project-boundary')
 def run(self,*args):
  b=subprocess.check_output(self.cmd+list(args),stdin=subprocess.DEVNULL,stderr=subprocess.DEVNULL,timeout=30);need(0<len(b)<=MAX,'git-output-size');return b
 def tree(self,commit,pin):need(self.run('rev-parse',commit+'^{tree}').decode().strip()==pin,'git-tree')
 def blob(self,commit,n):
  need(safe(n),'unsafe-source-path');raw=self.run('ls-tree','-z',commit,'--',n);parts=raw.split(b'\0');need(len(parts)==2 and parts[1]==b'','git-single-blob');header,path=parts[0].split(b'\t');mode,kind,oid=header.decode().split();need(mode in ('100644','100755') and kind=='blob' and HEX.fullmatch(oid) and path.decode()==n,'git-regular-blob');b=self.run('cat-file','blob',oid);need(len(b)<=MAX,'source-size');return b,mode

def literals(raw,var):
 vals=[]
 for n in ast.parse(raw).body:
  if isinstance(n,ast.Assign) and [x.id for x in n.targets if isinstance(x,ast.Name)]==[var]:vals.append(ast.literal_eval(n.value))
  elif isinstance(n,ast.AugAssign) and isinstance(n.target,ast.Name) and n.target.id==var and isinstance(n.op,ast.Add):vals.append(ast.literal_eval(n.value))
 need(bool(vals),'literal-source-inventory');return vals

def registry_pins(raw):
 result={}
 def add(n,h):need(safe(n) and type(h)is str and HEX.fullmatch(h) and (n not in result or result[n]==h),'registry-pin');result[n]=h
 for group in literals(raw,'REGISTERED_TRANSITIONS'):
  for entry in group:
   for s in entry['steps']:add(s['sqlPath'],s['sqlSHA256']);add(s['backupCompatibilityPath'],s['backupCompatibilitySHA256'])
   for key in ('oldChecks','targetChecks'):
    for c in entry[key]:add(c['queryPath'],c['querySHA256'])
 return result

def plan(g):
 g.tree(MAIN,TREE);g.tree(DRIVER,DRIVER_TREE);driver_names=literals(g.blob(DRIVER,STAGE)[0],'REQUIRED')[0];need(type(driver_names)is list and len(driver_names)==len(set(driver_names))==34 and STAGE in driver_names and BIND in driver_names and all(safe(n) and n.startswith(P) for n in driver_names),'driver-inventory')
 contract=js(g.blob(DRIVER,P+'maintenance-review.json')[0]);pins=js(g.blob(DRIVER,P+'old-controller-pins.json')[0]);need(len(contract['files'])==33 and len(pins['files'])==17,'contract-inventory');ordinary=registry_pins(g.blob(MAIN,'deploy/schema-maintenance-registry.py')[0]);union=BASE|set(contract['files'])|set(pins['files'])|set(ordinary);need(not union.intersection(driver_names),'product-driver-collision')
 result={}
 for n in sorted(union):
  b,mode=g.blob(MAIN,n);h=sha(b)
  for mapping in (ordinary,contract['files'],pins['files']):
   if n in mapping and n!='compose.messenger.yaml':need(h==mapping[n],'product-source-pin')
  if n=='compose.messenger.yaml':
   line=b'      PHARA_MESSENGER_DISCUSSIONS_ENABLED: ${PHARA_MESSENGER_DISCUSSIONS_ENABLED:-false}\n';need(b.count(line)==1 and h=='8f656af54bb226f0fe348a6355c4dc7fad091c0ccf9788aff9b2cf6bf365789d' and sha(b.replace(line,b''))==pins['files'][n],'target-regular-compose-pin')
  result[n]=(b,mode,'product')
 for n in sorted(driver_names):
  b,mode=g.blob(DRIVER,n);need(n!=BIND or b.count(CLOSED)==1,'closed-driver-binding');result[n]=(b,mode,'driver-closed')
 return result

def regular(path,limit):
 s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and not path.is_symlink() and s.st_nlink==1 and 0<s.st_size<=limit,'payload-regular');return s.st_size
def filehash(path,limit):
 size=regular(path,limit);h=hashlib.sha256();n=0
 with path.open('rb') as f:
  while chunk:=f.read(1<<20):n+=len(chunk);need(n<=size,'payload-size-drift');h.update(chunk)
 need(n==size,'payload-size-drift');return h.hexdigest(),size

def create(root,acq):
 parent=root/'.maintenance-artifact-quarantine';need(parent.resolve()==parent and acq.parent==parent and re.fullmatch(r'official-[a-zA-Z0-9_]+',acq.name) and acq.resolve()==acq and acq.is_dir(),'acquisition-local-boundary');metadata=acq/'acquisition.json';regular(metadata,MAX);a=js(metadata.read_bytes());need(a['status']=='local-only-verified-no-production' and a['targetProductCommit']==MAIN and a['targetProductTree']==TREE and a['artifact']=={'run':'53123952134','buildAttempt':'1','id':'18393874832','sha256':'fff3095e62a3f0e35cb044416466b869242584a4b36aba99e811713f75d4c4c8'} and a['receiptArtifact']=={'id':18395436622,'sha256':'7e8decdb3e657a39c20d3af1fe0e29d6c1fb56232f88831461b5e6ad1eb0098e'} and a['receiptAnchor'] in ('summary-sha','authenticated-zip-pair-and-independent-rederive'),'acquisition-provenance')
 payload=acq/'payload';need(payload.resolve()==payload and payload.is_dir() and {x.name for x in payload.iterdir()}==set(PAYLOAD),'payload-inventory');entries={};total=0
 for n,k in PAYLOAD.items():
  h,size=filehash(payload/n,MAX if k is None else ARCHIVE_MAX);expected=a['targetReceiptSHA256'] if k is None else a['images'][k]['archiveSHA256'];need(h==expected,'acquisition-payload-pin');entries[n]={'sha256':h,'bytes':size,'mode':'0600','origin':'official-payload','local':'payload/'+n};total+=size
 need(total<=ARCHIVE_MAX+MAX,'payload-total');receipt=js((payload/'phara-deploy-identities.json').read_bytes());need(receipt['sourceSha']==MAIN and receipt['artifact']==a['artifact'] and all(receipt['images'][k]['archiveSha256']==a['images'][k]['archiveSHA256'] and receipt['images'][k]['identity']['id']==a['images'][k]['configID'] for k in ('app','backup')),'receipt-binding')
 g=Git(root);sources=plan(g);out=acq/'source-stage';need(not os.path.lexists(out),'source-stage-exists');out.mkdir(mode=0o700)
 for n,(b,mode,kind) in sources.items():
  p=out.joinpath(*n.split('/'));p.parent.mkdir(parents=True,exist_ok=True,mode=0o700);need(p.resolve()==p and p.is_relative_to(out),'source-stage-boundary')
  with p.open('xb') as f:f.write(b);f.flush();os.fsync(f.fileno())
  entries[n]={'sha256':sha(b),'bytes':len(b),'mode':'0700' if mode=='100755' else '0600','origin':kind,'local':'source-stage/'+n}
 manifest={'format':1,'status':'closed-local-stage-only','targetProductCommit':MAIN,'targetProductTree':TREE,'driverSourceCommit':DRIVER,'driverSourceTree':DRIVER_TREE,'targetReceiptSHA256':a['targetReceiptSHA256'],'artifact':a['artifact'],'entries':entries,'rootTrust':'NOT_GRANTED','composeTopology':'regular-source; separate reviewed deterministic rendered stage pin when host requires it','acceptancePin':'None'};raw=canonical(manifest);m=acq/'stage-manifest.closed.json'
 with m.open('xb') as f:f.write(raw);f.flush();os.fsync(f.fileno())
 print(json.dumps({'status':manifest['status'],'sourceFiles':len(sources),'driverFiles':sum(x[2]=='driver-closed' for x in sources.values()),'payloadFiles':len(PAYLOAD),'stageManifestSHA256':sha(raw),'rootTrust':manifest['rootTrust']},sort_keys=True));return manifest

def main():
 p=argparse.ArgumentParser(description=__doc__);p.add_argument('--project',required=True);p.add_argument('--acquisition',required=True);a=p.parse_args()
 try:create(pathlib.Path(a.project).resolve(strict=True),pathlib.Path(a.acquisition).resolve(strict=True))
 except (Refused,OSError,ValueError,TypeError,KeyError,subprocess.SubprocessError) as e:sys.exit('LOCAL_STAGE_REFUSED '+str(e) if isinstance(e,Refused) else 'LOCAL_STAGE_REFUSED bounded-input-or-tool-error')
if __name__=='__main__':main()
