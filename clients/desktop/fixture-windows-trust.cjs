const path=require('node:path'),fs=require('node:fs');
const assert=require('node:assert/strict');
const {X509Certificate,createPrivateKey,createPublicKey,createHash}=require('node:crypto');

// Hosted packaged synthetic fixture only. Chromium documents the exact SPKI
// list as a process-local exception when a user-data-dir is explicitly set:
// https://chromium.googlesource.com/chromium/src/+/main/services/network/ignore_errors_cert_verifier.h
// No OS store, machine trust, broad certificate switch, or packaged app change.
function createFixtureLaunch(certPath,keyPath,certificate,{profile,origins,env=process.env,platform=process.platform}={}){
 if(platform!=='win32'||env.RUNNER_ENVIRONMENT!=='github-hosted'||env.CI!=='true'||env.GITHUB_ACTIONS!=='true')throw Error('fixture TLS launch is hosted Windows only');
 if(env.NODE_TLS_REJECT_UNAUTHORIZED==='0')throw Error('broad TLS exception is not allowed');
 assert.ok(certificate instanceof X509Certificate);
 assert.equal(certificate.ca,false,'fixture must be a leaf, not a CA');
 assert.equal(certificate.subject,'CN=localhost');
 assert.equal(certificate.issuer,certificate.subject);
 assert.equal(certificate.subjectAltName,'DNS:localhost, IP Address:127.0.0.1');
 assert.deepEqual(certificate.keyUsage,['1.3.6.1.5.5.7.3.1'],'fixture must be server authentication only');
 assert.ok(certificate.verify(certificate.publicKey),'fixture must be self-signed');
 assert.ok(Date.parse(certificate.validFrom)<=Date.now()&&Date.parse(certificate.validTo)>Date.now()&&Date.parse(certificate.validTo)-Date.parse(certificate.validFrom)<=86400000,'fixture certificate validity must be at most one day');
 assert.ok(Array.isArray(origins)&&origins.length===2&&new Set(origins).size===2);
 for(const origin of origins){const u=new URL(origin);assert.equal(u.origin,origin);assert.equal(u.protocol,'https:');assert.equal(u.hostname,'127.0.0.1');assert.ok(Number(u.port)>0);}
 const temp=path.dirname(profile);
 assert.ok(path.isAbsolute(profile)&&/^phara-api-only-smoke-[A-Za-z0-9]+$/.test(path.basename(temp))&&path.basename(profile)==='profile');
 for(const [p,base] of [[certPath,'cert.pem'],[keyPath,'key.pem']]){
  assert.equal(p,path.join(temp,base));const f=fs.lstatSync(p);assert.ok(f.isFile()&&!f.isSymbolicLink()&&f.nlink===1);
 }
 for(const p of [temp,profile]){const d=fs.lstatSync(p);assert.ok(d.isDirectory()&&!d.isSymbolicLink()&&fs.realpathSync.native(p)===p);}
 assert.equal(fs.readdirSync(profile).length,0,'initial synthetic profile must be empty');
 assert.ok(new X509Certificate(fs.readFileSync(certPath)).raw.equals(certificate.raw),'fixture file differs from generated certificate');
 const spki=certificate.publicKey.export({type:'spki',format:'der'});
 assert.ok(createPublicKey(createPrivateKey(fs.readFileSync(keyPath))).export({type:'spki',format:'der'}).equals(spki),'fixture private key mismatch');
 const pin=createHash('sha256').update(spki).digest('base64');
 assert.match(pin,/^[A-Za-z0-9+/]{43}=$/);
 return Object.freeze({pin,args:Object.freeze([`--user-data-dir=${profile}`,`--ignore-certificate-errors-spki-list=${pin}`]),env:Object.freeze({...env,NODE_EXTRA_CA_CERTS:certPath})});
}
module.exports={createFixtureLaunch};
