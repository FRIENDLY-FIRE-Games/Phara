import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/task-timeline-receipt.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {acceptsTimelineMoveReceipt:accept}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const date="2027-01-06",exact={id:31,version:8,dueDate:date};
test("whole-range move accepts the exact current Card receipt without inventing timelineStart",()=>{
  assert.equal(accept(31,7,date,exact),true);
  assert.equal(accept(31,7,date,{...exact,title:"Synthetic task",statusId:2}),true);
});
test("wrong task, stale or unexpected version, missing or different due date are uncertain receipts",()=>{
  for(const receipt of [null,undefined,[],{}, {...exact,id:32},{...exact,id:"31"},{...exact,version:7},{...exact,version:9},{...exact,version:"8"},{...exact,version:8.1},{...exact,dueDate:null},{...exact,dueDate:"2027-01-07"},{id:31,version:8,timelineStart:"2027-01-04",timelineEnd:date}]) assert.equal(accept(31,7,date,receipt),false,JSON.stringify(receipt));
});
test("invalid expectations and impossible version increment fail closed",()=>{
  for(const [id,version,end] of [[0,7,date],[31,0,date],[31,7.5,date],[31,Number.MAX_SAFE_INTEGER,date],[31,7,null],[31,7,""]])assert.equal(accept(id,version,end,exact),false);
});
