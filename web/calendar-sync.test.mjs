import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/calendar-sync.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {createCalendarSync} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

function device() {
  let revision = 0, data = null;
  return {
    open: async () => ({state:"online",accountId:7,revision,data,until:0}),
    load: async () => ({revision,data}),
    save: async (account, known, next) => { if (known !== revision) return {saved:false}; revision++; data = next; return {saved:true}; },
  };
}
function server() {
  const state = {online:true, status:200, calls:[]};
  state.request = async (route, init) => {
    if (!state.online) throw new TypeError("offline");
    const headers = init.headers ?? {};
    state.calls.push({route, method:init.method, headers});
    if (init.method !== "GET") return new Response(JSON.stringify(state.status === 200 ? {id:5,version:1} : {error:"calendar-forbidden"}), {status:state.status});
    if (headers["If-None-Match"] === '"a"') return new Response(null, {status:304});
    return new Response('{"items":[],"tasks":[],"blocks":[]}', {status:200, headers:{ETag:'"a"'}});
  };
  return state;
}
const session = {epoch:()=>1, headers:headers=>headers, expired:()=>{}};
const open = (host, remote) => createCalendarSync(session, host, undefined, remote.request);
const task = {method:"POST", route:"/api/calendar/items", body:{categoryId:1,title:"a",priority:0}};
const days = ["2027-01-04","2027-01-10"];

test("after a restart offline changes are kept, then sent, and the stored answer is revalidated",async()=>{
  const host = device(), remote = server();
  await open(host, remote).range(...days);
  remote.online = false;
  const restarted = open(host, remote);
  assert.deepEqual((await restarted.range(...days)).items, []);
  await restarted.write(task, "k1");
  const [item] = (await restarted.range(...days)).items;
  assert.ok(item.id < 0);
  assert.equal(await restarted.pending(), 1);
  remote.online = true;
  remote.calls.length = 0;
  await restarted.range(...days);
  assert.deepEqual(remote.calls.map(call => [call.method, call.headers["Idempotency-Key"], call.headers["If-None-Match"]]), [["POST","k1",undefined],["GET",undefined,'"a"']]);
  assert.equal(await restarted.pending(), 0);
});

test("a refused change is thrown and not kept, and an unsent space block cannot be changed",async()=>{
  const remote = server(), sync = open(device(), remote);
  await sync.range(...days);
  remote.status = 403;
  await assert.rejects(sync.write(task, "k1"), {message:"calendar-forbidden"});
  assert.equal(await sync.pending(), 0);
  remote.online = false;
  await sync.write({method:"POST",route:"/api/calendar/space-tasks",body:{spaceId:2,title:"n",priority:0,startDate:"2027-01-05",endDate:"2027-01-05"}}, "k2");
  const [block] = (await sync.range(...days)).blocks;
  await assert.rejects(sync.write({method:"DELETE",route:`/api/calendar/blocks/${block.id}?version=1`}, "k3"), {message:"calendar-unsent"});
  assert.equal(await sync.pending(), 1);
});
