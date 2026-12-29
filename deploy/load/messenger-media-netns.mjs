import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import http from "node:http";
import {spawn,spawnSync} from "node:child_process";
import {fileURLToPath} from "node:url";
import {privateIPv4} from "./messenger-media-topology.mjs";
const requireOK=condition=>{if(!condition)throw Error("unexpected isolated voice namespace");};
const same=(a,b)=>a.length===b.length&&a.slice().sort().every((v,i)=>v===b.slice().sort()[i]);
export function verifyNamespace(snapshot){
 const {uid,gid,expectedUid,expectedGid,namespace,hostNamespace,expectedNamespace,status,interfaces,expectedAddresses,routes4,routes6,nat=false,natRoutes4=[],natRoutes6=[]}=snapshot;
 requireOK(Number.isInteger(uid)&&uid>0&&uid===expectedUid&&Number.isInteger(gid)&&gid>0&&gid===expectedGid);
 requireOK(/^net:\[\d+\]$/.test(namespace)&&/^net:\[\d+\]$/.test(hostNamespace)&&namespace===expectedNamespace&&namespace!==hostNamespace);
 for(const key of ["CapInh","CapPrm","CapEff","CapBnd","CapAmb"])requireOK(new RegExp("^"+key+":\\s+0+$","m").test(status));
 requireOK(/^NoNewPrivs:\s+1$/m.test(status)&&Array.isArray(routes4)&&routes4.length===0&&Array.isArray(routes6)&&routes6.length===0);
 requireOK(Array.isArray(expectedAddresses)&&expectedAddresses.length===(nat?1:2)&&new Set(expectedAddresses).size===expectedAddresses.length&&expectedAddresses.every(ip=>nat?ip==="198.18.0.2":privateIPv4(ip)));
 const addresses=[],names=Object.keys(interfaces||{});
 requireOK(names.length===(nat?2:3)&&names.includes("lo"));
 for(const name of names){
  const values=interfaces[name];requireOK(Array.isArray(values)&&values.length>0);
  const ipv4=values.filter(x=>x.family==="IPv4");
  if(name==="lo")requireOK(ipv4.length===1&&ipv4[0].address==="127.0.0.1"&&ipv4[0].internal===true);
  else{
   requireOK(ipv4.length===1&&ipv4[0].internal===false&&expectedAddresses.includes(ipv4[0].address));
   addresses.push(ipv4[0].address);
  }
  for(const entry of values)requireOK(entry.family==="IPv4"||entry.family==="IPv6"&&(name==="lo"?entry.address==="::1":/^fe80:/i.test(entry.address)));
 }
 requireOK(same(addresses,expectedAddresses));
 if(nat){const iface=names.find(name=>name!=="lo");requireOK(Array.isArray(natRoutes4)&&natRoutes4.length===1&&natRoutes4[0].dst==="198.18.0.0/30"&&natRoutes4[0].dev===iface&&natRoutes4[0].scope==="link"&&Array.isArray(natRoutes6)&&natRoutes6.every(route=>route.dst==="fe80::/64"&&route.dev===iface));}

}
function defaultRoutes(version,all=false){
 const result=spawnSync("ip",["-j",version,"route","show",...(all?[]:["default"])],{encoding:"utf8",timeout:2000,maxBuffer:16384});
 requireOK(result.status===0);return JSON.parse(result.stdout);
}
function readiness(){
 return new Promise((resolve,reject)=>{
  const request=http.get("http://127.0.0.1:19081/readyz",{agent:false,timeout:3000},response=>{
   let text="";response.on("data",chunk=>{text+=chunk;if(text.length>32){response.destroy();reject(Error());}});
   response.on("end",()=>response.statusCode===200&&text==="ready\n"?resolve():reject(Error()));
   response.on("error",()=>reject(Error()));
  });
  request.on("timeout",()=>request.destroy(Error()));request.on("error",()=>reject(Error()));
 });
}
// Loopback-only TCP bridge to a single previously verified Caddy IP:80.
// Never resolves DNS, forwards elsewhere, alters HTTP headers or records bytes.
export function makeBridge(target,port=19081,connect=net.createConnection){requireOK(privateIPv4(target));return fixedBridge(target,80,port,connect);}
function fixedBridge(target,targetPort,port,connect){
 const sockets=new Set();
 const server=net.createServer(client=>{
  sockets.add(client);const upstream=connect({host:target,port:targetPort,family:4});sockets.add(upstream);
  const stop=()=>{client.destroy();upstream.destroy();};
  client.on("error",stop);upstream.on("error",stop);client.on("close",()=>{sockets.delete(client);upstream.destroy();});upstream.on("close",()=>{sockets.delete(upstream);client.destroy();});
  client.pipe(upstream);upstream.pipe(client);
 });
 return {address:()=>server.address(),start:()=>new Promise((resolve,reject)=>{server.once("error",reject);server.listen(port,"127.0.0.1",resolve);}),
  close:()=>new Promise(resolve=>{for(const socket of sockets)socket.destroy();if(server.listening)server.close(resolve);else resolve();})};
}
async function main(){
 requireOK(process.platform==="linux"&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.PHARA_MEDIA_COMPOSE_FIXTURE==="1");
 const expectedAddresses=(process.env.PHARA_MEDIA_NETNS_IPS||"").split(" "),target=process.env.PHARA_MEDIA_CADDY_IP,natMode=process.env.PHARA_MEDIA_NAT_MODE||"",nat=natMode!=="";
 requireOK(!nat||["direct","udp","tls"].includes(natMode));
 const sni=process.env.PHARA_MEDIA_NAT_SNI||"0";requireOK(sni==="0"||sni==="1"&&natMode==="tls");
 verifyNamespace({uid:process.getuid(),gid:process.getgid(),expectedUid:Number(process.env.PHARA_MEDIA_NETNS_UID),expectedGid:Number(process.env.PHARA_MEDIA_NETNS_GID),
  namespace:fs.readlinkSync("/proc/self/ns/net"),hostNamespace:process.env.PHARA_MEDIA_HOST_NETNS,expectedNamespace:process.env.PHARA_MEDIA_EXPECTED_NETNS,
  status:fs.readFileSync("/proc/self/status","utf8"),interfaces:os.networkInterfaces(),expectedAddresses,routes4:defaultRoutes("-4"),routes6:defaultRoutes("-6"),nat,natRoutes4:nat?defaultRoutes("-4",true):[],natRoutes6:nat?defaultRoutes("-6",true):[]});
 requireOK((nat?target==="198.18.0.1":privateIPv4(target))&&!expectedAddresses.includes(target));
 if(nat){const home=process.env.PHARA_MEDIA_NAT_HOME;requireOK(typeof home==="string"&&/^\/tmp\/phara-media-ci\.[A-Za-z0-9]{8}\/browser-home$/.test(home)&&fs.statSync(home).uid===process.getuid());process.env.HOME=home;process.env.XDG_CONFIG_HOME=home+"/.config";process.env.XDG_DATA_HOME=home+"/.local/share";}
 for(const key of ["PHARA_MEDIA_NETNS_IPS","PHARA_MEDIA_CADDY_IP","PHARA_MEDIA_NETNS_UID","PHARA_MEDIA_NETNS_GID","PHARA_MEDIA_HOST_NETNS","PHARA_MEDIA_EXPECTED_NETNS"])delete process.env[key];
 const bridge=nat?fixedBridge("198.18.0.1",19081,19081,net.createConnection):makeBridge(target);let child,interrupted=false;
 const interrupt=()=>{interrupted=true;child?.kill("SIGTERM");void bridge.close();};
 process.once("SIGTERM",interrupt);process.once("SIGINT",interrupt);
 const run=script=>new Promise((resolve,reject)=>{
  if(interrupted){reject(Error());return;}
  child=spawn(process.execPath,[fileURLToPath(new URL(script,import.meta.url))],{stdio:"inherit"});
  child.on("error",()=>reject(Error()));child.on("exit",code=>{child=undefined;code===0?resolve():reject(Error());});
 });
 try{
  await bridge.start();await readiness();console.log(nat?"PASS isolated NAT client namespace: exact interface, no default route, zero capabilities, real gateway via DNAT":"PASS isolated SFU namespace: exact interfaces, no default route, no capabilities, real gateway readiness");
  await run("./messenger-turn-deny.mjs");if(nat)await run("./messenger-media-nat-tls-deny.mjs");if(sni==="1")await run("./messenger-media-nat-sni-probe.mjs");await run("./messenger-media-gateway.mjs");
 }finally{if(child)child.kill("SIGTERM");await bridge.close();}
}
if(process.argv[1]===fileURLToPath(import.meta.url))main().catch(()=>{console.error("Isolated voice namespace or synthetic media test failed");process.exitCode=1;});
