"""Root-side review-only old recovery hold witness. Existing root transport
operations and native inspection retained. No arbitrary argv or privilege
acquisition. Must be transported by a separately reviewed single-approval broker.
"""
import hashlib,json,re,ipaddress,pathlib,stat
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');P='.presence-private.enabled';V='.voice-regular.enabled'
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def digest(v):return hashlib.sha256(canon(v)).hexdigest()
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None

def chains(rows,name):
 need(type(rows)is list and not any('flowtable' in x for x in rows),'root-recovery-flowtable');found=0
 for row in rows:
  if 'chain' in row:
   c=row['chain'];own=c.get('family')=='inet' and c.get('table')==name and c.get('name')=='external_sfu';found+=int(own);need(c.get('hook')!='ingress' and not(c.get('hook')=='prerouting' and (type(c.get('prio')) is not int or c['prio']<=-310) and not own),'root-recovery-early-hook');need(not own or c.get('hook')=='prerouting' and c.get('prio')==-310,'root-recovery-own-hook')
 need(found==1,'root-recovery-own-hook-count')
class Hold:
 def __init__(self,transport,rootmod,authorization,explicit_operator_digest):
  self.t=transport;self.rm=rootmod;self.a=authorization;self.h=explicit_operator_digest;need(valid(self.h) and digest(self.a)==self.h and self.a['preparedSHA256']==self.t.approval,'root-recovery-human-binding');self.removed=None
 def bound(self,h,c):
  need(h==self.h and c==self.t.approval,'root-recovery-operator-binding');r=self.t.record();need(r.get('sqlStarted') is False and r.get('targetVerified') is False and r.get('targetMarkers') is None and r.get('postpoint') is None and r.get('singleOperatorApprovalSHA256')==h and r.get('streamlinedAuthorization')==self.a,'root-recovery-no-sql');old=r['approved']['oldPresence'];need(old['schema']==r['approved']['oldVoice']['schema']=={'workspace':72,'messenger':11} and self.rm.read_fixed(ROOT/P,{self.t.owner},0o600)==canon(old) and self.rm.read_fixed(ROOT/V,{self.t.owner},0o600)==canon(r['approved']['oldVoice']) and self.t.keys()==self.a['actualPreflight']['privateKeysSHA256'],'root-recovery-original-markers-keys');return r
 def held_safety(self,r):
  t=self.t;candidate=t.candidate;need(candidate is not None and candidate['approvalSHA256']==t.approval,'root-recovery-candidate');name=candidate['desired']['table'];anchors=r['approved']['oldPresence']['anchors'];s=anchors['livekit'];i=s['id'];need(t.docker_view(i,'.Image')==s['image'] and t.docker_view(i,'.HostConfig.PortBindings')==s['ports'],'root-recovery-sfu-bindings');lan=s['ports']['7881/tcp'][0]['HostIp'];need(ipaddress.IPv4Address(lan).is_private,'root-recovery-lan');need(b'(nf_tables)' in t.run(['/usr/sbin/iptables','--version']) and not any(x.startswith(b'-A ') for x in t.run(['/usr/sbin/iptables-legacy-save']).splitlines()),'root-recovery-firewall-backend');rows=self.rm.json_read(t.run(['/usr/sbin/nft','-j','list','ruleset']))['nftables'];chains(rows,name);need({x for x in t.table_names() if x[1].startswith('phara_hold_')}=={('inet',name)},'root-recovery-single-hold');addresses=self.rm.json_read(t.run(['/usr/sbin/ip','-j','address','show']));ifs=[v['ifname'] for v in addresses for a in v.get('addr_info',[]) if a.get('family')=='inet' and a.get('local')==lan];need(len(ifs)==1 and re.fullmatch('[a-zA-Z0-9_.-]{1,15}',ifs[0]),'root-recovery-interface');links=self.rm.json_read(t.run(['/usr/sbin/ip','-j','-details','link','show','dev',ifs[0]]));need(len(links)==1 and not links[0].get('xdp'),'root-recovery-xdp');
  for direction in ('ingress','egress'):need(self.rm.json_read(t.run(['/usr/sbin/tc','-j','filter','show','dev',ifs[0],direction]))==[],'root-recovery-tc')
  routes=self.rm.json_read(t.run(['/usr/sbin/ip','-j','route','show','table','all']));need(any(x.get('type')=='local' and x.get('dst')==lan for x in routes),'root-recovery-route');need(stat.S_ISSOCK(pathlib.Path('/var/run/docker.sock').stat().st_mode),'root-recovery-socket');sec=self.rm.json_read(t.run(['/usr/bin/docker','info','--format','{{json .SecurityOptions}}']));need(type(sec)is list and not any('rootless' in str(x).lower() for x in sec),'root-recovery-rootful');return {'holdDesiredSHA256':candidate['desiredSHA256'],'nativeIdentitySHA256':t.readback(),'privateKeysSHA256':t.keys(),'bindingSHA256':digest(s['ports'])}
 def observe_recovery_hold(self,h,c,expected):
  r=self.bound(h,c);t=self.t;need(r.get('holdIdentitySHA256')==expected,'root-recovery-expected-hold');
  if expected is None:
   need(r['phase'] in ('approved-drain','hold-dispatched','pre-sql-recovery-dispatched') and t.identity is None and not t.deleted,'root-recovery-absence-phase');candidate=t.actual_backend(r);need(t.initial==digest({'approvalSHA256':c,'holdDesiredSHA256':candidate['desiredSHA256'],'privateKeysSHA256':t.keys()}),'root-recovery-absence-preflight-drift');state='confirmed-absent-before-hold';proof={'holdDesiredSHA256':candidate['desiredSHA256'],'nativeAbsenceConfirmed':True,'privateKeysSHA256':t.keys()}
  else:
   need(valid(expected) and not t.deleted and expected==t.identity,'root-recovery-hold-identity');proof=self.held_safety(r);need(proof['nativeIdentitySHA256']==expected,'root-recovery-native-identity');state='exact-held'
  return {'authorizationSHA256':h,'combinedApprovalSHA256':c,'state':state,'identitySHA256':expected,'nativeObservationSHA256':digest(proof)}
 def delete_recovery_hold(self,h,c,identity):
  r=self.bound(h,c);t=self.t;need(r['phase']=='pre-sql-recovery-dispatched' and valid(r.get('recoveryOriginalJournalSHA256')) and self.removed is None and self.observe_recovery_hold(h,c,identity)['state']=='exact-held','root-recovery-delete-phase');old=r['approved']['oldPresence'];
  # Independently observe exact current original private running IDs before
  # reopening. Existing Caddy may be unchanged when drain failed before stop.
  for k in ('platform','app','messenger','livekit','postgres','messenger-postgres'):
   i=old['anchors'][k]['id'];need(t.docker_view(i,'.Image')==old['anchors'][k]['image'] and t.docker_view(i,'.State.Running') is True,'root-recovery-private-running')
   if k in ('platform','app','messenger','postgres','messenger-postgres'):need(t.docker_view(i,'.State.Health.Status')=='healthy','root-recovery-private-health')
   if k in ('platform','app','messenger'):t.run(['/usr/bin/docker','exec',i,'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz'])
  for k,db,role,table,version in (('postgres','phara','phara','phara_schema_migrations',72),('messenger-postgres','messenger','phara_messenger_bootstrap','messenger_schema_migrations',11)):
   q=f"SELECT current_database()='{db}' AND current_user='{role}' AND session_user='{role}' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,{version})) FROM public.{table});";raw=t.run(['/usr/bin/docker','exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000',old['anchors'][k]['id'],'psql','-X','-w','-q','-At','-v','ON_ERROR_STOP=1','-U',role,'-d',db,'-c',q]);need(raw in (b't',b't\n'),'root-recovery-exact-old-ledger')
  t.run(['/usr/bin/docker','exec',old['anchors']['messenger']['id'],'/usr/local/bin/phara','presence-private-local-state','enabled']);need(self.observe_recovery_hold(h,c,identity)['state']=='exact-held','root-recovery-delete-readback');name=t.candidate['desired']['table'];t.run(['/usr/sbin/nft','delete','table','inet',name]);need(('inet',name) not in t.table_names(),'root-recovery-delete-unconfirmed');t.deleted=True;self.removed=identity;return True
 def verify_recovery_hold_absent(self,h,c):
  r=self.bound(h,c);t=self.t;need(r['phase']=='pre-sql-recovery-dispatched','root-recovery-final-phase');identity=r.get('holdIdentitySHA256')
  if identity is None:return self.observe_recovery_hold(h,c,None)['state']=='confirmed-absent-before-hold'
  need(self.removed==identity==t.identity and t.deleted,'root-recovery-final-deleted-identity');t.actual_backend(r);return True

