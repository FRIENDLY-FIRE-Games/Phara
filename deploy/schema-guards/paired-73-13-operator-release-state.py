"""Persist only exact authoritative image/release tag fields under sticky lock.
Other .env bytes (including credentials) are preserved, never printed.
No CLI/no automatic execution; old secure copies retained inside operation.
"""
import hashlib,json,os,pathlib,re,secrets,stat
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');NAMES=('.env','.messenger.release')
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def next_env(raw,old,target):
    need(type(raw) is bytes and 0<len(raw)<=65536 and b'\0' not in raw and HEX.fullmatch(old) and HEX.fullmatch(target) and old!=target,'release-env-shape')
    updates={b'PHARA_IMAGE':(b'phara:'+old.encode(),b'phara:'+target.encode()),b'PHARA_MESSENGER_BACKUP_IMAGE':(b'phara-backup:'+old.encode(),b'phara-backup:'+target.encode())}
    # Reject duplicate, exported, quoted, CRLF or alternate syntax on the two
    # exact managed tag lines. Preserve every other byte and newline as-is.
    lines=raw.splitlines(keepends=True);seen=set();out=[]
    for line in lines:
        m=re.match(rb'^\s*(?:export\s+)?(PHARA_IMAGE|PHARA_MESSENGER_BACKUP_IMAGE)\s*[:=]',line)
        if m is None:out.append(line);continue
        k=m[1];oldtag,newtag=updates[k];need(k not in seen and line in (k+b'='+oldtag+b'\n',k+b'='+oldtag),'release-env-old-tag');seen.add(k);out.append(k+b'='+newtag+(b'\n' if line.endswith(b'\n') else b''))
    need(seen==set(updates),'release-env-missing-tag');return b''.join(out)
class SecureIO:
    def __init__(self,p,approval):self.p=p;self.io=p.promotion.SecurePromotionIO(p,approval);self.owner=os.geteuid();p.host.lock()
    def current(self,name):
        self.p.host.lock();need(name in NAMES,'release-state-name');path=ROOT/name;mode=stat.S_IMODE(path.lstat().st_mode);need(mode==0o600 if name=='.env' else mode in (0o600,0o644),'release-state-mode');return self.p.read_source(path)
    def retain(self,name,raw):
        need(name in NAMES,'release-state-name');path=self.io.retained/(name.lstrip('.')+'-'+sha(raw));need(not os.path.lexists(path),'release-state-retain-collision');self.io.write_new(path,raw,0o400);self.io.sync(self.io.retained)
    def replace(self,name,expected,raw):
        self.p.host.lock();need(name in NAMES and self.current(name)==expected,'release-state-drift');p=ROOT/name;mode=stat.S_IMODE(p.lstat().st_mode);parent=p.parent.lstat();need(p.parent.resolve(strict=True)==p.parent and stat.S_ISDIR(parent.st_mode) and parent.st_uid==self.owner and not parent.st_mode&0o022,'release-state-parent');tmp=ROOT/('.paired-release-write-'+secrets.token_hex(16));self.io.write_new(tmp,raw,mode)
        try:need(self.current(name)==expected,'release-state-race');os.replace(tmp,p);self.io.sync(ROOT)
        finally:
            if os.path.lexists(tmp):tmp.unlink();self.io.sync(ROOT)
        need(self.current(name)==raw,'release-state-readback')
def promote(journal,r,p,io):
    journal.exact(r);p.host.lock();need(r['phase']=='target-runtime-verified' and r['sqlStarted'] is True and r['targetVerified'] is True and r['prepoint'] and r['postpoint'] and r['baselineObservation'],'release-state-target-phase');old=r['approved']['plan']['oldRelease'];target=r['approved']['plan']['targetRelease'];before={k:io.current(k) for k in NAMES};need(before['.messenger.release']==('phara:'+old+'\n').encode('ascii'),'release-marker-old-tag');after={'.env':next_env(before['.env'],old,target),'.messenger.release':('phara:'+target+'\n').encode('ascii')};receipt={'before':{k:sha(v) for k,v in before.items()},'after':{k:sha(v) for k,v in after.items()},'targetRelease':target}
    n=journal.update(r,'release-state-promoting',releaseStateSHA256=sha(canonical(receipt)))
    for k in NAMES:io.retain(k,before[k])
    for k in NAMES:journal.exact(n);io.replace(k,before[k],after[k])
    need(all(io.current(k)==after[k] for k in NAMES),'release-state-final-drift');p.host.v.stored_release(target);return journal.update(n,'target-runtime-verified',releaseStateReceipt=receipt)
def promote_verified(journal,r,p):return promote(journal,r,p,SecureIO(p,r['approvalSHA256']))
def observe(p,r):
    p.host.lock();target=r['approved']['plan']['targetRelease'];receipt=r.get('releaseStateReceipt');need(type(receipt) is dict and sha(canonical(receipt))==r.get('releaseStateSHA256') and receipt['targetRelease']==target and set(receipt['after'])==set(NAMES),'release-state-verified-receipt');actual={k:p.read_source(ROOT/k) for k in NAMES};need({k:sha(v) for k,v in actual.items()}==receipt['after'],'release-state-current-drift');p.host.v.stored_release(target);tag=b'PHARA_MESSENGER_BACKUP_IMAGE=phara-backup:'+target.encode('ascii');need([l for l in actual['.env'].splitlines() if re.match(rb'^\s*(?:export\s+)?PHARA_MESSENGER_BACKUP_IMAGE\s*[:=]',l)]==[tag],'release-backup-current-tag');return True
