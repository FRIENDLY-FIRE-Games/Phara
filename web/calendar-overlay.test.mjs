import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({stdin:{contents:'export * from "./calendar-overlay.ts";',resolveDir:"src",loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {overlayRange,overlayCategories,unsentBlock} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const change = (method,route,body,id) => ({key:route,request:{method,route,body},creates:id?{id}:undefined});
const plain = value => JSON.parse(JSON.stringify(value));
const daily = {id:1,categoryId:1,title:"a",priority:0,startDate:"2027-01-04",endDate:"2027-01-04",rule:{frequency:"daily",interval:1,count:5},skips:["2027-01-08"],completed:false,version:2};
const range = (...items) => ({items,tasks:[],blocks:[]});

test("editing this and following splits the series and carries its skipped dates",()=>{
  const body = {categoryId:1,title:"b",priority:0,startDate:"2027-01-07",endDate:"2027-01-07",rule:daily.rule,scope:"following",occurrence:"2027-01-06",version:2};
  const [head,next] = plain(overlayRange(range(daily),[change("PUT","/api/calendar/items/1",body,-1)])).items;
  assert.deepEqual([head.rule,head.version,head.skips],[{frequency:"daily",interval:1,until:"2027-01-05"},3,[]]);
  assert.deepEqual([next.id,next.title,next.rule.count,next.skips],[-1,"b",3,["2027-01-09"]]);
  assert.equal(daily.version,2);
});

test("deleting a series keeps its completed occurrence",()=>{
  const queue = [
    change("PUT","/api/calendar/items/1/completion",{completed:true,occurrence:"2027-01-05",version:2},-2),
    change("DELETE","/api/calendar/items/1?version=2&scope=all"),
  ];
  const items = plain(overlayRange(range(daily),queue)).items;
  assert.equal(items.length,1);
  assert.deepEqual([items[0].id,items[0].startDate,items[0].completed,items[0].seriesId],[-2,"2027-01-05",true,undefined]);
});

test("moving all occurrences shifts the anchor and the weekdays",()=>{
  const rule = {frequency:"weekly",interval:1,weekdays:[1],until:"2027-01-25"};
  const weekly = {id:1,categoryId:1,title:"a",priority:0,startsAt:"2027-01-04T09:00:00.000Z",endsAt:"2027-01-04T10:00:00.000Z",timeZone:"UTC",rule,completed:false,version:1};
  const body = {categoryId:1,title:"a",priority:0,startsAt:"2027-01-12T10:00:00.000Z",endsAt:"2027-01-12T11:00:00.000Z",timeZone:"UTC",rule,scope:"all",occurrence:"2027-01-11",version:1};
  const [moved] = plain(overlayRange(range(weekly),[change("PUT","/api/calendar/items/1",body)])).items;
  assert.deepEqual([moved.startsAt,moved.rule.weekdays,moved.rule.until,moved.version],["2027-01-05T10:00:00.000Z",[2],"2027-01-26",2]);
});

test("blocks, new space tasks and deleted categories are reflected",()=>{
  const base = {items:[daily],tasks:[{id:4,spaceId:2,code:"A-1",title:"t",completed:false,priority:0,hasBlock:true,hasOpenBlock:true}],blocks:[{id:9,taskId:4,startDate:"2027-01-04",endDate:"2027-01-04",completed:false,version:1}]};
  const queue = [
    change("DELETE","/api/calendar/blocks/9?version=1"),
    change("POST","/api/calendar/space-tasks",{spaceId:2,title:"n",priority:1,startDate:"2027-01-05",endDate:"2027-01-05"},-3),
    change("DELETE","/api/calendar/categories/1?version=1"),
  ];
  const shown = plain(overlayRange(base,queue));
  assert.deepEqual([shown.items,shown.tasks[0].hasBlock,shown.tasks[0].hasOpenBlock],[[],false,false]);
  assert.deepEqual(shown.blocks.map(unsentBlock),[true]);
  const categories = [{id:1,kind:"personal",name:"p"},{id:1,kind:"space",name:"s"}];
  assert.deepEqual(overlayCategories(categories,queue).map(category=>category.kind),["space"]);
});
