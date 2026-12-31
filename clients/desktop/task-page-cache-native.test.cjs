"use strict";
const test=require('node:test'),assert=require('node:assert/strict');
const {NATIVE_TASK_PAGE_APPROVED,registerTaskPageRead,preparePrivateTaskPageRoot}=require('./task-page-cache-native.cjs');
test('native task cache has no release IPC capability while review held',()=>{let calls=0;assert.equal(NATIVE_TASK_PAGE_APPROVED,false);assert.equal(registerTaskPageRead({enabled:NATIVE_TASK_PAGE_APPROVED,ipcMain:{handle(){calls++;}}}),false);assert.equal(calls,0);});
test('only zero-argument dedicated read and current guest can reach native host root',async()=>{let listener,roots=0,guests=0;const ipcMain={handle(channel,fn){assert.equal(channel,'phara:task-page-read');listener=fn;}};const controller=registerTaskPageRead({enabled:true,ipcMain,guest(){guests++;throw Error('untrusted');},privateRoot(){roots++;}});assert.equal(typeof controller.cancel,'function');assert.equal(typeof controller.purge,'function');assert.equal(await listener({},'/api/arbitrary'),undefined);assert.equal(guests,0);assert.equal(await listener({}),undefined);assert.equal(guests,1);assert.equal(roots,0);});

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