#!/usr/bin/env python3
"""One read-only privileged observation; no sudo, no writes, no raw rules.
This cannot prove actual packet path or authorize rule installation.
"""
import hashlib,json,os,pathlib,re,subprocess,sys

def run(*argv):
    p=subprocess.run(argv,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=10,check=False)
    if p.returncode!=0 or len(p.stdout)>8*1024*1024:raise ValueError('read-only-unavailable')
    return p.stdout

def main():
    if sys.platform!='linux' or os.geteuid()!=0 or not pathlib.Path('/opt/phara').is_dir():print('{"status":"root-host-inspection-required"}');return
    raw=run('/usr/sbin/nft','-j','list','ruleset');doc=json.loads(raw);rows=doc['nftables'];chains=[];flow=0;rule_count=0;early_hooks=[];possible_bypass_types={};table_names=[]
    for item in rows:
        if 'table' in item:
            v=item['table'];table_names.append(str(v.get('family',''))+':'+str(v.get('name','')))
        elif 'chain' in item:
            v=item['chain']
            if 'hook' in v:
                c={k:v.get(k) for k in ('family','type','hook','prio','policy')};chains.append(c)
                if c['hook'] in ('ingress','prerouting') and (type(c['prio']) is not int or c['prio']<=-310 or c['family']=='netdev'):early_hooks.append(c)
        elif 'flowtable' in item:flow+=1
        elif 'rule' in item:
            rule_count+=1
            for e in item['rule'].get('expr',[]):
                if not isinstance(e,dict):continue
                for k in ('flow','fwd','dup','tproxy','notrack','redirect','dnat','snat','masquerade'):
                    if k in e:possible_bypass_types[k]=possible_bypass_types.get(k,0)+1
    ipt=run('/usr/sbin/iptables','--version');result={'status':'root-readonly-only','iptablesBackend':'nf_tables' if b'(nf_tables)' in ipt else 'legacy' if b'(legacy)' in ipt else 'unknown','nftTableCount':len(table_names),'existingPharaHold':any(x.split(':',1)[1].startswith('phara_hold_') for x in table_names),'hooks':chains,'earlyHooks':early_hooks,'flowtableCount':flow,'ruleCount':rule_count,'expressionTypeCounts':possible_bypass_types,'ipv4Forwarding':run('/usr/sbin/sysctl','-n','net.ipv4.ip_forward')==b'1\n','noBypassVerified':False}
    print(json.dumps(result,sort_keys=True,separators=(',',':')))
if __name__=='__main__':
    try:main()
    except Exception:print('{"status":"root-firewall-inspection-incomplete"}');sys.exit(1)
