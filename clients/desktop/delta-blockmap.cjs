"use strict";
const {createHash,createPublicKey,verify}=require("node:crypto");
const {createReadStream}=require("node:fs");
const MAX_SIZE=512*1024*1024, MIN=2*1024*1024, MAX=4*1024*1024, MASK=MIN-1;
const RECORD=36, MAX_RECORDS=Math.ceil(MAX_SIZE/MIN), MAX_MAP=MAX_RECORDS*RECORD;
// Deterministic Gear hash. Chunk boundaries are not security decisions; full
// SHA-256 per chunk and the signed whole-file digest authenticate all bytes.
const gear=new Uint32Array(256);let seed=0x9e3779b9;for(let i=0;i<256;i++){seed^=seed<<13;seed^=seed>>>17;seed^=seed<<5;gear[i]=seed>>>0;}
function deltaPayload(release,map){return `phara-delta-v1\n${release.platform}\n${release.version}\n${release.build}\n${release.size}\n${release.sha256}\n${map}\n`;}
async function scanBlocks(stream,expected,signal){
 if(!Number.isSafeInteger(expected)||expected<1||expected>MAX_SIZE)throw Error("invalid-size");
 let offset=0,length=0,rolling=0,hash=createHash("sha256");const sha=createHash("sha256"),blocks=[];
 const finish=()=>{blocks.push({offset:offset-length,length,sha256:hash.digest("hex")});length=rolling=0;hash=createHash("sha256");};
 for await(const part of stream){
  if(signal?.aborted)throw Error("session-expired");const bytes=Buffer.from(part);if(offset+bytes.length>expected)throw Error("invalid-size");sha.update(bytes);
  let start=0;
  for(let i=0;i<bytes.length;i++){
   rolling=((rolling<<1)+gear[bytes[i]])>>>0;length++;offset++;
   if(length>=MIN&&((rolling&MASK)===0||length===MAX)){hash.update(bytes.subarray(start,i+1));finish();start=i+1;}
  }
  if(start<bytes.length)hash.update(bytes.subarray(start));
 }
 if(offset!==expected||signal?.aborted)throw Error(signal?.aborted?"session-expired":"invalid-size");if(length)finish();
 if(blocks.length>MAX_RECORDS)throw Error("invalid-block-map");return {blocks,sha256:sha.digest("hex")};
}
function encodeBlocks(blocks){const map=Buffer.alloc(blocks.length*RECORD);for(let i=0;i<blocks.length;i++){map.writeUInt32BE(blocks[i].length,i*RECORD);Buffer.from(blocks[i].sha256,"hex").copy(map,i*RECORD+4);}return map.toString("base64");}
function decodeBlocks(map,size){
 if(typeof map!=="string"||map.length>Math.ceil(MAX_MAP/3)*4||!map.length||!Number.isSafeInteger(size)||size<1||size>MAX_SIZE)throw Error("invalid-block-map");
 const bytes=Buffer.from(map,"base64");if(bytes.toString("base64")!==map||!bytes.length||bytes.length%RECORD||bytes.length>MAX_MAP)throw Error("invalid-block-map");
 const result=[];let offset=0;for(let i=0;i<bytes.length;i+=RECORD){const length=bytes.readUInt32BE(i);if(!length||length>MAX||(i+RECORD<bytes.length&&length<MIN)||offset+length>size)throw Error("invalid-block-map");result.push({offset,length,sha256:bytes.subarray(i+4,i+RECORD).toString("hex")});offset+=length;}
 if(offset!==size)throw Error("invalid-block-map");return result;
}
function verifiedBlocks(release,keyBytes){
 const delta=release.delta;if(!delta||Object.keys(delta).sort().join(",")!=="map,signature,version"||delta.version!==1||typeof delta.signature!=="string"||delta.signature.length>684)throw Error("invalid-block-map");
 const blocks=decodeBlocks(delta.map,release.size),key=createPublicKey({key:keyBytes,format:"der",type:"spki"});const signature=Buffer.from(delta.signature,"base64");
 if(signature.toString("base64")!==delta.signature||key.asymmetricKeyType!=="rsa"||!verify("sha256",Buffer.from(deltaPayload(release,delta.map)),key,signature))throw Error("invalid-block-map-signature");return blocks;
}
async function mapFile(filename,size){return scanBlocks(createReadStream(filename,{highWaterMark:256*1024}),size);}
module.exports={MAX_SIZE,MIN,MAX,MAX_RECORDS,MAX_MAP,scanBlocks,encodeBlocks,decodeBlocks,deltaPayload,verifiedBlocks,mapFile};
