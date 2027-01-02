"""Pure source-only comparison for the additive private mention source overlay.
No deployment, filesystem access, keys, shell commands, or generic override.
Actual private network collisions and signed managed state are separate gates.
"""
import copy
import ipaddress
import re

NETWORK='mention-source'
NAME='phara_mention-source'
OWNER=('audience-request','audience-signing-seed','messenger-spki','owner-client-ca.pem','owner-server-cert.pem','owner-server-key.pem')
WRITER=('audience-request','audience-public','owner-spki','owner-ca.pem','messenger-client-cert.pem','messenger-client-key.pem')
OWNER_OFF=('PHARA_QUIET_VIRGIN_OWNER_ENABLED','PHARA_WORKSPACE_ALERTS_ENABLED','PHARA_QUIET_FENCE_DELIVERY_ENABLED','PHARA_MENTION_OWNER_ENABLED','PHARA_WORKSPACE_QUIET_CONTROL_ENABLED')
WRITER_OFF=('PHARA_QUIET_VIRGIN_WRITER_ENABLED','PHARA_QUIET_FENCE_WRITER_ENABLED','PHARA_MESSENGER_MENTION_RUNTIME_ENABLED','PHARA_CHANNEL_MENTIONS_ENABLED')
class Refused(ValueError): pass

def need(ok):
    if not ok: raise Refused('mention source topology refused')

def mount(role,name):
    f='phara_mention_'+name
    return {'type':'bind','source':f'/etc/phara/mention-source/{role}/{f}','target':f'/run/secrets/{f}','read_only':True,'bind':{'create_host_path':False}}

def mounts(s):
    entries=s.get('volumes',[]);need(type(entries) is list)
    out={}
    for m in entries:
        need(type(m) is dict and type(m.get('target')) is str and m['target'] not in out)
        out[m['target']]=m
    return out

def exact_new(old,new,k,value):
    need(k not in old and new.pop(k,None)==value)

def guard(before,after,subnet,owner,writer,key_id,enabled):
    """Restore only the reviewed additions; entire remaining models must agree."""
    try:
        _guard(before,after,subnet,owner,writer,key_id,enabled)
    except (ValueError,TypeError,KeyError,AttributeError) as e:
        if isinstance(e,Refused):raise
        raise Refused('mention source topology refused') from None

def _guard(before,after,subnet,owner,writer,key_id,enabled):
    need(type(enabled) is bool and type(before) is dict and type(after) is dict)
    n=ipaddress.IPv4Network(subnet,strict=True);a=ipaddress.IPv4Address(owner);b=ipaddress.IPv4Address(writer)
    private=tuple(ipaddress.IPv4Network(x) for x in ('10.0.0.0/8','172.16.0.0/12','192.168.0.0/16'))
    need(str(n)==subnet and n.prefixlen==29 and any(n.subnet_of(x) for x in private) and str(a)==owner and str(b)==writer and a!=b and a in n and b in n and a not in (n.network_address,n.network_address+1,n.broadcast_address) and b not in (n.network_address,n.network_address+1,n.broadcast_address))
    need(type(key_id) is str and re.fullmatch(r'[A-Za-z0-9_-]{1,48}',key_id) is not None)
    old=copy.deepcopy(before);new=copy.deepcopy(after)
    need(old.get('name')==new.get('name')=='phara' and set(old['services'])==set(new['services']))
    need(NETWORK not in old['networks'] and new['networks'].pop(NETWORK)=={'name':NAME,'driver':'bridge','internal':True,'enable_ipv6':False,'ipam':{'config':[{'subnet':subnet,'gateway':str(n.network_address+1)}]}})
    for network in old['networks'].values():
        for item in (network or {}).get('ipam',{}).get('config',[]):
            if item.get('subnet'):
                prior=ipaddress.ip_network(item['subnet'],strict=True);need(prior.version!=4 or not n.overlaps(prior))
    op=old['services']['app']['environment'];wp=old['services']['messenger']['environment']
    need(all(op.get(k)=='1' for k in ('PHARA_PRESENCE_ENABLED','PHARA_PRESENCE_PRIVATE_ENABLED','PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED','PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED')) and op.get('PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED')=='0')
    need(all(wp.get(k)=='1' for k in ('PHARA_PRESENCE_DIRECT_ENABLED','PHARA_PRESENCE_MEMBERS_ENABLED')))
    presence=op['PHARA_PRESENCE_CONTROL_LISTEN_IP'];presence_net=ipaddress.IPv4Network(op['PHARA_PRESENCE_CONTROL_SUBNET'],strict=True)
    p=ipaddress.IPv4Address(presence);need(str(p)==presence and p in presence_net and not n.overlaps(presence_net))
    need(op.get('PHARA_PRESENCE_CONTROL_INCARNATION')==wp.get('PHARA_PRESENCE_CONTROL_INCARNATION'))
    for service,role,files,off,ip,flag in (('app','owner',OWNER,OWNER_OFF,owner,'PHARA_MENTION_SOURCE_OWNER_ENABLED'),('messenger','writer',WRITER,WRITER_OFF,writer,'PHARA_MESSENGER_MENTION_SOURCE_ENABLED')):
        x=old['services'][service];y=new['services'][service]
        need('presence-control' in x['networks'] and NETWORK not in x['networks'] and y['networks'].pop(NETWORK)=={'ipv4_address':ip})
        if service=='messenger':
            # Keep app:8443 deterministic: the source client dials its own
            # numeric address, so DNS must continue to resolve old Presence.
            need('extra_hosts' not in x and y.pop('extra_hosts')==['app='+presence])
        e=x['environment'];f=y['environment']
        for k,v in ((flag,'1' if enabled else '0'),('PHARA_MENTION_SOURCE_OWNER_IP',owner),('PHARA_MENTION_SOURCE_WRITER_IP',writer),('PHARA_MENTION_SOURCE_SUBNET',subnet),('PHARA_MENTION_AUDIENCE_KEY_ID',key_id)):
            exact_new(e,f,k,v)
        for k in off:
            need(e.get(k,'0')=='0' and f[k]=='0')
            if k not in e:del f[k]
        oldm=mounts(x);newm=mounts(y)
        for name in files:
            m=mount(role,name);need(m['target'] not in oldm and newm.pop(m['target'])==m)
        x['volumes']=oldm;y['volumes']=newm
    need(old==new)