const {test,before,after}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {execFileSync}=require('node:child_process');
const {X509Certificate}=require('node:crypto');
const {createFixtureTrust}=require('./fixture-windows-trust.cjs');

let temp,cert,certificate;
before(()=>{
 temp=fs.mkdtempSync(path.join(os.tmpdir(),'phara-fixture-trust-test-'));
 cert=path.join(temp,'cert.pem');
 const openssl=process.env.PHARA_SMOKE_OPENSSL||(process.platform==='win32'?'C:/Program Files/Git/usr/bin/openssl.exe':'openssl');
 execFileSync(openssl,['req','-x509','-newkey','rsa:2048','-nodes','-days','1','-keyout',path.join(temp,'key.pem'),'-out',cert,'-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost,IP:127.0.0.1','-addext','basicConstraints=critical,CA:FALSE','-addext','keyUsage=critical,digitalSignature,keyEncipherment','-addext','extendedKeyUsage=serverAuth'],{stdio:'ignore',timeout:15000});
 certificate=new X509Certificate(fs.readFileSync(cert));
});
after(()=>{if(temp)fs.rmSync(temp,{recursive:true,force:true});});

const env={RUNNER_ENVIRONMENT:'github-hosted',CI:'true',GITHUB_ACTIONS:'true',OS:'Windows_NT',SystemRoot:'C:/Windows'};
function mock({initial=false,installTimeout=false,noInstall=false,noRemove=false,preexistingRace=false,policyDenied=false,untrustedError=false}={}){
 let present=initial;const commands=[];
 function execute(exe,args,opts){
  commands.push({exe,args,opts});
  assert.ok(exe.endsWith('powershell.exe'));assert.ok(args.includes('-NonInteractive'));
  assert.equal(opts.timeout,15000);assert.equal(opts.stdio[0],'ignore');
  assert.equal(opts.env.PHARA_FIXTURE_THUMBPRINT,certificate.fingerprint.replaceAll(':',''));
  assert.equal(opts.env.PHARA_FIXTURE_SHA256,certificate.fingerprint256.replaceAll(':',''));
  assert.ok(args.at(-1).includes("::new('Root','CurrentUser')"));
  assert.ok(args.at(-1).includes("'ReadWrite, OpenExistingOnly'"));
  const operation=opts.env.PHARA_FIXTURE_STORE_ACTION;
  if(operation==='inspect'){assert.equal(opts.env.PHARA_FIXTURE_CERT_DER,undefined);return present?'present\n':'absent\n';}
  if(operation==='add'){
   assert.deepEqual(Buffer.from(opts.env.PHARA_FIXTURE_CERT_DER,'base64'),certificate.raw);
   if(policyDenied)throw Object.assign(Error('private fixture path must not be logged'),{status:1,stdout:'fixture-store-failed:add:access-or-policy-denied:80070005\n',stderr:'private'});
   if(untrustedError)throw Object.assign(Error('private fixture path must not be logged'),{status:1,stdout:'untrusted private certificate data',stderr:'private'});
   if(preexistingRace){present=true;return 'preexisting\n';}
   if(!noInstall)present=true;
   if(installTimeout)throw Object.assign(Error('private fixture path must not be logged'),{code:'ETIMEDOUT'});
   return 'added\n';
  }
  if(operation==='remove'){
   assert.equal(opts.env.PHARA_FIXTURE_CERT_DER,undefined);
   if(!noRemove)present=false;
   return 'removed\n';
  }
  assert.fail('unexpected certificate command');
 }
 return {execute,commands};
}
function setup(options){const m=mock(options);return {...m,trust:createFixtureTrust(cert,certificate,{execute:m.execute,env,platform:'win32'})};}
test('only exact current-user fixture root added, verified and removed',()=>{const {trust,commands}=setup();trust.install();trust.remove();trust.remove();assert.equal(commands.length,6);assert.deepEqual(commands.map(x=>x.opts.env.PHARA_FIXTURE_STORE_ACTION),['inspect','add','inspect','inspect','remove','inspect']);});
test('refuse preexisting root and never delete it',()=>{const {trust,commands}=setup({initial:true});assert.throws(()=>trust.install(),/already trusted/);trust.remove();assert.equal(commands.length,1);});
test('refuse exact preexisting race inside store operation, never delete it',()=>{const {trust,commands}=setup({preexistingRace:true});assert.throws(()=>trust.install(),/already trusted/);trust.remove();assert.deepEqual(commands.map(x=>x.opts.env.PHARA_FIXTURE_STORE_ACTION),['inspect','add']);});
test('bounded timeout sanitizes errors, cleanup finds possibly added exact certificate',()=>{const {trust,commands}=setup({installTimeout:true});assert.throws(()=>trust.install(),/^Error: install disposable user fixture certificate failed \(code=ETIMEDOUT, exit=none\)$/);trust.remove();assert.equal(commands.length,5);});
test('store policy denial is precise and sanitized, never retry or broaden trust',()=>{const {trust,commands}=setup({policyDenied:true});assert.throws(()=>trust.install(),/^Error: install disposable user fixture certificate failed \(code=none, exit=1, phase=add, reason=access-or-policy-denied, hresult=80070005\)$/);trust.remove();assert.deepEqual(commands.map(x=>x.opts.env.PHARA_FIXTURE_STORE_ACTION),['inspect','add','inspect','inspect']);});
test('unknown store failure strips stdout stderr and exception details',()=>{const {trust}=setup({untrustedError:true});assert.throws(()=>trust.install(),/^Error: install disposable user fixture certificate failed \(code=none, exit=1\)$/);trust.remove();});
test('X509Store false success without actual import fails closed',()=>{const {trust}=setup({noInstall:true});assert.throws(()=>trust.install(),/not present/);trust.remove();});
test('X509Store false cleanup success fails closed',()=>{const {trust}=setup({noRemove:true});trust.install();assert.throws(()=>trust.remove(),/remains after cleanup/);});
test('non-hosted environments cannot issue certificate commands',()=>{const execute=()=>assert.fail('no command');for(const settings of [{platform:'linux',env},{platform:'win32',env:{...env,RUNNER_ENVIRONMENT:'self-hosted'}},{platform:'win32',env:{...env,CI:'false'}},{platform:'win32',env:{...env,GITHUB_ACTIONS:'false'}},{platform:'win32',env:{...env,OS:'Linux'}}])assert.throws(()=>createFixtureTrust(cert,certificate,{execute,...settings}),/hosted Windows only/);});
