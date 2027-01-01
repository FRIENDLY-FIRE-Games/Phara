"""Exact additive OFF Compose source promotion after old render re-observed.
No CLI or activation; one known file only, under original FD9 sticky journal.
"""
import hashlib,json,os,pathlib,secrets,stat
ROOT=pathlib.Path('/opt/phara');NAME='compose.messenger.yaml';NAMES=('compose.yaml',NAME)
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
class SecureComposeIO:
    def __init__(self,preflight,approval):
        self.p=preflight;self.io=preflight.promotion.SecurePromotionIO(preflight,approval);self.owner=os.geteuid();self.p.host.lock()
    def current(self,name):
        self.p.host.lock();need(name in NAMES,'compose-name');return self.p.read_source(ROOT/name)
    def source(self,name):
        self.p.host.lock();need(name in NAMES,'compose-name');return self.p.read_source(self.p.stage/name)
    def retain(self,raw):
        self.p.host.lock();p=self.io.retained/(NAME+'-'+sha(raw));need(not os.path.lexists(p),'compose-retained-collision');self.io.write_new(p,raw,0o400);self.io.sync(self.io.retained)
    def replace(self,expected,raw):
        self.p.host.lock();p=ROOT/NAME;need(self.current(NAME)==expected,'compose-replace-drift');s=p.lstat();mode=stat.S_IMODE(s.st_mode);parent=p.parent.lstat();need(mode in (0o600,0o644) and p.parent.resolve(strict=True)==p.parent and stat.S_ISDIR(parent.st_mode) and parent.st_uid==self.owner and not parent.st_mode&0o022,'compose-replace-metadata')
        tmp=p.parent/('.paired-compose-write-'+secrets.token_hex(16));self.io.write_new(tmp,raw,mode)
        try:need(self.current(NAME)==expected,'compose-replace-race');os.replace(tmp,p);self.io.sync(p.parent)
        finally:
            if os.path.lexists(tmp):tmp.unlink();self.io.sync(p.parent)
        need(self.current(NAME)==raw,'compose-replace-readback')
def promote(journal,record,preflight,renderer,prior,io):
    journal.exact(record);preflight.host.lock();need(record['phase']=='controller-promoted' and record['sqlStarted'] is True and record['targetVerified'] is True and record['prepoint'] and record['postpoint'],'compose-promotion-phase')
    # Old root Compose must still be readable and rendered identically before
    # its single known additive replacement. The renderer rechecks actual
    # target catalogue and helper stack and does not dispatch services.
    plan=renderer.target(record,prior);need(plan['dispatchAllowed'] is False and plan['receipt']==prior,'compose-promotion-render-receipt')
    old={n:io.current(n) for n in NAMES};new={n:io.source(n) for n in NAMES};need({n:sha(v) for n,v in old.items()}==preflight.old_compose_pins and {n:sha(v) for n,v in new.items()}==preflight.target_compose_pins and old['compose.yaml']==new['compose.yaml'] and old[NAME]!=new[NAME],'compose-exact-old-target-pins')
    # The approved projected complete source map already contains target
    # Compose hash (not old). Reverify this relationship before first write.
    projected=preflight.promotion.projected_sources(preflight.host.sources(preflight.stage),preflight.promotion_candidate);need(sha(canonical(projected))==record['approved']['targetSourceSHA256'] and projected[NAME]==sha(new[NAME]),'compose-approved-source-projection')
    r=journal.update(record,'compose-promoting',renderReceiptSHA256=sha(canonical(prior)));io.retain(old[NAME]);io.replace(old[NAME],new[NAME]);need({n:sha(io.current(n)) for n in NAMES}==preflight.target_compose_pins and preflight.host.sources(ROOT)==projected,'compose-promoted-complete-sources')
    return journal.update(r,'compose-promoted'),plan
def promote_verified(journal,record,preflight,renderer,prior):
    return promote(journal,record,preflight,renderer,prior,SecureComposeIO(preflight,record['approvalSHA256']))
