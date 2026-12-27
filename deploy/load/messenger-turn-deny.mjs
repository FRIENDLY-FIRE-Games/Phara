import dgram from "node:dgram";
import {randomBytes} from "node:crypto";
import {anonymousAllocate,allocationResult} from "./messenger-media-metrics.mjs";
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_MEDIA_COMPOSE_FIXTURE!=="1"||process.env.PHARA_MEDIA_TEST_URL!=="http://127.0.0.1:19081")throw Error("isolated media fixture required");
const nat=process.env.PHARA_MEDIA_NAT_MODE||"";if(nat&&!["direct","udp","tls"].includes(nat))throw Error("invalid NAT fixture");const target=nat?"198.18.0.1":"127.0.0.1";
const id=randomBytes(12),socket=dgram.createSocket("udp4"),packet=anonymousAllocate(id);
try{
 const outcome=await new Promise((resolve,reject)=>{
  const timer=setTimeout(()=>reject(Error("loopback TURN allocation response timeout")),3000);
  socket.on("error",()=>{clearTimeout(timer);reject(Error("loopback TURN socket failure"));});
  socket.on("message",(data,remote)=>{if(remote.address!==target||remote.port!==3478)return;const parsed=allocationResult(data,id);if(!parsed)return;clearTimeout(timer);resolve(parsed);});
  socket.send(packet,3478,target,err=>{if(err){clearTimeout(timer);reject(Error("loopback TURN send failure"));}});
 });
 if(outcome.accepted||![401,403].includes(outcome.code))throw Error("anonymous TURN allocate not explicitly denied");
 console.log("PASS isolated TURN/UDP denies unauthenticated allocation, code="+outcome.code);
}finally{socket.close();}
