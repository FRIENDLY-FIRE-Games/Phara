"""Focused synthetic review of source-only topology; no daemon or host access."""
import copy
import importlib.util
import pathlib
import unittest
s=importlib.util.spec_from_file_location('contract',pathlib.Path(__file__).with_name('mention-source-compose-contract.py'));c=importlib.util.module_from_spec(s);s.loader.exec_module(c)
SUB='172.28.244.0/29';OWNER='172.28.244.2';WRITER='172.28.244.3';KEY='mention-source-fixture';PRESENCE='172.28.245.2';INC='755063a4-4f4f-4efb-9253-b642851683d6'

def pair(enabled):
    presence={'PHARA_PRESENCE_CONTROL_INCARNATION':INC}
    oe=presence|{'PHARA_PRESENCE_ENABLED':'1','PHARA_PRESENCE_PRIVATE_ENABLED':'1','PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED':'1','PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED':'1','PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED':'0','PHARA_PRESENCE_CONTROL_LISTEN_IP':PRESENCE,'PHARA_PRESENCE_CONTROL_SUBNET':'172.28.245.0/29','PHARA_PRESENCE_DND_ENABLED':'1'}
    we=presence|{'PHARA_PRESENCE_DIRECT_ENABLED':'1','PHARA_PRESENCE_MEMBERS_ENABLED':'1','PHARA_MESSENGER_DISCUSSIONS_ENABLED':'true'}
    old={'name':'phara','networks':{'presence-control':{'internal':True,'ipam':{'config':[{'subnet':'172.28.245.0/29'}]}},'default':{},'voice-regular-control':{}},'services':{'app':{'environment':oe,'networks':{'default':None,'presence-control':{'ipv4_address':PRESENCE}},'volumes':[{'type':'volume','target':'/var/lib/phara','source':'app-data'}]},'messenger':{'environment':we,'networks':{'presence-control':None,'voice-regular-control':None},'volumes':[{'type':'volume','target':'/run/phara-messenger-space','source':'attachment-space'}]},'caddy':{'ports':[{'target':443}]},'livekit':{'ports':[{'target':7881}]}}}
    new=copy.deepcopy(old);new['networks'][c.NETWORK]={'name':c.NAME,'driver':'bridge','internal':True,'enable_ipv6':False,'ipam':{'config':[{'subnet':SUB,'gateway':'172.28.244.1'}]}}
    for service,role,files,off,ip,flag in (('app','owner',c.OWNER,c.OWNER_OFF,OWNER,'PHARA_MENTION_SOURCE_OWNER_ENABLED'),('messenger','writer',c.WRITER,c.WRITER_OFF,WRITER,'PHARA_MESSENGER_MENTION_SOURCE_ENABLED')):
        x=new['services'][service];x['networks'][c.NETWORK]={'ipv4_address':ip};x['environment'].update({flag:'1' if enabled else '0','PHARA_MENTION_SOURCE_OWNER_IP':OWNER,'PHARA_MENTION_SOURCE_WRITER_IP':WRITER,'PHARA_MENTION_SOURCE_SUBNET':SUB,'PHARA_MENTION_AUDIENCE_KEY_ID':KEY}|{k:'0' for k in off});x['volumes'] +=[c.mount(role,n) for n in files]
        if service=='messenger':x['extra_hosts']=['app='+PRESENCE]
    return old,new

class Test(unittest.TestCase):
    def test_exact_off_on(self):
        for on in (False,True):a,b=pair(on);c.guard(a,b,SUB,OWNER,WRITER,KEY,on)
    def test_refuse_dns_topology_and_optional(self):
        for f in (lambda a,b:b['services']['messenger'].pop('extra_hosts'),lambda a,b:b['services']['messenger'].update(extra_hosts=['app='+OWNER]),lambda a,b:b['services']['app']['environment'].update(PHARA_PRESENCE_DND_ENABLED='0'),lambda a,b:b['services']['messenger']['environment'].update(PHARA_MESSENGER_DISCUSSIONS_ENABLED='false'),lambda a,b:b['services']['app']['environment'].update(PHARA_MENTION_OWNER_ENABLED='1'),lambda a,b:a['services']['app']['environment'].update(PHARA_WORKSPACE_ALERTS_ENABLED='1'),lambda a,b:b['services']['messenger']['environment'].update(PHARA_MESSENGER_MENTION_SOURCE_ENABLED='0'),lambda a,b:b['services']['app'].update(ports=[{'target':8445}]),lambda a,b:b['services']['caddy'].update(networks={c.NETWORK:{}}),lambda a,b:b['services']['messenger']['volumes'][-1].update(read_only=False),lambda a,b:b['services']['app']['volumes'][-1]['bind'].update(create_host_path=True),lambda a,b:b['services']['messenger']['networks'].pop('voice-regular-control'),lambda a,b:b['networks'][c.NETWORK].update(internal=False),lambda a,b:(a['networks']['default'].update(ipam={'config':[{'subnet':'172.28.244.0/24'}]}),b['networks']['default'].update(ipam={'config':[{'subnet':'172.28.244.0/24'}]}))):
            a,b=pair(True);f(a,b)
            with self.assertRaises(c.Refused):c.guard(a,b,SUB,OWNER,WRITER,KEY,True)
    def test_wrong_address(self):
        a,b=pair(True)
        for o,w in ((OWNER,OWNER),('172.28.244.1',WRITER),(OWNER,'172.28.244.7'),('127.0.0.1',WRITER)):
            with self.assertRaises(c.Refused):c.guard(a,b,SUB,o,w,KEY,True)
if __name__=='__main__':unittest.main()