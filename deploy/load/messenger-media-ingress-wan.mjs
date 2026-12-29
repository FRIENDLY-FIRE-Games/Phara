// Read-only gate. Inputs are independent observations from the local router,
// public DNS resolvers and the currently running SFU; no network or writes.
import { isIP, BlockList } from "node:net";
const excluded = new BlockList();
for (const [ip,prefix] of [
    ["0.0.0.0",8], ["10.0.0.0",8], ["100.64.0.0",10], ["127.0.0.0",8],
    ["169.254.0.0",16], ["172.16.0.0",12], ["192.0.0.0",24], ["192.0.2.0",24],
    ["192.88.99.0",24], ["192.168.0.0",16], ["198.18.0.0",15],
    ["198.51.100.0",24], ["203.0.113.0",24], ["224.0.0.0",3]
]) excluded.addSubnet(ip,prefix,"ipv4");
export const appHost = "phara.friendlyfire.games";
export const turnHost = "turn.phara.friendlyfire.games";
export function globalIPv4(value) {
    return typeof value === "string" && isIP(value) === 4 && !excluded.check(value,"ipv4");
}
function matchingDNS(observations, host, ip, now) {
    if (!Array.isArray(observations) || observations.length !== 2) return false;
    const sources = new Set();
    for (const result of observations) {
        if (!result || typeof result.resolver !== "string" || !result.resolver || sources.has(result.resolver)
            || result.host !== host || !Number.isFinite(result.observedAt) || result.observedAt > now
            || now - result.observedAt > 60000 || !Array.isArray(result.A) || result.A.length !== 1
            || result.A[0] !== ip || !Array.isArray(result.AAAA) || result.AAAA.length !== 0) return false;
        sources.add(result.resolver);
    }
    return true;
}
export function checkWAN(snapshot, now=Date.now()) {
    if (!snapshot || !Number.isFinite(now) || !Number.isFinite(snapshot.observedAt)
        || snapshot.observedAt > now || now - snapshot.observedAt > 60000)
        return {allowed:false, reason:"stale-wan-observation"};
    const ip=snapshot.routerWAN;
    if (!globalIPv4(ip) || snapshot.externalObservedIPv4 !== ip)
        return {allowed:false, reason:"nonpublic-or-mismatched-wan"};
    if (!matchingDNS(snapshot.appDNS,appHost,ip,now) || !matchingDNS(snapshot.turnDNS,turnHost,ip,now))
        return {allowed:false, reason:"ddns-not-converged"};
    if (snapshot.runningNodeIP !== ip)
        return {allowed:false, reason:"sfu-node-ip-stale", candidateNodeIP:ip};
    return {allowed:true, reason:"ipv4-ddns-and-node-match", candidateNodeIP:ip};
}
