const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {execFileSync}=require('node:child_process');
const {X509Certificate,createHash}=require('node:crypto');
const {createFixtureLaunch}=require('./fixture-windows-trust.cjs');

let temp,cert,key,certificate,profile,other;
before(()=>{
 temp=fs.mkdtempSync(path.join(fs.realpathSync.native(os.tmpdir()),'phara-api-only-smoke-'));
 cert=path.join(temp,'cert.pem');key=path.join(temp,'key.pem');profile=path.join(temp,'profile');fs.mkdirSync(profile);
 const openssl=process.env.PHARA_SMOKE_OPENSSL||(process.platform==='win32'?'C:/Program Files/Git/usr/bin/openssl.exe':'openssl');
 const generate=(c,k)=>execFileSync(openssl,['req','-x509','-newkey','rsa:2048','-nodes','-days','1','-keyout',k,'-out',c,'-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost,IP:127.0.0.1','-addext','basicConstraints=critical,CA:FALSE','-addext','keyUsage=critical,digitalSignature,keyEncipherment','-addext','extendedKeyUsage=serverAuth'],{stdio:'ignore',timeout:15000});
 generate(cert,key);certificate=new X509Certificate(fs.readFileSync(cert));
 const otherPath=path.join(temp,'other.pem');generate(otherPath,path.join(temp,'other-key.pem'));other=new X509Certificate(fs.readFileSync(otherPath));
});
after(()=>{if(temp)fs.rmSync(temp,{recursive:true,force:true});});
const env={RUNNER_ENVIRONMENT:'github-hosted',CI:'true',GITHUB_ACTIONS:'true'};
const origins=['https://127.0.0.1:18443','https://127.0.0.1:18444'];
const setup=(change={})=>createFixtureLaunch(cert,key,certificate,{profile,origins,env,platform:'win32',...change});
test('single SPKI pin scoped to disposable profile and matching extra CA, no broad TLS switch',()=>{
 const fixture=setup(),pin=createHash('sha256').update(certificate.publicKey.export({type:'spki',format:'der'})).digest('base64');
 assert.equal(fixture.pin,pin);assert.deepEqual(fixture.args,[`--user-data-dir=${profile}`,`--ignore-certificate-errors-spki-list=${pin}`]);assert.equal(fixture.env.NODE_EXTRA_CA_CERTS,cert);assert.equal(fixture.env.NODE_TLS_REJECT_UNAUTHORIZED,undefined);
 assert.ok(Object.isFrozen(fixture.args));assert.notEqual(pin,createHash('sha256').update(other.publicKey.export({type:'spki',format:'der'})).digest('base64'));
});
test('non-hosted or broad TLS environment denied',()=>{for(const settings of [{platform:'linux'},{env:{...env,RUNNER_ENVIRONMENT:'self-hosted'}},{env:{...env,CI:'false'}},{env:{...env,GITHUB_ACTIONS:'false'}},{env:{...env,NODE_TLS_REJECT_UNAUTHORIZED:'0'}}])assert.throws(()=>setup(settings));});
test('foreign, duplicate and unencrypted origins denied',()=>{for(const bad of [[origins[0],'https://example.test:18444'],[origins[0],origins[0]],[origins[0],'http://127.0.0.1:18444'],[origins[0]+'/path',origins[1]]])assert.throws(()=>setup({origins:bad}));});
test('existing profile data or other directory refused',()=>{assert.throws(()=>setup({profile:temp}));const dirty=path.join(profile,'unexpected');try{fs.writeFileSync(dirty,'synthetic');assert.throws(()=>setup(),/must be empty/);}finally{fs.unlinkSync(dirty);}});
test('different certificate and mismatched private key rejected',()=>{assert.throws(()=>createFixtureLaunch(cert,key,other,{profile,origins,env,platform:'win32'}),/differs/);const original=fs.readFileSync(key);try{fs.writeFileSync(key,fs.readFileSync(path.join(temp,'other-key.pem')));assert.throws(()=>setup(),/private key mismatch/);}finally{fs.writeFileSync(key,original);}});

test('fixture paths cannot reference a different key or cert outside exact disposable names',()=>{
 assert.throws(()=>createFixtureLaunch(path.join(temp,'other.pem'),key,other,{profile,origins,env,platform:'win32'}));
 assert.throws(()=>createFixtureLaunch(cert,path.join(temp,'other-key.pem'),certificate,{profile,origins,env,platform:'win32'}));
});
