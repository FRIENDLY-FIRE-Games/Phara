import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({stdin:{contents:'export * from "./calendar-host.ts";',resolveDir:"src",loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {portCalendarHost} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

test("each reply reaches the call that asked",async()=>{
  const sent = [];
  const port = {postMessage:message=>sent.push(JSON.parse(message)),onmessage:null};
  const host = portCalendarHost(port);
  const reply = (id,body) => port.onmessage({data:JSON.stringify({id,...body})});
  const load = host.load(7), save = host.save(7,2,"text");
  const refused = assert.rejects(load,/calendar-locked/);
  assert.deepEqual(sent.map(({id,...message})=>message),[{action:"load",accountId:7},{action:"save",accountId:7,revision:2,data:"text"}]);
  reply(sent[1].id,{result:{saved:true}});
  reply(sent[0].id,{error:"calendar-locked"});
  assert.deepEqual(await save,{saved:true});
  await refused;
});

test("an unanswered call fails",async()=>{
  await assert.rejects(portCalendarHost({postMessage(){},onmessage:null},10).open(),/calendar-unavailable/);
});
