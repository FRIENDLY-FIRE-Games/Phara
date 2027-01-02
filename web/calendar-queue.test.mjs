import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({stdin:{contents:'export * from "./calendar-queue.ts"; export * from "./calendar-merge.ts"; export {CalendarError} from "./calendar-api.ts";',resolveDir:"src",loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {advanceQueue,sendQueue,mergeCalendarFields,CalendarError} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const change = (key,method,route,body,creates) => ({key,request:{method,route,body},creates});
const store = queue => ({read:async()=>queue,update:async edit=>{queue=edit(queue);}});
const plain = value => JSON.parse(JSON.stringify(value));

test("temporary IDs and versions follow the server answers",async()=>{
  const queue = store([
    change("a","POST","/api/calendar/categories",{name:"c"},{kind:"categories",id:-1}),
    change("b","POST","/api/calendar/items",{categoryId:-1},{kind:"items",id:-2}),
    change("c","PUT","/api/calendar/items/-2",{categoryId:-1,version:0}),
    change("d","DELETE","/api/calendar/items/-2?version=0"),
  ]);
  const answers = [{id:5,version:1},{id:9,version:1},{id:9,version:2},{id:9,version:2}];
  const requests = [];
  assert.deepEqual(await sendQueue(queue,async request=>{requests.push(plain(request));return answers.shift();}),{state:"sent"});
  assert.deepEqual(requests.slice(1),[
    {method:"POST",route:"/api/calendar/items",body:{categoryId:5}},
    {method:"PUT",route:"/api/calendar/items/9",body:{categoryId:5,version:1}},
    {method:"DELETE",route:"/api/calendar/items/9?version=2"},
  ]);
  assert.deepEqual(await queue.read(),[]);
});

test("ending a series raises the version of later changes to it",()=>{
  const later = change("b","DELETE","/api/calendar/items/7?version=3&scope=this&occurrence=2027-01-04");
  const raised = "/api/calendar/items/7?version=4&scope=this&occurrence=2027-01-04";
  const split = change("a","PUT","/api/calendar/items/7",{scope:"following",version:3});
  assert.equal(advanceQueue([split,later],{id:12,version:1})[0].request.route,raised);
  const cut = change("a","DELETE","/api/calendar/items/7?version=3&scope=following&occurrence=2027-01-11");
  assert.equal(advanceQueue([cut,later],{id:7,version:3})[0].request.route,raised);
  const one = change("a","PUT","/api/calendar/items/7/completion",{completed:true,version:3});
  assert.equal(advanceQueue([one,later],{id:13,version:1})[0].request.route,later.request.route);
});

test("moving a series to another category raises the versions of its detached occurrences",async()=>{
  const queue = store([
    change("a","PUT","/api/calendar/items/7/completion",{completed:true,version:3},{kind:"items",id:-1}),
    {...change("b","PUT","/api/calendar/items/7",{categoryId:2,scope:"all",version:3}),bumps:[-1,9]},
    change("c","PUT","/api/calendar/items/-1/completion",{completed:false,version:1}),
    change("d","DELETE","/api/calendar/items/9?version=5"),
  ]);
  const answers = [{id:13,version:1},{id:7,version:4},{id:13,version:3},{id:9,version:6}];
  const requests = [];
  await sendQueue(queue,async request=>{requests.push(plain(request));return answers.shift();});
  assert.deepEqual(requests.slice(2),[
    {method:"PUT",route:"/api/calendar/items/13/completion",body:{completed:false,version:2}},
    {method:"DELETE",route:"/api/calendar/items/9?version=6"},
  ]);
});

test("a lost answer keeps the change and a refusal names it",async()=>{
  const first = change("a","PUT","/api/calendar/items/7",{version:1});
  const queue = store([first]);
  for (const error of [new TypeError("offline"),new CalendarError(503,"unavailable")]) {
    assert.deepEqual(await sendQueue(queue,async()=>{throw error;}),{state:"waiting"});
  }
  assert.deepEqual(await sendQueue(queue,async()=>{throw new CalendarError(409,"calendar-conflict");}),{state:"refused",change:first,status:409,code:"calendar-conflict"});
  assert.deepEqual(await queue.read(),[first]);
});

test("different fields merge and the same field asks",()=>{
  const base = {title:"a",note:"",startsAt:"2027-01-04T10:00:00Z",endsAt:"2027-01-04T11:00:00Z"};
  assert.deepEqual(mergeCalendarFields(base,{...base,title:"b"},{...base,note:"n"}),{merged:{...base,title:"b",note:"n"},conflicts:[]});
  assert.deepEqual(mergeCalendarFields(base,{...base,title:"b"},{...base,title:"c"}).conflicts,["title"]);
  const moved = {...base,startsAt:"2027-01-04T12:00:00Z",endsAt:"2027-01-04T13:00:00Z"};
  const day = {title:"a",note:"",startDate:"2027-01-05",endDate:"2027-01-05"};
  assert.deepEqual(mergeCalendarFields(base,moved,day),{merged:moved,conflicts:["schedule"]});
  assert.deepEqual(mergeCalendarFields(base,{...base,startsAt:"2027-01-04T13:00:00+03:00"},moved).conflicts,[]);
});
