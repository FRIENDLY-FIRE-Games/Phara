"use strict";
const test=require('node:test'),assert=require('node:assert/strict');
const {NATIVE_TASK_PAGE_APPROVED,nativeTaskPageEnabled,registerTaskPageRead,preparePrivateTaskPageRoot}=require('./task-page-cache-native.cjs');
test('enabled task cache registers only verified packaged bundled Windows with available encryption',()=>{
 let calls=0,probes=0;const ipcMain={handle(channel){assert.ok(['phara:task-page-read','phara:task-detail-read'].includes(channel));calls++;}},safeStorage={isEncryptionAvailable(){probes++;return true;}};
 const eligible={platform:'win32',packaged:true,bundled:true,safeStorage};
 assert.equal(NATIVE_TASK_PAGE_APPROVED,true);
 for(const off of [{platform:'linux'},{platform:'darwin'},{packaged:false},{bundled:false},{packaged:undefined},{bundled:undefined}]){
  assert.equal(registerTaskPageRead({enabled:nativeTaskPageEnabled({...eligible,...off}),ipcMain}),false);
 }
 assert.equal(probes,0);assert.equal(calls,0);
 for(const denied of [{safeStorage:undefined},{safeStorage:{isEncryptionAvailable:()=>false}},{safeStorage:{isEncryptionAvailable(){throw Error('fixture-unavailable');}}}]){
  assert.equal(registerTaskPageRead({enabled:nativeTaskPageEnabled({...eligible,...denied}),ipcMain}),false);
 }
 assert.equal(calls,0);const controller=registerTaskPageRead({enabled:nativeTaskPageEnabled(eligible),ipcMain});
 assert.equal(typeof controller.cancel,'function');assert.equal(typeof controller.purge,'function');assert.equal(probes,1);assert.equal(calls,2);
});
test('only zero-argument dedicated read and current guest can reach native host root',async()=>{let roots=0,guests=0;const handlers={};const ipcMain={handle(channel,fn){handlers[channel]=fn;}};const controller=registerTaskPageRead({enabled:true,ipcMain,guest(){guests++;throw Error('untrusted');},privateRoot(){roots++;}});assert.equal(typeof controller.cancel,'function');assert.equal(typeof controller.purge,'function');const page=handlers['phara:task-page-read'],detail=handlers['phara:task-detail-read'];assert.equal(await page({},'/api/arbitrary'),undefined);for(const args of [[],[0],[-1],[1.5],[Number.MAX_SAFE_INTEGER+1],['7'],[{}],[7,8],['/api/arbitrary']])assert.equal(await detail({},...args),undefined);assert.equal(guests,0);assert.equal(await page({}),undefined);assert.equal(await detail({},7),undefined);assert.equal(guests,2);assert.equal(roots,0);});

test('actual Windows private root SID-only ACL: fresh and reopen, inherited existing directory denied unchanged',{skip:process.platform!=='win32'},t=>{
 const fs=require('node:fs'),path=require('node:path');
 const parent=fs.realpathSync.native(__dirname),fixture=fs.mkdtempSync(path.join(parent,'task-page-acl-fixture-'));
 t.after(()=>{assert.equal(path.dirname(fs.realpathSync.native(fixture)),parent);assert.ok(path.basename(fixture).startsWith('task-page-acl-fixture-'));assert.equal(fs.lstatSync(fixture).isSymbolicLink(),false);fs.rmSync(fixture,{recursive:true});});
 const fresh=path.join(fixture,'fresh');fs.mkdirSync(fresh);assert.equal(preparePrivateTaskPageRoot(fresh,{create:false}),undefined);assert.deepEqual(fs.readdirSync(fresh),[]);const root=preparePrivateTaskPageRoot(fresh);
 assert.equal(root,path.join(fresh,'task-page-private-v1'));assert.equal(preparePrivateTaskPageRoot(fresh),root);assert.equal(preparePrivateTaskPageRoot(fresh,{create:false}),root);
 const existing=path.join(fixture,'existing');fs.mkdirSync(existing);const inherited=path.join(existing,'task-page-private-v1');fs.mkdirSync(inherited);
 // Existing unverified ACL is not repaired: both real admissions must deny.
 assert.throws(()=>preparePrivateTaskPageRoot(existing));assert.throws(()=>preparePrivateTaskPageRoot(existing));
 assert.deepEqual(fs.readdirSync(inherited),[]);
 const fileBase=path.join(fixture,'wrong');fs.mkdirSync(fileBase);const file=path.join(fileBase,'task-page-private-v1');fs.writeFileSync(file,'fixture');
 assert.throws(()=>preparePrivateTaskPageRoot(fileBase),/cache-directory/);assert.equal(fs.readFileSync(file,'utf8'),'fixture');
});