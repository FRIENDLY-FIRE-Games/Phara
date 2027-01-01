"""Durable exact pair receipt binding over actual authenticated helper output.
No CLI or live action. Existing real restore provisioning and SecureStore
approval remain separate requirements, never reconstruct synthetic receipts.
"""
import hashlib,json,os,pathlib,re,stat,time
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');POINT=re.compile('[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}')
SCHEMAS={'old':{'workspace':72,'messenger':11},'target':{'workspace':74,'messenger':13}};KINDS=('workspace','messenger')
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def unique(items):
    v={}
    for k,x in items:need(k not in v,'receipt-duplicate-key');v[k]=x
    return v
def strict(raw):
    need(type(raw) is bytes and 0<len(raw)<=65536 and raw.endswith(b'\n'),'receipt-output-boundary');v=json.loads(raw,object_pairs_hook=unique);need(canonical(v)+b'\n'==raw,'receipt-canonical-output');return v
class DurableReceipts:
    def __init__(self,preflight,journal,record):
        self.p=preflight;self.j=journal;self.j.exact(record);self.p.host.lock();self.owner=os.geteuid();need(self.owner>0 and pathlib.Path.cwd()==ROOT and ROOT.resolve(strict=True)==ROOT and HEX.fullmatch(record['approvalSHA256']),'receipt-host-lock')
        self.path=ROOT/'.schema-maintenance'/('paired-'+record['approvalSHA256'])/'verified-receipts';self.check_dir()
    def check_dir(self):
        self.p.host.lock()
        for p in (ROOT/'.schema-maintenance',self.path.parent,self.path):
            s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and s.st_uid==self.owner and stat.S_IMODE(s.st_mode)==0o700,'receipt-owned-directory')
        s=self.path.lstat();return (s.st_dev,s.st_ino)
    def read(self,name):
        need(name in ('old.json','target.json'),'receipt-file-name');self.check_dir();p=self.path/name;s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==self.owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600 and 0<s.st_size<=65536,'receipt-file-metadata');fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
        try:
            a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'receipt-file-race');raw=os.read(fd,s.st_size+1);need(len(raw)==s.st_size,'receipt-file-size');return strict(raw)
        finally:os.close(fd)
    def write(self,name,value):
        need(name in ('old.json','target.json'),'receipt-file-name');inode=self.check_dir();raw=canonical(value)+b'\n';need(len(raw)<=65536,'receipt-file-size');p=self.path/name;fd=os.open(p,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
        try:
            os.fchmod(fd,0o600)
            with os.fdopen(fd,'wb',closefd=False) as f:f.write(raw);f.flush();os.fsync(f.fileno())
        finally:os.close(fd)
        d=os.open(self.path,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
        try:os.fsync(d)
        finally:os.close(d)
        need(self.check_dir()==inode and self.read(name)==value,'receipt-durable-readback')
def capture_binding(record,which,captured):
    need(which in SCHEMAS and type(captured) is dict and set(captured)=={'which','combinedApprovalSHA256','backupImages','status','cipherStores','captureWindow','recipientApprovalSHA256'} and captured['recipientApprovalSHA256']==record.get('recipientApprovalSHA256') and type(captured['recipientApprovalSHA256']) is str and HEX.fullmatch(captured['recipientApprovalSHA256']) and captured['which']==which and captured['combinedApprovalSHA256']==record['approvalSHA256'] and set(captured['status'])==set(captured['cipherStores'])==set(captured['backupImages'])==set(KINDS),'capture-binding')
    for k in KINDS:
        s=captured['status'][k];d=captured['cipherStores'][k];need(type(d) is dict and set(d)=={'device','inode','point'} and type(d['device']) is int and type(d['inode']) is int and d['inode']>0 and d['point']==s['point'] and POINT.fullmatch(s['point']) and s['schema']==SCHEMAS[which][k] and s['scopeSHA256']==record['approved']['plan']['scopeSHA256'],'capture-store-scope')
    return sha(canonical(captured))
def observe_restore(preflight,journal,record,which,captured,kind,isolated):
    """Consume actual helper's bounded stdout after exact owned project check.
    `isolated` is future reviewed provisioning driver; it must return raw helper
    output only after actual fixed image/DB/network/mount/source inode checks.
    Never set isolatedRestoreVerified here. Never read credentials.
    """
    journal.exact(record);capture_binding(record,which,captured);need(kind in KINDS,'restore-kind');phase='writers-stopped' if which=='old' else 'target-schema-verified';need(record['phase']==phase and record['sqlStarted'] is (which=='target'),'restore-sticky-phase')
    checks='oldChecks' if which=='old' else 'targetChecks';preflight.stopped_evidence(record,checks,SCHEMAS[which]);expected=captured['status'][kind];store=captured['cipherStores'][kind]
    # No raw user-supplied receipt; this callback is bound to an exact already
    # created isolated project and runs the existing authenticated helper once.
    raw=isolated.run_authenticated_restore(record,which,kind,expected,store,captured['backupImages'][kind]);actual=strict(raw)
    fields=set(expected)|{'isolatedRestoreVerified','restoreProjectSHA256','verifiedAt'};need(set(actual)==fields and all(actual[k]==v for k,v in expected.items()) and actual['isolatedRestoreVerified'] is True and HEX.fullmatch(actual['restoreProjectSHA256']) and type(actual['verifiedAt']) is int,'actual-restore-receipt-binding')
    project=isolated.project(record,which,kind);need(type(project) is str and re.fullmatch('phara-'+kind+'-restore-[a-z0-9]{6,32}',project) and sha(project.encode('ascii'))==actual['restoreProjectSHA256'],'actual-restore-project-binding')
    isolated.verify_restored_and_cleanup(record,which,kind,actual)
    # Independently observe exact project resources after cleanup, no caller
    # cleanup boolean. Unknown leftovers leave the maintenance marker sticky.
    label='label=com.docker.compose.project='+project
    for command in (('container','ls','--all','--quiet','--filter',label),('network','ls','--quiet','--filter',label),('volume','ls','--quiet','--filter',label)):
        need(preflight.runner.docker(*command,timeout=30)==b'','isolated-restore-cleanup-incomplete')
    preflight.stopped_evidence(record,checks,SCHEMAS[which]);return actual
def capture_independent_pair(preflight,journal,record,which,captured,isolated,receipt_store):
    journal.exact(record);capture_pin=capture_binding(record,which,captured)
    # A caller cannot provide restored receipts. Obtain each actual helper's
    # authenticated output with exact project binding and direct cleanup check.
    restored={k:observe_restore(preflight,journal,record,which,captured,k,isolated) for k in KINDS}
    checks='oldChecks' if which=='old' else 'targetChecks';preflight.stopped_evidence(record,checks,SCHEMAS[which]);now=int(time.time());barrier=record['barrierAt'] if which=='old' else record['targetAt'];pair=preflight.contract.pair(preflight.manifest,which,captured['status'],restored,record['approved']['plan']['scopeSHA256'],barrier,now)
    value={'capture':captured,'captureSHA256':capture_pin,'restored':restored,'pairSHA256':pair[0],'restoreSHA256':pair[1],'approvalSHA256':record['approvalSHA256']};name=which+'.json';receipt_store.write(name,value);need(receipt_store.read(name)==value,'pair-durable-binding')
    return {'pairSHA256':pair[0],'restoreSHA256':pair[1],'approvalSHA256':sha(canonical({'combinedApprovalSHA256':record['approvalSHA256'],'pairSHA256':pair[0],'restoreSHA256':pair[1]}))}
def bind_pair_from_store(preflight,journal,record,which,receipt_store,approved_sha=None):
    journal.exact(record);need(which in SCHEMAS,'receipt-side');value=receipt_store.read(which+'.json');need(set(value)=={'capture','captureSHA256','restored','pairSHA256','restoreSHA256','approvalSHA256'} and value['approvalSHA256']==record['approvalSHA256'] and capture_binding(record,which,value['capture'])==value['captureSHA256'],'durable-receipt-scope');captured=value['capture'];restored=value['restored'];checks='oldChecks' if which=='old' else 'targetChecks';proof=preflight.stopped_evidence(record,checks,SCHEMAS[which]);now=int(time.time());barrier=record['barrierAt'] if which=='old' else record['targetAt'];pair=preflight.contract.pair(preflight.manifest,which,captured['status'],restored,record['approved']['plan']['scopeSHA256'],barrier,now);need(pair==(value['pairSHA256'],value['restoreSHA256']),'durable-receipt-digest')
    # Existing gate requires explicit exact prepoint approval from operator;
    # do not manufacture or infer this from synthetic receipt hashes.
    if which=='old':return journal.bind_prepoint(record,preflight.contract,preflight.manifest,captured['status'],restored,now,approved_sha,True,proof['barrier'])
    return journal.bind_postpoint(record,preflight.contract,preflight.manifest,captured['status'],restored,now,True,proof['barrier'])
