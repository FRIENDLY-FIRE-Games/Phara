import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/workspace-inbox-preference.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {inboxDefaultKey,readInboxDefault,inboxFilterOnOpen}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
test("workspace inbox uses exact actor and origin with a separate bounded preset",()=>{
 const origin="https://fixture.invalid",key=inboxDefaultKey(origin,7);assert.equal(key,"phara:workspace-inbox-default:v1:https://fixture.invalid:7");
 assert.notEqual(key,inboxDefaultKey(origin,8));assert.notEqual(key,inboxDefaultKey(origin+":8443",7));
 for(const invalid of ["null","https://fixture.invalid/","https://fixture.invalid:443","https://user@fixture.invalid","file://"])assert.equal(inboxDefaultKey(invalid,7),undefined);
 for(const invalid of [undefined,0,-1,1.5,NaN,"7",Number.MAX_SAFE_INTEGER+1])assert.equal(inboxDefaultKey(origin,invalid),undefined);
 for(const value of [null,"false","true","",7,"other"])assert.equal(readInboxDefault({getItem:()=>value},key),false);
 assert.equal(readInboxDefault({getItem:()=>"unread"},key),true);assert.equal(readInboxDefault({getItem(){throw Error("denied");}},key),false);
});
test("next authorized opening applies configured default; visible popup/page preserves manual override",()=>{
 for(const visible of [false,true])for(const current of [false,true])for(const configured of [false,true]) {
   assert.equal(inboxFilterOnOpen(false,visible,current,configured),false);
   assert.equal(inboxFilterOnOpen(true,visible,current,configured),visible?current:configured);
 }
});
