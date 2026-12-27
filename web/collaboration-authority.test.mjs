import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";

const compiled=await build({stdin:{contents:'export {CollaborativeEditor} from "./src/collaborative-editor.ts"; export * as Y from "yjs";',resolveDir:process.cwd()},bundle:true,format:"esm",platform:"node",write:false});
const {CollaborativeEditor,Y}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));

test("outer authority revocation persists confirmation before destroy and never applies backup before explicit recover",async()=>{
 const initial=new Y.Doc();initial.getMap("phara").set("title","Confirmed title");
 const checkpoint={revision:1,version:1,generation:1,update:Buffer.from(Y.encodeStateAsUpdate(initial)).toString("base64")};initial.destroy();
 const records=new Map(),calls=[];
 const oldWindow=globalThis.window,oldStorage=globalThis.localStorage,oldFetch=globalThis.fetch;
 let scheduled;
 globalThis.window={setTimeout:callback=>{scheduled=callback;return 1;},clearTimeout(){scheduled=undefined;},addEventListener(){},removeEventListener(){}};
 const poll=async()=>{const callback=scheduled;assert.equal(typeof callback,"function");scheduled=undefined;callback();await new Promise(resolve=>setImmediate(resolve));};
 globalThis.localStorage={get length(){return records.size;},key:i=>[...records.keys()][i]??null,getItem:key=>records.get(key)??null,setItem:(key,value)=>records.set(key,String(value)),removeItem:key=>records.delete(key)};
 globalThis.fetch=async(path,options)=>{calls.push(options.method);return new Response(JSON.stringify(checkpoint),{status:200,headers:{"Content-Type":"application/json"}});};
 const path="/api/spaces/1/documents/20",identity="private-editor@example.test";
 let first,restored;
 try{
  first=await CollaborativeEditor.open(path,identity,1);
  first.setTitle("Retained local edit");assert.equal(first.dirty,true);assert.equal(first.writable,true);
  assert.equal(JSON.parse([...records.values()][0]).confirm,false);
  // No collaboration sync response occurred: the outer ACL check wins.
  first.revokeAuthority();assert.equal(first.writable,false);first.close();first=undefined;
  assert.equal(JSON.parse([...records.values()][0]).confirm,true);
  restored=await CollaborativeEditor.open(path,identity,1);
  assert.equal(restored.title,"Confirmed title");assert.equal(restored.writable,false);
  let status;restored.start(value=>{status=value;});assert.equal(status.recover,true);
  await poll();assert.equal(calls.at(-1),"GET");assert.equal(calls.includes("POST"),false);assert.equal(status.recover,true);
  restored.recover();assert.equal(restored.title,"Retained local edit");assert.equal(restored.writable,true);assert.equal(status.recover,false);
  await poll();assert.equal(calls.at(-1),"POST");
 }finally{
  first?.close();restored?.close();
  globalThis.fetch=oldFetch;
  if(oldWindow===undefined)delete globalThis.window;else globalThis.window=oldWindow;
  if(oldStorage===undefined)delete globalThis.localStorage;else globalThis.localStorage=oldStorage;
 }
});
