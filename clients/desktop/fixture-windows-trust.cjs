const path=require('node:path'),fs=require('node:fs');
const assert=require('node:assert/strict');
const {execFileSync}=require('node:child_process');
const {X509Certificate}=require('node:crypto');

// Only the freshly generated certificate from this disposable hosted test is eligible.
// This helper is not packaged with Phara. Never attempt a different trust scope.
// Microsoft's X509Store.Add/Remove use the current user's existing store; Windows
// policy can still deny the operation, in which case the rehearsal fails closed.
const storeScript=String.raw`
$ErrorActionPreference='Stop'
$store=$null; $certificate=$null; $sha=$null; $stage='guard'
try {
  if($env:RUNNER_ENVIRONMENT -cne 'github-hosted' -or $env:CI -cne 'true' -or $env:GITHUB_ACTIONS -cne 'true' -or $env:OS -cne 'Windows_NT'){ throw 'not hosted Windows' }
  $operation=$env:PHARA_FIXTURE_STORE_ACTION
  if($operation -cnotin @('inspect','add','remove') -or $env:PHARA_FIXTURE_THUMBPRINT -cnotmatch '^[A-F0-9]{40}$' -or $env:PHARA_FIXTURE_SHA256 -cnotmatch '^[A-F0-9]{64}$'){ throw 'invalid fixture store scope' }
  $sha=[System.Security.Cryptography.SHA256]::Create()
  if($operation -ceq 'add'){
    $stage='validate-der'
    if(!$env:PHARA_FIXTURE_CERT_DER -or $env:PHARA_FIXTURE_CERT_DER.Length -gt 5464){ throw 'invalid public DER size' }
    $der=[Convert]::FromBase64String($env:PHARA_FIXTURE_CERT_DER)
    if($der.Length -gt 4096 -or $der.Length -eq 0 -or [Convert]::ToBase64String($der) -cne $env:PHARA_FIXTURE_CERT_DER){ throw 'invalid public DER' }
    if([System.Security.Cryptography.X509Certificates.X509Certificate2]::GetCertContentType($der) -ne [System.Security.Cryptography.X509Certificates.X509ContentType]::Cert){ throw 'not DER certificate' }
    $certificate=[System.Security.Cryptography.X509Certificates.X509Certificate2]::new($der)
    $actual=[BitConverter]::ToString($sha.ComputeHash($certificate.RawData)).Replace('-','')
    if($certificate.HasPrivateKey -or $certificate.Thumbprint -cne $env:PHARA_FIXTURE_THUMBPRINT -or $actual -cne $env:PHARA_FIXTURE_SHA256 -or [Convert]::ToBase64String($certificate.RawData) -cne $env:PHARA_FIXTURE_CERT_DER){ throw 'unexpected public certificate bytes' }
  }
  $stage='open'
  $store=[System.Security.Cryptography.X509Certificates.X509Store]::new('Root','CurrentUser')
  if($operation -ceq 'inspect'){ $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]'ReadOnly, OpenExistingOnly') }
  else { $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]'ReadWrite, OpenExistingOnly') }
  $stage='find'
  $matches=$store.Certificates.Find([System.Security.Cryptography.X509Certificates.X509FindType]::FindByThumbprint,$env:PHARA_FIXTURE_THUMBPRINT,$false)
  if($matches.Count -gt 1){ throw 'ambiguous fixture root' }
  if($matches.Count -eq 1){
    $actual=[BitConverter]::ToString($sha.ComputeHash($matches[0].RawData)).Replace('-','')
    if($matches[0].HasPrivateKey -or $actual -cne $env:PHARA_FIXTURE_SHA256){ throw 'unexpected fixture root bytes' }
  }
  if($operation -ceq 'inspect'){
    if($matches.Count -eq 0){ 'absent' } else { 'present' }
  } elseif($operation -ceq 'add'){
    if($matches.Count -eq 1){ 'preexisting' }
    else { $stage='add'; $store.Add($certificate); 'added' }
  } elseif($operation -ceq 'remove'){
    if($matches.Count -eq 0){ 'absent' }
    else { $stage='remove'; $store.Remove($matches[0]); 'removed' }
  }
} catch {
  # Never emit an exception message, path, raw store entry or DER. Preserve
  # exact phase and bounded HRESULT for a policy denial or crypto failure.
  $ex=$_.Exception
  for($i=0;$i -lt 4 -and $ex.InnerException;$i++){ $ex=$ex.InnerException }
  $hr='{0:X8}' -f $ex.HResult
  $category='other'
  if($ex -is [System.UnauthorizedAccessException] -or $hr -cin @('80070005','800704EC')){ $category='access-or-policy-denied' }
  elseif($ex -is [System.Security.Cryptography.CryptographicException]){ $category='cryptographic' }
  elseif($stage -cin @('guard','validate-der','find')){ $category='validation' }
  [Console]::Out.WriteLine(('fixture-store-failed:{0}:{1}:{2}' -f $stage,$category,$hr))
  exit 1
} finally {
  if($store){ $store.Close() }
  if($certificate){ $certificate.Dispose() }
  if($sha){ $sha.Dispose() }
}
`;
function createFixtureTrust(certPath,certificate,{execute=execFileSync,env=process.env,platform=process.platform}={}){
 if(platform!=='win32'||env.RUNNER_ENVIRONMENT!=='github-hosted'||env.CI!=='true'||env.GITHUB_ACTIONS!=='true'||env.OS!=='Windows_NT')throw Error('fixture trust is hosted Windows only');
 assert.ok(certificate instanceof X509Certificate);
 const thumb=certificate.fingerprint.replaceAll(':',''),sha256=certificate.fingerprint256.replaceAll(':','');
 assert.match(thumb,/^[A-F0-9]{40}$/);assert.match(sha256,/^[A-F0-9]{64}$/);
 assert.equal(certificate.ca,false,'fixture must be a leaf, not a CA');
 assert.equal(certificate.subjectAltName,'DNS:localhost, IP Address:127.0.0.1');
 assert.equal(certificate.subject,'CN=localhost');assert.equal(certificate.issuer,certificate.subject);
 assert.ok(certificate.verify(certificate.publicKey),'fixture must be self-signed');
 const now=Date.now();assert.ok(Date.parse(certificate.validFrom)<=now&&Date.parse(certificate.validTo)>now&&Date.parse(certificate.validTo)-Date.parse(certificate.validFrom)<=86400000,'fixture certificate validity must be at most one day');
 assert.ok(certificate.raw.length>0&&certificate.raw.length<=4096,'bounded public DER required');
 if(!env.SystemRoot||!path.win32.isAbsolute(env.SystemRoot))throw Error('Windows system path required');
 const powershell=path.win32.join(env.SystemRoot,'System32','WindowsPowerShell','v1.0','powershell.exe');
 const commandEnv={...env,PHARA_FIXTURE_THUMBPRINT:thumb,PHARA_FIXTURE_SHA256:sha256};
 delete commandEnv.PHARA_FIXTURE_CERT_DER;delete commandEnv.PHARA_FIXTURE_STORE_ACTION;
 let attempted=false;
 function invoke(action,label){
  const args=['-NoLogo','-NoProfile','-NonInteractive','-Command',storeScript];
  const operationEnv={...commandEnv,PHARA_FIXTURE_STORE_ACTION:action,...(action==='add'?{PHARA_FIXTURE_CERT_DER:certificate.raw.toString('base64')}:{})};
  try{return String(execute(powershell,args,{env:operationEnv,encoding:'utf8',stdio:['ignore','pipe','pipe'],windowsHide:true,timeout:15000,maxBuffer:32768})).trim();}
  catch(error){
   const code=typeof error.code==='string'&&/^[A-Z0-9_]{1,32}$/.test(error.code)?error.code:'none',status=Number.isInteger(error.status)?error.status:'none';
   const detail=/^fixture-store-failed:(guard|validate-der|open|find|add|remove):(access-or-policy-denied|cryptographic|validation|other):([A-F0-9]{8})$/.exec(String(error.stdout??'').trim());
   throw Error(label+' failed (code='+code+', exit='+status+(detail?', phase='+detail[1]+', reason='+detail[2]+', hresult='+detail[3]:'')+')');
  }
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
   const result=invoke('add','install disposable user fixture certificate');
   if(result==='preexisting'){attempted=false;throw Error('fixture certificate unexpectedly already trusted');}
   if(result!=='added'||!present())throw Error('fixture certificate not present after X509Store success');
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
