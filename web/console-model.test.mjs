import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/console-model.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {consoleSection,consolePreferenceKey,consoleMetric,consoleServices,searchConsole}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
test("console remembered section is a closed enum partitioned by a verified numeric account",()=>{
 assert.equal(consoleSection(null),"overview");assert.equal(consoleSection("../secret"),"overview");assert.equal(consoleSection("audit"),"audit");
 assert.notEqual(consolePreferenceKey(7),consolePreferenceKey(8));for(const bad of [null,undefined,"7",0,-1,NaN])assert.equal(consolePreferenceKey(bad),undefined);
});
test("console search uses only actual static titles/descriptions with case and ё normalization",()=>{
 assert.ok(searchConsole("ЗАПОМНИТЬ дни").some(e=>e.section==="sessions"&&e.target?.includes("rememberDays")));
 assert.ok(searchConsole("разрешенные домены").some(e=>e.section==="domains"));
 assert.ok(searchConsole("токенами").some(e=>e.section==="service-accounts"));
 assert.deepEqual(searchConsole(""),[]);assert.deepEqual(searchConsole("<script>"),[]);assert.deepEqual(searchConsole("пароли пользователей"),[]);
});
test("dashboard metric and service status reject invented, missing and malformed data",()=>{
 assert.equal(consoleMetric("spaces",0),0);assert.equal(consoleMetric("teams","12"),undefined);assert.equal(consoleMetric("domains",-1),undefined);assert.equal(consoleMetric("rememberDays",365),365);assert.equal(consoleMetric("rememberDays",366),undefined);assert.equal(consoleMetric("rememberDays",0),undefined);
 const workspace={id:"workspace",route:"/",enabled:true,availability:"available",capabilities:["workspace-v1"]},messenger={id:"messenger",route:"/messenger/",enabled:false,availability:"disabled",capabilities:["platform-session-v1","webhook-v1"]};
 assert.deepEqual(consoleServices({services:[workspace,messenger]}),{workspace:"available",messenger:"disabled"});
 assert.deepEqual(consoleServices({services:[workspace,{...messenger,enabled:true,availability:"unavailable"}]}),{workspace:"available",messenger:"unavailable"});
 assert.deepEqual(consoleServices({services:[workspace,workspace,{...messenger,enabled:"false"},{id:"unknown",availability:"available"}]}),{});
 assert.deepEqual(consoleServices({services:[{...workspace,route:"https://other.invalid"}, {...messenger,capabilities:[]}]}),{});
 assert.deepEqual(consoleServices(null),{});
});
