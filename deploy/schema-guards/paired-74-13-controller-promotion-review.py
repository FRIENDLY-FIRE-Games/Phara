"""Exact separate 74/13 ordinary controller promotion, inactive review only.

Old canonical controller sources remain untouched by source preparation. The
new bytes are separately pinned and preflight projects their hashes. Actual
installation is allowed only after verified target postpoint under FD9 and a
separate exact promotion approval. No runtime starts, gate bypass, or CLI.
"""
import hashlib,json,os,pathlib,re,secrets,stat,sys
ROOT=pathlib.Path('/opt/phara')
PIN='6f3c6443d35f0ae456e1b8644ad130c129c6d04fc5a33635f7d86470ae939f62'
CANONICAL_PIN='6f3c6443d35f0ae456e1b8644ad130c129c6d04fc5a33635f7d86470ae939f62'
FILES=('deploy/release-schema-gate.py','deploy/presence-private-managed-transition.py','deploy/voice-regular-managed-executor.py','deploy/messenger-vps.sh')
class Refused(ValueError):pass
def need(ok,reason):
    if not ok:raise Refused(reason)
def sha(raw):return hashlib.sha256(raw).hexdigest()
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def unique(items):
    out={}
    for k,v in items:need(k not in out,'duplicate-json');out[k]=v
    return out

def load_candidate(stage,reader=None):
    """Verify same staged old controllers and exact new candidate copies."""
    stage=pathlib.Path(stage)
    read=reader or (lambda path:path.read_bytes())
    raw=read(stage/'deploy/schema-guards/paired-74-13-controller-promotion-review.json');need(sha(raw)==PIN,'promotion-manifest')
    r=json.loads(raw,object_pairs_hook=unique);need(set(r)=={'format','oldSchema','targetSchema','files'} and r['format']==1 and r['oldSchema']=={'workspace':72,'messenger':11} and r['targetSchema']=={'workspace':74,'messenger':13} and set(r['files'])==set(FILES),'promotion-shape')
    for n,item in r['files'].items():
        need(set(item)=={'old','target','source'} and item['source']=='deploy/schema-guards/paired-74-13-promoted-controller/'+pathlib.Path(n).name and sha(read(stage/n))==item['old'] and sha(read(stage/item['source']))==item['target'] and item['old']!=item['target'],'promotion-source-drift')
    return r

def projected_sources(source_hashes,candidate):
    need(sha(canonical(candidate))==CANONICAL_PIN,'promotion-candidate-identity')
    v=dict(source_hashes)
    for name in FILES:
        item=candidate['files'][name];need(v.get(name)==item['old'],'old-controller-source-projection');v[name]=item['target']
    return v

def promotion_approval(record,candidate):
    need(record['phase']=='postpoint-verified' and record['sqlStarted'] is True and record['targetVerified'] is True and type(record['postpoint']) is dict,'promotion-postpoint')
    return {'combinedApprovalSHA256':record['approvalSHA256'],'promotionManifestSHA256':PIN,'targetRelease':record['approved']['plan']['targetRelease'],'artifactSHA256':record['approved']['artifactSHA256'],'targetSourceSHA256':record['approved']['targetSourceSHA256'],'postpointSHA256':record['postpoint']['pairSHA256'],'postrestoreSHA256':record['postpoint']['restoreSHA256']}

