// Actual disposable internal bridge probe. Literal private destinations, no
// DNS or external trust, no production auth materials; fixed redacted output.
import fs from "node:fs";
import net from "node:net";
import tls from "node:tls";
import http from "node:http";
import {createHmac,randomBytes,X509Certificate} from "node:crypto";
import {anonymousAllocate,allocationResult} from "./messenger-media-metrics.mjs";
const check=v=>{if(!v)throw Error("fixture gate")};
const host="10.253.10.26",turn="turn.phara.friendlyfire.games",site="phara.friendlyfire.games";
const ca=fs.readFileSync("/fixture/ca.crt");
const fingerprint=path=>new X509Certificate(fs.readFileSync(path)).fingerprint256;
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
function exchange({name,target=host,port=443,data,trust=true,plain=false,turnMessage=false}){
 return new Promise(resolve=>{let chunks=[],handshake=false,peer="",done=false,response=false;
  const socket=plain?net.connect({host:target,port}):tls.connect({host:target,port,servername:name,ca:trust?ca:undefined,rejectUnauthorized:true});
  const finish=code=>{if(done)return;done=true;clearTimeout(timer);socket.destroy();resolve({code,handshake,peer,data:Buffer.concat(chunks),response});};
  const timer=setTimeout(()=>finish("timeout"),6000);
  socket.on(plain?"connect":"secureConnect",()=>{handshake=true;if(!plain)peer=socket.getPeerCertificate().fingerprint256;if(data)socket.write(data);else socket.end();});
  socket.on("data",chunk=>{chunks.push(chunk);const b=Buffer.concat(chunks);if(b.length>8192)finish("oversize");else if(turnMessage&&b.length>=20&&b.length>=20+b.readUInt16BE(2)){response=true;socket.end();}});
  socket.on("error",()=>finish("error"));socket.on("close",()=>finish("closed"));
 });
}
const webReq=`GET /probe HTTP/1.1\r\nHost: ${site}\r\nX-Forwarded-For: 8.8.8.8\r\nConnection: close\r\n\r\n`;
async function web(){for(let i=0;i<15;i++){const r=await exchange({name:site,data:webReq});if(r.handshake&&r.data.length){check(r.peer===fingerprint("/fixture/app.crt")&&/^HTTP\/1\.1 200 /.test(r.data.toString())&&r.data.toString().includes("app-shape-ok"));return;}await sleep(250);}throw Error("app route unavailable");}
async function denied(target,port,name){const r=await exchange({target,port,name,data:webReq});check(!r.handshake&&r.data.length===0&&r.code!=="timeout");}
async function turnProof(generation){const id=randomBytes(12);for(let i=0;i<15;i++){const r=await exchange({name:turn,data:anonymousAllocate(id),turnMessage:true});if(r.handshake&&r.response){check(r.peer===fingerprint(`/fixture/turn-${generation}.crt`)&&r.code==="closed");const a=allocationResult(r.data,id);check(a&&!a.accepted&&[401,403].includes(a.code));return;}await sleep(250);}throw Error("TURN TLS unavailable");}
async function httpCheck(){const request=(host,path)=>new Promise((resolve,reject)=>{const r=http.request({hostname:"10.253.10.34",port:80,path,headers:{Host:host},method:"GET",timeout:3000},res=>{let body="";res.on("data",x=>{body+=x;if(body.length>4096)r.destroy(Error())});res.on("end",()=>resolve({status:res.statusCode,location:res.headers.location,body}));});r.on("error",reject);r.on("timeout",()=>r.destroy(Error()));r.end();});const a=await request(site,"/probe"),b=await request(turn,"/.well-known/acme-challenge/fixture-proof"),c=await request(turn,"/other");check([301,308].includes(a.status)&&a.location===`https://${site}/probe`&&b.status===200&&b.body==="synthetic-http01-proof\n"&&c.status===404);console.log("PASS exact HTTP app redirect and TURN challenge-only route");}
function adminToken(grant){const raw=fs.readFileSync("/fixture/keys.yaml","utf8"),m=/^fixture-shape: ([a-f0-9]{64})\n$/.exec(raw);check(m);const now=Math.floor(Date.now()/1000),part=Buffer.from(JSON.stringify({alg:"HS256",typ:"JWT"})).toString("base64url")+"."+Buffer.from(JSON.stringify({iss:"fixture-shape",nbf:now-1,exp:now+30,video:grant})).toString("base64url");return part+"."+createHmac("sha256",m[1]).update(part).digest("base64url");}
async function rpc(method,payload,grant){const r=await fetch("http://10.253.10.3:7880/twirp/livekit.RoomService/"+method,{method:"POST",headers:{authorization:"Bearer "+adminToken(grant),"content-type":"application/json"},body:JSON.stringify(payload),signal:AbortSignal.timeout(3000)});check(r.ok);return r.json();}
async function drain(){let rooms=await rpc("ListRooms",{}, {roomList:true});check(Array.isArray(rooms.rooms)&&rooms.rooms.length===0);const room="phara-"+"a".repeat(32),created=await rpc("CreateRoom",{name:room,maxParticipants:2},{room:room,roomCreate:true});check(created.name===room&&(created.max_participants??created.maxParticipants)===2);const list=await rpc("ListParticipants",{room},{room,roomAdmin:true});check(Array.isArray(list.participants)&&list.participants.length===0);await rpc("DeleteRoom",{room},{room,roomCreate:true});rooms=await rpc("ListRooms",{}, {roomList:true});check(Array.isArray(rooms.rooms)&&rooms.rooms.length===0);console.log("PASS private control API, exactly zero participants/rooms before controlled restart");}
async function mediaDeny(){await denied("10.253.10.10",5349,turn);const s=await exchange({target:"10.253.10.10",port:7880,name:site,data:webReq,plain:true});check(!s.handshake&&s.code!=="timeout");console.log("PASS media-network direct TURN/TLS without trusted PROXY and media-side signalling denied");}
let phase=process.argv[2];try{
 const status=fs.readFileSync("/proc/self/status","utf8");check(process.getuid()===10001&&process.getgid()===10001&&["CapInh","CapPrm","CapEff","CapBnd","CapAmb"].every(k=>new RegExp(`^${k}:\\s+0+$`,"m").test(status))&&/^NoNewPrivs:\s+1$/m.test(status));
 if(phase==="http"){await httpCheck();}
 else if(phase==="drain"){await drain();}
 else if(phase==="media-deny"){await mediaDeny();}
 else if(["before","outage","after"].includes(phase)){
  await web();
  if(phase==="outage"){await denied(host,443,turn);console.log("PASS app HTTPS unchanged while TURN backend stopped, no fallback");}
  else{await turnProof(phase==="before"?"v1":"v2");await denied(host,443,"wrong.fixture.invalid");await denied(host,443,"");const plain=await exchange({plain:true,data:webReq});check(plain.data.length===0&&plain.code!=="timeout");for(const name of [site,turn]){const r=await exchange({name,trust:false,data:webReq});check(!r.handshake&&r.data.length===0);}console.log(`PASS ${phase}: shared SNI app unchanged, exact TURN cert generation, denied anonymous TURN, unknown/no-SNI/plain/untrusted rejected, TLS closed for drain`);}
 }else throw Error();
}catch{console.error("Synthetic shaped fixture failed: "+(["before","outage","after","http","drain","media-deny"].includes(phase)?phase:"invalid-phase"));process.exitCode=1;}
