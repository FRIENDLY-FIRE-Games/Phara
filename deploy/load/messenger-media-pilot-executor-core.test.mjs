import test from "node:test";
import assert from "node:assert/strict";
import {executeFixturePilot,plan} from "./messenger-media-pilot-executor-core.mjs";
const order=["validate","captureBaseline","verifyBaseline","writeTransition","stagePilotConfig","moveCaddyPrivate","startTurn","startMux","verifySharedTLS","markEnabled","writeRollback","stopTurn","stopMux","restoreOriginalConfig","restoreOriginalCaddy","verifyBaseline","clearMarkers"];
function fixture(fails=[]) {
 const calls=[],markers=new Set(),baseline={identity:"original",volumes:["persistent-data","persistent-config"]};
 const adapter={};
 for(const method of new Set(order)) adapter[method]=async arg=>{
  calls.push(method);if(fails.includes(method)||fails.includes(method+":"+calls.filter(x=>x===method).length))throw Error("synthetic fail");
  if(method==="captureBaseline")return baseline;
  if(["verifyBaseline","restoreOriginalConfig","restoreOriginalCaddy"].includes(method))assert.equal(arg,baseline);
  if(method==="writeTransition")markers.add("transition");
  if(method==="markEnabled"){markers.delete("transition");markers.add("enabled");}
  if(method==="writeRollback")markers.add("rollback");
  if(method==="clearMarkers")markers.clear();
 };
 return {adapter,calls,markers};
}
test("deterministic dry-run plan, exact activation and rollback order",async()=>{
 const x=fixture();assert.deepEqual(await executeFixturePilot(x.adapter),{activated:true,rolledBack:true,activationError:null,rollbackError:null});
 assert.deepEqual(x.calls,order);assert.equal(x.markers.size,0);assert.ok(Object.isFrozen(plan));assert.equal(plan.rollback.at(-1),"clear-fixture-markers");
});
test("reject failed preflight and baseline before transition or service mutation",async()=>{
 for(const method of ["validate","captureBaseline","verifyBaseline","writeTransition"]){
  const x=fixture([method]);await assert.rejects(executeFixturePilot(x.adapter));
  assert.ok(!x.calls.includes("stagePilotConfig"));assert.ok(!x.calls.includes("clearMarkers"));
 }
});
test("failure at each activation stage triggers ordered recovery, no further activation",async()=>{
 for(const method of ["stagePilotConfig","moveCaddyPrivate","startTurn","startMux","verifySharedTLS","markEnabled"]){
  const x=fixture([method]),result=await executeFixturePilot(x.adapter);
  assert.deepEqual(result,{activated:false,rolledBack:true,activationError:"pilot-activation-failed",rollbackError:null});
  const index=x.calls.indexOf(method);assert.deepEqual(x.calls.slice(index+1),order.slice(order.indexOf("writeRollback")));
  assert.equal(x.markers.size,0);
 }
});
test("rollback failure at every stage leaves markers and prevents clearing",async()=>{
 for(const method of ["writeRollback","stopTurn","stopMux","restoreOriginalConfig","restoreOriginalCaddy","verifyBaseline:2","clearMarkers"]){
  const x=fixture([method]),result=await executeFixturePilot(x.adapter);
  assert.equal(result.rolledBack,false);assert.equal(result.rollbackError,"pilot-rollback-incomplete");
  assert.ok(x.markers.size>0);if(method!=="clearMarkers")assert.ok(!x.calls.includes("clearMarkers"));
 }
});
