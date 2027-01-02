import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({stdin:{contents:'export * from "./calendar-resolve.ts"; export * from "./calendar-sync.ts"; export * from "./calendar-enqueue.ts"; export * from "./calendar-overlay.ts";',resolveDir:"src",loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {createCalendarSettle,createCalendarSync,queuedChange,overlayRange} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const item = {id:1,categoryId:1,title:"a",priority:0,startDate:"2027-01-05",endDate:"2027-01-05",completed:false,version:1};
const edit = (values, version) => ({method:"PUT",route:"/api/calendar/items/1",body:{categoryId:1,title:"a",priority:0,startDate:"2027-01-05",endDate:"2027-01-05",...values,version}});

test("the same field asks, and keeping the other side discards the change",async()=>{
  const asked = [];
  const settle = createCalendarSettle(async text => { asked.push(text); return "theirs"; });
  const server = {range:async()=>({items:[{...item,title:"c",version:2}],tasks:[],blocks:[]})};
  assert.equal(await settle({code:"calendar-conflict",change:{key:"k",request:edit({title:"b"},1),base:item}}, server), null);
  assert.equal(asked.length, 1);
});

test("two previously retained edits merge with another side without reverting it after current online admission",async()=>{
  // Exercise the real queue construction and projected base as a pure legacy
  // fixture. This is not permission to create new private offline edits.
  const range = {items:[item],tasks:[],blocks:[]};
  const first = queuedChange([], "k1", edit({title:"b"},1), range, []);
  const projected = overlayRange(range,[first]);
  const second = queuedChange([first], "k2", edit({title:"b",priority:3},2), projected, []);
  assert.equal(first.base.title,"a");
  assert.equal(second.base.title,"b");
  let revision = 2, data = JSON.stringify({schema:1,reads:[],queue:[first,second]});
  let current = {...item, note:"n", version:2};
  const host = {
    open:async()=>({state:"online",accountId:7,revision,data,until:0}),
    load:async(account)=>{assert.equal(account,7);return {revision,data};},
    save:async(account,known,next)=>{assert.equal(account,7);if (known !== revision) return {saved:false}; revision++; data = next; return {saved:true}; },
  };
  const writes = [];
  const request = async (route, init) => {
    if (init.method === "GET") return new Response(JSON.stringify({items:[current],tasks:[],blocks:[]}), {status:200, headers:{ETag:'"phara-calendar-v1-'+String(current.version).padStart(64,"0")+'"',"Cache-Control":"no-store"}});
    writes.push(init.headers["Idempotency-Key"]);
    const {version, ...fields} = JSON.parse(init.body);
    if (version !== current.version) return new Response('{"error":"calendar-conflict"}', {status:409});
    current = {...current, ...fields, version:version + 1};
    return new Response(JSON.stringify({id:1,version:current.version}), {status:200});
  };
  const settle = createCalendarSettle(async () => assert.fail("different fields must not ask"));
  const sync = createCalendarSync({epoch:()=>1,accountId:()=>7,headers:headers=>headers,expired:()=>{}}, host, settle, request);
  assert.deepEqual(await sync.cached("2027-01-04","2027-01-10"),{range:undefined,categories:undefined});
  const accepted=await sync.range("2027-01-04","2027-01-10");
  assert.deepEqual([current.title,current.note,current.priority,current.version], ["b","n",3,4]);
  assert.deepEqual(accepted.items,[current]);
  assert.ok(writes.includes("k1")&&writes.includes("k2"));
  assert.equal(await sync.pending(), 0);
});

test("ordinary online-first runtime does not admit new offline edits or paint a retained range",async()=>{
  const sync=createCalendarSync({epoch:()=>1,accountId:()=>7,headers:h=>h,expired:()=>{}},undefined,undefined,async()=>{throw new TypeError("offline");});
  await assert.rejects(sync.write(edit({title:"b"},1),"new-offline"),/offline/);
  await assert.rejects(sync.range("2027-01-04","2027-01-10"),/offline/);
  assert.deepEqual(await sync.cached("2027-01-04","2027-01-10"),{range:undefined,categories:undefined});
  assert.equal(await sync.pending(),0);
});
