import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/chat-enter-preference.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {enterPreferenceKey,chatPreferenceIdentity,readEnterPreference,observeEnterPreference,writeEnterPreference}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const scope="00000000-0000-4000-8000-000000000001",actor={serverScope:scope,accountId:7},key=enterPreferenceKey(actor);
test("existing stable key only and verified durable Messenger capability",()=>{
 assert.equal(key,`phara:messenger:enter:${scope}:7`);assert.notEqual(key,enterPreferenceKey({...actor,accountId:8}));
 for(const a of [undefined,{...actor,accountId:0},{...actor,accountId:"7"},{...actor,serverScope:"wrong"},{...actor,serverScope:"00000000-0000-0000-0000-000000000000"}])assert.equal(enterPreferenceKey(a),undefined);
 assert.deepEqual(chatPreferenceIdentity({...actor,capabilities:["durable-chat-v1"]},7),actor);assert.equal(chatPreferenceIdentity({...actor,capabilities:[]},7),undefined);assert.equal(chatPreferenceIdentity({...actor,capabilities:["durable-chat-v1"]},8),undefined);
});
test("current composer default, stored choice, reset, local subscriptions and external storage change",()=>{
 const store=new Map(),storage={getItem:k=>store.get(k)??null,setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)};globalThis.localStorage=storage;globalThis.window=new EventTarget();
 const a=[],b=[],other=[];const off=observeEnterPreference(key,v=>a.push(v)),offB=observeEnterPreference(key,v=>b.push(v)),offOther=observeEnterPreference(enterPreferenceKey({...actor,accountId:8}),v=>other.push(v));
 assert.deepEqual(a,[true]);assert.equal(writeEnterPreference(key,false),true);assert.deepEqual(a,[true,false]);assert.deepEqual(b,a);assert.deepEqual(other,[true]);
 store.set(key,"true");window.dispatchEvent(Object.assign(new Event("storage"),{key,storageArea:storage}));assert.deepEqual(a,[true,false,true]);assert.deepEqual(b,a);
 assert.equal(writeEnterPreference(key),true);assert.equal(store.has(key),false);
 off();writeEnterPreference(key,false);assert.equal(a.at(-1),true);assert.equal(b.at(-1),false);offB();offOther();
 assert.equal(readEnterPreference({getItem(){throw Error("denied");}},key),true);storage.setItem=()=>{throw Error("denied");};assert.equal(writeEnterPreference(key,true),false);assert.equal(store.get(key),"false");
 delete globalThis.window;delete globalThis.localStorage;
});
