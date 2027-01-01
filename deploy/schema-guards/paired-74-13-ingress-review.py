"""Review-only exact Phara ingress choreography. No CLI, auto-deploy or activation.

Uses a caller-held original FD9 and already-approved CombinedJournal. The
current SecureStore still refuses actual drain/clear until full recovery and
media rehearsal. Do not remove that refusal based on this module's tests.
"""
import ipaddress,re,time
OLD={'workspace':72,'messenger':11};TARGET={'workspace':74,'messenger':13}
SERVICE_ORDER=('caddy','messenger','livekit','app','platform')
HEX=re.compile('[a-f0-9]{64}')
SFU_TAG='livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c'
SFU_CHILD='sha256:c706987d9ce8f8259cf715c26d1ae079e9b381546a1fb3b012d363bd44ec0e8f'
CADDY_TAG='caddy:2.11.9-alpine'
class Refused(ValueError):pass
def need(ok,reason):
    if not ok:raise Refused(reason)

def ingress_shape(a):
    """Only the exact Caddy/SFU topology already active; no extra public ports."""
    caddy,sfu=a['caddy'],a['livekit'];cp=caddy['ports'];sp=sfu['ports']
    need(set(cp)=={'80/tcp','443/tcp'} and set(sp)=={'7881/tcp','7882/udp'},'ingress-port-shape')
    for port in ('80','443'):
        b=cp[port+'/tcp'];need(len(b)==1 and b[0]['HostPort']==port,'caddy-binding')
        ip=ipaddress.ip_address(b[0]['HostIp']);need(ip.version==4,'caddy-binding-ipv4')
    lan=sp['7881/tcp'][0]['HostIp'];ip=ipaddress.ip_address(lan)
    need(ip.version==4 and ip.is_private and not ip.is_loopback and sp=={'7881/tcp':[{'HostIp':lan,'HostPort':'7881'}],'7882/udp':[{'HostIp':lan,'HostPort':'7882'}]},'sfu-lan-binding')
    need(all(not a[k]['ports'] for k in ('app','messenger','platform','postgres','messenger-postgres')),'public-writer-port')
    need([m for m in caddy['mounts'] if m[3]=='/etc/caddy/Caddyfile']==[['bind','','/opt/phara/deploy/Caddyfile.messenger','/etc/caddy/Caddyfile',False]],'dedicated-caddy')
    need(sorted(sfu['networks'])==['phara_voice-regular-control','phara_voice-regular-media'],'sfu-network-boundary')
    need(all(HEX.fullmatch(a[k]['id']) for k in a),'anchor-id')
    return lan

