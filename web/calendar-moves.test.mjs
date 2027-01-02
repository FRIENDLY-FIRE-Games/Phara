import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/calendar-moves.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {movedSchedule,resizedSchedule,droppedSlot,snap} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const zone = "Europe/Moscow";
const at = time => `2027-01-04T${time}:00.000Z`;

test("a move keeps the length, and a new time lasts half an hour",()=>{
  assert.deepEqual(movedSchedule({startsAt:at("06:00"),endsAt:at("07:30")},{date:"2027-01-06",minute:600},zone),{startsAt:"2027-01-06T07:00:00.000Z",endsAt:"2027-01-06T08:30:00.000Z"});
  assert.deepEqual(movedSchedule({},{date:"2027-01-04",minute:540},zone),{startsAt:at("06:00"),endsAt:at("06:30")});
  assert.deepEqual(movedSchedule({startDate:"2027-01-04",endDate:"2027-01-06",timeZone:"Europe/Berlin"},{date:"2027-01-31"},zone),{startDate:"2027-01-31",endDate:"2027-02-02",timeZone:"Europe/Berlin"});
});
test("a drop keeps the grabbed point under the pointer",()=>{
  assert.deepEqual(droppedSlot("2027-01-04",547,0),{date:"2027-01-04",minute:540});
  assert.deepEqual(droppedSlot("2027-01-04",30,60),{date:"2027-01-03",minute:1410});
});
test("a resize moves only the end and keeps a quarter of an hour",()=>{
  const current = {startsAt:at("06:00"),endsAt:at("07:00"),timeZone:zone};
  assert.deepEqual(resizedSchedule(current,"2027-01-04",660,zone),{...current,endsAt:at("08:00")});
  assert.deepEqual(resizedSchedule(current,"2027-01-04",0,zone),{...current,endsAt:at("06:15")});
  assert.deepEqual([snap(-5),snap(7),snap(8),snap(1439)],[0,0,15,1425]);
});