class SecurePromotionIO:
    """Only exact fixed files on Linux under the existing verified FD9 lock.
    No arbitrary paths, symlink writes, root, or generic source installation.
    """
    def __init__(self,preflight,approval):
        need(sys.platform=='linux' and os.geteuid()>0 and pathlib.Path.cwd()==ROOT and ROOT.resolve(strict=True)==ROOT and re.fullmatch('[a-f0-9]{64}',approval),'production-lock-boundary')
        self.h=preflight;self.approval=approval;self.owner=os.geteuid();self.retained=ROOT/'.schema-maintenance'/('paired-'+approval)/'retained-controllers'
        self.h.host.lock()
        for path in (ROOT/'.schema-maintenance',self.retained.parent,self.retained):
            s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISDIR(s.st_mode) and s.st_uid==self.owner and stat.S_IMODE(s.st_mode)==0o700,'retained-directory')
    def projected(self,candidate):
        return projected_sources(self.h.host.sources(self.h.stage),candidate)
    def current(self,name):
        self.h.host.lock();need(name in FILES,'controller-name');return self.h.read_source(ROOT/name)
    def source(self,name):return self.h.read_source(self.h.stage/name)
    def retain(self,name,raw):
        self.h.host.lock();need(name in FILES,'controller-name');p=self.retained/(pathlib.Path(name).name+'-'+sha(raw));need(not os.path.lexists(p),'retained-controller-collision')
        self.write_new(p,raw,0o400);self.sync(self.retained)
    def write_new(self,p,raw,mode):
        fd=os.open(p,os.O_CREAT|os.O_EXCL|os.O_WRONLY|os.O_NOFOLLOW,mode)
        try:
            os.fchmod(fd,mode)
            with os.fdopen(fd,'wb',closefd=False) as f:f.write(raw);f.flush();os.fsync(f.fileno())
        finally:os.close(fd)
    def sync(self,p):
        fd=os.open(p,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
        try:os.fsync(fd)
        finally:os.close(fd)
    def replace(self,name,expected,raw):
        self.h.host.lock();need(name in FILES and self.current(name)==expected,'controller-install-drift');p=ROOT/name;mode=stat.S_IMODE(p.lstat().st_mode);need(mode in (0o600,0o644,0o700,0o755),'controller-install-mode')
        parent=p.parent.lstat();need(p.parent.resolve(strict=True)==p.parent and stat.S_ISDIR(parent.st_mode) and parent.st_uid==self.owner and not parent.st_mode&0o022,'controller-parent')
        tmp=p.parent/('.paired-controller-write-'+secrets.token_hex(16));self.write_new(tmp,raw,mode)
        try:
            need(self.current(name)==expected,'controller-install-race');os.replace(tmp,p);self.sync(p.parent)
        finally:
            if os.path.lexists(tmp):tmp.unlink();self.sync(p.parent)
        need(self.current(name)==raw,'controller-install-verify')

def promote(journal,record,candidate,io,approved_sha,barrier_verified,target_verified):
    """Exact source promotion under the existing common+component marker.

    This is not a restart or generic install. Caller is the separately reviewed
    maintenance driver, which obtains fresh exact actual evidence. No automatic
    retry after any partial installation. Old files are retained before writes.
    """
    journal.exact(record);need(sha(canonical(candidate))==CANONICAL_PIN,'promotion-candidate-identity');need(sha(canonical(io.projected(candidate)))==record['approved']['targetSourceSHA256'],'promotion-projected-source');need(barrier_verified is True and target_verified is True and approved_sha==sha(canonical(promotion_approval(record,candidate))),'promotion-approval')
    old={};new={}
    for name,item in candidate['files'].items():
        old[name]=io.current(name);new[name]=io.source(item['source']);need(sha(old[name])==item['old'] and sha(new[name])==item['target'],'promotion-old-or-new-drift')
    # Sticky marker before any file operation; create all old immutable copies
    # before replacing the first canonical controller file.
    r=journal.update(record,'controller-promoting',promotionSHA256=approved_sha)
    for name in FILES:io.retain(name,old[name])
    for name in FILES:io.replace(name,old[name],new[name])
    need(all(sha(io.current(n))==candidate['files'][n]['target'] for n in FILES),'promoted-controller-drift')
    return journal.update(r,'controller-promoted',controllerManifestSHA256=PIN)

def promote_verified(preflight,journal,record,approved_sha):
    """Concrete guarded adapter using actual stopped target evidence; no CLI."""
    journal.exact(record);e=preflight.stopped_evidence(record,'targetChecks',{'workspace':74,'messenger':13});preflight.verify_backup_helpers('target')
    io=SecurePromotionIO(preflight,record['approvalSHA256'])
    return promote(journal,record,preflight.promotion_candidate,io,approved_sha,e['barrier'],e['exactCatalogue'])
