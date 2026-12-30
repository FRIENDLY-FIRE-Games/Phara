import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/account-chrome.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {accountView,hasMessengerReturn,sharedAccountRoute,sharedLauncherRoute,messengerReturnRoute,writeAccountRoute,finishAccountSession}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const id="00000000-0000-4000-8000-000000000001";
test("account return routes are same-origin, allowlisted and native tab scope preserved",()=>{
 const route=sharedAccountRoute("profile","?nativeInstance="+id,true,id),url=new URL(route,"https://fixture.invalid");
 assert.equal(accountView(url.search),"profile");assert.equal(hasMessengerReturn(url.search),true);
 assert.equal(messengerReturnRoute(url.search,true),"/messenger/?channel="+id+"&nativeInstance="+id);
 assert.equal(messengerReturnRoute(url.search,false),"/messenger/?channel="+id);
 assert.equal(hasMessengerReturn("?accountView=profile&returnService=messenger&returnChannel=https://evil.invalid"),false);
 assert.equal(accountView("?accountView=profile&accountView=appearance"),undefined);
 assert.equal(sharedLauncherRoute("?nativeInstance=https://evil.invalid",true),"/?service=launcher");
 writeAccountRoute(url,"appearance");assert.equal(accountView(url.search),"appearance");
 const cli=new URL(sharedAccountRoute("account-settings","?nativeInstance="+id,true,id),"https://fixture.invalid");assert.equal(accountView(cli.search),"account-settings");assert.equal(messengerReturnRoute(cli.search,true),"/messenger/?channel="+id+"&nativeInstance="+id);
 writeAccountRoute(url,"overview");assert.equal(hasMessengerReturn(url.search),false);
});
test("shared session-ending flow never logs out when a pending view refuses",async()=>{
 const log=[];const hooks={canLeave:async()=>false,prepareSessionEnd:async()=>true,logout:async()=>log.push("logout"),sessionEnded:()=>log.push("ended"),onDenied:()=>log.push("denied")};
 assert.equal(await finishAccountSession(hooks),false);assert.deepEqual(log,[]);
 hooks.canLeave=async()=>true;hooks.prepareSessionEnd=async()=>false;
 assert.equal(await finishAccountSession(hooks),false);assert.deepEqual(log,["denied"]);
 hooks.prepareSessionEnd=async()=>true;assert.equal(await finishAccountSession(hooks),true);assert.deepEqual(log,["denied","logout","ended"]);
});