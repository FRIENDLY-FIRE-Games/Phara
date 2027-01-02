#!/usr/bin/env python3
"""Strict host-key SSH caller only. Read-only exact remote 72/11 or bundled Calendar 75/13 observation;
no credentials, arbitrary commands, schema changes, or service operations."""
import fcntl, hashlib, json, os, pathlib, re, stat, subprocess, sys, time
ROOT=pathlib.Path('/opt/phara');LIVE='e18d3d6276430d857f4da5ea544a117c699c8311bf9115a0125b35cc63cd0e06';HEX=re.compile('[a-f0-9]{64}');PAIR={'workspace':72,'messenger':11}
# The old 9f02 observation came from a manual build-only activation and is
# not authority for the grouped new cache APIs. Fill this exact source/image/
# marker pin only from the actual successful successor deploy and observation.
# Mirrors must use the same protected source; no input supplies these values.
BUNDLED_SUCCESSOR={"image":"sha256:22905cb8d6653bf2b92c7d557f2812126c780e60ac27c0afab9b497f26ca4cf3","markers":{"presence":"875abc772fa552590fe110104f451978e1d26920b72c709ebdaf9ecf704ebad8","voice":"13d38fb9761170e25249ffb3ca9668407b78a404fb16eb549f8a08b433a8f1e7"},"source":"857dcb17fe3545ce129bf35602fbf53112ba79def47c2c9a2afd53d616a54bf3"}
HISTORICAL_BUNDLED_LIVE='9f02f3c09421794f0db4c64edd5fd5f4aa9243e61c6a6b5b7925576c4aab7f0c'
BUNDLED_PAIR={'workspace':75,'messenger':13}
class Refused(ValueError):pass
def need(ok):
    if not ok:raise Refused('native-only compatible server observation refused')
