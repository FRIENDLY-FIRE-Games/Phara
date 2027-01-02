const path=require('node:path'),fs=require('node:fs');
const assert=require('node:assert/strict');
const {execFileSync}=require('node:child_process');
const {X509Certificate}=require('node:crypto');

// Hosted fixture only. Do not send certutil a root-store import that can rely
// on an interactive policy/UI. Exact DER in-process, CurrentUser Root only;
// neither machine trust nor a production certificate is eligible.
const trustScript=String.raw`
$ErrorActionPreference='Stop'
$PSModuleAutoLoadingPreference='None'
$action=$env:PHARA_FIXTURE_ACTION
if($action -cnotin @('inspect','install','remove')){ throw 'unexpected fixture trust action' }
$der=[Convert]::FromBase64String($env:PHARA_FIXTURE_DER)
$cert=[System.Security.Cryptography.X509Certificates.X509Certificate2]::new($der)
function AssertExact($item) {
  $sha=[System.Security.Cryptography.SHA256]::Create()
  try { $actual=[BitConverter]::ToString($sha.ComputeHash($item.RawData)).Replace('-','') } finally { $sha.Dispose() }
  if($item.Thumbprint -cne $env:PHARA_FIXTURE_THUMBPRINT -or $actual -cne $env:PHARA_FIXTURE_SHA256){ throw 'unexpected fixture root bytes' }
}
$store=[System.Security.Cryptography.X509Certificates.X509Store]::new('Root','CurrentUser')
try {
  AssertExact $cert
  if($action -ceq 'inspect') {
    $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]'ReadOnly, OpenExistingOnly')
  } else {
    $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]'ReadWrite, OpenExistingOnly')
  }
  $matches=$store.Certificates.Find([System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,$env:PHARA_FIXTURE_THUMBPRINT,$false)
  if($matches.Count -gt 1){ throw 'ambiguous fixture root' }
  if($matches.Count -eq 1){ AssertExact $matches[0] }
  if($action -ceq 'inspect'){ if($matches.Count -eq 0){ 'absent' } else { 'present' }; return }
  if($action -ceq 'install'){
    if($matches.Count -ne 0){ 'already-present'; return }
    $store.Add($cert)
    'installed'; return
  }
  if($matches.Count -eq 0){ 'absent'; return }
  $store.Remove($matches[0])
  'removed'
} finally { $store.Close(); $cert.Dispose() }
`;
function createFixtureTrust(certPath,certificate,{execute=execFileSync,env=process.env,platform=process.platform}={}){
 if(platform!=='win32'||env.RUNNER_ENVIRONMENT!=='github-hosted'||env.CI!=='true'||env.GITHUB_ACTIONS!=='true')throw Error('fixture trust is hosted Windows only');
 assert.ok(certificate instanceof X509Certificate);
 const thumb=certificate.fingerprint.replaceAll(':',''),sha256=certificate.fingerprint256.replaceAll(':','');
 assert.match(thumb,/^[A-F0-9]{40}$/);assert.match(sha256,/^[A-F0-9]{64}$/);
 assert.equal(certificate.ca,false,'fixture must be a leaf, not a CA');
 assert.equal(certificate.subject,'CN=localhost');
 assert.equal(certificate.issuer,certificate.subject);
 assert.equal(certificate.subjectAltName,'DNS:localhost, IP Address:127.0.0.1');
 assert.deepEqual(certificate.keyUsage,['1.3.6.1.5.5.7.3.1'],'fixture must be server authentication only');
 assert.ok(certificate.verify(certificate.publicKey),'fixture must be self-signed');
 assert.ok(Date.parse(certificate.validFrom)<=Date.now()&&Date.parse(certificate.validTo)>Date.now()&&Date.parse(certificate.validTo)-Date.parse(certificate.validFrom)<=86400000,'fixture certificate validity must be at most one day');
 if(!env.SystemRoot||!path.win32.isAbsolute(env.SystemRoot))throw Error('Windows system path required');
 const system=path.win32.join(env.SystemRoot,'System32'),powershell=path.win32.join(system,'WindowsPowerShell','v1.0','powershell.exe');
 const commandEnv={...env,PHARA_FIXTURE_THUMBPRINT:thumb,PHARA_FIXTURE_SHA256:sha256,PHARA_FIXTURE_DER:certificate.raw.toString('base64')};
 let attempted=false;
 function invoke(action,label){
  try{return String(execute(powershell,['-NoLogo','-NoProfile','-NonInteractive','-Command',trustScript],{env:{...commandEnv,PHARA_FIXTURE_ACTION:action},encoding:'utf8',stdio:['ignore','pipe','pipe'],windowsHide:true,timeout:15000,maxBuffer:32768})).trim();}
  catch(error){const code=typeof error.code==='string'&&/^[A-Z0-9_]+$/.test(error.code)?error.code:'none',status=Number.isInteger(error.status)?error.status:'none';throw Error(label+' failed (code='+code+', exit='+status+')');}
 }
 function present(){
  const result=invoke('inspect','inspect exact fixture certificate');
  if(result!=='present'&&result!=='absent')throw Error('unexpected fixture trust inspection result');
  return result==='present';
 }
 return {
  install(){
   if(attempted||present())throw Error('fixture certificate unexpectedly already trusted');
   assert.ok(new X509Certificate(fs.readFileSync(certPath)).raw.equals(certificate.raw),'fixture file differs from generated certificate');
   attempted=true;
   // The store is checked again inside the writable operation. If another
   // owner somehow inserted identical DER, do not claim or delete that entry.
   const result=invoke('install','install disposable user fixture certificate');
   if(result==='already-present'){attempted=false;throw Error('fixture certificate unexpectedly already trusted');}
   if(result!=='installed')throw Error('unexpected fixture trust installation result');
   if(!present())throw Error('fixture certificate not present after store add');
  },
  remove(){
   if(!attempted)return;
   if(present()){
    const result=invoke('remove','remove disposable user fixture certificate');
    if(result!=='removed'&&result!=='absent')throw Error('unexpected fixture trust cleanup result');
   }
   if(present())throw Error('fixture certificate remains after cleanup');
   attempted=false;
  }
 };
}
module.exports={createFixtureTrust};
