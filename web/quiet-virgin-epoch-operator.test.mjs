import assert from "node:assert/strict";
import test from "node:test";
import {parseVirginEpochCapability,parseVirginEpochSummary} from "./src/quiet-virgin-epoch-operator.ts";
const id={accountId:7,serverScope:"11111111-1111-1111-1111-111111111111",epoch:2};
const cap={version:1,accountId:7,scope:id.serverScope,incarnation:"22222222-2222-2222-2222-222222222222",deliveryEpoch:"33333333-3333-3333-3333-333333333333",writerInstance:"44444444-4444-4444-4444-444444444444",releaseDigest:"1".repeat(64),pinDigest:"2".repeat(64)};
const now=Date.now(),prepared={challenge:"55555555-5555-5555-5555-555555555555",seedDigest:"3".repeat(64),releaseDigest:cap.releaseDigest,targets:3,expires:new Date(now+60000).toISOString(),state:"prepared"};
test("virgin operator capability is exact current owner account/scope and release only",()=>{
 assert.deepEqual(parseVirginEpochCapability(cap,id),cap);
 for(const bad of [{...cap,accountId:8},{...cap,scope:cap.incarnation},{...cap,deliveryEpoch:cap.incarnation},{...cap,pinDigest:"0".repeat(64)},{...cap,unknown:true},undefined])assert.equal(parseVirginEpochCapability(bad,id),undefined);
});
test("only explicit same challenge may progress; pending cannot masquerade as committed or expose seed",()=>{
 assert.deepEqual(parseVirginEpochSummary(prepared,cap,"prepare",200,undefined,now),prepared);
 const pending={...prepared,state:"pending"};assert.deepEqual(parseVirginEpochSummary(pending,cap,"approve",202,prepared,now),pending);
 const committed={...pending,state:"committed"};const out=parseVirginEpochSummary(committed,cap,"resume",200,pending,now);
 assert.equal(out.state,"committed");assert.equal(Object.hasOwn(out,"seedJSON"),false);
 for(const bad of [{...committed,seedDigest:"4".repeat(64)},{...committed,challenge:cap.scope},{...committed,releaseDigest:"4".repeat(64)},{...committed,expires:new Date(now-1).toISOString()},{...committed,seedJSON:undefined},{...committed,seedJSON:"opaque-server-field"}])assert.equal(parseVirginEpochSummary(bad,cap,"resume",200,pending,now),undefined);
 assert.equal(parseVirginEpochSummary(committed,cap,"approve",202,prepared,now),undefined);
 assert.equal(parseVirginEpochSummary(pending,cap,"resume",200,prepared,now),undefined);
});
