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
