// Source-only compose rendering: no Docker daemon, secrets, or containers.
import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';
const cwd=fileURLToPath(new URL('../',import.meta.url));
const files=['compose.yaml','compose.messenger.yaml','compose.presence-private.review.yaml','compose.quiet-virgin.review.yaml'];
const args=['compose','--env-file',process.platform==='win32'?'NUL':'/dev/null',...files.flatMap(f=>['-f',f]),'config','--no-interpolate','--format','json'];
const out=JSON.parse(execFileSync('docker',args,{cwd,encoding:'utf8'}));
const s=out.services;
for(const service of [s.app,s.messenger]) if(Array.isArray(service.environment)) service.environment=Object.fromEntries(service.environment.map(v=>[v.slice(0,v.indexOf('=')),v.slice(v.indexOf('=')+1)]));
assert.deepEqual(Object.keys(s).filter(k=>s[k].networks?.['quiet-virgin']).sort(),['app','messenger']);
assert.deepEqual(Object.keys(s.app.networks).sort(),['default','presence-control','quiet-virgin']);
assert.deepEqual(Object.keys(s.messenger.networks).sort(),['messenger-control','messenger-data','presence-control','quiet-virgin']);
assert.match(s.app.networks['presence-control'].ipv4_address,/PHARA_PRESENCE_CONTROL_LISTEN_IP/);
assert.match(s.app.networks['quiet-virgin'].ipv4_address,/PHARA_QUIET_VIRGIN_OWNER_INTERFACE_IP/);
assert.match(s.messenger.networks['quiet-virgin'].ipv4_address,/PHARA_QUIET_VIRGIN_WRITER_LISTEN_IP/);
assert.match(s.messenger.extra_hosts.app,/PHARA_PRESENCE_CONTROL_LISTEN_IP/);
assert.equal(out.networks['quiet-virgin'].internal,true);
assert.equal(out.networks['quiet-virgin'].enable_ipv6,false);
assert(!s.app.ports?.length&&!s.messenger.ports?.length);
assert.equal(s.app.environment.PHARA_QUIET_VIRGIN_OWNER_ENABLED,'${PHARA_QUIET_VIRGIN_OWNER_ENABLED:-0}');
assert.equal(s.messenger.environment.PHARA_QUIET_VIRGIN_WRITER_ENABLED,'${PHARA_QUIET_VIRGIN_WRITER_ENABLED:-0}');
for(const key of ['PHARA_WORKSPACE_ALERTS_ENABLED','PHARA_QUIET_FENCE_DELIVERY_ENABLED','PHARA_MENTION_OWNER_ENABLED','PHARA_WORKSPACE_QUIET_CONTROL_ENABLED']) assert.equal(s.app.environment[key],'0');
for(const key of ['PHARA_QUIET_FENCE_WRITER_ENABLED','PHARA_MESSENGER_MENTION_RUNTIME_ENABLED']) assert.equal(s.messenger.environment[key],'0');
const expected={app:['pin.json','owner-signing-seed','ring-witness-seed','ring-permit-public','writer-ca.pem','writer-spki','owner-client-cert.pem','owner-client-key.pem'],messenger:['pin.json','writer-receipt-seed','ring-witness-public','ring-permit-public','owner-ca.pem','owner-spki','writer-server-cert.pem','writer-server-key.pem']};
for(const [name,files] of Object.entries(expected)){
 const role=name==='app'?'owner':'writer';
 const mounts=s[name].volumes.filter(m=>m.target.startsWith('/run/secrets/phara_virgin_epoch_'));
 assert.equal(mounts.length,files.length);
 for(const file of files){
  const target=`/run/secrets/phara_virgin_epoch_${file}`;
  const mount=mounts.find(m=>m.target===target);assert(mount);
  assert.equal(mount.source,`/etc/phara/quiet-virgin/${role}/phara_virgin_epoch_${file}`);
  assert.equal(mount.type,'bind');assert.equal(mount.read_only,true);assert.equal(mount.bind.create_host_path,false);
 }
}
console.log('PASS isolated default-off virgin review config, existing networks, exact protected role mounts, optional delivery off');