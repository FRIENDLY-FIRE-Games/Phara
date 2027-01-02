import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/calendar-form.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {whenFields,formSchedule,repeatFields,formRule} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const zone = "Europe/Moscow";

test("an untouched time is sent as it was",()=>{
  const current = {startsAt:"2027-01-04T06:00:00Z",endsAt:"2027-01-04T07:00:00Z"};
  const when = whenFields(current,zone);
  assert.deepEqual(when,{date:"2027-01-04",start:"09:00",endDate:"2027-01-04",end:"10:00"});
  assert.equal(formSchedule(current,when,zone,false),current);
  assert.deepEqual(formSchedule(current,{...when,end:"11:00"},zone,false),{startsAt:"2027-01-04T06:00:00.000Z",endsAt:"2027-01-04T08:00:00.000Z"});
});
test("dates, a missing end and a new series",()=>{
  const empty = whenFields({},zone);
  assert.deepEqual(formSchedule({},{...empty,date:"2027-01-04"},zone,true),{startDate:"2027-01-04",endDate:"2027-01-04",timeZone:zone});
  assert.deepEqual(formSchedule({},{...empty,date:"2027-01-04",start:"09:00"},zone,false),{startsAt:"2027-01-04T06:00:00.000Z",endsAt:"2027-01-04T06:30:00.000Z"});
  assert.deepEqual(formSchedule({},empty,zone,false),{});
});
test("a rule keeps one end and sorted weekdays",()=>{
  assert.equal(formRule(repeatFields()),undefined);
  const rule = {frequency:"weekly",interval:2,weekdays:[1,5],count:3};
  assert.deepEqual(formRule(repeatFields(rule)),rule);
  assert.deepEqual(formRule({frequency:"daily",interval:0,weekdays:[3],until:"2027-02-01",count:5}),{frequency:"daily",interval:1,until:"2027-02-01"});
});
