"""Dedicated retained maintenance age identity and isolated recipient copy.
No CLI/no automatic execution; original recipient file never modified/read
into logs. Fixed local helper image, no network, protected exclusive paths.
"""
import hashlib,json,os,pathlib,re,stat,shutil
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');AGE=re.compile(rb'age1[023456789acdefghjklmnpqrstuvwxyz]{58}')
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def capacity(observed):
    # Conservative bounded tmpfs restore: exact PG database bytes, attachment
    # bytes and authenticated ciphertext size measured before outage; no
    # plaintext disk fallback. Actual helper checks decompression/headroom too.
    fields={'workspaceDBBytes','messengerDBBytes','workspaceAttachmentBytes','availableDiskBytes','availableMemoryBytes','swapActive','sourceCapBytes'};need(type(observed) is dict and set(observed)==fields and all(type(observed[k]) is int and observed[k]>=0 for k in fields-{'swapActive'}) and type(observed['swapActive']) is bool,'capacity-shape')
    pg=536870912;scratch=268435456;attachment=2147483648;reserve=134217728;need(not observed['swapActive'] and max(observed['workspaceDBBytes'],observed['messengerDBBytes'])<=pg//2 and observed['workspaceAttachmentBytes']<=134217728 and observed['sourceCapBytes']*2+reserve<=scratch and observed['sourceCapBytes']+2**30<attachment,'restore-capacity-insufficient')
    # Two pre/post encrypted pairs retained plus safety headroom, one isolated
    # PG and helper at a time; leave 1GiB reserve for existing stopped services.
    need(observed['availableDiskBytes']>=max(2**30,4*observed['sourceCapBytes']+2**30) and observed['availableMemoryBytes']>=3*2**30,'restore-headroom-insufficient')
    return {'pgTmpfsBytes':pg,'scratchTmpfsBytes':scratch,'attachmentTmpfsBytes':attachment,'sourceCapBytes':observed['sourceCapBytes']}
def measure_capacity(preflight,record):
    preflight.host.lock();need(not record['sqlStarted'] and record['phase']=='approved-drain','capacity-before-outage')
    def amount(kind,sql,role):
        raw=preflight.runner.db_query(kind,sql,role);need(type(raw) is str and re.fullmatch('[0-9]{1,16}',raw),'capacity-query-output');return int(raw)
    workspace=amount('workspace',b'SELECT pg_database_size(current_database());','phara');messenger=amount('messenger',b'SELECT pg_database_size(current_database());','phara_messenger')
    # Match the actual backup helper's inventory relation, not only task files.
    inventory=preflight.runner.db_query('workspace',b"SELECT to_regclass('phara_attachment_inventory') IS NOT NULL;",'phara');need(inventory in ('t','f'),'capacity-inventory-shape');relation='phara_attachment_inventory' if inventory=='t' else 'phara_document_images';attachments=amount('workspace',('SELECT coalesce(sum(size),0) FROM public.'+relation+';').encode('ascii'),'phara')
    # Independent byte count from the exact live app attachment volume. The
    # source is mounted read-only in a network-none verified backup helper;
    # only a bounded integer is emitted. A concurrent drift refuses before
    # interruption rather than underestimating restore capacity.
    approved=record['approved'];mounts=approved['oldPresence']['anchors']['app']['mounts'];live=[x for x in mounts if x[0]=='volume' and x[3]=='/var/lib/phara'];need(len(live)==1 and re.fullmatch('[a-zA-Z0-9_.-]+',live[0][1]),'capacity-attachment-volume');release=approved['plan']['oldRelease'];tag='phara-backup:'+release;image=preflight.runner.view('image',tag,'.Id');need(type(image) is str and IMAGE.fullmatch(image),'capacity-backup-image');preflight.runner.image_pin(tag,image)
    code="import pathlib,stat; root=pathlib.Path('/data/attachments'); assert root.is_dir() and not root.is_symlink(); files=list(root.iterdir()); assert all(stat.S_ISREG(p.lstat().st_mode) and not p.is_symlink() for p in files); print(sum(p.lstat().st_size for p in files))"
    raw=preflight.runner.docker('run','--rm','--pull','never','--network','none','--read-only','--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','64m','--memory-swap','64m','--pids-limit','32','--mount','type=volume,source='+live[0][1]+',target=/data,volume-nocopy,readonly','--entrypoint','python3',image,'-I','-c',code,timeout=60);need(type(raw) is bytes and re.fullmatch(rb'[0-9]{1,16}\n',raw) and int(raw)==attachments,'capacity-attachment-byte-drift')
    mem=re.search(r'^MemAvailable:\s+(\d+) kB$',pathlib.Path('/proc/meminfo').read_text(encoding='ascii'),re.M);need(mem is not None,'capacity-memory-observation');swaps=pathlib.Path('/proc/swaps').read_text(encoding='ascii').splitlines();need(swaps and swaps[0].startswith('Filename'),'capacity-swap-observation')
    # Conservative worst-case bound; host may refuse even when compressed
    # archive would be smaller. No outage is preferable to uncertain scratch.
    source_cap=max(workspace+attachments,messenger)+16*2**20
    return capacity({'workspaceDBBytes':workspace,'messengerDBBytes':messenger,'workspaceAttachmentBytes':attachments,'availableDiskBytes':shutil.disk_usage(ROOT).free,'availableMemoryBytes':int(mem[1])*1024,'swapActive':len(swaps)>1,'sourceCapBytes':source_cap})

def secure_read(path,owner,mode=None):
    s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and not path.is_symlink() and s.st_nlink==1 and s.st_uid==owner and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode) and 0<s.st_size<=65536,'recipient-source-metadata');fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW)
    try:
        a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'recipient-source-race');raw=os.read(fd,s.st_size+1);need(len(raw)==s.st_size,'recipient-source-size');return raw
    finally:os.close(fd)
