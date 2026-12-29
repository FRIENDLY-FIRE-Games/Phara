"use strict";
const test=require("node:test"),assert=require("node:assert/strict"),{randomBytes,createCipheriv,createDecipheriv}=require("node:crypto");
const codec=require("../../web/src/client-cache-domain.ts");
const {MAX_ENVELOPE,PURPOSE,sealPrivateRecord,openPrivateRecord,encodePrivateEnvelope,decodePrivateEnvelope,wipePrivateRecord}=require("./client-cache-private-draft.cjs");
const {privateTaskVector,syntheticCurrentProof,runPrivateTaskPersistenceFixture}=require("./client-cache-private-dpapi-fixture.cjs");
function protector(){const secret=randomBytes(32);return {available:async()=>true,wrap:async key=>{const iv=randomBytes(12),c=createCipheriv("aes-256-gcm",secret,iv);return Buffer.concat([iv,c.update(key),c.final(),c.getAuthTag()]);},unwrap:async sealed=>{const d=createDecipheriv("aes-256-gcm",secret,sealed.subarray(0,12));d.setAuthTag(sealed.subarray(-16));return Buffer.concat([d.update(sealed.subarray(12,-16)),d.final()]);}};}
test("same deterministic Go task vector and independent synthetic receipt purpose, no metadata proof",()=>{
 const v=privateTaskVector(codec);assert.equal(v.raw.length,144);assert.equal(v.proof.purpose,PURPOSE);assert.deepEqual(syntheticCurrentProof(codec,v.key,v.proof),v.proof);
 assert.throws(()=>syntheticCurrentProof(codec,v.key,{status:"authorized",metadataDigest:v.proof.payloadDigest}));
 assert.throws(()=>syntheticCurrentProof(codec,v.key,{...v.proof,key:{...v.key,scope:{...v.key.scope,accountId:8}}}));
 assert.throws(()=>syntheticCurrentProof(codec,v.key,{...v.proof,receiptExpiresAt:1}));v.raw.fill(0);
});
test("bounded private envelope canonical roundtrip, no plaintext/metadata scope and bad AEAD rejected",async()=>{
 const v=privateTaskVector(codec),p=protector(),proof=syntheticCurrentProof(codec,v.key,v.proof);let record,decoded,plain;
 try{record=await sealPrivateRecord(v.raw,proof,p);const bytes=encodePrivateEnvelope(record);assert.ok(bytes.length<MAX_ENVELOPE&&!bytes.includes(v.raw)&&!bytes.includes(Buffer.from(v.key.scope.origin))&&!bytes.includes(Buffer.from(v.proof.payloadDigest)));decoded=decodePrivateEnvelope(codec,bytes);assert.ok(decoded);plain=await openPrivateRecord(decoded,proof,p);assert.ok(plain.equals(v.raw));
 for(const field of ["tag","iv","wrapped","ciphertext"]){const bad=decodePrivateEnvelope(codec,bytes);bad[field][0]^=1;try{await assert.rejects(openPrivateRecord(bad,proof,p));}finally{wipePrivateRecord(bad);}}
 await assert.rejects(openPrivateRecord(decoded,{...proof,authorityLineage:"00000000-0000-4000-8000-000000000041"},p));await assert.rejects(openPrivateRecord(decoded,{status:"authorized",metadataDigest:proof.payloadDigest},p));
 const value=JSON.parse(bytes.toString());for(const raw of [Buffer.alloc(MAX_ENVELOPE+1),Buffer.from(JSON.stringify({...value,format:"workspace-ui"})),Buffer.from(JSON.stringify({...value,unknown:"x"})),Buffer.from(JSON.stringify({...value,tag:"AAAA"})),Buffer.from(JSON.stringify({...value,wrapped:"AA==="})),Buffer.from(bytes.toString()+" "),Buffer.from(bytes.toString().replace('{','{"format":"bad",'))])assert.equal(decodePrivateEnvelope(codec,raw),undefined);
 }finally{plain?.fill(0);v.raw.fill(0);wipePrivateRecord(record);wipePrivateRecord(decoded);}
});
test("hosted fixture refuses ordinary node/personal PC before touching provider/filesystem",async()=>{
 let called=false;await assert.rejects(runPrivateTaskPersistenceFixture("not-a-real-path","write",codec,{available:async()=>{called=true;return true;}}));assert.equal(called,false);
});
