import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/messenger/attachment-android.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {saveAndroidAttachment}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const file={id:"00000000-0000-4000-8000-000000000001",filename:"test.bin",size:32775,contentType:"application/octet-stream"};
const bytes=Uint8Array.from({length:file.size},(_,i)=>i&255),blob=new Blob([bytes],{type:file.contentType});
globalThis.window={setTimeout,clearTimeout};
function fixture(handler){const calls=[],port={onmessage:null,postMessage(raw){const req=JSON.parse(raw);calls.push(req);handler(req,(action,offset,id=req.id)=>queueMicrotask(()=>port.onmessage?.({data:JSON.stringify({action,offset,id})})));}};return {calls,port};}
test("Android SAF confirmation precedes authenticated GET; exact chunk offsets and bytes",async()=>{
 let loaded=false;const {calls,port}=fixture((req,reply)=>{if(req.action==="begin"){assert.equal(loaded,false);assert.equal(req.accountId,7);assert.equal(req.filename,file.filename);reply("ready",0);}if(req.action==="chunk"){assert.equal(loaded,true);reply("ack",Math.min(file.size,req.offset+32768));}if(req.action==="finish")reply("saved",file.size);});
 assert.equal(await saveAndroidAttachment(port,file,7,async()=>{loaded=true;return blob;},new AbortController().signal),true);
 assert.equal(port.onmessage,null);const chunks=calls.filter(c=>c.action==="chunk");assert.deepEqual(chunks.map(c=>c.offset),[0,32768]);assert.deepEqual(Buffer.concat(chunks.map(c=>Buffer.from(c.data,"base64"))),Buffer.from(bytes));assert.equal(calls.filter(c=>c.action==="finish").length,1);assert.equal(new Set(calls.map(c=>c.id)).size,1);
});
test("cancellation, out-of-order ack, invalid metadata, abort and native rejection never finish",async()=>{
 for(const mode of ["cancel","wrong-ack","abort","rejected","invalid-size"]){const ctrl=new AbortController();let loads=0;const {port,calls}=fixture((req,reply)=>{if(req.action==="begin"){if(mode==="cancel")reply("cancelled",0);else if(mode==="rejected")reply("rejected",0);else reply("ready",0);}if(req.action==="chunk"){if(mode==="abort")ctrl.abort();else reply("ack",1);}});assert.equal(await saveAndroidAttachment(port,mode==="invalid-size"?{...file,size:0}:file,7,async()=>{loads++;return blob;},ctrl.signal),false);assert.equal(calls.some(c=>c.action==="finish"),false);assert.equal(loads,["wrong-ack","abort"].includes(mode)?1:0);assert.equal(port.onmessage,null);}
});
test("a revoked fetch or response of wrong type never sends a chunk",async()=>{
 const ctrl=new AbortController();const {port,calls}=fixture((req,reply)=>{if(req.action==="begin")reply("ready",0);});assert.equal(await saveAndroidAttachment(port,file,7,async()=>{ctrl.abort();return blob;},ctrl.signal),false);assert.equal(calls.some(c=>c.action==="chunk"),false);
 const other=fixture((req,reply)=>{if(req.action==="begin")reply("ready",0);});assert.equal(await saveAndroidAttachment(other.port,file,7,async()=>new Blob([bytes],{type:"text/html"}),new AbortController().signal),false);assert.equal(other.calls.some(c=>c.action==="chunk"),false);
});
