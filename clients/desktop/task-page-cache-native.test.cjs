"use strict";
const test=require('node:test'),assert=require('node:assert/strict');
const {NATIVE_TASK_PAGE_APPROVED,registerTaskPageRead}=require('./task-page-cache-native.cjs');
test('native task cache has no release IPC capability while review held',()=>{let calls=0;assert.equal(NATIVE_TASK_PAGE_APPROVED,false);assert.equal(registerTaskPageRead({enabled:NATIVE_TASK_PAGE_APPROVED,ipcMain:{handle(){calls++;}}}),false);assert.equal(calls,0);});
test('only zero-argument dedicated read and current guest can reach native host root',async()=>{let listener,roots=0,guests=0;const ipcMain={handle(channel,fn){assert.equal(channel,'phara:task-page-read');listener=fn;}};assert.equal(registerTaskPageRead({enabled:true,ipcMain,guest(){guests++;throw Error('untrusted');},privateRoot(){roots++;}}),true);assert.equal(await listener({},'/api/arbitrary'),undefined);assert.equal(guests,0);assert.equal(await listener({}),undefined);assert.equal(guests,1);assert.equal(roots,0);});
