#!/usr/bin/env python3
"""Review-only exact pre-SQL old-service recovery for the existing stopped
operation. No migration, Compose, recreate, backup deletion or target enable.
Must be separately reviewed and explicitly authorized by operator; no retry.
"""
import argparse,fcntl,hashlib,ipaddress,json,os,pathlib,pwd,re,secrets,stat,subprocess,sys,time,types
ROOT=pathlib.Path('/opt/phara');APPROVAL='122fe8efe85fb930df6a956034668b454d3ef24381c8e2eec01410460253c519';JOURNAL_SHA='56d5b386ba370d692831268b595fd00d669226674b6f56341080e3cf3b9a7447';HOLD='6520b12c1dec04296059fd676505a46cbc95779400ba6d62fd895c0464e70e9b';OLD={'workspace':72,'messenger':11};ROOT_TRUST=pathlib.Path('/root/phara-paired-73-13-951e70c62c97e857f53bdb93-3936db9dff86d9379c37c7bc-progress1');J='.schema-maintenance.transition';PT='.presence-private.transition';VT='.voice-regular.transition';P='.presence-private.enabled';V='.voice-regular.enabled';HEX=re.compile('[a-f0-9]{64}');UUID=re.compile('[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}');SERVICES=('app','platform','messenger','postgres','messenger-postgres','livekit','caddy');START=('platform','app','livekit','messenger');BLOCKERS=('.schema-maintenance.recovery','.presence-private.rollback','.voice-regular.rollback','.voice-pilot.enabled','.voice-pilot.transition','.voice-pilot.rollback','.messenger.transition');CATALOG_SHA='ed220910df2af4281730e94c041bcd82aa57bd1628809aecb18a123666ef7363';ENV={'PATH':'/usr/bin:/usr/sbin:/bin','LANG':'C','DOCKER_HOST':'unix:///var/run/docker.sock'}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(b):return hashlib.sha256(b).hexdigest()
def unique(items):
 d={}
 for k,v in items:need(k not in d,'duplicate-json');d[k]=v
 return d
def js(b):return json.loads(b,object_pairs_hook=unique)
def safe(n):return type(n)is str and re.fullmatch(r'(?:[a-zA-Z0-9_.-]+/)*[a-zA-Z0-9_.-]+',n) is not None and all(x not in ('','.','..') for x in n.split('/'))
def report(msg):print('[Phara recovery] '+msg,flush=True)
def read(p,owner,limit=1<<20):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_uid in owner and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=limit,'exact-file-metadata');fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
 try:
  a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'file-race');b=os.read(fd,s.st_size+1);need(len(b)==s.st_size,'file-size');return b
 finally:os.close(fd)
