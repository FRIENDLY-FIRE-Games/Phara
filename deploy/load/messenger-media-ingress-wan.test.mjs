import test from "node:test";
import assert from "node:assert/strict";
import { checkWAN, globalIPv4, appHost, turnHost } from "./messenger-media-ingress-wan.mjs";
const now=12345678, ip="8.8.8.8";
const dns=host=>["resolver-a","resolver-b"].map(resolver=>({resolver,host,observedAt:now,A:[ip],AAAA:[]}));
const good=()=>({observedAt:now,routerWAN:ip,externalObservedIPv4:ip,runningNodeIP:ip,appDNS:dns(appHost),turnDNS:dns(turnHost)});
test("strict publicly routable IPv4, reject RFC1918, CGNAT and special ranges",()=>{
    for(const bad of ["10.10.206.105","100.64.0.1","100.127.255.255","192.168.0.101","198.18.0.1","203.0.113.7","127.0.0.1","169.254.2.1","224.0.0.1","255.255.255.255","::1","08.8.8.8","8.8.8.8\n",""]) assert.equal(globalIPv4(bad),false,bad);
    assert.equal(globalIPv4(ip),true);
});
test("both DNS sources and names must converge on current WAN with no AAAA",()=>{
    assert.deepEqual(checkWAN(good(),now),{allowed:true,reason:"ipv4-ddns-and-node-match",candidateNodeIP:ip});
    for(const mutation of [
        s=>s.externalObservedIPv4="1.1.1.1",
        s=>s.appDNS[0].A=["1.1.1.1"],
        s=>s.turnDNS[1].AAAA=["2001:4860:4860::8888"],
        s=>s.turnDNS[1].A=[ip,"1.1.1.1"],
        s=>s.turnDNS[0].host=appHost,
        s=>s.turnDNS[1].resolver=s.turnDNS[0].resolver,
        s=>s.turnDNS[1].observedAt=now-60001,
        s=>s.observedAt=now+1,
        s=>s.observedAt=now-60001
    ]) { const s=good(); mutation(s); assert.equal(checkWAN(s,now).allowed,false); }
});
test("DDNS convergence alone cannot activate stale SFU; candidate is only an advisory",()=>{
    const s=good(); s.runningNodeIP="1.1.1.1";
    assert.deepEqual(checkWAN(s,now),{allowed:false,reason:"sfu-node-ip-stale",candidateNodeIP:ip});
    s.runningNodeIP=null;
    assert.equal(checkWAN(s,now).allowed,false);
    assert.equal(checkWAN(null,now).allowed,false);
});
