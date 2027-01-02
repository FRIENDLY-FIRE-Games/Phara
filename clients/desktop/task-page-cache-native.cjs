"use strict";
const fs=require('node:fs'),path=require('node:path'),{execFileSync}=require('node:child_process');
const {createTaskPageGuestCapture,createTaskPageCacheBroker,purgeTaskPageProfile,profileHash}=require('./task-page-cache-broker.cjs');
const CHANNEL='phara:task-page-read',DETAIL_CHANNEL='phara:task-detail-read';
// Reviewed Windows content cohort only; no CLI/env or renderer activation.
const NATIVE_TASK_PAGE_APPROVED=true;
function nativeTaskPageEnabled({platform,packaged,bundled,safeStorage}){
 if(!NATIVE_TASK_PAGE_APPROVED||platform!=='win32'||packaged!==true||bundled!==true)return false;
 try{return safeStorage?.isEncryptionAvailable?.()===true;}catch{return false;}
}
const ACL=`$ErrorActionPreference='Stop'
# Fixed .NET path, no module auto-load/provider or NTAccount name lookup.
$PSModuleAutoLoadingPreference='None'
[Console]::Write('begin;')
$p=$env:PHARA_TASK_CACHE_ROOT
$item=[IO.DirectoryInfo]::new($p)
if(!$item.Exists -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $item.FullName -cne $p){throw 'cache-directory'}
[Console]::Write('path;')
$sid=[Security.Principal.WindowsIdentity]::GetCurrent().User
if($null -eq $sid){throw 'cache-acl'}
[Console]::Write('identity;')
$sections=[Security.AccessControl.AccessControlSections]::Access -bor [Security.AccessControl.AccessControlSections]::Owner
$acl=$item.GetAccessControl($sections)
[Console]::Write('initial;')
if($env:PHARA_TASK_CACHE_NEW -eq '1'){
 $acl.SetAccessRuleProtection($true,$false)
 # Do not request WRITE_OWNER for a no-op on an already-owned fresh directory.
 if($acl.GetOwner([Security.Principal.SecurityIdentifier]) -ne $sid){$acl.SetOwner($sid)}
 foreach($rule in $acl.GetAccessRules($true,$true,[Security.Principal.SecurityIdentifier])){$acl.RemoveAccessRuleSpecific($rule)}
 $rule=[Security.AccessControl.FileSystemAccessRule]::new($sid,'FullControl','ContainerInherit,ObjectInherit','None','Allow')
 $acl.SetAccessRule($rule); $item.SetAccessControl($acl)
 [Console]::Write('modified;')
}
$item.Refresh()
if(!$item.Exists -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $item.FullName -cne $p){throw 'cache-directory'}
$acl=$item.GetAccessControl($sections)
[Console]::Write('readback;')
$rules=@($acl.GetAccessRules($true,$true,[Security.Principal.SecurityIdentifier]))
if(!$acl.AreAccessRulesProtected -or $acl.GetOwner([Security.Principal.SecurityIdentifier]) -ne $sid -or $rules.Count -ne 1){throw 'cache-acl'}
$r=$rules[0]
if($r.IdentityReference -ne $sid -or $r.IsInherited -or $r.AccessControlType -ne 'Allow' -or ($r.FileSystemRights -band [Security.AccessControl.FileSystemRights]::FullControl) -ne [Security.AccessControl.FileSystemRights]::FullControl -or !$r.InheritanceFlags.HasFlag([Security.AccessControl.InheritanceFlags]::ContainerInherit) -or !$r.InheritanceFlags.HasFlag([Security.AccessControl.InheritanceFlags]::ObjectInherit) -or $r.PropagationFlags -ne 'None'){throw 'cache-acl'}
[Console]::Write('OK')`;
// Only the new exact dedicated app-owned directory can receive an ACL change.
// Never alter userData itself, an existing cache ACL, or user/system settings.
function preparePrivateTaskPageRoot(userData,{create=true}={}){
 if(process.platform!=='win32'||typeof userData!=='string'||!path.isAbsolute(userData))throw Error('cache-unavailable');const base=fs.realpathSync.native(userData),st=fs.lstatSync(base);if(!st.isDirectory()||st.isSymbolicLink()||fs.lstatSync(userData).isSymbolicLink())throw Error('cache-directory');const dir=path.join(base,'task-page-private-v1');let created=false;if(create){try{fs.mkdirSync(dir,{mode:0o700});created=true;}catch(e){if(e.code!=='EEXIST')throw e;}}else if(!fs.existsSync(dir))return undefined;const d=fs.lstatSync(dir);if(!d.isDirectory()||d.isSymbolicLink()||fs.realpathSync.native(dir)!==dir)throw Error('cache-directory');
 const sys=process.env.SystemRoot;if(typeof sys!=='string'||!path.isAbsolute(sys))throw Error('cache-unavailable');const program=path.join(sys,'System32','WindowsPowerShell','v1.0','powershell.exe');if(!fs.statSync(program).isFile())throw Error('cache-unavailable');const env={SystemRoot:sys,WINDIR:sys,PATH:path.join(sys,'System32'),PHARA_TASK_CACHE_ROOT:dir,PHARA_TASK_CACHE_NEW:created?'1':'0'};for(const k of ['TEMP','TMP','USERPROFILE'])if(process.env[k])env[k]=process.env[k];
 const result=execFileSync(program,['-NoLogo','-NoProfile','-NonInteractive','-Command',ACL],{env,encoding:'utf8',stdio:['ignore','pipe','pipe'],windowsHide:true,timeout:5000,maxBuffer:16384});if(result!==(created?'begin;path;identity;initial;modified;readback;OK':'begin;path;identity;initial;readback;OK')||fs.realpathSync.native(dir)!==dir)throw Error('cache-acl');return dir;
}
function registerTaskPageRead({enabled,ipcMain,guest,activeEntry,profile,epoch,validated,closing,privateRoot,existingRoot,safeStorage,fetcher}){
 if(enabled!==true)return false;
 let root;const active=new Map(),blocked=new Set();
 const cancel=entry=>{for(const [assigned,broker] of active)if(!entry||assigned===entry)broker.cancel();};
 // Host-only: root callers pass an existing verified server or its durable
 // retired-profile tombstone, never origin/profile arguments from IPC.
 const purge=server=>{
  if(server?.profileId==='legacy')return true;
  let key;try{key=profileHash(server);}catch{return false;}
  for(const [assigned,broker] of active)if(profileHash(assigned.server)===key)broker.cancel();
  blocked.add(key);
  try{const dir=existingRoot();if(dir!==undefined)purgeTaskPageProfile(dir,server);blocked.delete(key);return true;}catch{return false;}
 };
 async function read(event,taskId){
  let entry,broker;
  try{
   entry=guest(event);if(active.has(entry)||closing()||entry!==activeEntry())return undefined;
   const capture=createTaskPageGuestCapture({event,guest,activeEntry,profile,epoch,validated,closing,taskId});capture();
   if(blocked.has(profileHash(entry.server))&&!purge(entry.server))return undefined;
   root??=privateRoot();
   broker=createTaskPageCacheBroker({privateRoot:root,safeStorage,capture,fetcher,onSessionDenied:()=>purge(entry.server)});
   active.set(entry,broker);return await broker.read();
  }catch{return undefined;}finally{if(broker&&active.get(entry)===broker)active.delete(entry);}
 }
 ipcMain.handle(CHANNEL,(event,...args)=>args.length?undefined:read(event));
 ipcMain.handle(DETAIL_CHANNEL,(event,...args)=>args.length===1&&Number.isSafeInteger(args[0])&&args[0]>0?read(event,args[0]):undefined);
 return Object.freeze({cancel,purge});
}
module.exports={NATIVE_TASK_PAGE_APPROVED,nativeTaskPageEnabled,preparePrivateTaskPageRoot,registerTaskPageRead};
