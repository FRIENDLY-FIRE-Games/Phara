"""Exact original Caddy/SFU final ingress observation and bounded stop path.
No CLI/no root acquisition. Used only after verified target marker conversion.
"""
import time,hashlib,json
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
class Gateway:
    def __init__(self,p,j,ingress,hold,health):self.p=p;self.j=j;self.h=p.host;self.v=self.h.v;self.ingress=ingress;self.hold=hold;self.health=health
    def anchor(self,r,k):
        self.j.exact(r);a=r['approved']['oldPresence']['anchors'][k];i=self.v.ids(k);self.v.check_id(i,k);need(i==a['id'] and self.h.anchor(i,k,ready=False)==a and r['targetMarkers']['presence']['anchors'][k]==a,'gateway-exact-original-anchor');return i
    def caddy_stopped(self,r):return self.v.view('container',self.anchor(r,'caddy'),'.State.Running') is False
    def target_private_ready(self,r,health):need(health==self.health,'gateway-target-health-binding');return self.j.s.verify_promoted(r)
    def start_exact_gateway(self,r):
        need(r['phase']=='gateway-start-dispatched' and self.hold.absent_exact(r['holdIdentitySHA256']) is True and self.caddy_stopped(r),'gateway-start-phase');self.v.docker('container','start',self.anchor(r,'caddy'),timeout=30)
    def gateway_ready(self,r,health):
        need(health==self.health and r['phase']=='gateway-start-dispatched','gateway-ready-phase')
        i=self.anchor(r,'caddy');need(self.v.view('container',i,'.State.Running') is True,'gateway-not-running');_,cfg=self.v.config(self.h.origin)
        # Bounded readiness of exact original Caddy local HTTPS only. No WAN
        # retry, no external probe or credential access. Identity rechecked.
        for _ in range(10):
            self.anchor(r,'caddy')
            try:self.v.site_health(cfg);return self.j.s.verify_promoted(r) is True
            except Exception:time.sleep(.5)
        return False
    def stop(self,r,k):
        i=self.anchor(r,k)
        if self.v.view('container',i,'.State.Running') is True:self.v.docker('container','stop','--time','15',i,timeout=30)
        need(self.v.view('container',i,'.State.Running') is False,'gateway-stop-unconfirmed')
    def stop_exact_gateway(self,r):self.stop(r,'caddy')
    def stop_exact_sfu(self,r):self.stop(r,'livekit')
