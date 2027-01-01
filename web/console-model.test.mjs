import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/console-model.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {consoleSection,consolePreferenceKey,consoleMetric,consoleServices,parseConsoleAggregate,parseMessengerOverview,searchConsole}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
test("console remembered section is a closed enum partitioned by a verified numeric account",()=>{
 assert.equal(consoleSection(null),"overview");assert.equal(consoleSection("../secret"),"overview");assert.equal(consoleSection("audit"),"audit");assert.equal(consoleSection("users"),"users");assert.equal(consoleSection("diagnostics"),"diagnostics");assert.ok(searchConsole("СОЕДИНЕНИЯ POSTGRESQL").some(e=>e.section==="diagnostics"));assert.ok(searchConsole("ПОИСК ПОЛЬЗОВАТЕЛЯ").some(e=>e.section==="users"&&e.target==="#admin-users input[name=q]"));
 assert.notEqual(consolePreferenceKey(7),consolePreferenceKey(8));for(const bad of [null,undefined,"7",0,-1,NaN])assert.equal(consolePreferenceKey(bad),undefined);
});
test("console search uses only actual static titles/descriptions with case and ё normalization",()=>{
 assert.ok(searchConsole("ЗАПОМНИТЬ дни").some(e=>e.section==="sessions"&&e.target?.includes("rememberDays")));
 assert.ok(searchConsole("разрешенные домены").some(e=>e.section==="domains"));
 assert.ok(searchConsole("токенами").some(e=>e.section==="service-accounts"));
 assert.ok(searchConsole("активации пользователей 90").some(e=>e.section==="overview"));assert.ok(searchConsole("первые публикации документов").some(e=>e.section==="overview"));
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
test("aggregate response has exact safe counters and honest limited/unavailable/history states",()=>{
 const exact=value=>({state:"exact",value}),snapshot={asOf:"2027-01-01T00:00:00Z",rowLimit:50000,historyLimit:10000,metrics:{accounts:exact(3),activeAccounts:exact(2),tasks:exact(3),documents:{state:"limit"},attachmentBytes:exact(323)},retainedTaskCreations:{state:"exact",days7:1,days30:2,days90:3}};
 assert.deepEqual(parseConsoleAggregate(snapshot),snapshot);
 for(const malformed of [
  {...snapshot,asOf:"nonsense"},
  {...snapshot,metrics:{...snapshot.metrics,documents:{state:"limit",value:0}}},
  {...snapshot,metrics:{...snapshot.metrics,accounts:exact(1)}},
  {...snapshot,metrics:{...snapshot.metrics,accounts:{state:"limit"}}},
  {...snapshot,metrics:{...snapshot.metrics,attachmentBytes:exact(Number.MAX_SAFE_INTEGER+1)}},
  {...snapshot,retainedTaskCreations:{state:"exact",days7:3,days30:2,days90:3}},
  {...snapshot,retainedTaskCreations:{state:"exact",days7:1,days30:2,days90:4}},
  {...snapshot,retainedTaskCreations:{state:"unavailable",days7:0}},
 ])assert.equal(parseConsoleAggregate(malformed),undefined);
 assert.ok(parseConsoleAggregate({...snapshot,retainedTaskCreations:{state:"unavailable"}}));
});

test("Messenger aggregates accept only exact bounded counters, no identities or partial values",()=>{
 const snapshot={asOf:"2027-01-01T00:00:00Z",rowLimit:50000,activeChannels:{state:"exact",value:0},retainedMessages:{state:"exact",total:4,days7:1,days30:2,days90:3}};
 assert.deepEqual(parseMessengerOverview(snapshot),snapshot);
 assert.ok(parseMessengerOverview({...snapshot,activeChannels:{state:"limit"},retainedMessages:{state:"unavailable"}}));
 for(const bad of [{...snapshot,secret:"marker"},{...snapshot,activeChannels:{state:"exact",value:50001}},{...snapshot,activeChannels:{state:"limit",value:1}},{...snapshot,retainedMessages:{...snapshot.retainedMessages,days90:5}},{...snapshot,retainedMessages:{...snapshot.retainedMessages,users:[]}}])assert.equal(parseMessengerOverview(bad),undefined);
});

test("account activation and first-publication trends are optional for old servers, exact bounded data only",()=>{
 const exact=value=>({state:"exact",value}),history=(days7,days30,days90)=>({state:"exact",days7,days30,days90});
 const old={asOf:"2027-01-01T00:00:00Z",rowLimit:50000,historyLimit:10000,metrics:{accounts:exact(3),activeAccounts:exact(2),tasks:exact(3),documents:exact(5),attachmentBytes:exact(323)},retainedTaskCreations:history(1,2,3)};
 assert.deepEqual(parseConsoleAggregate(old),old);const current={...old,activeAccountActivations:history(1,2,2),retainedDocumentFirstPublications:history(1,2,3)};assert.deepEqual(parseConsoleAggregate(current),current);
 for(const field of ["activeAccountActivations","retainedDocumentFirstPublications"]){for(const malformed of [null,history(2,1,3),history(1,2,6),{...history(1,2,2),userId:1},{state:"unavailable",days7:0},{state:"limit",title:"marker"}])assert.equal(parseConsoleAggregate({...current,[field]:malformed}),undefined);assert.ok(parseConsoleAggregate({...current,[field]:{state:"limit"}}));assert.ok(parseConsoleAggregate({...current,[field]:{state:"unavailable"}}));}
 assert.equal(parseConsoleAggregate({...current,activeAccountActivations:history(1,2,3)}),undefined);
 assert.equal(parseConsoleAggregate({...current,metrics:{...current.metrics,documents:{state:"limit"}}}),undefined);
 assert.equal(parseConsoleAggregate({...current,metrics:{...current.metrics,documents:exact(10001)}}),undefined);
});

test("password policy is searchable in the security console",()=>{
 const entries=searchConsole("Минимальная длина пароля");
 assert.ok(entries.some(e=>e.section==="sessions"&&e.target==="#password-policy-settings input[name=minimumLength]"));
});
