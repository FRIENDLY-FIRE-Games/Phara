import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({stdin:{contents:'export * from "./calendar-cache.ts";',resolveDir:"src",loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {createCalendarCache,coveringAnswer} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

function host() {
  let revision = 0, data = null;
  return {
    load: async () => ({revision,data}),
    save: async (_account,seen,next) => {if(seen!==revision)return {saved:false};revision++;data=next;return {saved:true};},
    saved: () => revision,
    put: value => {data=value;},
  };
}
const week = "/api/calendar/range?from=2027-01-04&to=2027-01-10";
const change = key => ({key,request:{method:"POST",route:"/api/calendar/items",body:{}}});
const add = key => queue => [...queue,change(key)];

test("answers and unsent changes survive a restart",async()=>{
  const device = host(), cache = createCalendarCache(device,7);
  await cache.remember(week,{tag:"a",value:{items:[1]}});
  await cache.remember(week,{tag:"a",value:{items:[1]}});
  assert.equal(device.saved(),1);
  await cache.queue.update(add("one"));
  const answers = await createCalendarCache(device,7).answers();
  assert.equal(answers.get(week).tag,"a");
  assert.deepEqual(coveringAnswer(answers,"2027-01-05","2027-01-07"),{items:[1]});
  assert.equal(coveringAnswer(answers,"2027-01-08","2027-01-11"),undefined);
  assert.deepEqual(await createCalendarCache(device,7).queue.read(),[change("one")]);
});

test("two tabs do not lose each other's changes",async()=>{
  const device = host();
  await Promise.all(["one","two"].map(key=>createCalendarCache(device,7).queue.update(add(key))));
  assert.deepEqual((await createCalendarCache(device,7).queue.read()).map(({key})=>key).sort(),["one","two"]);
});

test("old days make room and unsent changes stay",async()=>{
  const cache = createCalendarCache(host(),7,600);
  await cache.queue.update(add("one"));
  for (const day of ["2027-01-04","2027-01-05","2027-01-06"]) await cache.remember(`/api/calendar/range?from=${day}&to=${day}`,{tag:day,value:"x".repeat(200)});
  assert.deepEqual([...(await cache.answers()).keys()],["/api/calendar/range?from=2027-01-06&to=2027-01-06"]);
  await assert.rejects(cache.queue.update(add("k".repeat(600))),/calendar-quota/);
  assert.deepEqual(await cache.queue.read(),[change("one")]);
});

test("an unknown copy is not overwritten",async()=>{
  const device = host();
  device.put('{"schema":2}');
  await assert.rejects(createCalendarCache(device,7).queue.update(add("one")),/calendar-copy/);
  assert.equal(device.saved(),0);
});
