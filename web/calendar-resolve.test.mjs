import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({stdin:{contents:'export * from "./calendar-resolve.ts"; export * from "./calendar-sync.ts";',resolveDir:"src",loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {createCalendarSettle,createCalendarSync} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const item = {id:1,categoryId:1,title:"a",priority:0,startDate:"2027-01-05",endDate:"2027-01-05",completed:false,version:1};
const edit = (values, version) => ({method:"PUT",route:"/api/calendar/items/1",body:{categoryId:1,title:"a",priority:0,startDate:"2027-01-05",endDate:"2027-01-05",...values,version}});

test("the same field asks, and keeping the other side discards the change",async()=>{
  const asked = [];
  const settle = createCalendarSettle(async text => { asked.push(text); return "theirs"; });
  const server = {range:async()=>({items:[{...item,title:"c",version:2}],tasks:[],blocks:[]})};
  assert.equal(await settle({code:"calendar-conflict",change:{key:"k",request:edit({title:"b"},1),base:item}}, server), null);
  assert.equal(asked.length, 1);
});

test("two offline edits merge with another side's edit without reverting it",async()=>{
  let revision = 0, data = null, online = true, current = item;
  const host = {
    open:async()=>({state:"online",accountId:7,revision,data,until:0}),
    load:async()=>({revision,data}),
    save:async(account,known,next)=>{ if (known !== revision) return {saved:false}; revision++; data = next; return {saved:true}; },
  };
  const request = async (route, init) => {
    if (!online) throw new TypeError("offline");
    if (init.method === "GET") return new Response(JSON.stringify({items:[current],tasks:[],blocks:[]}), {status:200, headers:{ETag:`"${current.version}"`}});
    const {version, ...fields} = JSON.parse(init.body);
    if (version !== current.version) return new Response('{"error":"calendar-conflict"}', {status:409});
    current = {...current, ...fields, version:version + 1};
    return new Response(JSON.stringify({id:1,version:current.version}), {status:200});
  };
  const settle = createCalendarSettle(async () => assert.fail("different fields must not ask"));
  const sync = createCalendarSync({epoch:()=>1,headers:headers=>headers,expired:()=>{}}, host, settle, request);
  await sync.range("2027-01-04","2027-01-10");
  online = false;
  await sync.write(edit({title:"b"},1), "k1");
  await sync.write(edit({title:"b",priority:3},2), "k2");
  current = {...current, note:"n", version:2};
  online = true;
  await sync.range("2027-01-04","2027-01-10");
  assert.deepEqual([current.title,current.note,current.priority,current.version], ["b","n",3,4]);
  assert.equal(await sync.pending(), 0);
});