def write_new(path,raw,mode):
    fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,mode)
    try:
        os.fchmod(fd,mode)
        with os.fdopen(fd,'wb',closefd=False) as f:f.write(raw);f.flush();os.fsync(f.fileno())
    finally:os.close(fd)
    d=os.open(path.parent,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:os.fsync(d)
    finally:os.close(d)
def append_recipient(original,pub):
    need(type(original) is bytes and 0<len(original)<=32768 and b'\0' not in original and b'\r' not in original and type(pub) is bytes and AGE.fullmatch(pub),'recipient-copy-shape');need(pub not in original.splitlines(),'recipient-already-present');return original+(b'' if original.endswith(b'\n') else b'\n')+pub+b'\n'
class Recipient:
    def __init__(self,preflight,journal,record):
        self.p=preflight;self.j=journal;self.j.exact(record);self.p.host.lock();self.owner=os.geteuid();need(self.owner>0 and pathlib.Path.cwd()==ROOT and ROOT.resolve(strict=True)==ROOT and HEX.fullmatch(record['approvalSHA256']),'recipient-host-boundary');self.dir=ROOT/'.schema-maintenance'/('paired-'+record['approvalSHA256'])/'age-material'
        for p in (ROOT/'.schema-maintenance',self.dir.parent,self.dir):
            s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and s.st_uid==self.owner and stat.S_IMODE(s.st_mode)==0o700,'recipient-private-directory')
    def fixed(self,image,*args,data=None):
        need(IMAGE.fullmatch(image),'age-image-pin');return self.p.runner.docker('run','--rm','--pull','never','--network','none','--read-only','--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','64m','--memory-swap','64m','--pids-limit','32','-i','--entrypoint','age-keygen',image,*args,data=data,timeout=30)
    def generate(self,record,backup_image):
        self.j.exact(record);self.p.host.lock();need(record['phase']=='approved-drain' and not record['sqlStarted'],'recipient-before-outage');self.p.runner.image_pin(backup_image['tag'],backup_image['image']);original=secure_read(ROOT/'.backup.recipients',self.owner);identity=self.fixed(backup_image['image']);need(type(identity) is bytes and 0<len(identity)<=4096 and len([x for x in identity.splitlines() if x.startswith(b'AGE-SECRET-KEY-1')])==1,'age-identity-shape');pub=self.fixed(backup_image['image'],'-y',data=identity).strip();copy=append_recipient(original,pub)
        write_new(self.dir/'identity.age',identity,0o400);write_new(self.dir/'recipients.txt',copy,0o444)
        record_pin={'combinedApprovalSHA256':record['approvalSHA256'],'oldRelease':record['approved']['plan']['oldRelease'],'targetRelease':record['approved']['plan']['targetRelease'],'originalRecipientsSHA256':sha(original),'maintenanceRecipientSHA256':sha(pub),'isolatedRecipientsSHA256':sha(copy)};write_new(self.dir/'receipt.json',canonical(record_pin)+b'\n',0o400);need(secure_read(ROOT/'.backup.recipients',self.owner)==original,'original-recipient-drift');return record_pin
    def verify(self,record,backup_image,approved_recipient_sha):
        self.p.host.lock();self.j.exact(record);self.p.runner.image_pin(backup_image['tag'],backup_image['image']);raw=secure_read(self.dir/'receipt.json',self.owner,0o400);v=json.loads(raw);need(canonical(v)+b'\n'==raw and v['combinedApprovalSHA256']==record['approvalSHA256'] and v['oldRelease']==record['approved']['plan']['oldRelease'] and v['targetRelease']==record['approved']['plan']['targetRelease'] and sha(canonical(v))==approved_recipient_sha,'recipient-approval-drift');original=secure_read(ROOT/'.backup.recipients',self.owner);identity=secure_read(self.dir/'identity.age',self.owner,0o400);pub=self.fixed(backup_image['image'],'-y',data=identity).strip();copy=secure_read(self.dir/'recipients.txt',self.owner,0o444);need(sha(original)==v['originalRecipientsSHA256'] and sha(pub)==v['maintenanceRecipientSHA256'] and copy==append_recipient(original,pub) and sha(copy)==v['isolatedRecipientsSHA256'],'recipient-key-or-copy-drift');return self.dir/'recipients.txt',identity,v
