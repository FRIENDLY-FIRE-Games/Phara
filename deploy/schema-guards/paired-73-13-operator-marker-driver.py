"""Review-only executable split marker choreography over CombinedJournal.
Real SecureStore still refuses before live driver/host proof is complete.
No CLI, network, arbitrary command dispatch or direct production paths.
"""
import hashlib,json,re
JOURNAL='.schema-maintenance.transition';PT='.presence-private.transition';VT='.voice-regular.transition';PRESENCE='.presence-private.enabled';VOICE='.voice-regular.enabled'
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def exact_pending_gate(journal,r,target_health,hold_identity):
    journal.exact(r);need(r['phase']=='conversion-prepared' and r['sqlStarted'] is True and r['targetVerified'] is True and r['prepoint'] and r['postpoint'] and sha(canonical(target_health))==r['targetHealthSHA256'],'pending-conversion-not-ready')
    need(type(hold_identity) is str and re.fullmatch('[a-f0-9]{64}',hold_identity),'exact-hold-identity')
    need(journal.s.verify_promoted(r) is True,'target-controller-not-promoted')
def convert_held(journal,r,target_health,hold):
    # Hold is a reviewed real observation callback, not caller-provided bool.
    # It must verify exact native table/chain/rule handles and active packet
    # barrier; no real source can enter until SecureStore separately admits it.
    initial=hold.readback();exact_pending_gate(journal,r,target_health,initial)
    r=journal.update(r,'marker-conversion-dispatched',holdIdentitySHA256=initial)
    for name,key,oldkey in ((VOICE,'voice','oldVoice'),(PRESENCE,'presence','oldPresence')):
        journal.exact(r);need(hold.readback()==initial,'hold-drift-during-marker-conversion')
        journal.s.replace(name,canonical(r['approved'][oldkey]),canonical(r['targetMarkers'][key]))
    for name,key in ((VOICE,'voice'),(PRESENCE,'presence')):need(journal.s.read(name)==canonical(r['targetMarkers'][key]),'target-marker-readback')
    need(hold.readback()==initial,'hold-drift-after-marker-conversion')
    return journal.update(r,'target-markers-committed-held')
def reopen_and_clear(journal,r,target_health,hold,ingress):
    # Actual driver methods must read current host state themselves. Do not
    # supply target health or hold state from unverified process output.
    journal.exact(r);need(r['phase']=='target-markers-committed-held' and r['sqlStarted'] is True and r['targetVerified'] is True and sha(canonical(target_health))==r['targetHealthSHA256'],'exact-target-held-phase')
    need(journal.s.verify_promoted(r) is True,'target-controller-not-promoted');initial=r['holdIdentitySHA256'];need(hold.readback()==initial and ingress.target_private_ready(r,target_health) is True and ingress.caddy_stopped(r) is True,'target-held-real-readiness')
    for name,k in ((VOICE,'voice'),(PRESENCE,'presence')):need(journal.s.read(name)==canonical(r['targetMarkers'][k]),'target-marker-drift')
    r=journal.update(r,'hold-delete-dispatched');need(hold.readback()==initial,'predelete-hold-drift')
    try:
        hold.delete_exact(initial);need(hold.absent_exact(initial) is True,'hold-deletion-unconfirmed')
        r=journal.update(r,'gateway-start-dispatched');need(ingress.caddy_stopped(r) is True,'gateway-already-started');ingress.start_exact_gateway(r)
        need(ingress.gateway_ready(r,target_health) is True,'gateway-not-ready-recovery-required')
        need(hold.absent_exact(initial) is True and ingress.target_private_ready(r,target_health) is True and journal.s.verify_promoted(r) is True,'final-target-drift')
        for name,k in ((VOICE,'voice'),(PRESENCE,'presence')):need(journal.s.read(name)==canonical(r['targetMarkers'][k]),'final-target-marker-drift')
    except Exception:
        # Hold deletion may be ambiguous. Close BOTH exact public ingress
        # identities even if Caddy startup never completed. No mutation of
        # unrelated firewall rules, no old runtime startup or SQL retry.
        try:ingress.stop_exact_gateway(r)
        finally:ingress.stop_exact_sfu(r)
        raise
    r=journal.update(r,'gateway-verified-clear-dispatched')
    # No call to journal.exact after first component removal: both previous
    # byte identities and their common parent were already observed. Secure
    # store's expected-byte compare and fsync make each removal conditional.
    journal.exact(r);journal.s.remove(PT,journal.component(r,'presence'));journal.s.remove(VT,journal.component(r,'voice'));journal.s.remove(JOURNAL,canonical(r))
    return {'status':'target-ready-markers-cleared','schema':{'workspace':73,'messenger':13}}
