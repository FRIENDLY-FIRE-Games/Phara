#!/usr/bin/env python3
"""Nonroot same-release DDNS restart phases; only via inherited deploy lock.

No root writes, credentials, DNS queries, migration, app/platform/PG changes,
external media tests, public signalling or TURN. The root coordinator verifies
configuration observation and performs the one constrained root file update.
"""
import hashlib,importlib.util,ipaddress,os,pathlib,re,stat,sys,time

ROOT=pathlib.Path('/opt/phara')
# Exact currently installed managed schema contract; no future registration.
SCHEMA={'workspace':69,'messenger':9}
SOURCE_NAMES=('compose.yaml','compose.messenger.yaml','compose.voice-regular-direct.yaml','deploy/voice-regular-managed-executor.py','deploy/voice-regular-managed-contract.py','deploy/voice-regular-ddns-runtime.py')
def source_pins(m):return {name:m.sha(ROOT/name) for name in SOURCE_NAMES}
def load_executor():
    p=ROOT/'deploy/voice-regular-managed-executor.py';s=p.lstat()
    if not stat.S_ISREG(s.st_mode) or p.resolve(strict=True)!=p or s.st_uid!=os.geteuid() or s.st_mode&0o022:
        raise ValueError('executor identity')
    spec=importlib.util.spec_from_file_location('managed_runtime',p);m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)
    m.ROOT=ROOT;m.OWNER=os.geteuid();m.STAGE=ROOT;m.OVERLAY=ROOT/'compose.voice-regular-direct.yaml'
    return m

def plan(raw,m):
    r=m.strict(raw)
    m.need(set(r)=={'siteHost','beforeIPv4','afterIPv4','beforeYAMLSHA','afterYAMLSHA','beforeConfigSHA','afterConfigSHA'},'ddns-plan-shape')
    m.need(all(type(r[k]) is str and re.fullmatch('[a-f0-9]{64}',r[k]) for k in ('beforeYAMLSHA','afterYAMLSHA','beforeConfigSHA','afterConfigSHA')) and r['beforeIPv4']!=r['afterIPv4'],'ddns-plan-pins')
    m.need(type(r['siteHost']) is str and re.fullmatch(r'[a-z0-9](?:[a-z0-9.-]{1,251}[a-z0-9])?',r['siteHost']),'ddns-plan-site')
    for key in ('beforeIPv4','afterIPv4'):
        a=ipaddress.IPv4Address(r[key]);m.need(type(r[key]) is str and str(a)==r[key] and a.is_global and not a.is_multicast and not a.is_reserved,'ddns-plan-ip')
    return r
def sha(raw):return hashlib.sha256(raw).hexdigest()
def local_config(m,p,before):
    raw=m.smallfile(m.CONFIG,0o400);c=m.strict(raw)
    m.need(set(c)=={'siteHost','publicIPv4','receiptSHA256','overlaySHA256'} and c['siteHost']==p['siteHost'] and c['publicIPv4']==p['beforeIPv4' if before else 'afterIPv4'] and sha(raw)==p['beforeConfigSHA' if before else 'afterConfigSHA'],'ddns-config-pin')
    return c,raw
