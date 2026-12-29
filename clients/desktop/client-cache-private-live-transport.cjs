"use strict";
// Test-only local pipe framing, no credentials in process arguments/environment.
const assert=require("node:assert/strict"),path=require("node:path"),net=require("node:net"),{randomBytes,createHash}=require("node:crypto");
const MAX=16*1024,PREFIX="phara-private-live-",NAME=/^phara-private-live-[0-9a-f]{64}$/;
function pipeName(base,mode,nonce=randomBytes(32)){
 assert.ok(path.isAbsolute(base)&&["write","read","revoke","expired"].includes(mode)&&Buffer.isBuffer(nonce)&&nonce.length===32);
 return PREFIX+createHash("sha256").update(base).update("\0").update(mode).update("\0").update(nonce).digest("hex");
}
function pipePath(name){assert.match(name,NAME);return "\\\\.\\pipe\\"+name;}
function decodeInput(raw){assert.ok(Buffer.isBuffer(raw)&&raw.length>0&&raw.length<=MAX);return JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw));}
async function boundedInput(stream){const raw=Buffer.alloc(MAX);let count=0;try{for await(const chunk of stream){assert.ok(Buffer.isBuffer(chunk)&&count+chunk.length<=MAX);chunk.copy(raw,count);count+=chunk.length;}return decodeInput(raw.subarray(0,count));}finally{raw.fill(0);}}
function parentFrame(pid,bytes){assert.ok(Number.isInteger(pid)&&pid>0&&pid<=0xffffffff&&Buffer.isBuffer(bytes)&&bytes.length>0&&bytes.length<=MAX);const frame=Buffer.alloc(8+bytes.length);frame.writeUInt32LE(pid);frame.writeUInt32LE(bytes.length,4);bytes.copy(frame,8);return frame;}
// Wire frame is length + raw JSON. Return only after exact frame, reject any
// surplus/truncation, acknowledge before helper closes, wipe temporary bytes.
async function readPipeInput(socket,timeoutMs=10000){
 assert.ok(Number.isInteger(timeoutMs)&&timeoutMs>0&&timeoutMs<=10000);
 const raw=Buffer.alloc(MAX+4);let count=0,length;
 let timer;try{return await new Promise((resolve,reject)=>{
  let done=false;const finish=(error,value)=>{if(done)return;done=true;clearTimeout(timer);socket.destroy();error?reject(Error("fixture pipe input denied")):resolve(value);};
  timer=setTimeout(()=>finish(true),timeoutMs);socket.on("error",()=>finish(true));socket.on("close",()=>finish(true));
  socket.on("end",()=>{try{assert.ok(length!==undefined&&count===length+4);const value=decodeInput(raw.subarray(4,count));finish(false,value);}catch{finish(true);}});
  socket.on("data",chunk=>{try{assert.ok(Buffer.isBuffer(chunk)&&count+chunk.length<=raw.length);chunk.copy(raw,count);count+=chunk.length;if(length===undefined&&count>=4){length=raw.readUInt32LE(0);assert.ok(length>0&&length<=MAX);}if(length!==undefined){assert.ok(count<=length+4);if(count===length+4){/* Validate before ack. EOF must still be exact. */decodeInput(raw.subarray(4,count));socket.write(Buffer.from([0x41]));}}}catch{finish(true);}});
 });}finally{clearTimeout(timer);raw.fill(0);socket.destroy();}
}
function readHostedPipe(name){return readPipeInput(net.createConnection(pipePath(name)));}
module.exports={MAX,pipeName,pipePath,decodeInput,boundedInput,parentFrame,readPipeInput,readHostedPipe};
