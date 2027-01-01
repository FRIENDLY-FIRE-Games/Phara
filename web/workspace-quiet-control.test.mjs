import assert from "node:assert/strict";
import test from "node:test";
import {parseWorkspaceQuietCapability,parseWorkspaceQuietSnapshot} from "./src/workspace-quiet-control.ts";
const identity={accountId:7,serverScope:"11111111-1111-1111-1111-111111111111",epoch:2},surface="workspace-optional-alerts";
const cap={version:1,accountId:7,scope:identity.serverScope,surface};
const schedule={enabled:true,zone:"UTC",startMinute:1320,endMinute:420};
const snapshot={serverScope:identity.serverScope,accountId:7,surface,globalGeneration:1,recipientGeneration:2,globalVersion:1,personalVersion:1,availabilityRevision:1,overridden:true,schedule,mandatory:false,globalSchedule:{enabled:false,zone:"UTC",startMinute:0,endMinute:0},pendingWriterReceipt:true};
test("scope and pending receipt are explicit, not global DND or successful delivery",()=>{
 assert.deepEqual(parseWorkspaceQuietCapability(cap,identity),cap);
 assert.equal(parseWorkspaceQuietCapability({...cap,surface:"all"},identity),undefined);
 assert.equal(parseWorkspaceQuietCapability(cap,{...identity,accountId:8}),undefined);
 assert.equal(parseWorkspaceQuietCapability(undefined,identity),undefined);
 assert.deepEqual(parseWorkspaceQuietSnapshot(snapshot,identity),snapshot);
 assert.deepEqual(parseWorkspaceQuietSnapshot({...snapshot,pendingWriterReceipt:false},identity),{...snapshot,pendingWriterReceipt:false});
 for(const bad of [{...snapshot,surface:"all"},{...snapshot,pendingWriterReceipt:undefined},{...snapshot,accountId:8},{...snapshot,recipientGeneration:0},{...snapshot,overridden:false},{...snapshot,schedule:{...schedule,endMinute:1320}},{...snapshot,schedule:{...schedule,zone:"invalid"}}])assert.equal(parseWorkspaceQuietSnapshot(bad,identity),undefined);
});
