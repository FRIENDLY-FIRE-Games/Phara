#!/usr/bin/env python3
"""Hosted disposable physical packet proof for review-only hold, no prod IO.
Must be invoked in fresh unshared netns by github-hosted root test runner.
No host namespace handles, host ports or existing firewall changes.
"""
import importlib.util,json,os,pathlib,re,secrets,socket,subprocess,sys,tempfile,threading,time
spec=importlib.util.spec_from_file_location('hold',pathlib.Path(__file__).with_name('paired-73-13-operator-hold-review.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
def need(ok,r):
    if not ok:raise RuntimeError(r)
def run(*a,raw=None):
    p=subprocess.run(a,input=raw,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=10,check=False);need(p.returncode==0,'synthetic-'+pathlib.Path(a[0]).name+'-failed');return p.stdout
class Echo:
    def __init__(self,kind,port):
        self.sock=socket.socket(socket.AF_INET,kind);self.sock.bind(('192.168.249.1' if port==7880 else '192.168.249.5',port));self.sock.settimeout(.2);self.done=False
        if kind==socket.SOCK_STREAM:self.sock.listen(8)
        self.kind=kind;self.thread=threading.Thread(target=self.loop,daemon=True);self.thread.start()
    def loop(self):
        while not self.done:
            try:
                if self.kind==socket.SOCK_STREAM:
                    c,_=self.sock.accept()
                    with c:c.settimeout(.2);c.sendall(c.recv(8))
                else:
                    data,p=self.sock.recvfrom(8);self.sock.sendto(data,p)
            except OSError:pass
    def close(self):self.done=True;self.thread.join(1);self.sock.close()
def main():
    host=os.environ.get('PHARA_HOLD_HOST_NETNS','');here=os.readlink('/proc/self/ns/net');need(os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and os.environ.get('PHARA_HOLD_NETNS_FIXTURE')=='1' and os.geteuid()==0 and re.fullmatch(r'net:\[[0-9]+\]',host) and here!=host and not pathlib.Path('/opt/phara').exists(),'synthetic-isolated-boundary')
    ip='/usr/sbin/ip';nft='/usr/sbin/nft';nsenter='/usr/bin/nsenter';need(json.loads(run(ip,'-j','route','show'))==[] and [i['ifname'] for i in json.loads(run(ip,'-j','link','show'))]==['lo'],'synthetic-fresh-network')
    need(not any('table' in x for x in json.loads(run(nft,'-j','list','ruleset'))['nftables']),'synthetic-empty-firewall')
    # Nested disposable sender network; no host namespace or public route.
    sender=subprocess.Popen(['/usr/bin/unshare','--net','/usr/bin/sleep','90'],stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL);echo=[]
    try:
        for _ in range(50):
            if os.readlink(f'/proc/{sender.pid}/ns/net')!=here:break
            time.sleep(.02)
        else:raise RuntimeError('synthetic-sender-netns')
        run(ip,'link','set','lo','up');run(ip,'link','add','phara_rx','type','veth','peer','name','phara_tx');run(ip,'link','set','phara_tx','netns',str(sender.pid));run(ip,'address','add','192.168.249.1/30','dev','phara_rx');run(ip,'link','set','phara_rx','up')
        prefix=(nsenter,'--target',str(sender.pid),'--net','--');run(*prefix,ip,'link','set','lo','up');run(*prefix,ip,'address','add','192.168.249.2/30','dev','phara_tx');run(*prefix,ip,'link','set','phara_tx','up')
        run(ip,'address','add','192.168.249.5/32','dev','lo')
        # Real DNAT before local socket delivery models the actual Docker port
        # publish hook (priority -100), without exposing a host port/daemon.
        baseline=b'create table ip phara_fixture_dnat\ncreate chain ip phara_fixture_dnat pre { type nat hook prerouting priority -100; policy accept; }\nadd rule ip phara_fixture_dnat pre ip daddr 192.168.249.1 tcp dport 7881 dnat to 192.168.249.5:7881\nadd rule ip phara_fixture_dnat pre ip daddr 192.168.249.1 udp dport 7882 dnat to 192.168.249.5:7882\n'
        run(nft,'-f','-',raw=baseline);baseline_rules=json.loads(run(nft,'-j','-a','list','table','ip','phara_fixture_dnat'))
        echo=[Echo(socket.SOCK_STREAM,7881),Echo(socket.SOCK_DGRAM,7882),Echo(socket.SOCK_STREAM,7880)]
        client="import socket,sys; p=int(sys.argv[1]);s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM if p==7882 else socket.SOCK_STREAM);s.settimeout(.6);ok=False\ntry:\n s.connect(('192.168.249.1',p));s.sendall(b'fixture');ok=s.recv(8)==b'fixture'\nexcept OSError:pass\nprint('reachable' if ok else 'blocked')"
        def test(want):
            observed=[run(*prefix,sys.executable,'-I','-c',client,str(p)).strip()==b'reachable' for p in (7881,7882,7880)];need(observed==want,'synthetic-exact-packet-policy')
        test([True,True,True]);a=secrets.token_hex(32);lan='192.168.249.1';cfg=m.plan(a,lan,{'7881/tcp':[{'HostIp':lan,'HostPort':'7881'}],'7882/udp':[{'HostIp':lan,'HostPort':'7882'}]},{k:True for k in ('linux','rootfulDocker','localUnixSocket','nftSupported','ipv4DNATAfterPriorityMinus310','noOtherPublicSFUBinding','tableAbsent','noForwardingBypass')})
        table=cfg['desired']['table'];need(re.fullmatch('phara_hold_[a-f0-9]{24}',table),'synthetic-table-name')
        with tempfile.TemporaryDirectory(prefix='phara-hold-fixture-') as tmp:
            marker=pathlib.Path(tmp)/'journal';last=None
            def state(phase,**fields):
                nonlocal last
                need(last is None and not marker.exists() or last is not None and marker.read_bytes()==last,'synthetic-sticky-drift');data=m.canonical({'fixtureOnly':True,'phase':phase,'approvalSHA256':a,**fields});new=marker.with_suffix('.next')
                with new.open('xb') as f:f.write(data);f.flush();os.fsync(f.fileno())
                os.replace(new,marker);fd=os.open(tmp,os.O_RDONLY|os.O_DIRECTORY);os.fsync(fd);os.close(fd);last=data
            state('hold-dispatched');run(nft,'-f','-',raw=cfg['transaction'].encode('ascii'))
            def read():return m.nft_readback(cfg,json.loads(run(nft,'-j','-a','list','table','inet',table)))
            proof=read();state('hold-verified',identitySHA256=proof['identitySHA256']);test([False,False,True]);need(read()==proof,'synthetic-nft-identity-drift')
            # Refuse partial, prove exact target-held contract independently of
            # separate actual DB/media rehearsal. No production authorization.
            journal={'phase':'target-markers-committed-held','approvalSHA256':a,'holdSHA256':cfg['desiredSHA256'],'sqlStarted':True,'targetVerified':True,'commonMarkerHeld':True,'bothComponentMarkersHeld':True,'prepointVerified':True,'postpointVerified':True,'promotedControllerVerified':True};target={'schema':{'workspace':73,'messenger':13},**{k:True for k in ('actualExactScopeReady','directMembersReady','boardReady','channelInfoReady','regularVoiceReady','additionalDeliveryDisabled','caddyStopped','sameIngressIdentityAndKeys','authenticatedPrivateProbe')}}
            try:m.release_plan(cfg,proof['observed'],journal,{**target,'schema':{'workspace':73,'messenger':11}});raise AssertionError('partial-release-allowed')
            except m.Refused:pass
            test([False,False,True]);state('target-markers-committed-held',identitySHA256=proof['identitySHA256']);decision=m.release_plan(cfg,read()['observed'],journal,target);need(decision['deleteOnlyTable']=={'family':'inet','name':table},'synthetic-delete-scope');state('hold-delete-dispatched',identitySHA256=proof['identitySHA256']);need(read()==proof,'synthetic-predelete-drift');run(nft,'delete','table','inet',table);need([x['table']['name'] for x in json.loads(run(nft,'-j','list','ruleset'))['nftables'] if 'table' in x]==['phara_fixture_dnat'] and json.loads(run(nft,'-j','-a','list','table','ip','phara_fixture_dnat'))==baseline_rules,'synthetic-owned-table-removal');test([True,True,True]);state('fixture-complete');print('PASS isolated actual pre-DNAT TCP7881/UDP7882 hold, TCP7880 unchanged, exact native rule identity, partial-target refusal and scoped deletion')
    finally:
        for e in echo:e.close()
        sender.terminate();sender.wait(timeout=5)
if __name__=='__main__':
    try:main()
    except Exception as e:sys.exit('isolated hold rehearsal refused: '+str(e) if isinstance(e,RuntimeError) and re.fullmatch('synthetic-[a-z0-9-]+',str(e)) else 'isolated hold rehearsal refused')
