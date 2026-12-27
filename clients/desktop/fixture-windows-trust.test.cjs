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

const env={RUNNER_ENVIRONMENT:'github-hosted',CI:'true',SystemRoot:'C:/Windows'};
function mock({initial=false,installTimeout=false,noInstall=false,noRemove=false}={}){
 let present=initial;const commands=[];
 function execute(exe,args,opts){
  commands.push({exe,args,opts});
  assert.equal(opts.timeout,15000);assert.equal(opts.stdio[0],'ignore');
  assert.match(opts.env.PHARA_FIXTURE_THUMBPRINT,/^[A-F0-9]{40}$/);
  if(exe.endsWith('powershell.exe')){
   assert.ok(args.includes('-NonInteractive'));
   assert.ok(args.at(-1).includes("::new('Root','CurrentUser')"));
   return present?'present\n':'absent\n';
  }
  assert.ok(exe.endsWith('certutil.exe'));
  assert.ok(args.includes('-user')&&args.includes('-Silent'));
  if(args.includes('-addstore')){
   assert.equal(args.at(-1),cert);
   if(!noInstall)present=true;
   if(installTimeout)throw Object.assign(Error('private fixture path must not be logged'),{code:'ETIMEDOUT'});
  }else if(args.includes('-delstore')){
   assert.equal(args.at(-1),certificate.fingerprint.replaceAll(':',''));
   if(!noRemove)present=false;
  }else assert.fail('unexpected certificate command');
  return '';
 }
 return {execute,commands};
}
function setup(options){const m=mock(options);return {...m,trust:createFixtureTrust(cert,certificate,{execute:m.execute,env,platform:'win32'})};}
test('only exact current-user fixture root added, verified and removed',()=>{const {trust,commands}=setup();trust.install();trust.remove();trust.remove();assert.equal(commands.length,6);});
test('refuse preexisting root and never delete it',()=>{const {trust,commands}=setup({initial:true});assert.throws(()=>trust.install(),/already trusted/);trust.remove();assert.equal(commands.length,1);});
test('bounded timeout sanitizes errors, cleanup finds possibly added exact certificate',()=>{const {trust,commands}=setup({installTimeout:true});assert.throws(()=>trust.install(),/^Error: install disposable user fixture certificate failed \(code=ETIMEDOUT, exit=none\)$/);trust.remove();assert.equal(commands.length,5);});
test('certutil false success without actual import fails closed',()=>{const {trust}=setup({noInstall:true});assert.throws(()=>trust.install(),/not present/);trust.remove();});
test('certutil false cleanup success fails closed',()=>{const {trust}=setup({noRemove:true});trust.install();assert.throws(()=>trust.remove(),/remains after cleanup/);});
test('non-hosted environments cannot issue certificate commands',()=>{const execute=()=>assert.fail('no command');for(const settings of [{platform:'linux',env},{platform:'win32',env:{...env,RUNNER_ENVIRONMENT:'self-hosted'}},{platform:'win32',env:{...env,CI:'false'}}])assert.throws(()=>createFixtureTrust(cert,certificate,{execute,...settings}),/hosted Windows only/);});
