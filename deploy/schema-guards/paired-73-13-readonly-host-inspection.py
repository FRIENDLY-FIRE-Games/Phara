#!/usr/bin/env python3
"""Bounded read-only host inspection, no sudo, no writes, no secrets output.
Run by installed deploy owner with Docker access; firewall/root privileges may
be needed to observe nftables. No missing capability is treated as passed.
"""
import os,sys,pathlib,subprocess,json,stat,hashlib,re,shutil,ipaddress
ROOT=pathlib.Path('/opt/phara')
PINS={'files': {'compose.messenger.yaml': 'dcd6c2a93b3ca6b566216297a1a97fec35e5f5a1cbc86b6d0ccc00753db70875', 'compose.presence-private.review.yaml': '1376046140e16b235b756edbac10c3ca014fae87d8369f7a7f63b1cc8afc1185', 'compose.voice-regular-direct.yaml': 'e283e9284121b6b22aea119b05f82986e93be85512f8430e905ed27cc5cb6bc1', 'compose.yaml': '675a17e89a7d7b34dd4a594795800665ea55ee0e92b0448acaf682f3edccdf73', 'deploy/Caddyfile': '39d2dc0650e5754b05c451ac19f48ae2b74a96c00edef418b78e92191886fa4b', 'deploy/Caddyfile.messenger': '63daa0d14cf42cf21aec2fb7123f69578ac92ab9f3a7cc9cce819d60045c29aa', 'deploy/messenger-backup.compose.yaml': '6089fbe0c84cc759aa93a5bbf571413b392b2cd9c3d4d71b904a6bd10071b5c9', 'deploy/presence-private-managed-adapter.py': 'e45c4a321d3f30cb3431ac7b56c6a09d5b3858baafcc9f300416fb8eee57e18b', 'deploy/presence-private-managed-contract.py': 'a9bdc7baaf711ac5630690cbb03a5e95b93d846904e11c6ac90759babf9b3fd6', 'deploy/presence-private-managed-transition.py': '7e9d76ccc493e8a036a015a14fc3b00bb209ea5e6a4318cc99ef7d62ecfa83ac', 'deploy/release-schema-gate.py': 'fa1533a609c2879c54697082a7dd7ba307093be86a69a134b73367b0a8e8e2c8', 'deploy/schema-maintenance-runner.py': '2534bfc4ece189986263578344dcb0a51c30462b509842414d943f471cb997bf', 'deploy/verify-deploy-images.py': 'd208b3948ad26cad411aa0ad6f7e63196f164197814e9a83b20da7ed73b01e24', 'deploy/voice-regular-managed-contract.py': '1aff569ca1b06155e7c2258045bce571758c3746cf4a24bc390429ca3461832e', 'deploy/voice-regular-managed-executor.py': '31534e9bae998e7414667a60455dc10a2ff52d237d6a761552b04ee9c2ac4130', 'deploy/workspace-local-backup.compose.yaml': '6258b29aa08daf24826e17f70a12056e20867e38be3a5a959b64a46ba378c64a', 'deploy/workspace-postgres-topology.py': 'd3fdb8a801956cfeaf875d70dd4c8be101ff8424caaf1962223bfc52238993ed'}, 'renderedCompose': {'compose.messenger.yaml': '87f687f8f592ef798e14abe516bb7a0ac7c218c31dfd4baa8eece76a45f31945', 'compose.yaml': '61f5d789692a19e34095051ca8bba8364d4f3a4b4a597c965140583cec554d94'}}
def sha(raw):return hashlib.sha256(raw).hexdigest()
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def run(*a):
    try:
        p=subprocess.run(a,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=12,check=False)
        if p.returncode==0 and len(p.stdout)<=8*1024*1024:return p.stdout
    except (OSError,subprocess.SubprocessError):pass
    return None
def parse(raw):
    try:return json.loads(raw) if raw is not None else None
    except (ValueError,TypeError):return None
def meta(name,hash_it=False):
    p=ROOT/name
    try:
        s=p.lstat();safe=stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_nlink==1 and p.resolve(strict=True)==p and not s.st_mode&0o022 and 0<s.st_size<=1024*1024
        result={'present':True,'regularSafe':safe,'uid':s.st_uid,'gid':s.st_gid,'mode':oct(stat.S_IMODE(s.st_mode))}
        if hash_it and safe:
            fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
            try:
                observed=os.fstat(fd)
                if (observed.st_dev,observed.st_ino,observed.st_size)!=(s.st_dev,s.st_ino,s.st_size):return {'present':True,'race':True}
                raw=os.read(fd,s.st_size+1)
                if len(raw)==s.st_size:result['sha256']=sha(raw)
            finally:os.close(fd)
        return result
    except FileNotFoundError:return {'present':False}
    except OSError:return {'present':True,'unreadable':True}
