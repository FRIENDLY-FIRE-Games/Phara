import {test} from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import {createHash} from "node:crypto";
import {rawUpgrade} from "./messenger-media-raw-probe.mjs";
const token="synthetic.payload.signature",nonce="a".repeat(32),cookie="b".repeat(43);
async function fixture(status,run){
 const server=http.createServer();let requests=0;
 server.on("upgrade",(request,socket)=>{
  requests++;
  assert.equal(request.headers.cookie,"phara_session="+cookie);
  assert.equal(request.headers.origin,"http://127.0.0.1:"+server.address().port);
  assert.equal(request.headers["sec-websocket-extensions"],"permessage-deflate; client_max_window_bits");
  assert.equal(request.url,"/api/messenger/v1/voice/signal/rtc/v1?phara_client_id="+nonce+"&access_token="+token+"&join_request=synthetic%3D");
  if(status!==101){socket.end("HTTP/1.1 403 Forbidden\r\nConnection: close\r\nContent-Length: 0\r\n\r\n");return;}
  const accept=createHash("sha1").update(request.headers["sec-websocket-key"]+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
  socket.write("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+accept+"\r\n\r\n");
  socket.on("end",()=>socket.destroy());
 });
 await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
 const origin="http://127.0.0.1:"+server.address().port,url=origin.replace("http:","ws:")+"/api/messenger/v1/voice/signal/rtc/v1?phara_client_id="+nonce+"&access_token="+token+"&join_request=synthetic%3D";
 try{await run(url,origin,()=>requests);}finally{await new Promise(resolve=>server.close(resolve));}
}
test("raw synthetic V1 upgrade verifies 101 and closes without logging credentials",async()=>fixture(101,async(url,origin,count)=>{
 const result=await rawUpgrade(url,origin,cookie);
 assert.deepEqual(result,{route:"rtc-v1",category:"upgrade-accepted",status:101});assert.equal(count(),1);
 assert.equal(JSON.stringify(result).includes(token),false);
}));
test("raw V1 denial exposes only numeric HTTP status; unsafe URL never sent",async()=>fixture(403,async(url,origin,count)=>{
 assert.deepEqual(await rawUpgrade(url,origin,cookie),{route:"rtc-v1",category:"http-response",status:403});
 for(const unsafe of [url+"&unknown=secret",url+"&access_token=secret",url.replace("127.0.0.1","192.0.2.1"),url.replace("rtc/v1","rtc/v1/validate"),url.replace("rtc/v1","rtc"),url.replace("ws:","wss:")])
  assert.deepEqual(await rawUpgrade(unsafe,origin,cookie),{category:"invalid-fixture-url"});
 assert.equal(count(),1);
}));

import {installProbeCapture,expectedProbeOutcome} from "./messenger-media-probe-capture.mjs";
test("probe captures exact URL without native constructor or unhandled throw; close delivered after listeners",async()=>{
 let nativeCalls=0;class Native {static CONNECTING=0;static CLOSED=3;constructor(){nativeCalls++;throw Error("native socket forbidden");}}
 const scope={WebSocket:Native},capture=installProbeCapture(scope),url="ws://127.0.0.1:19081/api/messenger/v1/voice/signal/rtc/v1?access_token=synthetic";
 const socket=new scope.WebSocket(url);assert.equal(socket.readyState,0);
 const closed=new Promise(resolve=>socket.addEventListener("close",resolve,{once:true}));
 assert.equal(await capture.captured,url);const ev=await closed;assert.equal(ev.code,1006);assert.equal(ev.wasClean,false);assert.equal(socket.readyState,3);assert.equal(nativeCalls,0);assert.deepEqual(capture.state,{attempts:1,closed:1});
 socket.close();assert.equal(capture.state.closed,1);assert.throws(()=>socket.send("unexpected"),/fixture-capture-socket-never-open/);
});

test("only exact handled SDK WebSocket failure and one captured close qualify",()=>{
 const status={connected:false,kind:"ConnectionError",reason:6},state={attempts:1,closed:1};assert.equal(expectedProbeOutcome(status,state,true),true);
 for(const invalid of [{...status,kind:"Error"},{...status,reason:2},{...status,connected:true},undefined])assert.equal(expectedProbeOutcome(invalid,state,true),false);
 assert.equal(expectedProbeOutcome(status,{attempts:2,closed:2},true),false);assert.equal(expectedProbeOutcome(status,{attempts:1,closed:0},true),false);assert.equal(expectedProbeOutcome(status,state,false),false);
});
