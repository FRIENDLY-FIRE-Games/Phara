#!/usr/bin/env python3
"""Durable, explicit workspace cluster selector. No service starts/stops or secrets."""
import json, os, re, stat, subprocess, sys
from pathlib import Path

MARKER='.workspace-postgres-v2'
TRANSITION=MARKER+'.transition'
OLD='postgres'
NEW='workspace-postgres'
OLD_VOLUME='phara_postgres-data'
NEW_VOLUME='phara_workspace-postgres-data-v2'
ID=re.compile(r'[a-f0-9]{64}')
IMAGE=re.compile(r'sha256:[a-f0-9]{64}')

class Refused(ValueError): pass

def need(ok):
    if not ok: raise Refused('workspace topology refused')

def canonical(r): return json.dumps(r,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')

def parse(raw):
    def pairs(xs):
        d={}
        for k,v in xs:
            need(k not in d);d[k]=v
        return d
    r=json.loads(raw,object_pairs_hook=pairs)
    need(type(r) is dict and canonical(r)==raw and set(r)=={'version','oldContainer','newContainer','oldImage','newImage'})
    need(type(r['version']) is int and r['version']==1)
    need(all(type(r[k]) is str and ID.fullmatch(r[k]) for k in ('oldContainer','newContainer')) and r['oldContainer']!=r['newContainer'])
    need(all(type(r[k]) is str and IMAGE.fullmatch(r[k]) for k in ('oldImage','newImage')))
    return r

def present(p): return os.path.lexists(p)

def record(root):
    need(not present(root/TRANSITION))
    p=root/MARKER
    if not present(p): return None
    fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
    try:
        s=os.fstat(fd);need(stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1 and 0<s.st_size<=4096)
        raw=os.read(fd,4097);need(len(raw)==s.st_size)
        return parse(raw)
    finally: os.close(fd)

def invoke(*args):
    p=subprocess.run(('docker',)+args,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=15,check=True)
    need(len(p.stdout)<=65536)
    return p.stdout.decode('ascii')

def ids(service):
    values=invoke('container','ls','--all','--no-trunc','--filter','label=com.docker.compose.project=phara','--filter','label=com.docker.compose.service='+service,'--format','{{.ID}}').splitlines()
    need(len(values)<=1 and all(ID.fullmatch(v) for v in values));return values

def view(i,field): return json.loads(invoke('container','inspect','--format','{{json '+field+'}}',i))

def verify(r):
    if r is None:
        need(ids(NEW)==[])
        return OLD
    for prefix,service,volume,running in (('old',OLD,OLD_VOLUME,False),('new',NEW,NEW_VOLUME,True)):
        i=r[prefix+'Container'];need(ids(service)==[i])
        need(view(i,'.Id')==i and view(i,'.Image')==r[prefix+'Image'] and view(i,'.State.Running') is running)
        need(view(i,'(index .Config.Labels "com.docker.compose.project")')=='phara' and view(i,'(index .Config.Labels "com.docker.compose.service")')==service)
        need(view(i,'.Config.Image')=='postgres:17.12' and not view(i,'.HostConfig.PortBindings'))
        m=view(i,'.Mounts');need(len(m)==1 and m[0]['Type']=='volume' and m[0]['Name']==volume and m[0]['Destination']=='/var/lib/postgresql/data' and m[0]['RW'] is True)
        n=view(i,'.NetworkSettings.Networks') or {}
        need(view(i,'.HostConfig.RestartPolicy.Name')==('unless-stopped' if running else 'no'))
        if running:
            need(set(n)=={'phara_default'} and 'postgres' in n['phara_default']['Aliases'] and view(i,'.State.Health.Status')=='healthy')
        else: need(not n)
    # Current ordinary owner must be distinct from the immutable bootstrap
    # administrator. No network admin login or credential is requested here.
    sql=("SELECT current_user='phara' AND session_user='phara' AND current_database()='phara' "
         "AND EXISTS (SELECT 1 FROM pg_roles r WHERE r.rolname='phara' AND r.oid<>10 AND r.rolcanlogin "
         "AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls) "
         "AND NOT EXISTS (SELECT 1 FROM pg_auth_members m WHERE m.member=r.oid OR m.roleid=r.oid) "
         "AND EXISTS (SELECT 1 FROM pg_database d WHERE d.datname='phara' AND d.datdba=r.oid)) "
         "AND EXISTS (SELECT 1 FROM pg_roles WHERE oid=10 AND rolname='phara_cluster_admin' AND rolsuper AND rolcanlogin)")
    need(invoke('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000',r['newContainer'],'psql','-X','-w','-q','-At','-v','ON_ERROR_STOP=1','-U','phara','-d','phara','-c',sql) in ('t','t\n'))
    return NEW

def one(raw,old,new):
    need(raw.count(old)==1);return raw.replace(old,new)

def render(base,messenger):
    # Exact structural edits; unexpected source changes deny instead of silently
    # generating a partial topology. Keep all other source bytes unchanged.
    base=one(base,b'\n  postgres:\n',b'\n  workspace-postgres:\n')
    base=one(base,b'      POSTGRES_USER: phara\n      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?Set POSTGRES_PASSWORD}\n',b'      POSTGRES_USER: phara_cluster_admin\n')
    base=one(base,b'      - postgres-data:/var/lib/postgresql/data\n',b'      - workspace-postgres-data-v2:/var/lib/postgresql/data\n    networks:\n      default:\n        aliases: [postgres]\n')
    base=one(base,b'      postgres:\n        condition: service_healthy\n',b'      workspace-postgres:\n        condition: service_healthy\n')
    base=one(base,b'  postgres-data:\n',b'  workspace-postgres-data-v2:\n    external: true\n    name: phara_workspace-postgres-data-v2\n')
    messenger=one(messenger,b'      postgres:\n        condition: service_healthy\n',b'      workspace-postgres:\n        condition: service_healthy\n')
    return base,messenger

def selected(base,messenger):
    need(b'\n  workspace-postgres:\n' in base and b'\n  postgres:\n' not in base and b'    name: phara_workspace-postgres-data-v2\n' in base and b'      workspace-postgres:\n' in messenger)

def sources(root):
    result=[]
    for n in ('compose.yaml','compose.messenger.yaml'):
        p=root/n;s=p.lstat();need(stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_uid==os.geteuid() and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=65536)
        result.append(p.read_bytes())
    return tuple(result)

def prepare(root,stage):
    r=record(root);service=verify(r)
    if r is None:
        if (root/'compose.yaml').exists(): need(b'\n  workspace-postgres:\n' not in (root/'compose.yaml').read_bytes())
    else:
        selected(*sources(root))
        if stage is not None:
            raw=render(*sources(stage))
            for n,data in zip(('compose.yaml','compose.messenger.yaml'),raw):
                p=stage/n;need(not p.is_symlink() and p.is_file());p.write_bytes(data)
    return service

if __name__=='__main__':
    try:
        need(len(sys.argv) in (2,3) and os.geteuid()>0)
        root=Path(sys.argv[1]);need(root.resolve(strict=True)==root and root==Path.cwd())
        stage=Path(sys.argv[2]) if len(sys.argv)==3 else None
        if stage is not None: need(stage.resolve(strict=True)==stage and stage.parent==root)
        print(prepare(root,stage))
    except (Refused,OSError,ValueError,TypeError,KeyError,subprocess.SubprocessError):
        sys.exit('Workspace cluster topology refused; no service operation performed.')
