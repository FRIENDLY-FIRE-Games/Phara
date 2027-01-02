const path=require('node:path'),fs=require('node:fs');
const assert=require('node:assert/strict');
const {X509Certificate,createPrivateKey,createPublicKey,createHash,randomBytes}=require('node:crypto');
const {execFileSync}=require('node:child_process');

// Hosted packaged synthetic fixture only. Chromium documents the exact SPKI
// list as a process-local exception when a user-data-dir is explicitly set:
// https://chromium.googlesource.com/chromium/src/+/main/services/network/ignore_errors_cert_verifier.h
// No OS store, machine trust, broad certificate switch, or packaged app change.
// Generate only a one-day leaf and constrained disposable signing root. Node
// does not trust a CA:false self-signed leaf even in its default CA array.
// The signing key is erased before either process is launched.
function createFixtureCertificates(temp,openssl){
 const root=path.join(temp,'fixture-ca.pem'),rootKey=path.join(temp,'fixture-ca-key.pem'),cert=path.join(temp,'cert.pem'),key=path.join(temp,'key.pem'),csr=path.join(temp,'fixture.csr'),ext=path.join(temp,'fixture.ext'),config=path.join(temp,'fixture.cnf');
 const run=args=>execFileSync(openssl,args,{stdio:'pipe',windowsHide:true,timeout:15000});
 try{
  // Avoid the host OpenSSL default v3_ca section introducing duplicate
  // basicConstraints or key usage extensions. Electron 45.8.2 BoringSSL
  // rejects IP nameConstraints (unsupported name constraint type). Keep
  // DNS localhost restriction, exact IP leaf SAN, pathlen:0, verified leaf
  // and root fingerprints, and discard the signing key before launch.
  fs.writeFileSync(config,'[req]\ndistinguished_name=dn\n[dn]\n',{flag:'wx'});
  run(['req','-config',config,'-x509','-newkey','rsa:2048','-nodes','-days','1','-keyout',rootKey,'-out',root,'-subj','/CN=Phara fixture local CA','-addext','basicConstraints=critical,CA:TRUE,pathlen:0','-addext','keyUsage=critical,keyCertSign,cRLSign','-addext','nameConstraints=critical,permitted;DNS:localhost','-addext','subjectKeyIdentifier=hash']);
  run(['req','-config',config,'-new','-newkey','rsa:2048','-nodes','-keyout',key,'-out',csr,'-subj','/CN=localhost']);
  fs.writeFileSync(ext,'basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:localhost,IP:127.0.0.1\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\n',{flag:'wx'});
  run(['x509','-req','-in',csr,'-CA',root,'-CAkey',rootKey,'-set_serial','0x'+randomBytes(16).toString('hex'),'-days','1','-extfile',ext,'-out',cert]);
  const description=run(['x509','-in',root,'-noout','-text']).toString();
  assert.match(description,/CA:TRUE, pathlen:0/);assert.match(description,/Name Constraints: critical/);assert.match(description,/DNS:localhost/);
  run(['verify','-CAfile',root,'-verify_ip','127.0.0.1','-purpose','sslserver',cert]);
  return {root,cert,key};
 }finally{for(const p of [rootKey,csr,ext,config])if(fs.existsSync(p))fs.unlinkSync(p);}
}
function createFixtureLaunch(certPath,keyPath,certificate,{profile,origins,rootPath,rootCertificate,env=process.env,platform=process.platform}={}){
 if(platform!=='win32'||env.RUNNER_ENVIRONMENT!=='github-hosted'||env.CI!=='true'||env.GITHUB_ACTIONS!=='true')throw Error('fixture TLS launch is hosted Windows only');
 if(env.NODE_TLS_REJECT_UNAUTHORIZED==='0')throw Error('broad TLS exception is not allowed');
 assert.ok(certificate instanceof X509Certificate);
 assert.equal(certificate.ca,false,'fixture must be a leaf, not a CA');
 assert.equal(certificate.subject,'CN=localhost');
 assert.ok(rootCertificate instanceof X509Certificate&&rootCertificate.ca);
 assert.equal(rootCertificate.subject,'CN=Phara fixture local CA');assert.equal(rootCertificate.issuer,rootCertificate.subject);assert.ok(rootCertificate.verify(rootCertificate.publicKey));
 assert.equal(certificate.issuer,rootCertificate.subject,'fixture leaf issuer mismatch');
 assert.equal(certificate.subjectAltName,'DNS:localhost, IP Address:127.0.0.1');
 assert.deepEqual(certificate.keyUsage,['1.3.6.1.5.5.7.3.1'],'fixture must be server authentication only');
 assert.ok(certificate.verify(rootCertificate.publicKey),'fixture leaf must be signed by exact disposable root');
 assert.ok(Date.parse(certificate.validFrom)<=Date.now()&&Date.parse(certificate.validTo)>Date.now()&&Date.parse(certificate.validTo)-Date.parse(certificate.validFrom)<=86400000,'fixture certificate validity must be at most one day');
 assert.ok(Array.isArray(origins)&&origins.length===2&&new Set(origins).size===2);
 for(const origin of origins){const u=new URL(origin);assert.equal(u.origin,origin);assert.equal(u.protocol,'https:');assert.equal(u.hostname,'127.0.0.1');assert.ok(Number(u.port)>0);}
 const temp=path.dirname(profile);
 assert.ok(path.isAbsolute(profile)&&/^phara-api-only-smoke-[A-Za-z0-9]+$/.test(path.basename(temp))&&path.basename(profile)==='profile');
 for(const [p,base] of [[certPath,'cert.pem'],[keyPath,'key.pem'],[rootPath,'fixture-ca.pem']]){
  assert.equal(p,path.join(temp,base));const f=fs.lstatSync(p);assert.ok(f.isFile()&&!f.isSymbolicLink()&&f.nlink===1);
 }
 for(const p of [temp,profile]){const d=fs.lstatSync(p);assert.ok(d.isDirectory()&&!d.isSymbolicLink()&&fs.realpathSync.native(p)===p);}
 assert.equal(fs.readdirSync(profile).length,0,'initial synthetic profile must be empty');
 assert.ok(new X509Certificate(fs.readFileSync(certPath)).raw.equals(certificate.raw),'fixture file differs from generated certificate');
 assert.ok(new X509Certificate(fs.readFileSync(rootPath)).raw.equals(rootCertificate.raw)&&!fs.existsSync(path.join(temp,'fixture-ca-key.pem')),'fixture root mismatch or signing key retained');
 assert.ok(Date.parse(rootCertificate.validFrom)<=Date.now()&&Date.parse(rootCertificate.validTo)>Date.now()&&Date.parse(rootCertificate.validTo)-Date.parse(rootCertificate.validFrom)<=86400000,'fixture root validity must be at most one day');
 const spki=certificate.publicKey.export({type:'spki',format:'der'});
 assert.ok(createPublicKey(createPrivateKey(fs.readFileSync(keyPath))).export({type:'spki',format:'der'}).equals(spki),'fixture private key mismatch');
 const pin=createHash('sha256').update(spki).digest('base64');
 assert.match(pin,/^[A-Za-z0-9+/]{43}=$/);
 return Object.freeze({pin,args:Object.freeze([`--user-data-dir=${profile}`,`--ignore-certificate-errors-spki-list=${pin}`]),env:Object.freeze({...env,NODE_EXTRA_CA_CERTS:rootPath})});
}
// Executed only by the hosted Playwright evaluator in the verified disposable
// packaged process, not imported by the application. Electron may strip the
// startup NODE_EXTRA_CA_CERTS environment under its packaged Node options fuse.
// Node's documented thread-local CA API adds one exact verified leaf while
// preserving all existing defaults, without touching OS trust or a fuse.
// https://nodejs.org/download/release/v24.22.0/docs/api/tls.html
function admitFixtureNodeCA({app},{pem,rootPem,pin,profile,exe,fingerprint,rootFingerprint}){
 const get=process.getBuiltinModule;
 if(typeof get!=='function')throw Error('packaged Node builtin API unavailable');
 const tls=get('node:tls'),crypto=get('node:crypto'),path=get('node:path');
 if(!app.isPackaged||process.platform!=='win32'||process.env.RUNNER_ENVIRONMENT!=='github-hosted'||process.env.CI!=='true'||process.env.GITHUB_ACTIONS!=='true'||process.env.NODE_TLS_REJECT_UNAUTHORIZED==='0')throw Error('fixture Node CA is hosted Windows only');
 if(path.relative(path.resolve(profile),path.resolve(app.getPath('userData')))!==''||path.relative(path.resolve(exe),path.resolve(app.getPath('exe')))!=='')throw Error('fixture Node CA process identity mismatch');
 if(app.commandLine.hasSwitch('ignore-certificate-errors')||app.commandLine.getSwitchValue('ignore-certificate-errors-spki-list')!==pin)throw Error('fixture Node CA SPKI mismatch');
 if(typeof tls.getCACertificates!=='function'||typeof tls.setDefaultCACertificates!=='function')throw Error('packaged Node default CA API unavailable');
 const leaf=new crypto.X509Certificate(pem),root=new crypto.X509Certificate(rootPem);
 if(leaf.ca||leaf.subject!=='CN=localhost'||leaf.issuer!==root.subject||leaf.subjectAltName!=='DNS:localhost, IP Address:127.0.0.1'||leaf.keyUsage?.length!==1||leaf.keyUsage[0]!=='1.3.6.1.5.5.7.3.1'||!leaf.verify(root.publicKey)||leaf.fingerprint256!==fingerprint||crypto.createHash('sha256').update(leaf.publicKey.export({type:'spki',format:'der'})).digest('base64')!==pin||Date.parse(leaf.validFrom)>Date.now()||Date.parse(leaf.validTo)<=Date.now()||Date.parse(leaf.validTo)-Date.parse(leaf.validFrom)>86400000)throw Error('fixture Node CA certificate mismatch');
 if(!root.ca||root.subject!=='CN=Phara fixture local CA'||root.subject!==root.issuer||!root.verify(root.publicKey)||root.fingerprint256!==rootFingerprint||Date.parse(root.validFrom)>Date.now()||Date.parse(root.validTo)<=Date.now()||Date.parse(root.validTo)-Date.parse(root.validFrom)>86400000)throw Error('fixture Node root mismatch');
 const list=tls.getCACertificates('default'),fingerprints=xs=>new Set(xs.map(x=>new crypto.X509Certificate(x).fingerprint256)),expected=fingerprints(list);
 if(!expected.has(rootFingerprint)){tls.setDefaultCACertificates([...list,rootPem]);expected.add(rootFingerprint);}
 const actual=fingerprints(tls.getCACertificates('default'));
 if(actual.size!==expected.size||[...expected].some(x=>!actual.has(x)))throw Error('fixture Node CA list drift');
 return {verified:true,version:process.versions.node};
}
module.exports={createFixtureCertificates,createFixtureLaunch,admitFixtureNodeCA};
