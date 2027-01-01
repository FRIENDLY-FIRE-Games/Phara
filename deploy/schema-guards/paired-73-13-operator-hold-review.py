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
def release_plan(candidate,observed,journal,target):
    pin=verify_hold(candidate,observed)
    need(type(journal) is dict and journal=={'phase':'target-markers-committed-held','approvalSHA256':candidate['approvalSHA256'],'holdSHA256':pin,'sqlStarted':True,'targetVerified':True,'commonMarkerHeld':True,'bothComponentMarkersHeld':True,'prepointVerified':True,'postpointVerified':True,'promotedControllerVerified':True},'sticky-marker-required')
    need(type(target) is dict and target=={'schema':{'workspace':73,'messenger':13},'actualExactScopeReady':True,'directMembersReady':True,'boardReady':True,'channelInfoReady':True,'regularVoiceReady':True,'additionalDeliveryDisabled':True,'caddyStopped':True,'sameIngressIdentityAndKeys':True,'authenticatedPrivateProbe':True},'target-readiness-required')
    return {'deleteOnlyTable':{'family':'inet','name':candidate['desired']['table']},'holdSHA256':pin,'dispatchAllowed':False}
