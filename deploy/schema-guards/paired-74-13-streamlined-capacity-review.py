"""Read-only preapproval capacity projection; existing post-swap capacity guard
still requires actual no swap. No service changes, swap or root operation."""
import hashlib,json,pathlib,re,shutil
ROOT=pathlib.Path('/opt/phara');IMAGE=re.compile('sha256:[a-f0-9]{64}')
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def digest(v):return hashlib.sha256(json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')).hexdigest()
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
def observe_capacity(preflight,record):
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
    return {'workspaceDBBytes':workspace,'messengerDBBytes':messenger,'workspaceAttachmentBytes':attachments,'availableDiskBytes':shutil.disk_usage(ROOT).free,'availableMemoryBytes':int(mem[1])*1024,'swapActive':len(swaps)>1,'sourceCapBytes':source_cap}, swaps

def project(observed,swaps):
 # Projection only, never actual no-swap evidence. Require exactly one known
 # temporary file, count used bytes against current memory conservatively.
 need(type(swaps)is list and swaps and swaps[0].split()==['Filename','Type','Size','Used','Priority'] and observed['swapActive']==(len(swaps)>1),'capacity-projection-swap-shape');used=0
 if len(swaps)>1:
  need(len(swaps)==2,'capacity-projection-other-swap');x=swaps[1].split();need(len(x)==5 and x[:2]==['/swap.img','file'] and all(re.fullmatch(r'[0-9]{1,14}',z) for z in x[2:4]) and re.fullmatch(r'-?[0-9]{1,5}',x[4]),'capacity-projection-swap-file');size,used,priority=map(int,x[2:]);need(size>0 and 0<=used<=size and (priority==-2 or 0<=priority<=32767),'capacity-projection-swap-bounds');used*=1024
 need(observed['availableMemoryBytes']>=used,'capacity-projection-memory');return capacity({**observed,'availableMemoryBytes':observed['availableMemoryBytes']-used,'swapActive':False})
def project_capacity(preflight,record):
 observed,swaps=observe_capacity(preflight,record);return project(observed,swaps)
def measure_capacity(preflight,record):
 observed,_=observe_capacity(preflight,record);return capacity(observed)
