"""Exact old to target backup-helper promotion after proven target catalogue.
Retain original bytes, promote known staged helpers only; no runtime starts.
No CLI/no real execution from import.
"""
import hashlib,json,os,pathlib,secrets,stat
ROOT=pathlib.Path('/opt/phara');TARGET={'workspace':73,'messenger':13}
GROUPS={'workspace':{'backup.py':'workspace-backup-common.py','messenger-backup.py':'workspace-backup-storage.py','workspace-local-backup.py':'workspace-local-backup.py'},'messenger':{'backup.py':'messenger-backup-common.py','messenger-backup.py':'messenger-backup.py'}};FILES=tuple(sorted({n for names in GROUPS.values() for n in names.values()}));STAGE_NAMES={n:logical for names in GROUPS.values() for logical,n in names.items()}
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def stacks(files):need(set(files)==set(FILES),'helper-file-inventory');return {k:sha(canonical({logical:sha(files[name]) for logical,name in names.items()})) for k,names in GROUPS.items()}
class SecureIO:
    def __init__(self,preflight,approval):self.p=preflight;self.io=preflight.promotion.SecurePromotionIO(preflight,approval);self.owner=os.geteuid();self.p.host.lock()
    def current(self,n):need(n in FILES,'helper-fixed-name');return self.p.read_source(ROOT/'deploy'/n)
    def source(self,n):need(n in FILES,'helper-fixed-name');return self.p.read_source(self.p.stage/'deploy'/STAGE_NAMES[n])
    def retain(self,n,raw):
        need(n in FILES,'helper-fixed-name');p=self.io.retained/(n+'-'+sha(raw));need(not os.path.lexists(p),'helper-retained-collision');self.io.write_new(p,raw,0o400);self.io.sync(self.io.retained)
    def replace(self,n,expected,raw):
        self.p.host.lock();need(n in FILES and self.current(n)==expected,'helper-replace-drift');p=ROOT/'deploy'/n;s=p.lstat();mode=stat.S_IMODE(s.st_mode);parent=p.parent.lstat();need(mode in (0o600,0o644,0o700,0o755) and p.parent.resolve(strict=True)==p.parent and stat.S_ISDIR(parent.st_mode) and parent.st_uid==self.owner and not parent.st_mode&0o022,'helper-replace-metadata');tmp=p.parent/('.paired-helper-write-'+secrets.token_hex(16));self.io.write_new(tmp,raw,mode)
        try:need(self.current(n)==expected,'helper-replace-race');os.replace(tmp,p);self.io.sync(p.parent)
        finally:
            if os.path.lexists(tmp):tmp.unlink();self.io.sync(p.parent)
        need(self.current(n)==raw,'helper-replace-readback')
def promote(journal,r,preflight,io,approved_sha):
    journal.exact(r);preflight.host.lock();need(r['phase']=='target-schema-verified' and r['sqlStarted'] is True and r['targetVerified'] is True and r['prepoint'] and not r['postpoint'],'helper-promotion-phase');proof=preflight.stopped_evidence(r,'targetChecks',TARGET);need(proof['barrier'] is True and proof['exactCatalogue'] is True,'helper-target-catalogue')
    old={n:io.current(n) for n in FILES};new={n:io.source(n) for n in FILES};pins=preflight.manifest['backupStacks'];need(stacks(old)==pins['old'] and stacks(new)==pins['target'] and preflight.verify_backup_helpers('old')==pins['old'],'helper-stack-source-drift')
    approval={'combinedApprovalSHA256':r['approvalSHA256'],'targetRelease':r['approved']['plan']['targetRelease'],'artifactSHA256':r['approved']['artifactSHA256'],'oldStacks':pins['old'],'targetStacks':pins['target'],'prepointSHA256':r['prepoint']['pairSHA256'],'preRestoreSHA256':r['prepoint']['restoreSHA256']};need(sha(canonical(approval))==approved_sha,'helper-promotion-approval')
    n=journal.update(r,'target-helpers-promoting',helperPromotionSHA256=approved_sha)
    for name in FILES:io.retain(name,old[name])
    for name in FILES:
        journal.exact(n)
        if old[name]!=new[name]:io.replace(name,old[name],new[name])
    need(stacks({name:io.current(name) for name in FILES})==pins['target'] and preflight.verify_backup_helpers('target')==pins['target'],'helper-promoted-stack-drift');return journal.update(n,'target-schema-verified',targetHelperStacksSHA256=sha(canonical(pins['target'])))
def promote_verified(journal,r,preflight,approved_sha):return promote(journal,r,preflight,SecureIO(preflight,r['approvalSHA256']),approved_sha)
