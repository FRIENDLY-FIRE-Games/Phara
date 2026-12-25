import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";

// Use the exact TypeScript layout model shipped to browser/native guest.
const compiled=await build({entryPoints:["src/task-dock.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {defaultTaskDock,normalizeTaskDock,taskGroups,moveTaskTab,taskDockMin}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const tabs=["table","board","timeline","links"];
test("all four edges split evenly and undock without duplicate or lost views",()=>{
  for(const placement of ["left","right","top","bottom"]){
    const original=defaultTaskDock([...tabs],"table");
    const moved=moveTaskTab(original,"links",original.primaryGroupId,placement,4);
    assert.ok(moved);
    assert.equal(moved.root.axis,["left","right"].includes(placement)?"x":"y");
    const side=["left","top"].includes(placement)?"first":"second";
    assert.deepEqual(moved.root[side].tabs,["links"]);
    assert.equal(moved.root.ratio,.5);
    assert.deepEqual(taskGroups(moved.root).flatMap(g=>g.tabs).sort(),[...tabs].sort());
    assert.deepEqual(original.root.tabs,tabs,"model move must not mutate previous arrangement");
    assert.equal(moveTaskTab(moved,"links",moved.root[side].id,placement,1),undefined);
    const undocked=moveTaskTab(moved,"links",moved.primaryGroupId,"center",3);
    assert.equal(undocked.root.kind,"group");assert.deepEqual(undocked.root.tabs,tabs);
  }
});
test("nested layout minimums, ratios and active groups survive normalization",()=>{
  const base=defaultTaskDock([...tabs],"table");
  const side=moveTaskTab(base,"links",base.primaryGroupId,"right",4);
  const nested=moveTaskTab(side,"timeline",side.primaryGroupId,"bottom",3);
  assert.equal(taskGroups(nested.root).length,3);assert.deepEqual(taskDockMin(nested.root),{width:512,height:428});
  nested.root.ratio=.63;
  const restored=normalizeTaskDock(JSON.parse(JSON.stringify(nested)),tabs,"board");
  assert.equal(restored.root.ratio,.63);assert.equal(taskGroups(restored.root).find(g=>g.id===base.primaryGroupId).activeTabId,"board");
  const closed=normalizeTaskDock(restored,tabs.filter(tab=>tab!=="links"),"board");
  assert.equal(taskGroups(closed.root).length,2);assert.ok(!taskGroups(closed.root).some(g=>g.tabs.includes("links")));
  const reopened=normalizeTaskDock(closed,tabs,"table");
  assert.ok(taskGroups(reopened.root).find(g=>g.id===reopened.primaryGroupId).tabs.includes("links"));
});
test("corrupt and unknown persisted layout never duplicates or loses allowed views",()=>{
  const bad={primaryGroupId:"fake",root:{kind:"split",id:"same",axis:"x",ratio:.5,
    first:{kind:"group",id:"same",tabs:["table","unknown"],activeTabId:"unknown"},
    second:{kind:"group",id:"other",tabs:["table","links"],activeTabId:"links"}}};
  const fixed=normalizeTaskDock(bad,tabs,"board");
  assert.deepEqual(taskGroups(fixed.root).flatMap(g=>g.tabs).sort(),[...tabs].sort());
});
