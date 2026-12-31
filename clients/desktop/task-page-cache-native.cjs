"use strict";
const fs=require('node:fs'),path=require('node:path'),{execFileSync}=require('node:child_process');
const {createTaskPageGuestCapture,createTaskPageCacheBroker}=require('./task-page-cache-broker.cjs');
const CHANNEL='phara:task-page-read';
// Release switch is a reviewed source literal, not a CLI/env or renderer flag.
const NATIVE_TASK_PAGE_APPROVED=false;
const ACL=`$ErrorActionPreference='Stop'
$p=$env:PHARA_TASK_CACHE_ROOT
$item=Get-Item -LiteralPath $p -Force
if(!$item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $item.FullName -cne $p){throw 'cache-directory'}
$sid=[Security.Principal.WindowsIdentity]::GetCurrent().User
$acl=Get-Acl -LiteralPath $p
if($env:PHARA_TASK_CACHE_NEW -eq '1'){
 $acl.SetAccessRuleProtection($true,$false)
 $acl.SetOwner($sid)
 foreach($r in @($acl.Access)){ $acl.RemoveAccessRuleSpecific($r) }
 $rule=[Security.AccessControl.FileSystemAccessRule]::new($sid,'FullControl','ContainerInherit,ObjectInherit','None','Allow')
 $acl.SetAccessRule($rule); Set-Acl -LiteralPath $p -AclObject $acl
}
$acl=Get-Acl -LiteralPath $p
if(!$acl.AreAccessRulesProtected -or $acl.GetOwner([Security.Principal.SecurityIdentifier]) -ne $sid -or @($acl.Access).Count -ne 1){throw 'cache-acl'}
$r=@($acl.Access)[0]
if($r.IdentityReference.Translate([Security.Principal.SecurityIdentifier]) -ne $sid -or $r.AccessControlType -ne 'Allow' -or ($r.FileSystemRights -band [Security.AccessControl.FileSystemRights]::FullControl) -ne [Security.AccessControl.FileSystemRights]::FullControl -or !$r.InheritanceFlags.HasFlag([Security.AccessControl.InheritanceFlags]::ContainerInherit) -or !$r.InheritanceFlags.HasFlag([Security.AccessControl.InheritanceFlags]::ObjectInherit)){throw 'cache-acl'}
[Console]::Write('OK')`;
// Only the new exact dedicated app-owned directory can receive an ACL change.
// Never alter userData itself, an existing cache ACL, or user/system settings.
function preparePrivateTaskPageRoot(userData){
 if(process.platform!=='win32'||typeof userData!=='string'||!path.isAbsolute(userData))throw Error('cache-unavailable');const base=fs.realpathSync.native(userData),st=fs.lstatSync(base);if(!st.isDirectory()||st.isSymbolicLink()||fs.lstatSync(userData).isSymbolicLink())throw Error('cache-directory');const dir=path.join(base,'task-page-private-v1');let created=false;try{fs.mkdirSync(dir,{mode:0o700});created=true;}catch(e){if(e.code!=='EEXIST')throw e;}const d=fs.lstatSync(dir);if(!d.isDirectory()||d.isSymbolicLink()||fs.realpathSync.native(dir)!==dir)throw Error('cache-directory');
 const sys=process.env.SystemRoot;if(typeof sys!=='string'||!path.isAbsolute(sys))throw Error('cache-unavailable');const program=path.join(sys,'System32','WindowsPowerShell','v1.0','powershell.exe');if(!fs.statSync(program).isFile())throw Error('cache-unavailable');const env={SystemRoot:sys,WINDIR:sys,PATH:path.join(sys,'System32'),PHARA_TASK_CACHE_ROOT:dir,PHARA_TASK_CACHE_NEW:created?'1':'0'};for(const k of ['TEMP','TMP','USERPROFILE'])if(process.env[k])env[k]=process.env[k];
 const result=execFileSync(program,['-NoLogo','-NoProfile','-NonInteractive','-Command',ACL],{env,encoding:'utf8',windowsHide:true,timeout:5000,maxBuffer:16384});if(result!=='OK'||fs.realpathSync.native(dir)!==dir)throw Error('cache-acl');return dir;
}
function registerTaskPageRead({enabled,ipcMain,guest,activeEntry,profile,epoch,validated,closing,privateRoot,safeStorage,fetcher}){
 if(enabled!==true)return false;
 let root;const active=new WeakMap();
 ipcMain.handle(CHANNEL,async (event,...args)=>{
  // No renderer path, account, DTO, validator, key or destination arguments.
  if(args.length)return undefined;
  let entry,broker;try{entry=guest(event);if(active.has(entry)||closing()||entry!==activeEntry())return undefined;const capture=createTaskPageGuestCapture({event,guest,activeEntry,profile,epoch,validated,closing});capture();root??=privateRoot();broker=createTaskPageCacheBroker({privateRoot:root,safeStorage,capture,fetcher});active.set(entry,broker);return await broker.read();}catch{return undefined;}finally{if(broker&&active.get(entry)===broker)active.delete(entry);}
 });return true;
}
module.exports={NATIVE_TASK_PAGE_APPROVED,preparePrivateTaskPageRoot,registerTaskPageRead};