def dc(*a):
    if a[0]=='context':return run('/usr/bin/docker',*a)
    # Never use a remote context/socket from caller environment.
    if os.getenv('DOCKER_HOST') or os.getenv('DOCKER_CONTEXT'):return None
    try:
        if not stat.S_ISSOCK(pathlib.Path('/var/run/docker.sock').stat().st_mode):return None
    except OSError:return None
    return run('/usr/bin/docker','--host','unix:///var/run/docker.sock',*a)
def view(kind,i,fmt):return parse(dc(kind,'inspect','--format','{{json '+fmt+'}}',i))
def main():
    if sys.platform!='linux' or not ROOT.is_dir():print('{"status":"wrong-host"}');return
    out={'status':'inspection-only','root':os.geteuid()==0,'deployOwnerUID':ROOT.stat().st_uid,'source':{},'markers':{},'privateMetadata':{},'docker':{},'firewall':{},'backup':{}}
    for name,pin in PINS['files'].items():
        m=meta(name,True);m['expectedSource']=m.get('sha256')==pin;m['expectedRendered']=m.get('sha256')==PINS['renderedCompose'].get(name) if name in PINS['renderedCompose'] else False;out['source'][name]=m
    for name in ('deploy/vps.sh','deploy/messenger-vps.sh','deploy/voice-pilot-guard.sh'):out['source'][name]=meta(name,True)
    for name in ('.schema-maintenance.transition','.schema-maintenance.recovery','.presence-private.enabled','.presence-private.transition','.presence-private.rollback','.voice-regular.enabled','.voice-regular.transition','.voice-regular.rollback','.voice-pilot.enabled','.voice-pilot.transition','.voice-pilot.rollback','.messenger.enabled','.messenger.transition'):
        out['markers'][name]=meta(name,True)
    for name in ('.env','.messenger.env','.backup.recipients','.workspace-backup.auth.env','.messenger-backup.auth.env','.messenger-backup.env','.voice-regular-managed/regular-direct.env','.voice-regular-managed/config.json','.presence-private-managed/presence.env'):
        out['privateMetadata'][name]=meta(name,False)
    b=out['backup'];b['availableBytes']=shutil.disk_usage(ROOT).free
    p=ROOT/'.messenger-backup.env'
    try:
        s=p.lstat();b['messengerLocalBackend']=False
        if stat.S_ISREG(s.st_mode) and not p.is_symlink() and p.resolve(strict=True)==p and s.st_size in (len(b'PHARA_MESSENGER_BACKUP_BACKEND=local'),len(b'PHARA_MESSENGER_BACKUP_BACKEND=local\n')):
            fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
            try:
                a=os.fstat(fd);b['messengerLocalBackend']=(a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size) and os.read(fd,s.st_size+1) in (b'PHARA_MESSENGER_BACKUP_BACKEND=local',b'PHARA_MESSENGER_BACKUP_BACKEND=local\n')
            finally:os.close(fd)
    except OSError:b['messengerLocalBackend']=None
    d=out['docker'];context=dc('context','show');d['defaultContext']=context==b'default\n';endpoint=dc('context','inspect','default','--format','{{.Endpoints.docker.Host}}');d['localSocket']=endpoint==b'unix:///var/run/docker.sock\n' and not os.getenv('DOCKER_HOST') and not os.getenv('DOCKER_CONTEXT')
    sec=parse(dc('info','--format','{{json .SecurityOptions}}'));d['rootful']=isinstance(sec,list) and not any('rootless' in str(v).lower() for v in sec) if sec is not None else None
    d['serverVersion']=parse(dc('version','--format','{{json .Server.Version}}'));d['containers']={};lan=None;release=None
    for service in ('app','platform','messenger','postgres','workspace-postgres','messenger-postgres','caddy','livekit'):
        ids=dc('container','ls','--all','--quiet','--no-trunc','--filter','label=com.docker.compose.project=phara','--filter','label=com.docker.compose.service='+service)
        if ids is None:d['containers'][service]={'status':'unavailable'};continue
        ids=ids.decode('ascii','replace').splitlines()
        if not ids:d['containers'][service]={'status':'absent'};continue
        if len(ids)!=1 or not re.fullmatch('[a-f0-9]{64}',ids[0]):d['containers'][service]={'status':'ambiguous'};continue
        i=ids[0];image=view('container',i,'.Image');ports=view('container',i,'.HostConfig.PortBindings') or {};network=view('container',i,'.NetworkSettings.Networks');runstate=view('container',i,'.State.Running');rev=view('container',i,'(index .Config.Labels "org.opencontainers.image.revision")');v={'idSHA256':sha(i.encode()),'running':runstate,'image':image if isinstance(image,str) and re.fullmatch('sha256:[a-f0-9]{64}',image) else None,'networkCount':len(network) if isinstance(network,dict) else None,'networkNamesSHA256':sha(canon(sorted(network))) if isinstance(network,dict) else None,'publicBindingCount':len(ports),'revision':rev if isinstance(rev,str) and re.fullmatch('[a-f0-9]{40,64}',rev) else None}
        if service=='app':release=v['revision']
        if service=='caddy':v['exactExpectedPublicPorts']=set(ports)=={'80/tcp','443/tcp'} and all(isinstance(ports[k],list) and len(ports[k])==1 and ports[k][0].get('HostPort')==k.split('/')[0] for k in ports)
        if service=='livekit':
            try:
                lan=ports['7881/tcp'][0]['HostIp'];a=ipaddress.IPv4Address(lan);v['exactExpectedPublicPorts']=a.is_private and ports=={'7881/tcp':[{'HostIp':lan,'HostPort':'7881'}],'7882/udp':[{'HostIp':lan,'HostPort':'7882'}]};v['lanSHA256']=sha(lan.encode())
                if not v['exactExpectedPublicPorts']:lan=None
            except (KeyError,IndexError,TypeError,ValueError):v['exactExpectedPublicPorts']=False;lan=None
            desc=view('container',i,'.ImageManifestDescriptor');v['childDescriptorSupported']=isinstance(desc,dict) and isinstance(desc.get('digest'),str);v['childDescriptorExact']=v['childDescriptorSupported'] and desc['digest']=='sha256:c706987d9ce8f8259cf715c26d1ae079e9b381546a1fb3b012d363bd44ec0e8f'
            conf=view('container',i,'.Config.Image');v['pinnedSFUTag']=conf=='livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c'
            if v['image']:
                ii=view('image',v['image'],'.Id');repo=view('image',v['image'],'.RepoDigests');v['localImageID']=ii if isinstance(ii,str) and re.fullmatch('sha256:[a-f0-9]{64}',ii) else None;v['localLinuxAMD64']=view('image',v['image'],'.Os')=='linux' and view('image',v['image'],'.Architecture')=='amd64';v['pinnedRepoDigest']=isinstance(repo,list) and any(x in ('livekit/livekit-server@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c','docker.io/livekit/livekit-server@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c') for x in repo)
        d['containers'][service]=v
    if release:
        tag='phara-backup:'+release;bi=view('image',tag,'.Id');b['currentBackupImage']=bi if isinstance(bi,str) and re.fullmatch('sha256:[a-f0-9]{64}',bi) else None;b['currentBackupUserExact']=view('image',tag,'.Config.User')=='10001:10001';b['currentBackupRevisionExact']=view('image',tag,'(index .Config.Labels "org.opencontainers.image.revision")')==release
    f=out['firewall'];nv=run('/usr/sbin/nft','--version');iv=run('/usr/sbin/iptables','--version');f['nftAvailable']=nv is not None;f['iptablesBackend']='nf_tables' if iv and b'(nf_tables)' in iv else 'legacy' if iv and b'(legacy)' in iv else 'unknown';raw=run('/usr/sbin/nft','-j','list','ruleset');doc=parse(raw);f['nftRulesetReadable']=isinstance(doc,dict) and isinstance(doc.get('nftables'),list)
    if f['nftRulesetReadable']:
        f['nftHooks']=[{k:v[k] for k in ('family','type','hook','prio','policy') if k in v} for x in doc['nftables'] if isinstance(x,dict) and isinstance((v:=x.get('chain')),dict) and 'hook' in v];f['nftHooks']=sorted(f['nftHooks'],key=canon);f['nftTables']=sum(isinstance(x,dict) and 'table' in x for x in doc['nftables']);f['existingPharaHold']=any(isinstance(x,dict) and isinstance(x.get('table'),dict) and str(x['table'].get('name','')).startswith('phara_hold_') for x in doc['nftables'])
    ip=shutil.which('ip');addrs=parse(run(ip,'-j','address','show')) if ip else None;routes=parse(run(ip,'-j','route','show','table','all')) if ip else None;f['routeReadable']=isinstance(routes,list);f['localExactLAN']=isinstance(addrs,list) and lan is not None and sum(1 for a in addrs for x in a.get('addr_info',[]) if x.get('family')=='inet' and x.get('local')==lan)==1;f['localRouteExactLAN']=isinstance(routes,list) and lan is not None and any(x.get('type')=='local' and x.get('dst')==lan for x in routes);f['nonLocalDefaultRouteCount']=sum(x.get('dst')=='default' for x in routes) if isinstance(routes,list) else None;f['ipv4Forwarding']=run('/usr/sbin/sysctl','-n','net.ipv4.ip_forward')==b'1\n';f['noBypassVerified']=False # Cannot establish from static inspection alone.
    print(json.dumps(out,sort_keys=True,separators=(',',':')))
if __name__=='__main__':
    try:main()
    except Exception:print('{"status":"inspection-incomplete"}');sys.exit(1)
