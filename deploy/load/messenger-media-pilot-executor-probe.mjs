import assert from "node:assert/strict";
import fs from "node:fs";
import tls from "node:tls";
const ca=fs.readFileSync("/fixture/ca.crt");
async function run(){
 return await new Promise(resolve=>{
  let body="",done=false,authenticated=false;
  const socket=tls.connect({host:"10.77.89.2",port:443,servername:"app.fixture.invalid",ca,rejectUnauthorized:true});
  const finish=()=>{if(done)return;done=true;clearTimeout(timer);socket.destroy();resolve({body,authenticated});};
  const timer=setTimeout(finish,3000);
  socket.on("secureConnect",()=>{authenticated=socket.authorized;socket.write("GET /probe HTTP/1.1\r\nHost: app.fixture.invalid\r\nConnection: close\r\n\r\n");});
  socket.on("data",chunk=>{body+=chunk;if(body.length>8192)finish();});
  socket.on("error",finish);socket.on("close",finish);
 });
}
let result;
for(let i=0;i<10;i++){result=await run();if(result.authenticated&&result.body)break;await new Promise(r=>setTimeout(r,300));}
assert.ok(result.authenticated);assert.match(result.body,/^HTTP\/1\.1 200 /);assert.match(result.body,/\r\n\r\n10\.77\.89\.3$/);
console.log("PASS restored original direct Caddy TLS front and client source");
