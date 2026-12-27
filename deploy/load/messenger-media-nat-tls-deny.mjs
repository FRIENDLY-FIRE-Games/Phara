import fs from "node:fs";
import tls from "node:tls";
import {randomBytes} from "node:crypto";
import {anonymousAllocate,allocationResult} from "./messenger-media-metrics.mjs";
if(process.platform!=="linux"||process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted"||process.env.PHARA_MEDIA_COMPOSE_FIXTURE!=="1"||!["direct","udp","tls"].includes(process.env.PHARA_MEDIA_NAT_MODE))throw Error("isolated NAT fixture required");
const file=process.env.PHARA_MEDIA_NAT_CA;if(!/^\/tmp\/phara-media-ci\.[A-Za-z0-9]{8}\/ca\.crt$/.test(file||"")||fs.lstatSync(file).isSymbolicLink()||fs.statSync(file).size>16384)throw Error("invalid fixture CA");
const ca=fs.readFileSync(file),id=randomBytes(12);
function negotiate(useCA){return new Promise(resolve=>{
 let done=false,buffer=Buffer.alloc(0);const socket=tls.connect({host:"198.18.0.1",port:443,servername:"turn.fixture.invalid",rejectUnauthorized:true,...(useCA?{ca}: {})});
 const finish=result=>{if(done)return;done=true;clearTimeout(timer);socket.destroy();resolve(result);};const timer=setTimeout(()=>finish({category:"timeout"}),3000);
 socket.on("secureConnect",()=>{if(!socket.authorized||!useCA){finish({category:"unexpected-tls-acceptance"});return;}socket.write(anonymousAllocate(id));});
 socket.on("data",data=>{buffer=Buffer.concat([buffer,data]);if(buffer.length>2048){finish({category:"invalid-turn-response"});return;}if(buffer.length<20)return;const length=20+buffer.readUInt16BE(2);if(buffer.length<length)return;const result=allocationResult(buffer.subarray(0,length),id);finish(result?{category:"turn-result",...result}:{category:"invalid-turn-response"});});
 socket.on("error",error=>finish({category:!useCA&&["SELF_SIGNED_CERT_IN_CHAIN","UNABLE_TO_VERIFY_LEAF_SIGNATURE","UNABLE_TO_GET_ISSUER_CERT_LOCALLY"].includes(error.code)?"untrusted-ca-denied":"tls-error"}));
 socket.on("close",()=>finish({category:"closed"}));
});}
const negative=await negotiate(false),positive=await negotiate(true);
if(negative.category!=="untrusted-ca-denied"||positive.category!=="turn-result"||positive.accepted!==false||![401,403].includes(positive.code))throw Error("isolated TLS/TURN proof failed");
console.log("PASS isolated TURN/TLS trusted fixture CA, untrusted chain refused, unauthenticated allocation denied, code="+positive.code);
