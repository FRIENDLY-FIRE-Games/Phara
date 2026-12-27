/** Verify exact synthetic Docker topology from selected inspect fields only.
 * No environment, credentials, raw inspect output or unrelated containers. */
import net from "node:net";
import {fileURLToPath} from "node:url";
const requireOK=(condition)=>{if(!condition)throw Error("unexpected isolated voice fixture topology");};
const isID=value=>typeof value==="string"&&/^[0-9a-f]{64}$/.test(value);
export const privateIPv4=value=>net.isIPv4(value)&&(/^(?:10\.|192\.168\.|172\.(?:1[6-9]|2[0-9]|3[01])\.)/.test(value));
const same=(values,expected)=>Array.isArray(values)&&values.length===expected.length&&values.slice().sort().every((value,i)=>value===expected.slice().sort()[i]);
const keys=value=>Object.keys(value||{});
function verifyContainer(container,project,service,networks){
 requireOK(isID(container?.id)&&container.project===project&&container.service===service&&container.running===true&&container.privileged===false);
 requireOK(same(keys(container.networks),networks));
}
function subnet(value){
 const [address,bits,extra]=String(value).split("/"),prefix=Number(bits),minimum=address.startsWith("10.")?8:address.startsWith("172.")?12:16;
 requireOK(extra===undefined&&privateIPv4(address)&&Number.isInteger(prefix)&&prefix>=minimum&&prefix<=30);
 const number=ip=>ip.split(".").reduce((n,part)=>(n*256+Number(part))>>>0,0),mask=(0xffffffff<<(32-prefix))>>>0,base=number(address)&mask;
 return {prefix,contains:ip=>privateIPv4(ip)&&(number(ip)&mask)===base};
}
function verifyNetwork(network,project,name,containers){
 requireOK(network?.project===project&&network.network===name&&network.name===project+"_"+name&&network.internal===true&&network.driver==="bridge");
 requireOK(same(keys(network.containers),containers.map(x=>x.id)));
 requireOK(Array.isArray(network.subnets)&&network.subnets.length===1);const range=subnet(network.subnets[0]?.Subnet);
 for(const container of containers){
  const address=network.containers[container.id]?.IPv4Address;
  requireOK(typeof address==="string"&&privateIPv4(address.split("/")[0])&&address.split("/").length===2);
  const [ip,prefix]=address.split("/");requireOK(range.contains(ip)&&Number(prefix)===range.prefix&&container.networks[network.name]?.IPAddress===ip);
 }
}
export function verifyTopology(project,sfu,gateway,messenger,control,media){
 requireOK(/^phara-media-ci-[0-9a-f]{12}$/.test(project));
 const controlName=project+"_voice-control",mediaName=project+"_voice-media";
 verifyContainer(sfu,project,"livekit",[controlName,mediaName]);
 verifyContainer(gateway,project,"caddy",[project+"_default",project+"_messenger-control",mediaName]);
 verifyContainer(messenger,project,"messenger",[project+"_messenger-control",project+"_messenger-data",controlName]);
 requireOK(new Set([sfu.id,gateway.id,messenger.id]).size===3&&Number.isInteger(sfu.pid)&&sfu.pid>1);
 requireOK([controlName,mediaName].includes(sfu.networkMode)&&keys(sfu.portBindings).length===0&&Object.values(sfu.ports||{}).every(v=>v===null||Array.isArray(v)&&v.length===0));
 verifyNetwork(control,project,"voice-control",[sfu,messenger]);
 verifyNetwork(media,project,"voice-media",[sfu,gateway]);
 const target=gateway.networks[mediaName].IPAddress,addresses=[sfu.networks[controlName].IPAddress,sfu.networks[mediaName].IPAddress];
 requireOK(new Set([target,...addresses]).size===3);
 return {pid:sfu.pid,target,addresses};
}
if(process.argv[1]===fileURLToPath(import.meta.url)){
 try{
  let input="";for await(const chunk of process.stdin){input+=chunk;if(input.length>262144)throw Error();}
  const lines=input.trim().split("\n");requireOK(lines.length===5);
  const result=verifyTopology(process.argv[2],...lines.map(line=>JSON.parse(line)));
  // Internal handoff consumed by shell read, never printed in CI.
  process.stdout.write([result.pid,result.target,...result.addresses].join(" ")+"\n");
 }catch{console.error("Refusing unexpected isolated voice fixture topology");process.exitCode=1;}
}
