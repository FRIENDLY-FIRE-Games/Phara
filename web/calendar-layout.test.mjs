import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/calendar-layout.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {arrangeCalendar} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const at = time => `2027-01-04T${time}:00Z`;
const item = (id, extra) => ({id,categoryId:1,title:"t"+id,priority:0,completed:false,version:1,...extra});
const task = (id, extra) => ({id,spaceId:1,code:"A-"+id,title:"s"+id,completed:false,priority:0,hasBlock:false,hasOpenBlock:false,...extra});
const dates = ["2027-01-04","2027-01-05"];
const range = {
  items: [
    item(1,{startDate:"2027-01-04",endDate:"2027-01-05"}),
    item(2,{startsAt:at("06:00"),endsAt:at("07:00")}),
    item(3,{startsAt:at("06:30"),endsAt:at("08:00")}),
    item(4,{startsAt:at("20:00"),endsAt:at("22:00")}),
    item(5,{startsAt:at("09:00"),endsAt:at("10:00"),timeZone:"Europe/Moscow",rule:{frequency:"daily",interval:1,count:3},skips:["2027-01-05"]}),
    item(6,{}),
  ],
  tasks: [task(10,{deadline:"2027-01-05"}), task(11,{hasBlock:true,hasOpenBlock:true})],
  blocks: [{id:20,taskId:11,startsAt:at("11:00"),endsAt:at("11:30"),completed:false,version:1}],
};
const keys = entries => entries.map(entry => entry.key);
const placed = day => day.timed.map(s => [s.entry.key,s.start,s.end,s.lane,s.lanes]);

test("calendar range is split into device days, with overlaps side by side",()=>{
  const {days,unscheduled} = arrangeCalendar(range,dates,"Europe/Moscow");
  assert.deepEqual(keys(days[0].allDay),["item:1"]);
  assert.deepEqual(keys(days[1].allDay),["item:1","deadline:10"]);
  assert.deepEqual(placed(days[0]),[["item:2",540,600,0,2],["item:3",570,660,1,2],["item:5:2027-01-04",720,780,0,1],["block:20",840,870,0,1],["item:4",1380,1440,0,1]]);
  assert.deepEqual(placed(days[1]),[["item:4",0,60,0,1]]);
  assert.deepEqual(keys(unscheduled),["item:6","task:10"]);
});
test("a task completed on the board completes its blocks",()=>{
  const {days} = arrangeCalendar({items:[],tasks:[task(11,{completed:true,hasBlock:true})],blocks:range.blocks},dates,"Europe/Moscow");
  assert.equal(days[0].timed[0].entry.completed,true);
});
