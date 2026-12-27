import {fileURLToPath} from "node:url";
import {privateIPv4} from "./messenger-media-topology.mjs";
const ok=v=>{if(!v)throw Error("unexpected isolated NAT topology");};
const keys=x=>Object.keys(x||{}),same=(a,b)=>a.length===b.length&&a.slice().sort().every((v,i)=>v===b.slice().sort()[i]);
const noPorts=x=>keys(x.portBindings).length===0&&Object.values(x.ports||{}).every(v=>v===null||Array.isArray(v)&&v.length===0);
export function verifyNatTopology(project,sfu,gateway,messenger,router,client,control,media){
 ok(/^phara-media-ci-[0-9a-f]{12}$/.test(project));const cn=project+"_voice-control",mn=project+"_voice-media";
 const rows=[[sfu,"livekit",[cn,mn]],[gateway,"caddy",[project+"_default",project+"_messenger-control",mn]],[messenger,"messenger",[project+"_messenger-control",project+"_messenger-data",cn]],[router,"nat-router",[mn]],[client,"nat-client",["none"]]];
 for(const [x,service,networks] of rows){ok(/^[a-f0-9]{64}$/.test(x?.id)&&x.project===project&&x.service===service&&x.running===true&&x.privileged===false&&Number.isInteger(x.pid)&&x.pid>1&&noPorts(x));ok(same(keys(x.networks),networks));}
 ok(new Set(rows.map(([x])=>x.id)).size===5&&new Set(rows.map(([x])=>x.pid)).size===5&&client.networkMode==="none"&&router.networkMode===mn&&[cn,mn].includes(sfu.networkMode));
 for(const [n,name,attached] of [[control,"voice-control",[sfu,messenger]],[media,"voice-media",[sfu,gateway,router]]]){ok(n?.name===project+"_"+name&&n.project===project&&n.network===name&&n.internal===true&&n.driver==="bridge"&&same(keys(n.containers),attached.map(x=>x.id))&&Array.isArray(n.subnets)&&n.subnets.length===1);for(const x of attached){const address=n.containers[x.id]?.IPv4Address;ok(typeof address==="string"&&privateIPv4(address.split("/")[0])&&x.networks[n.name]?.IPAddress===address.split("/")[0]);}}
 ok(media.subnets[0].Subnet==="10.77.88.0/29");for(const [x,ip] of [[sfu,"10.77.88.2"],[router,"10.77.88.3"],[gateway,"10.77.88.4"]])ok(x.networks[mn].IPAddress===ip&&media.containers[x.id].IPv4Address===ip+"/29");
 return{sfu:sfu.pid,router:router.pid,client:client.pid,sfuControl:sfu.networks[cn].IPAddress};
}
if(process.argv[1]===fileURLToPath(import.meta.url)){try{let input="";for await(const chunk of process.stdin){input+=chunk;if(input.length>262144)throw Error();}const lines=input.trim().split("\n");ok(lines.length===7);const result=verifyNatTopology(process.argv[2],...lines.map(x=>JSON.parse(x)));process.stdout.write([result.sfu,result.router,result.client,result.sfuControl].join(" ")+"\n");}catch{console.error("Refusing unexpected isolated NAT fixture topology");process.exitCode=1;}}
