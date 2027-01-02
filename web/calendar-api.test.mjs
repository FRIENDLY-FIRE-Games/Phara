import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/calendar-api.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {createCalendarApi} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

function setup(...replies) {
  const state = {epoch:1, expired:0, calls:[]};
  const api = createCalendarApi({epoch:()=>state.epoch, headers:headers=>headers, expired:()=>state.expired++}, async (route, init) => {
    state.calls.push({route, ...init});
    const reply = replies.shift();
    return typeof reply === "function" ? reply(state) : reply;
  });
  return {api, state};
}
const tag='"phara-calendar-v1-'+'a'.repeat(64)+'"';
const headers={ETag:tag,"Cache-Control":"no-store"};
const page = value => new Response(JSON.stringify(value), {status:200, headers});

test("calendar reads revalidate the kept answer",async()=>{
  const {api, state} = setup(page({items:[1]}), new Response(null,{status:304,headers}), new Response('{"error":"calendar-forbidden"}',{status:403}));
  const first = await api.range("2027-01-04","2027-01-10");
  assert.equal(await api.range("2027-01-04","2027-01-10"), first);
  assert.equal(state.calls[1].headers["If-None-Match"], tag);
  await assert.rejects(api.range("2027-01-04","2027-01-10"), {status:403, message:"calendar-forbidden"});
  assert.equal(api.cachedRange("2027-01-04","2027-01-10"), undefined);
});

test("calendar answers never cross sessions",async()=>{
  const {api, state} = setup(page({items:[1]}), page({items:[2]}), state => { state.epoch++; return page({items:[3]}); });
  await api.range("2027-01-04","2027-01-10");
  state.epoch++;
  assert.equal(api.cachedRange("2027-01-04","2027-01-10"), undefined);
  await api.range("2027-01-04","2027-01-10");
  assert.equal(state.calls[1].headers, undefined);
  await assert.rejects(api.range("2027-01-04","2027-01-10"), {status:401});
  assert.equal(api.cachedRange("2027-01-04","2027-01-10"), undefined);
  state.epoch = undefined;
  await assert.rejects(api.categories(), {status:401});
});

test("calendar writes carry the caller's key and report refusals",async()=>{
  const {api, state} = setup(new Response('{"id":7,"version":1}',{status:201}), new Response('{"error":"calendar-conflict"}',{status:409}), new Response(null,{status:401}));
  assert.deepEqual(await api.write("POST","/api/calendar/items","key-1",{title:"a"}), {id:7, version:1});
  assert.deepEqual(state.calls[0].headers, {"Idempotency-Key":"key-1","Content-Type":"application/json"});
  await assert.rejects(api.write("DELETE","/api/calendar/items/7?version=1","key-2"), {status:409, message:"calendar-conflict"});
  await assert.rejects(api.write("DELETE","/api/calendar/items/7?version=1","key-3"), {status:401});
  assert.equal(state.expired, 1);
});

test("a missing or wrong validator on 304 never releases retained content",async()=>{
 const {api,state}=setup(page({items:[1]}),new Response(null,{status:304,headers:{ETag:'"wrong"',"Cache-Control":"no-store"}}),page({items:[2]}));
 await api.range("2027-01-04","2027-01-10");
 await assert.rejects(api.range("2027-01-04","2027-01-10"),{status:409,message:"calendar-cache-validator"});
 assert.equal(api.cachedRange("2027-01-04","2027-01-10"),undefined);
 assert.deepEqual(await api.range("2027-01-04","2027-01-10"),{items:[2]});
 assert.equal(state.calls[2].headers,undefined);
});
