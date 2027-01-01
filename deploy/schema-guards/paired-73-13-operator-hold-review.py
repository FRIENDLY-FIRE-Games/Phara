"""Pure review-only public SFU hold proposal; no executor, no privileged IO.
The caller must validate rootful Docker/NFT routing and exact real readback.
Existing production controller remains unchanged and refuses this transition.
"""
import hashlib,ipaddress,json,re
HEX=re.compile(r'[a-f0-9]{64}')
class Refused(ValueError):pass
def need(ok,reason):
    if not ok:raise Refused(reason)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(v):return hashlib.sha256(v).hexdigest()
def plan(approval,lan,ports,backend):
    need(type(approval) is str and HEX.fullmatch(approval),'exact-approval-digest')
    try: ip=ipaddress.IPv4Address(lan)
    except (ValueError,TypeError):raise Refused('exact-lan-address') from None
    need(str(ip)==lan and any(ip in ipaddress.IPv4Network(x) for x in ('10.0.0.0/8','172.16.0.0/12','192.168.0.0/16')),'exact-lan-address')
    need(ports=={'7881/tcp':[{'HostIp':lan,'HostPort':'7881'}],'7882/udp':[{'HostIp':lan,'HostPort':'7882'}]},'exact-existing-sfu-binding')
    # Backend is an observation contract, not a caller operator attestation.
    need(type(backend) is dict and backend=={'linux':True,'rootfulDocker':True,'localUnixSocket':True,'nftSupported':True,'ipv4DNATAfterPriorityMinus310':True,'noOtherPublicSFUBinding':True,'tableAbsent':True,'noForwardingBypass':True},'unverified-host-firewall-routing')
    name='phara_hold_'+approval[:24];chain='external_sfu';rules=[{'family':'inet','table':name,'chain':chain,'destination':lan,'protocol':'tcp','destinationPort':7881,'verdict':'drop'},{'family':'inet','table':name,'chain':chain,'destination':lan,'protocol':'udp','destinationPort':7882,'verdict':'drop'}]
    desired={'family':'inet','table':name,'chain':chain,'hook':'prerouting','type':'filter','priority':-310,'policy':'accept','rules':rules}
    # One atomic transaction, no flush/replace, no existing-table fallback.
    # Script is data only: proposed exact content to be passed to a future
    # reviewed privileged driver after sticky hold-dispatched journal write.
    script=f'create table inet {name}\ncreate chain inet {name} {chain} {{ type filter hook prerouting priority -310; policy accept; }}\nadd rule inet {name} {chain} ip daddr {lan} tcp dport 7881 counter drop\nadd rule inet {name} {chain} ip daddr {lan} udp dport 7882 counter drop\n'
    return {'approvalSHA256':approval,'desired':desired,'desiredSHA256':sha(canonical(desired)),'transaction':script,'dispatchAllowed':False}
def verify_hold(candidate,observed):
    # Future driver projects only known nft JSON fields after rejecting
    # foreign chains/rules/expressions/unknown metadata; counters/handles
    # observed separately, full exact table identity rechecked at removal.
    need(type(candidate) is dict and candidate.get('dispatchAllowed') is False and sha(canonical(candidate.get('desired')))==candidate.get('desiredSHA256'),'hold-plan-drift')
    need(type(observed) is dict and observed==candidate['desired'],'hold-readback-mismatch')
    return candidate['desiredSHA256']
def nft_readback(candidate,document):
    """Strictly project native `nft -j list table inet ...` readback.
    No command execution. Fail closed on unfamiliar output/backend, any
    extra object/expression/metadata, duplicate handle or foreign table.
    Counters may change; their exact identity/order and integer bounds remain.
    """
    desired=candidate['desired'];need(type(document) is dict and set(document)=={'nftables'} and type(document['nftables']) is list and len(document['nftables'])==5,'nft-exact-object-count')
    rows=document['nftables'];need(all(type(x) is dict and len(x)==1 for x in rows),'nft-object-shape')
    kinds=[next(iter(x)) for x in rows];need(kinds==['metainfo','table','chain','rule','rule'],'nft-exact-object-order')
    meta=rows[0]['metainfo'];need(type(meta) is dict and set(meta)=={'version','release_name','json_schema_version'} and type(meta['version']) is str and re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+',meta['version']) and type(meta['release_name']) is str and 0<len(meta['release_name'])<=100 and meta['json_schema_version']==1,'nft-json-schema')
    table=rows[1]['table'];chain=rows[2]['chain'];family=desired['family'];name=desired['table'];ch=desired['chain']
    def fixed(obj,expected):
        need(type(obj) is dict and set(obj)==set(expected)|{'handle'} and all(obj[k]==v for k,v in expected.items()) and type(obj['handle']) is int and obj['handle']>0,'nft-fixed-identity');return obj['handle']
    table_handle=fixed(table,{'family':family,'name':name});chain_handle=fixed(chain,{'family':family,'table':name,'name':ch,'type':desired['type'],'hook':desired['hook'],'prio':desired['priority'],'policy':desired['policy']})
    handles=[];result=[]
    for row,wanted in zip(rows[3:],desired['rules']):
        rule=row['rule'];need(type(rule) is dict and set(rule)=={'family','table','chain','handle','expr'} and rule['family']==family and rule['table']==name and rule['chain']==ch and type(rule['handle']) is int and rule['handle']>0,'nft-rule-identity')
        expr=rule['expr'];need(type(expr) is list and len(expr)==4,'nft-exact-expression-count')
        match=lambda proto,field,value:{'match':{'op':'==','left':{'payload':{'protocol':proto,'field':field}},'right':value}}
        need(expr[0]==match('ip','daddr',wanted['destination']) and expr[1]==match(wanted['protocol'],'dport',wanted['destinationPort']) and expr[3]=={'drop':None},'nft-rule-expression')
        c=expr[2];need(type(c) is dict and set(c)=={'counter'} and type(c['counter']) is dict and set(c['counter'])=={'packets','bytes'} and all(type(v) is int and 0<=v<2**64 for v in c['counter'].values()),'nft-rule-counter')
        handles.append(rule['handle']);result.append(wanted)
    need(len(set(handles))==2,'nft-duplicate-rule-handle')
    observed={**desired,'rules':result};pin=verify_hold(candidate,observed)
    identity={'tableHandle':table_handle,'chainHandle':chain_handle,'ruleHandles':handles,'holdSHA256':pin}
    return {'observed':observed,'identity':identity,'identitySHA256':sha(canonical(identity))}

def release_plan(candidate,observed,journal,target):
    pin=verify_hold(candidate,observed)
    need(type(journal) is dict and journal=={'phase':'target-markers-committed-held','approvalSHA256':candidate['approvalSHA256'],'holdSHA256':pin,'sqlStarted':True,'targetVerified':True,'commonMarkerHeld':True,'bothComponentMarkersHeld':True,'prepointVerified':True,'postpointVerified':True,'promotedControllerVerified':True},'sticky-marker-required')
    need(type(target) is dict and target=={'schema':{'workspace':73,'messenger':13},'actualExactScopeReady':True,'directMembersReady':True,'boardReady':True,'channelInfoReady':True,'regularVoiceReady':True,'additionalDeliveryDisabled':True,'caddyStopped':True,'sameIngressIdentityAndKeys':True,'authenticatedPrivateProbe':True},'target-readiness-required')
    return {'deleteOnlyTable':{'family':'inet','name':candidate['desired']['table']},'holdSHA256':pin,'dispatchAllowed':False}
