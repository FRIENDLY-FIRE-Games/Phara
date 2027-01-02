import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/calendar-requests.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {scheduleRequest,completionRequest,deleteRequest,saveRequests} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const sent = request => JSON.parse(JSON.stringify(request));
const day = {startDate:"2027-01-04",endDate:"2027-01-04"};
const item = {id:7,categoryId:2,title:"t",priority:1,completed:false,version:3};
const series = {...item,rule:{frequency:"daily",interval:1}};
const block = {id:5,taskId:9,completed:false,version:2};

test("saving sends only what changed for a space task",()=>{
  const values = {title:"t",note:"",priority:0,category:{id:4,kind:"space"},schedule:{}};
  const current = values.schedule, task = {id:9,priority:0};
  assert.deepEqual(saveRequests({task},current,values),[]);
  assert.deepEqual(saveRequests({task,block},current,values),[]);
  assert.deepEqual(saveRequests({task,block},day,values),[{method:"DELETE",route:"/api/calendar/blocks/5?version=2"}]);
  assert.deepEqual(saveRequests({task},current,{...values,priority:2}),[{method:"PUT",route:"/api/calendar/tasks/9/priority",body:{priority:2,previous:0}}]);
  const created = saveRequests({},{},{...values,schedule:{startDate:"2027-01-04",endDate:"2027-01-06"}});
  assert.deepEqual(created,[{method:"POST",route:"/api/calendar/space-tasks",body:{spaceId:4,title:"t",priority:0,...day}}]);
});
test("only a series sends a scope and an occurrence",()=>{
  const single = sent(scheduleRequest({item},day,"all"));
  assert.deepEqual(single,{method:"PUT",route:"/api/calendar/items/7",body:{categoryId:2,title:"t",priority:1,...day,version:3}});
  const repeated = sent(scheduleRequest({item:series,occurrence:"2027-01-03"},day,"this")).body;
  assert.deepEqual([repeated.scope,repeated.occurrence,repeated.rule],["this","2027-01-03",series.rule]);
  assert.equal(completionRequest({item},true).body.occurrence,undefined);
  assert.equal(completionRequest({item:series,occurrence:"2027-01-03"},true).body.occurrence,"2027-01-03");
  assert.equal(deleteRequest({item}).route,"/api/calendar/items/7?version=3");
  assert.equal(deleteRequest({item:series,occurrence:"2027-01-03"},"following").route,"/api/calendar/items/7?version=3&scope=following&occurrence=2027-01-03");
});
test("a space task is scheduled and completed through its blocks",()=>{
  assert.deepEqual(sent(scheduleRequest({task:{id:9}},day)),{method:"POST",route:"/api/calendar/blocks",body:{taskId:9,...day}});
  assert.deepEqual(sent(scheduleRequest({task:{id:9},block},day)),{method:"PUT",route:"/api/calendar/blocks/5",body:{taskId:9,...day,version:2}});
  assert.deepEqual(completionRequest({task:{id:9},block},true),{method:"PUT",route:"/api/calendar/blocks/5/completion",body:{completed:true,version:2}});
  assert.deepEqual(deleteRequest({task:{id:9},block}),{method:"DELETE",route:"/api/calendar/blocks/5?version=2"});
});
