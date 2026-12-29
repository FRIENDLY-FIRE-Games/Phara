// Pure review-only rollback planner. No filesystem, shell, Docker or network.
const hex = value => typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
const expectedSource = "/opt/phara/deploy/Caddyfile.messenger";
const expectedPorts = ["0.0.0.0:80:80/tcp","0.0.0.0:443:443/tcp"];
const equalList = (a,b) => Array.isArray(a)&&Array.isArray(b)&&a.length===b.length
    && [...a].sort().every((value,i)=>value===[...b].sort()[i]);
const volumeName = value => typeof value==="string" && /^phara_[a-z0-9][a-z0-9_-]*$/.test(value);
const requiredVolumes = ["phara_postgres-data","phara_app-data","phara_messenger-postgres-data","phara_caddy-data","phara_caddy-config"];
function validVolumes(value) {
    return value && typeof value==="object"&&!Array.isArray(value)
        && requiredVolumes.every(name=>hex(value[name]))&&Object.entries(value).every(([name,id])=>volumeName(name)&&hex(id));
}
function sameVolumes(a,b) {
    return validVolumes(a)&&validVolumes(b)&&equalList(Object.keys(a),Object.keys(b))
        && Object.keys(a).every(name=>a[name]===b[name]);
}
function validAnchor(anchor) {
    return anchor?.project==="phara"&&anchor.textMarker==="text-v1"
        && anchor.caddyConfigSource===expectedSource&&hex(anchor.caddyConfigSHA)
        && hex(anchor.caddyImageID)&&equalList(anchor.caddyPublishedPorts,expectedPorts)
        && hex(anchor.pilotCaddyConfigSHA)&&anchor.pilotCaddyConfigSHA!==anchor.caddyConfigSHA
        && anchor.pilotCaddyImageID===anchor.caddyImageID
        && equalList(anchor.pilotCaddyPublishedPorts,["0.0.0.0:80:80/tcp"])
        && validVolumes(anchor.volumeFingerprints);
}
const stop = reason=>({allowed:false,step:"stop-for-review",reason});
const next = step=>({allowed:true,step});
// This planner only states the next named operation for a future reviewed
// executor. It will never suggest a generic compose down, migration, volume
// deletion, chmod, arbitrary shell instruction, or marker repair.
export function nextPilotRollback(anchor, observation) {
    if(!validAnchor(anchor)||!observation||observation.project!=="phara")
        return stop("invalid-baseline-or-project");
    if(observation.textMarker!=="text-v1"||observation.textTransition!==false)
        return stop("text-maintenance-conflict");
    if(observation.pilotTransition!==true||observation.lockHeld!==true)
        return stop("rollback-marker-or-lock-not-verified");
    if(!sameVolumes(anchor.volumeFingerprints,observation.volumeFingerprints))
        return stop("volume-identity-drift");
    if(typeof observation.voiceAdmissionOff!=="boolean"||
       typeof observation.sfuStopped!=="boolean"||typeof observation.muxStopped!=="boolean")
        return stop("unknown-pilot-state");
    if(!observation.voiceAdmissionOff)return next("disable-test-voice-admission");
    if(!observation.sfuStopped)return next("stop-only-pilot-sfu");
    if(!observation.muxStopped)return next("stop-only-pilot-mux");
    const caddyMatches=observation.caddyConfigSource===anchor.caddyConfigSource
        && observation.caddyConfigSHA===anchor.caddyConfigSHA
        && observation.caddyImageID===anchor.caddyImageID
        && equalList(observation.caddyPublishedPorts,anchor.caddyPublishedPorts);
    if(!caddyMatches) {
        // A crash mid-rollback can leave a mixture of the two reviewed config
        // digests and port maps. Unknown paths/images/configs are not ours to
        // replace. Recover only exact recorded original/pilot combinations.
        const knownCaddy=observation.caddyConfigSource===anchor.caddyConfigSource
            && [anchor.caddyConfigSHA,anchor.pilotCaddyConfigSHA].includes(observation.caddyConfigSHA)
            && observation.caddyImageID===anchor.caddyImageID
            && (equalList(observation.caddyPublishedPorts,anchor.caddyPublishedPorts)
                || equalList(observation.caddyPublishedPorts,anchor.pilotCaddyPublishedPorts));
        return knownCaddy?next("restore-exact-original-caddy-only"):stop("unexpected-caddy-identity");
    }
    if(observation.httpsReady!==true||observation.textAclHealthy!==true||
       observation.voiceCapabilityAbsent!==true||observation.backupStatusHealthy!==true)
        return stop("rollback-health-or-voice-off-not-verified");
    return next("mark-pilot-rollback-complete");
}