def canonical(r):return json.dumps(r,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def small(path):
    p=ROOT/path;need(p.resolve(strict=True)==p);s=p.lstat();need(stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=131072)
    with os.fdopen(os.open(p,os.O_RDONLY|os.O_NOFOLLOW),'rb') as f:
        q=os.fstat(f.fileno());need((q.st_dev,q.st_ino,q.st_size)==(s.st_dev,s.st_ino,s.st_size));raw=f.read(s.st_size+1);need(len(raw)==s.st_size);return raw
def unique(items):
    r={}
    for k,v in items:need(k not in r);r[k]=v
    return r
def marker(n):
    raw=small(n);r=json.loads(raw,object_pairs_hook=unique);need(canonical(r)==raw);return r
def docker(*args):
    r=subprocess.run(['/usr/bin/docker','--context','default',*args],cwd=ROOT,env={'PATH':'/usr/bin:/bin','HOME':os.environ.get('HOME','/nonexistent')},stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=12);need(r.returncode==0 and len(r.stdout)<=16384);return r.stdout.decode('ascii').strip()
def service(name):
    ids=docker('container','ls','--all','--filter','label=com.docker.compose.project=phara','--filter','label=com.docker.compose.service='+name,'--format','{{.ID}}','--no-trunc').splitlines();need(len(ids)==1 and HEX.fullmatch(ids[0]));i=ids[0];need(docker('container','inspect','--format','{{.State.Running}}',i)=='true');image=docker('container','inspect','--format','{{.Image}}',i);need(re.fullmatch('sha256:[a-f0-9]{64}',image));return {'id':i,'image':image}
def ledger(container,db,role,table,version):
    q=f"SELECT current_user='{role}' AND session_user='{role}' AND current_database()='{db}' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,{version})) FROM public.{table});"
    return docker('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000',container,'psql','-X','-w','-q','-At','-v','ON_ERROR_STOP=1','-U',role,'-d',db,'-c',q)=='t'
def observe(source,nonce,hold=False,inherited=False,mode="0"):
    need(mode in ("0","1"));live,pair=LIVE,PAIR
    if mode=='1':
        pin=BUNDLED_SUCCESSOR;need(type(pin) is dict and set(pin)=={'source','image','markers'} and HEX.fullmatch(pin['source']) and pin['source']!=HISTORICAL_BUNDLED_LIVE and re.fullmatch('sha256:[a-f0-9]{64}',pin['image']) and type(pin['markers']) is dict and set(pin['markers'])=={'presence','voice'} and all(HEX.fullmatch(v) for v in pin['markers'].values()))
        live,pair=pin['source'],BUNDLED_PAIR
    need(HEX.fullmatch(source) and HEX.fullmatch(nonce) and sys.platform=='linux' and os.geteuid()>0 and pathlib.Path.cwd()==ROOT and ROOT.resolve(strict=True)==ROOT)
    lock=ROOT/'.deploy.lock';s=lock.lstat();need(stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1 and s.st_size==0)
    fd=os.dup(8) if inherited else os.open(lock,os.O_RDONLY|os.O_NOFOLLOW)
    f=os.fstat(fd);need((f.st_dev,f.st_ino)==(s.st_dev,s.st_ino));fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
    if inherited:
        probe=os.open(lock,os.O_RDONLY|os.O_NOFOLLOW)
        try:
            try:fcntl.flock(probe,fcntl.LOCK_EX|fcntl.LOCK_NB);need(False)
            except BlockingIOError:pass
        finally:os.close(probe)
    try:
        # Fail closed on any unfinished migration, rollback or archive transition.
        for p in ROOT.iterdir():
            if p.name.startswith('.') and ('transition' in p.name or 'rollback' in p.name or p.name in ('.schema-maintenance.recovery','.voice-pilot.enabled')):need(False)
        need(small('.messenger.enabled')==b'text-v1\n')
        need(docker('context','inspect','default','--format','{{.Endpoints.docker.Host}}')=='unix:///var/run/docker.sock')
        presence=marker('.presence-private.enabled');voice=marker('.voice-regular.enabled');need(presence.get('release')==voice.get('release')==live and presence.get('schema')==voice.get('schema')==pair and presence.get('voiceSHA')==hashlib.sha256(small('.voice-regular.enabled')).hexdigest())
        if mode=='1':need(presence.get('image')==pin['image'] and hashlib.sha256(small('.presence-private.enabled')).hexdigest()==pin['markers']['presence'] and hashlib.sha256(small('.voice-regular.enabled')).hexdigest()==pin['markers']['voice'])
        anchors={k:service(k) for k in ('app','platform','messenger','caddy','livekit','messenger-postgres')};workspace='workspace-postgres' if os.path.lexists(ROOT/'.workspace-postgres-v2') else 'postgres';anchors['workspace']=service(workspace)
        for k in ('app','platform','messenger'):
            a=anchors[k];need(a['id']==presence['anchors'][k]['id'] and a['image']==presence['image'] and docker('container','inspect','--format','{{.Config.Image}}',a['id'])=='phara:'+live and docker('image','inspect','--format','{{index .Config.Labels "org.opencontainers.image.revision"}}',a['image'])==live);docker('exec',a['id'],'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz')
        for k in ('caddy','livekit','messenger-postgres'):
            need(all(anchors[k][field]==presence['anchors'][k][field] for field in ('id','image')))
        need(all(anchors['workspace'][field]==presence['anchors']['postgres'][field] for field in ('id','image')))
        need(ledger(anchors['workspace']['id'],'phara','phara','phara_schema_migrations',pair['workspace']) and ledger(anchors['messenger-postgres']['id'],'messenger','phara_messenger','messenger_schema_migrations',pair['messenger']))
        # Re-read original lock, marker and container identity under same FD.
        need((lock.stat().st_dev,lock.stat().st_ino)==(s.st_dev,s.st_ino) and marker('.presence-private.enabled')==presence and marker('.voice-regular.enabled')==voice)
        catalog=json.loads(small('client-releases/latest.json'),object_pairs_hook=unique);need(set(catalog)=={'windows','android'})
        builds={k:catalog[k]['build'] for k in ('windows','android')};need(all(type(v) is int and 15601<=v<=2100000000 and catalog[k]['platform']==k and catalog[k]['version']==f'1.0.{v}' for k,v in builds.items()))
        # Only the existing public signed records, not optional large delta maps
        # or any private credential; receiver verifies stable installed key.
        fields=('platform','version','build','size','sha256','signature');records={k:{f:v[f] for f in fields} for k,v in catalog.items()}
        need(all(type(r['size']) is int and 0<r['size']<=536870912 and HEX.fullmatch(r['sha256']) and type(r['signature']) is str and len(r['signature'])<=684 for r in records.values()))
        receipt={'format':2 if mode=='1' else 1,'release':live,'source':source,'nonce':nonce,'schema':pair,'anchors':hashlib.sha256(canonical(anchors)).hexdigest(),'builds':builds,'catalog':records,'observedAt':int(time.time()*1000)}
        if mode=='1':
            measured={'presence':hashlib.sha256(small('.presence-private.enabled')).hexdigest(),'voice':hashlib.sha256(small('.voice-regular.enabled')).hexdigest()}
            need(anchors['app']['image']==pin['image'] and measured==pin['markers']);receipt.update(image=anchors['app']['image'],markerSHA256=measured)
        print(json.dumps(receipt,sort_keys=True,separators=(',',':')),flush=True)
        if hold:
            # Keep the existing deployment mutex held across protected GitHub
            # publication; the authenticated caller must return the exact nonce.
            import select
            need(select.select([sys.stdin],[],[],600)[0] and sys.stdin.readline(100)==f'RELEASE {nonce}\n')
    finally:os.close(fd)
if __name__=='__main__':
    try:
        args=sys.argv[3:];need(len(sys.argv)>=3 and args in ([],['hold'],['inherited'],['0'],['1'],['hold','0'],['hold','1'],['inherited','0'],['inherited','1']));mode=args[-1] if args and args[-1] in ('0','1') else '0';observe(sys.argv[1],sys.argv[2],'hold' in args,'inherited' in args,mode)
    except (Refused,OSError,ValueError,TypeError,KeyError,subprocess.SubprocessError):sys.exit('Native-only compatible server observation refused (no changes)')