class Ingress:
    def __init__(self,preflight,journal,hold=None):self.p=preflight;self.j=journal;self.h=preflight.host;self.v=self.h.v;self.hold=hold
    def ids(self):
        # Only exact IDs, no env, command line, credentials, or runtime logs.
        raw=self.v.docker('container','ls','--quiet','--no-trunc','--filter','label=com.docker.compose.project=phara').stdout.decode('ascii').splitlines()
        need(len(raw)==len(set(raw)) and all(HEX.fullmatch(x) for x in raw),'project-running-id-shape');return set(raw)
    def id_state(self,k,old,expected_running):
        self.h.lock();i=self.v.ids(k);self.v.check_id(i,k);need(i==old[k]['id'] and self.h.anchor(i,k,ready=False)==old[k],'ingress-anchor-drift')
        need(self.v.view('container',i,'.State.Running') is expected_running,'ingress-running-drift');return i
    def source_identity(self,old):
        self.h.lock();self.p.verify_pins();lan=ingress_shape(old)
        for k,tag in [('caddy',CADDY_TAG),('livekit',SFU_TAG)]:
            i=old[k]['id'];self.v.check_id(i,k);need(self.v.view('container',i,'.Config.Image')==tag and self.v.view('container',i,'.Image')==old[k]['image'],'exact-ingress-image')
        self.v.exact_sfu(old['livekit']['id']);need(self.v.view('container',old['livekit']['id'],'.ImageManifestDescriptor')['digest']==SFU_CHILD,'sfu-child-pin')
        _,cfg=self.v.config(self.h.origin);need(cfg['PHARA_REGULAR_VOICE_HOST_LAN_IPV4']==lan,'sfu-approved-lan');return cfg
    def isolated(self,old):
        # After workers have stopped, no project job may remain except both
        # DB containers. Reject unknown or foreign endpoints on writer nets.
        allowed={old[k]['id'] for k in ('postgres','messenger-postgres')};need(self.ids()==allowed,'project-writer-barrier')
        networks={n for a in old.values() for n in a['networks']}
        for n in networks:
            members=self.v.view('network',n,'.Containers') or {};need(type(members) is dict and set(members)<=allowed,'network-writer-barrier')
        for k in SERVICE_ORDER:self.id_state(k,old,False)
        self.p.runner.writer_barrier()
    def drain(self,r,now):
        """Fixed old stop dispatch, one durable claim; never automatic retry.
        Only the exact existing approved journal can enter; current secure
        store deliberately cannot create it. No arbitrary command argv.
        """
        self.j.exact(r);need(r['phase']=='hold-verified' and not r['sqlStarted'] and now<r['approved']['plan']['expiresAt'],'drain-phase')
        need(self.hold is not None and type(r.get('holdIdentitySHA256')) is str and HEX.fullmatch(r['holdIdentitySHA256']) and self.hold.readback()==r['holdIdentitySHA256'],'verified-hold-before-ingress-drain');approval=r['approved'];need(approval['ingressInterruption'] is True and approval['voiceInterruption'] is True,'explicit-call-interruption')
        old=approval['oldPresence']['anchors'];self.source_identity(old)
        need(self.ids()=={a['id'] for a in old.values()},'unexpected-project-process')
        for k in SERVICE_ORDER:self.id_state(k,old,True)
        cmds=self.j.drain_commands(r,now)
        # Preserve a durable claim before first side effect. Each observed
        # stopped ID is exact, no old start branch once SQL was dispatched.
        n=self.j.update(r,'ingress-drain-dispatched')
        for k,cmd in zip(SERVICE_ORDER,cmds):
            self.j.exact(n);need(self.hold.readback()==n['holdIdentitySHA256'],'hold-drift-during-drain');need(cmd==('/usr/bin/docker','container','stop','--time','15',old[k]['id']),'fixed-drain-command');self.id_state(k,old,True)
            self.v.docker(*cmd[1:],timeout=30);self.id_state(k,old,False)
        need(self.hold.readback()==n['holdIdentitySHA256'],'hold-drift-after-drain');self.isolated(old);proof=self.p.stopped_evidence(n,'oldChecks',OLD)
        need(proof['barrier'] is True and proof['oldCatalogue'] is True and proof['at']<approval['plan']['expiresAt'],'stopped-catalogue')
        return self.j.update(n,'writers-stopped',barrierAt=proof['at'])
    def no_rollback(self,r):
        self.j.exact(r);need(r['sqlStarted'] is False and r['phase'] in ('approved-drain','hold-dispatched','hold-verified','ingress-drain-dispatched','writers-stopped','prepoint-verified'),'old-start-permanently-refused-after-sql')
        # Intentionally no old restart: reviewed full recovery path required.
        raise Refused('old-restart-not-implemented')
    def target_commands(self,r,transition):
        """Return only fixed no-deps product recreation plans; no dispatch.
        SFU start exposes LAN direct media ports before control readies; an
        independent explicit ingress/SFU barrier design is still required.
        """
        self.j.exact(r);need(r['phase']=='compose-promoted' and r.get('renderReceiptSHA256') and r['sqlStarted'] is True and r['targetVerified'] is True and r['postpoint'] and r['prepoint'],'target-postpoint-promotion-required')
        p=r['approved']['plan'];old=r['approved']['oldPresence']['anchors'];stage=r['approved']['stage']
        self.isolated(old);self.p.exact('targetChecks',TARGET,r['approved']['oldPresence']['scope']);self.p.verify_backup_helpers('target')
        plan=transition._compose_recreate_plan(p['targetRelease'],stage,True);base=tuple(plan['commands'][0][:-1]);need(base[-10:]==('up','-d','--wait','--wait-timeout','90','--no-deps','--force-recreate','--no-build','--pull','never'),'fixed-no-deps-plan')
        # Never pass this to a generic operator shell. No Caddy or SFU in
        # Compose up. Same exact previously stopped container IDs only.
        return {'product':tuple(base+(k,) for k in ('platform','app','messenger')),'sfu':('/usr/bin/docker','container','start',old['livekit']['id']),'caddyLast':('/usr/bin/docker','container','start',old['caddy']['id']),'dispatchAllowed':False}
