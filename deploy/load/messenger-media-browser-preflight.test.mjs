import {test} from "node:test";
import assert from "node:assert/strict";
import {fixtureRoute} from "./messenger-media-browser-preflight.mjs";
const origin="http://127.0.0.1:19081",url="ws://127.0.0.1:19081/api/messenger/v1/voice/signal/rtc/v1?access_token=a.b.c&phara_client_id="+"a".repeat(32)+"&join_request=synthetic";
test("only exact same literal origin signalling may continue through test HTTP router",()=>{
 assert.equal(fixtureRoute(url,origin,false),"exact-ws-blocked");
 assert.equal(fixtureRoute(url,origin,true),"exact-ws");
 assert.equal(fixtureRoute(origin+"/api/messenger/v1/session",origin),"http");
 for(const bad of [url.replace("127.0.0.1","localhost"),url.replace("127.0.0.1","192.0.2.1"),url.replace("19081","19082"),url.replace("ws:","wss:"),url.replace("rtc/v1","rtc/v1/validate"),url+"&unknown=secret",url+"&access_token=secret",url.replace("phara_client_id=","unknown="),url+"#fragment"]){
  assert.notEqual(fixtureRoute(bad,origin),"exact-ws");
 }
});