def replace_config(m,p,to_new):
    c,raw=local_config(m,p,to_new);n=dict(c);n['publicIPv4']=p['afterIPv4' if to_new else 'beforeIPv4'];new=m.canonical(n)
    m.need(sha(new)==p['afterConfigSHA' if to_new else 'beforeConfigSHA'],'ddns-config-render')
    tmp=m.CONFIG.parent/('.ddns-write-'+os.urandom(16).hex());m.create(tmp,new);os.chmod(tmp,0o400)
    try:
        m.need(m.smallfile(m.CONFIG,0o400)==raw,'ddns-config-race')
        os.replace(tmp,m.CONFIG);fd=os.open(m.CONFIG.parent,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
        try:os.fsync(fd)
        finally:os.close(fd)
    finally:
        if tmp.exists():tmp.unlink()
def read_marker(m,p):
    m.need(m.markers()==['transition'],'ddns-transition')
    r=m.strict(m.smallfile(m.marker('transition'),0o600))
    m.need(set(r)=={'kind','old','plan','schema','sources','sfu','messenger','phase'} and r['kind']=='ddns' and r['plan']==p and r['phase'] in ('draining','drained','restarting','recovery-required'),'ddns-marker-shape')
    m.old_contract(m.canonical(r['old']));m.need(r['schema']==SCHEMA and source_pins(m)==r['sources'],'ddns-schema-source-pin')
    return r
def set_phase(m,r,phase):
    n=dict(r);n['phase']=phase;m.replace_tx(r,n);return n
def prepare(m,p):
    m.need(m.markers()==['enabled'],'ddns-enabled')
    raw=m.smallfile(m.marker('enabled'),0o600);m.old_contract(raw);old=m.strict(raw)
    local_config(m,p,True);_,v=m.config('https://'+p['siteHost'])
    release,image=old['release'],old['image'];m.stored_release(release);m.image_check(release,image);m.ledger()
    m.need(m.anchors()==old['anchors'],'ddns-anchor-drift')
    messenger=m.current_messenger(release,image,True);m.expected_messenger_mounts(messenger,old,True)
    sfu=m.sfu_check(v);m.private_config(messenger,sfu,v);m.local_health(messenger,v['PHARA_REGULAR_VOICE_CONTROL_IP']);m.site_health(v)
    m.compose(release,True,'config','--quiet')
    r={'kind':'ddns','old':old,'plan':p,'schema':dict(SCHEMA),'sources':source_pins(m),'sfu':sfu,'messenger':messenger,'phase':'draining'}
    m.create(m.marker('transition'),m.canonical(r));m.sync_dir()
    m.need(m.smallfile(m.marker('enabled'),0o600)==raw,'ddns-enabled-drift');m.marker('enabled').unlink();m.sync_dir()
    m.halt(messenger,'messenger');m.exact_sfu(sfu);m.halt(sfu,'livekit')
    set_phase(m,r,'drained')
def resume(m,p):
    r=read_marker(m,p);m.need(r['phase']=='drained','ddns-not-drained')
    old=r['old'];release,image=old['release'],old['image'];m.stored_release(release);m.image_check(release,image);m.ledger()
    m.need(m.anchors()==old['anchors'],'ddns-anchor-drift');m.exact_sfu(r['sfu'])
    m.need(m.view('container',r['sfu'],'.State.Running') is False,'ddns-sfu-active')
    replace_config(m,p,True);_,v=m.config('https://'+p['siteHost'])
    r=set_phase(m,r,'restarting')
    # Recreate the dedicated SFU: its single-file bind must reference the
    # newly replaced root inode, not a stale stopped-container mount.
    m.compose(release,True,'up','-d','--no-deps','--no-build','--pull','never','--force-recreate','livekit')
    time.sleep(3);sfu=m.sfu_check(v)
    m.recreate(release,True);i=m.current_messenger(release,image,True);m.expected_messenger_mounts(i,old,True)
    m.private_config(i,sfu,v);m.local_health(i,v['PHARA_REGULAR_VOICE_CONTROL_IP']);time.sleep(7);m.local_health(i,v['PHARA_REGULAR_VOICE_CONTROL_IP'])
    m.need(m.anchors()==old['anchors'] and m.sfu_check(v)==sfu,'ddns-continuation-drift');m.site_health(v)
    # Preserve the exact ordinary M069/9 enabled record shape; schema is
    # a DDNS transition-only pin, never a new enabled-marker field.
    record=dict(old);m.old_contract(m.canonical(record))
    m.need(m.smallfile(m.marker('transition'),0o600)==m.canonical(r) and not m.exists(m.name('enabled')),'ddns-commit-drift')
    m.create(m.marker('enabled'),m.canonical(record));m.sync_dir();m.marker('transition').unlink();m.sync_dir()
def rollback(m,p):
    # The root coordinator first restores exact old root node config if it
    # wrote it. Restore healthy text, never blindly re-open stale old media.
    if m.markers()==['enabled']:return
    r=read_marker(m,p);old=r['old'];release,image=old['release'],old['image']
    c=m.smallfile(m.CONFIG,0o400)
    if sha(c)==p['afterConfigSHA']:replace_config(m,p,False)
    else:local_config(m,p,True)
    _,v=m.config('https://'+p['siteHost']);m.stored_release(release);m.image_check(release,image);m.ledger()
    m.need(m.anchors()==old['anchors'],'ddns-rollback-anchor-drift')
    i=m.ids('messenger')
    if i:m.check_id(i,'messenger');m.halt(i,'messenger')
    s=m.ids('livekit')
    if s:m.exact_sfu(s);m.halt(s,'livekit')
    m.recreate(release,False);i=m.current_messenger(release,image,False);m.expected_messenger_mounts(i,old,False)
    m.need(m.anchors()==old['anchors'],'ddns-rollback-anchor-drift');m.site_health(v)
    r=set_phase(m,r,'recovery-required');m.move_marker('transition','rollback',m.canonical(r));m.sync_dir()

if __name__=='__main__':
    try:
        if os.geteuid()==0 or pathlib.Path.cwd()!=ROOT or len(sys.argv)!=2 or sys.argv[1] not in ('prepare','resume','rollback'):
            raise ValueError('explicit nonroot phase required')
        m=load_executor();m.lock();m.select_workspace()
        raw=sys.stdin.buffer.read(8193);m.need(0<len(raw)<=8192,'ddns-plan-size');p=plan(raw,m)
        {'prepare':prepare,'resume':resume,'rollback':rollback}[sys.argv[1]](m,p)
    except (OSError,ValueError,TypeError,KeyError,AttributeError,RuntimeError) as e:
        sys.exit('DDNS runtime phase refused/incomplete; inspect exact markers')
    except Exception:
        sys.exit('DDNS runtime phase refused/incomplete; inspect exact markers')