def sync(p):
 fd=os.open(p,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
 try:os.fsync(fd)
 finally:os.close(fd)
def write(p,b,owner):
 fd=os.open(p,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
 try:
  os.fchown(fd,owner, -1)
  with os.fdopen(fd,'wb',closefd=False) as f:f.write(b);f.flush();os.fsync(fd)
 finally:os.close(fd)
def command(args,data=None,timeout=30):
 need(args[0] in ('/usr/bin/docker','/usr/sbin/nft','/usr/bin/curl','/usr/sbin/iptables','/usr/sbin/iptables-legacy-save'),'fixed-command');p=subprocess.run(args,input=data,stdin=subprocess.DEVNULL if data is None else None,stdout=subprocess.PIPE,stderr=subprocess.PIPE,env=ENV,timeout=timeout);need(p.returncode==0 and len(p.stdout)<=8*1024*1024,'fixed-command-refused');return p.stdout
def docker(*a,timeout=30,data=None):return command(['/usr/bin/docker',*a],data,timeout)
def view(kind,i,expr):return js(docker(kind,'inspect','--format','{{json '+expr+'}}',i))
def db(ids,kind,raw,role=None):
 dbname,defrole,service=('phara','phara','postgres') if kind=='workspace' else ('messenger','phara_messenger_bootstrap','messenger-postgres');r=role or defrole;need((kind=='workspace' and r=='phara') or (kind=='messenger' and r in ('phara_messenger','phara_messenger_bootstrap')),'db-role');out=docker('exec','-i','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=10000',ids[service],'psql','-X','-w','-q','-At','-v','ON_ERROR_STOP=1','-U',r,'-d',dbname,'-f','-',data=raw,timeout=20);need(len(out)<=1024,'db-output-bound');return out.decode('ascii').strip()
def module(name,pin):
 p=ROOT_TRUST/(name+'.py');raw=read(p,{0});need(sha(raw)==pin,'trusted-root-source-pin');m=types.ModuleType('recovery_'+name.replace('-','_'));m.__file__=str(p);sys.modules[m.__name__]=m;exec(compile(raw,str(p),'exec'),m.__dict__);return m

def journal_gate(raw):
 need(sha(raw)==JOURNAL_SHA,'exact-original-journal-sha');r=js(raw);need(canon(r)==raw and r['kind']=='paired-numbered-maintenance-v1' and r['phase']=='writers-stopped' and r['approvalSHA256']==APPROVAL and sha(canon(r['approved']))==APPROVAL and r['sqlStarted'] is False and r['targetVerified'] is False and r['prepoint'] is None and r['postpoint'] is None and r['targetMarkers'] is None and r['holdIdentitySHA256']==HOLD and type(r['barrierAt'])is int,'strict-pre-sql-only');a=r['approved'];need(a['oldPresence']['schema']==a['oldVoice']['schema']==OLD and a['oldPresence']['release']==a['plan']['oldRelease']==a['oldVoice']['release'] and a['oldPresence']['image']==a['plan']['oldImage']==a['oldVoice']['image'] and set(a['oldPresence']['anchors'])==set(SERVICES),'old-approved-scope');return r

def component(name):return canon({'kind':'paired-numbered-maintenance-v1','component':name,'approvalSHA256':APPROVAL})
class Recovery:
 def __init__(self,owner,raw,r):
  self.owner=owner;self.raw=raw;self.r=r;self.a=r['approved'];self.old=self.a['oldPresence'];self.anchors=self.old['anchors'];self.ids={k:v['id'] for k,v in self.anchors.items()};need(len(set(self.ids.values()))==7 and all(HEX.fullmatch(v) for v in self.ids.values()),'unique-old-ids');self.stage=pathlib.Path(self.a['stage']);need(self.stage.parent==ROOT and self.stage.name.startswith('.release.review') and self.stage.resolve()==self.stage,'exact-inactive-stage');self.deleted=False
  self.holdmod=module('operator-hold-review','0b01c58de0ebb6b52fa78c137e8ef095dc3c2d0e301fcbec557bbf58b30abed7');self.rootmod=module('operator-root-hold','76b2d48ef5033c9172ee4109cdcb6a07d27bb68fcaa1e913a66aaeea2d2d898a');self.transport=self.rootmod.Transport(self.holdmod,owner,APPROVAL,self.a)
  ports=self.anchors['livekit']['ports'];self.lan=ports['7881/tcp'][0]['HostIp'];need(ipaddress.IPv4Address(self.lan).is_private,'old-sfu-lan');self.candidate=self.holdmod.plan(APPROVAL,self.lan,ports,{k:True for k in ('linux','rootfulDocker','localUnixSocket','nftSupported','ipv4DNATAfterPriorityMinus310','noOtherPublicSFUBinding','tableAbsent','noForwardingBypass')});self.table=self.candidate['desired']['table']
 def lock(self):
  s=(ROOT/'.deploy.lock').lstat();a=os.fstat(9);need(stat.S_ISREG(s.st_mode) and s.st_uid==self.owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600 and (s.st_dev,s.st_ino)==(a.st_dev,a.st_ino),'original-fd9');fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
 def marker(self):
  self.lock();need(read(ROOT/J,{self.owner})==self.raw and read(ROOT/PT,{self.owner})==component('presence') and read(ROOT/VT,{self.owner})==component('voice') and read(ROOT/P,{self.owner})==canon(self.old) and read(ROOT/V,{self.owner})==canon(self.a['oldVoice']) and sha(read(ROOT/'.messenger.enabled',{self.owner}))==self.a['oldMessengerEnabledSHA256'] and not any(os.path.lexists(ROOT/n) for n in BLOCKERS),'sticky-old-markers')
 def sources(self):
  for n,h in self.old['sources'].items():need(safe(n) and HEX.fullmatch(h) and sha(read(ROOT/n,{self.owner}))==h,'old-source-drift')
  need(read(ROOT/'.messenger.release',{self.owner}).strip()==('phara:'+self.old['release']).encode() and [x for x in read(ROOT/'.env',{self.owner}).splitlines() if x.startswith(b'PHARA_IMAGE=')]==[('PHARA_IMAGE=phara:'+self.old['release']).encode()],'old-release-state')
  config={'presenceEnv':sha(read(ROOT/'.presence-private-managed/presence.env',{self.owner})),'voiceEnv':sha(read(ROOT/'.voice-regular-managed/regular-direct.env',{self.owner})),'voiceConfig':sha(read(ROOT/'.voice-regular-managed/config.json',{self.owner})),'presenceMounts':{k:self.anchors[k]['mounts'] for k in ('app','messenger')},'sfuMounts':self.anchors['livekit']['mounts']};need(sha(canon(config))==self.a['plan']['privateConfigurationSHA256'] and self.transport.keys()==self.r['privateKeysSHA256'],'old-private-config-keys')
 def anchor(self,k,running=None):
  i=self.ids[k];a=self.anchors[k];label=view('container',i,'(index .Config.Labels "com.docker.compose.service")');need(view('container',i,'.Id')==i and view('container',i,'(index .Config.Labels "com.docker.compose.project")')=='phara' and label in (('workspace-postgres','postgres') if k=='postgres' else (k,)),'old-container-label');mounts=sorted([m['Type'],m.get('Name',''),m['Source'],m['Destination'],m['RW']] for m in view('container',i,'.Mounts'));nets=sorted(view('container',i,'.NetworkSettings.Networks'));ports=view('container',i,'.HostConfig.PortBindings') or {};need({'id':i,'image':view('container',i,'.Image'),'mounts':mounts,'networks':nets,'ports':ports}==a,'old-container-anchor');state=view('container',i,'.State.Running');need(type(state)is bool and (running is None or state is running),'old-container-state');return i
 def health(self,k):
  i=self.anchor(k,True)
  if k not in ('caddy','livekit'):need(view('container',i,'.State.Health.Status')=='healthy','old-container-health')
  return i
 def catalog(self,barrier):
  for k,n,dbn,role,table in [('workspace',72,'phara','phara','phara_schema_migrations'),('messenger',11,'messenger','phara_messenger_bootstrap','messenger_schema_migrations')]:
   q=f"SELECT current_database()='{dbn}' AND current_user='{role}' AND session_user='{role}' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,{n})) FROM public.{table});".encode();need(db(self.ids,k,q)=='t','exact-old-ledger')
   if barrier:need(db(self.ids,k,b"SELECT NOT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend');")=='t','old-writer-barrier')
  raw=read(self.stage/'deploy/schema-guards/paired-73-13-maintenance-review.json',{self.owner});need(sha(raw)==CATALOG_SHA,'catalog-manifest-pin');m=js(raw);need(m['oldSchema']==OLD,'catalog-old-pin');scope=self.old['scope'];inc=self.old['incarnation'];need(UUID.fullmatch(scope) and UUID.fullmatch(inc),'scope-format')
  for n in m['oldChecks']:
   need(safe(n),'catalog-query-path');q=read(self.stage/n,{self.owner});need(sha(q)==m['files'][n],'catalog-source-pin');kind='messenger' if '/messenger-' in n else 'workspace'
   if 'prior-voice' in n or 'voice-target' in n:q=b'SET search_path=public,pg_catalog;\n'+q
   need(db(self.ids,kind,q,'phara_messenger' if kind=='messenger' else 'phara')==m['checks'][n],'old-catalog-acl')
  for kind,table,role in [('workspace','phara_platform_config','phara'),('messenger','messenger_platform_config','phara_messenger')]:
   q=f"SELECT (SELECT count(*) FROM public.{table})=1 AND EXISTS(SELECT 1 FROM public.{table} WHERE singleton AND server_scope='{scope}'::uuid);".encode();need(db(self.ids,kind,q,role)=='t','old-database-scope')
  q=f"SELECT EXISTS(SELECT 1 FROM public.phara_presence_review_epoch WHERE singleton AND phase='open' AND incarnation='{inc}'::uuid);".encode();need(db(self.ids,'workspace',q,'phara')=='t','old-incarnation')
 def flags(self):
  groups={'app':{'PHARA_PRESENCE_ENABLED':'1','PHARA_PRESENCE_PRIVATE_ENABLED':'1','PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED':'1','PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED':'1','PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED':'0','PHARA_VISUAL_BOARD_READ_ENABLED':'1','PHARA_VISUAL_BOARD_COMMENTS_ENABLED':'1','PHARA_VISUAL_BOARD_LIVE_ENABLED':'1'},'messenger':{'PHARA_PRESENCE_DIRECT_ENABLED':'1','PHARA_PRESENCE_MEMBERS_ENABLED':'1','PHARA_MESSENGER_CHANNEL_INFO_ENABLED':'true','PHARA_VOICE_ENABLED':'false','PHARA_VOICE_CANARY_REQUESTED':'false','PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED':'false','PHARA_VOICE_REGULAR_DIRECT_REQUESTED':'true'}}
  for k,expected in groups.items():
   names=set(expected)|({'PHARA_MESSENGER_DISCUSSIONS_ENABLED'} if k=='messenger' else set());cond=' '.join('(eq (index (split . "=") 0) "'+n+'")' for n in sorted(names));fmt='{{range .Config.Env}}{{if or '+cond+'}}{{println .}}{{end}}{{end}}';lines=docker('container','inspect','--format',fmt,self.ids[k]).decode('ascii').splitlines();actual=dict(x.split('=',1) for x in lines if x);need(len(actual)==len([x for x in lines if x]) and actual==expected,'old-active-flags')
  network=self.old['network'];need(view('network',network['id'],'.Name')==network['name'] and view('network',network['id'],'.Internal') is True,'old-private-network-id');
 def hold(self):  self.lock();raw=command(['/usr/sbin/nft','-j','-a','list','table','inet',self.table]);proof=self.holdmod.nft_readback(self.candidate,js(raw));need(proof['identitySHA256']==HOLD,'old-native-hold-identity');return True
 def firewall_boundary(self):
  need(b'(nf_tables)' in command(['/usr/sbin/iptables','--version']) and not any(l.startswith(b'-A ') for l in command(['/usr/sbin/iptables-legacy-save']).splitlines()),'old-firewall-backend');rows=js(command(['/usr/sbin/nft','-j','list','ruleset']))['nftables'];need(not any('flowtable' in x for x in rows),'old-flowtable-present')
  for x in rows:
   if 'chain' in x:
    c=x['chain'];own=c.get('family')=='inet' and c.get('table')==self.table and c.get('name')=='external_sfu';need(c.get('hook')!='ingress' and not(c.get('hook')=='prerouting' and (type(c.get('prio')) is not int or c['prio']<=-310) and not own),'old-firewall-early-hook')
  self.hold()
 def running_ids(self):return set(docker('container','ls','--quiet','--no-trunc','--filter','label=com.docker.compose.project=phara').decode('ascii').splitlines())
 def preflight(self):
  self.marker();self.sources();self.firewall_boundary();need(self.running_ids()=={self.ids['postgres'],self.ids['messenger-postgres']},'old-writers-stopped');
  for k in START+('caddy',):self.anchor(k,False)
  for k in ('postgres','messenger-postgres'):self.health(k)
  self.catalog(True);self.flags();report('Exact old schema/catalogue/ACL/scope, writers stopped, original IDs, markers and hold verified.')
 def claim(self):
  self.marker();dir=ROOT/'.schema-maintenance'/('paired-'+APPROVAL)/'verified-receipts';need(dir.resolve()==dir and dir.is_dir() and dir.stat().st_uid==self.owner,'recovery-receipt-dir');write(dir/'pre-sql-recovery-original-journal.json',self.raw,self.owner);sync(dir);new=canon({**self.r,'phase':'pre-sql-recovery-dispatched','recoveryOriginalJournalSHA256':JOURNAL_SHA,'recoveryStartedAt':int(time.time())});tmp=ROOT/('.paired-old-recovery-'+secrets.token_hex(16));write(tmp,new,self.owner);self.marker();os.replace(tmp,ROOT/J);sync(ROOT);self.raw=new;self.marker();return dir
 def start(self,k):
  self.marker();self.hold();i=self.anchor(k,False);docker('container','start',i);self.anchor(k,True);self.hold();report('Started exact original '+k+' container.')
 def wait_private(self):
  cfg=read(ROOT/'.voice-regular-managed/regular-direct.env',{self.owner});lines=[x.split(b'=',1)[1] for x in cfg.splitlines() if x.startswith(b'PHARA_REGULAR_VOICE_CONTROL_IP=')];need(len(lines)==1,'voice-control-ip');ctrl=lines[0].decode('ascii');need(ipaddress.IPv4Address(ctrl).is_private,'voice-control-ip');
  for _ in range(35):
   self.marker();self.hold()
   try:
    for k in ('platform','app','messenger'):i=self.health(k);docker('exec',i,'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz')
    docker('exec',self.ids['messenger'],'/usr/local/bin/phara','check','http://'+ctrl+':7880/');docker('exec',self.ids['app'],'/usr/local/bin/phara','presence-private-file-metadata','owner');docker('exec',self.ids['messenger'],'/usr/local/bin/phara','presence-private-file-metadata','messenger');docker('exec',self.ids['messenger'],'/usr/local/bin/phara','presence-private-local-state','enabled');self.health('livekit');return True
   except Exception:time.sleep(2)
  return False
 def private_checks(self):
  need(self.running_ids()=={self.ids[k] for k in SERVICES if k!='caddy'},'old-private-running-set');self.sources();self.catalog(False);self.flags();need(self.wait_private(),'old-private-ready');report('Original app/platform/Messenger and private Presence/SFU ready under hold.')
 def reopen(self):
  self.marker();self.hold();self.anchor('caddy',False);self.deleted=True;command(['/usr/sbin/nft','delete','table','inet',self.table]);tables=js(command(['/usr/sbin/nft','-j','list','tables']))['nftables'];need(not any(x.get('table',{}).get('name')==self.table for x in tables),'hold-delete-unconfirmed');docker('container','start',self.ids['caddy']);self.anchor('caddy',True)
  for _ in range(10):
   try:
    out=command(['/usr/bin/curl','--noproxy','*','--proto','=https','--resolve','phara.friendlyfire.games:443:'+self.lan,'--fail','--silent','--max-time','10','https://phara.friendlyfire.games/readyz']);need(out in (b'ready',b'ready\n'),'old-https-ready');return True
   except Exception:time.sleep(1)
  return False
 def clear(self,dir):
  self.marker();self.sources();self.catalog(False);self.flags();need(self.running_ids()==set(self.ids.values()),'old-final-running-set')
  for k in SERVICES:self.health(k)
  for k in ('app','platform','messenger'):docker('exec',self.ids[k],'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz')
  docker('exec',self.ids['messenger'],'/usr/local/bin/phara','presence-private-local-state','enabled')
  receipt=canon({'status':'old-pre-sql-restored','schema':OLD,'approvalSHA256':APPROVAL,'originalJournalSHA256':JOURNAL_SHA,'holdIdentitySHA256':HOLD,'oldRelease':self.old['release'],'oldPresenceSHA256':sha(canon(self.old)),'oldVoiceSHA256':sha(canon(self.a['oldVoice']))});write(dir/'pre-sql-recovery-verified.json',receipt,self.owner);sync(dir);self.marker()
  for n,b in ((PT,component('presence')),(VT,component('voice')),(J,self.raw)):
   self.lock();need(read(ROOT/n,{self.owner})==b,'conditional-marker-remove');(ROOT/n).unlink();sync(ROOT)
  report('OLD 72/11 restored, local HTTPS ready, original markers preserved, recovery receipt retained.')
 def close_public(self):
  for k in ('caddy','livekit'):
   try:
    i=self.anchor(k)
    if view('container',i,'.State.Running') is True:docker('container','stop','--time','15',i)
   except Exception:pass
 def recover(self):
  self.preflight();dir=self.claim()
  try:
   for k in START:self.start(k)
   self.private_checks();need(self.reopen(),'old-https-not-ready');self.clear(dir)
  except Exception:
   self.close_public()
   raise

def main():
 p=argparse.ArgumentParser(description=__doc__);p.add_argument('--approve-old-recovery',required=True);a=p.parse_args();need(a.approve_old_recovery==APPROVAL and sys.platform=='linux' and sys.flags.isolated and os.geteuid()==0,'explicit-old-recovery-approval');owner=pwd.getpwnam('phara-deploy').pw_uid;need(ROOT.resolve()==ROOT and ROOT.stat().st_uid==owner,'old-host-owner');lp=ROOT/'.deploy.lock';s=lp.lstat();need(lp.resolve()==lp and stat.S_ISREG(s.st_mode) and s.st_uid==owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600,'original-lock');fd=os.open(lp,os.O_RDWR|os.O_NOFOLLOW);a=os.fstat(fd);need((s.st_dev,s.st_ino)==(a.st_dev,a.st_ino),'original-lock-inode');fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
 try:
  if fd!=9:os.dup2(fd,9,inheritable=True)
  else:os.set_inheritable(9,True)
  raw=read(ROOT/J,{owner});r=journal_gate(raw);Recovery(owner,raw,r).recover()
 finally:
  if fd!=9:os.close(9)
  os.close(fd)
if __name__=='__main__':
 try:main()
 except Exception as e:sys.exit('OLD_RECOVERY_REFUSED '+(str(e) if isinstance(e,Refused) and re.fullmatch('[a-z0-9-]+',str(e)) else type(e).__name__))
