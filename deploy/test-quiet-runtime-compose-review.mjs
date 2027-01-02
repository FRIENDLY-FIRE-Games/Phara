// Source-only render; no daemon, credentials or runtime changes.
import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';
const cwd=fileURLToPath(new URL('../',import.meta.url));
const files=['compose.yaml','compose.messenger.yaml','compose.presence-private.review.yaml','compose.quiet-runtime.review.yaml'];
const args=['compose','--env-file',process.platform==='win32'?'NUL':'/dev/null',...files.flatMap(f=>['-f',f]),'config','--no-interpolate','--format','json'];
const out=JSON.parse(execFileSync('docker',args,{cwd,encoding:'utf8'}));
const s=out.services;
for(const service of [s.app,s.messenger]) if(Array.isArray(service.environment)) service.environment=Object.fromEntries(service.environment.map(v=>[v.slice(0,v.indexOf('=')),v.slice(v.indexOf('=')+1)]));
assert.deepEqual(Object.keys(s).filter(k=>s[k].networks?.['quiet-runtime']).sort(),['app','messenger']);
assert.deepEqual(Object.keys(s.app.networks).sort(),['default','presence-control','quiet-runtime']);
assert.deepEqual(Object.keys(s.messenger.networks).sort(),['messenger-control','messenger-data','presence-control','quiet-runtime']);
assert.match(s.app.networks['presence-control'].ipv4_address,/PHARA_PRESENCE_CONTROL_LISTEN_IP/);
assert.match(s.app.networks['quiet-runtime'].ipv4_address,/PHARA_MENTION_OWNER_LISTEN_IP/);
assert.match(s.messenger.networks['quiet-runtime'].ipv4_address,/PHARA_QUIET_FENCE_WRITER_LISTEN_IP/);
assert.match(s.messenger.extra_hosts.app,/PHARA_PRESENCE_CONTROL_LISTEN_IP/);
assert.equal(out.networks['quiet-runtime'].internal,true);
assert.equal(out.networks['quiet-runtime'].enable_ipv6,false);
assert(!s.app.ports?.length&&!s.messenger.ports?.length);
for(const key of ['PHARA_WORKSPACE_ALERTS_ENABLED','PHARA_QUIET_FENCE_DELIVERY_ENABLED','PHARA_MENTION_OWNER_ENABLED']) assert.equal(s.app.environment[key],'${'+key+':-0}');
for(const key of ['PHARA_QUIET_FENCE_WRITER_ENABLED','PHARA_MESSENGER_MENTION_RUNTIME_ENABLED']) assert.equal(s.messenger.environment[key],'${'+key+':-0}');
for(const key of ['PHARA_QUIET_VIRGIN_OWNER_ENABLED','PHARA_WORKSPACE_QUIET_CONTROL_ENABLED']) assert.equal(s.app.environment[key],'0');
for(const key of ['PHARA_QUIET_VIRGIN_WRITER_ENABLED','PHARA_CHANNEL_MENTIONS_ENABLED']) assert.equal(s.messenger.environment[key],'0');
for(const [name,count] of [['app',16],['messenger',14]]){
 const role=name==='app'?'owner':'writer';
 const mounts=s[name].volumes.filter(m=>m.source.startsWith('/etc/phara/quiet-runtime/'));
 assert.equal(mounts.length,count);
 for(const mount of mounts){
  assert(mount.target.startsWith('/run/secrets/phara_'));
  const filename=mount.target.split('/').pop();
  const expected=filename.endsWith('seed.json')?'provisioned/seed.json':filename;
  assert.equal(mount.source,'/etc/phara/quiet-runtime/'+role+'/'+expected);
  assert.equal(mount.type,'bind'); assert.equal(mount.read_only,true); assert.equal(mount.bind.create_host_path,false);
 }
}
console.log('PASS isolated default-off quiet runtime review, exact role mounts and Presence preserved');