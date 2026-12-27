const path=require('node:path'),fs=require('node:fs');
const assert=require('node:assert/strict');
const {execFileSync}=require('node:child_process');
const {X509Certificate}=require('node:crypto');

// Only the freshly generated certificate from this disposable hosted test is eligible.
// This helper is not packaged with Phara.
const inspectScript=String.raw`
$ErrorActionPreference='Stop'
$store=[System.Security.Cryptography.X509Certificates.X509Store]::new('Root','CurrentUser')
try {
  $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]'ReadOnly, OpenExistingOnly')
  $matches=$store.Certificates.Find([System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,$env:PHARA_FIXTURE_THUMBPRINT,$false)
  if($matches.Count -eq 0){ 'absent'; exit 0 }
  if($matches.Count -ne 1){ throw 'ambiguous fixture root' }
  $sha=[System.Security.Cryptography.SHA256]::Create()
  try { $actual=[BitConverter]::ToString($sha.ComputeHash($matches[0].RawData)).Replace('-','') } finally { $sha.Dispose() }
  if($actual -cne $env:PHARA_FIXTURE_SHA256){ throw 'unexpected fixture root bytes' }
  'present'
} finally { $store.Close() }
`;
function createFixtureTrust(certPath,certificate,{execute=execFileSync,env=process.env,platform=process.platform}={}){
 if(platform!=='win32'||env.RUNNER_ENVIRONMENT!=='github-hosted'||env.CI!=='true')throw Error('fixture trust is hosted Windows only');
 assert.ok(certificate instanceof X509Certificate);
 const thumb=certificate.fingerprint.replaceAll(':',''),sha256=certificate.fingerprint256.replaceAll(':','');
 assert.match(thumb,/^[A-F0-9]{40}$/);assert.match(sha256,/^[A-F0-9]{64}$/);
 assert.equal(certificate.ca,false,'fixture must be a leaf, not a CA');
 assert.equal(certificate.subjectAltName,'DNS:localhost, IP Address:127.0.0.1');
 assert.ok(certificate.verify(certificate.publicKey),'fixture must be self-signed');
 assert.ok(Date.parse(certificate.validTo)>Date.now()&&Date.parse(certificate.validTo)-Date.parse(certificate.validFrom)<=86400000,'fixture certificate validity must be at most one day');
 if(!env.SystemRoot||!path.win32.isAbsolute(env.SystemRoot))throw Error('Windows system path required');
 const system=path.win32.join(env.SystemRoot,'System32'),certutil=path.win32.join(system,'certutil.exe'),powershell=path.win32.join(system,'WindowsPowerShell','v1.0','powershell.exe');
 const commandEnv={...env,PHARA_FIXTURE_THUMBPRINT:thumb,PHARA_FIXTURE_SHA256:sha256};
 let attempted=false;
 function invoke(exe,args,label){
  try{return String(execute(exe,args,{env:commandEnv,encoding:'utf8',stdio:['ignore','pipe','pipe'],windowsHide:true,timeout:15000,maxBuffer:32768})).trim();}
  catch(error){const code=typeof error.code==='string'&&/^[A-Z0-9_]+$/.test(error.code)?error.code:'none',status=Number.isInteger(error.status)?error.status:'none';throw Error(label+' failed (code='+code+', exit='+status+')');}
 }
 function present(){
  const result=invoke(powershell,['-NoLogo','-NoProfile','-NonInteractive','-Command',inspectScript],'inspect exact fixture certificate');
  if(result!=='present'&&result!=='absent')throw Error('unexpected fixture trust inspection result');
  return result==='present';
 }
 return {
  install(){
   if(attempted||present())throw Error('fixture certificate unexpectedly already trusted');
   assert.ok(new X509Certificate(fs.readFileSync(certPath)).raw.equals(certificate.raw),'fixture file differs from generated certificate');
   attempted=true;
   // -Silent is a documented certutil option; it may not suppress every Windows
   // root-store UI. If this still blocks, fail rather than changing trust scope.
   invoke(certutil,['-f','-user','-Silent','-addstore','Root',certPath],'install disposable user fixture certificate');
   if(!present())throw Error('fixture certificate not present after certutil success');
  },
  remove(){
   if(!attempted)return;
   if(present())invoke(certutil,['-f','-user','-Silent','-delstore','Root',thumb],'remove disposable user fixture certificate');
   if(present())throw Error('fixture certificate remains after cleanup');
   attempted=false;
  }
 };
}
module.exports={createFixtureTrust};
