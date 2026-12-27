import {test} from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import net from "node:net";
import {verifyTopology} from "./messenger-media-topology.mjs";
import {verifyNamespace,makeBridge} from "./messenger-media-netns.mjs";

const project="phara-media-ci-abcdef012345",control=project+"_voice-control",media=project+"_voice-media";
function fixtures(){
 const container=(id,service,networkMode,networks)=>({id:id.repeat(64),project,service,running:true,pid:999,privileged:false,networkMode,portBindings:{},ports:{"7880/tcp":null},networks:Object.fromEntries(networks.map(([name,IPAddress])=>[name,{IPAddress}]))});
 const sfu=container("a","livekit",control,[[control,"172.21.1.2"],[media,"172.22.1.2"]]);
 const gateway=container("b","caddy",project+"_default",[[project+"_default","172.20.1.2"],[project+"_messenger-control","172.23.1.2"],[media,"172.22.1.3"]]);
 const messenger=container("c","messenger",project+"_messenger-control",[[project+"_messenger-control","172.23.1.3"],[project+"_messenger-data","172.24.1.3"],[control,"172.21.1.3"]]);
 const network=(name,c1,c2,Subnet)=>({project,network:name,name:project+"_"+name,internal:true,driver:"bridge",subnets:[{Subnet}],containers:Object.fromEntries([c1,c2].map(c=>[c.id,{IPv4Address:c.networks[project+"_"+name].IPAddress+"/24"}]))});
 return [sfu,gateway,messenger,network("voice-control",sfu,messenger,"172.21.1.0/24"),network("voice-media",sfu,gateway,"172.22.1.0/24")];
}
test("exact isolated network topology, own labels, SFU no port bindings",()=>{
 assert.deepEqual(verifyTopology(project,...fixtures()),{pid:999,target:"172.22.1.3",addresses:["172.21.1.2","172.22.1.2"]});
 for(const mutate of [
  a=>a[0].networkMode="host",a=>a[0].portBindings={"7882/udp":[{HostIp:"127.0.0.1",HostPort:"7882"}]},
  a=>a[0].ports={"7880/tcp":[{HostIp:"0.0.0.0"}]},a=>a[0].privileged=true,a=>a[0].networks.extra={},
  a=>a[3].internal=false,a=>a[4].driver="host",a=>a[4].containers["d".repeat(64)]={},
  a=>a[1].project="other",a=>a[4].subnets=[{Subnet:"8.8.8.0/24"}],a=>a[4].containers[a[1].id].IPv4Address="172.22.2.3/24"
 ]){
  const a=fixtures();mutate(a);assert.throws(()=>verifyTopology(project,...a),/unexpected isolated/);
 }
});
function namespace(){
 return {uid:1001,gid:1001,expectedUid:1001,expectedGid:1001,namespace:"net:[200]",hostNamespace:"net:[100]",expectedNamespace:"net:[200]",
  status:"CapInh:\t0000\nCapPrm:\t0000\nCapEff:\t0000\nCapBnd:\t0000\nCapAmb:\t0000\nNoNewPrivs:\t1\n",
  interfaces:{lo:[{family:"IPv4",address:"127.0.0.1",internal:true},{family:"IPv6",address:"::1",internal:true}],eth0:[{family:"IPv4",address:"172.21.1.2",internal:false}],eth1:[{family:"IPv4",address:"172.22.1.2",internal:false}]},
  expectedAddresses:["172.21.1.2","172.22.1.2"],routes4:[],routes6:[]};
}
test("namespace requires exact verified addresses, no host/default route/capabilities",()=>{
 verifyNamespace(namespace());
 for(const mutate of [
  s=>s.uid=0,s=>s.gid=0,s=>s.namespace=s.hostNamespace,s=>s.namespace="net:[300]",
  s=>s.status=s.status.replace("CapEff:\t0000","CapEff:\t0001"),s=>s.status=s.status.replace("NoNewPrivs:\t1","NoNewPrivs:\t0"),
  s=>s.routes4=[{}],s=>s.routes6=[{}],s=>s.interfaces.eth2=[],s=>s.interfaces.eth1[0].address="8.8.8.8",
  s=>s.interfaces.eth1.push({family:"IPv6",address:"2001:4860::1",internal:false})
 ]){
  const s=namespace();mutate(s);assert.throws(()=>verifyNamespace(s),/unexpected isolated/);
 }
});
test("only fixture overlay allows exact loopback TURN; full matrix stays unchanged",()=>{
 const overlay=fs.readFileSync("compose.voice-spike.yaml","utf8"),config=fs.readFileSync("deploy/livekit-voice-spike.example.yaml","utf8"),workflow=fs.readFileSync(".github/workflows/voice-media.yml","utf8");
 assert.match(overlay,/voice-media:\s*\n\s*driver: bridge\s*\n\s*internal: true/);
 assert.doesNotMatch(overlay,/^\s*ports:/m);assert.match(overlay,/cpus: 2\.0/);assert.match(overlay,/mem_limit: 512m/);
 assert.match(config,/node_ip: 127\.0\.0\.1/);assert.match(config,/enable_loopback_candidate: true/);assert.match(config,/includes: \[127\.0\.0\.1\/32\]/);
 assert.match(config,/bind_addresses: \[127\.0\.0\.1\]/);assert.match(config,/allow_restricted_peer_cidrs: \[127\.0\.0\.1\/32\]/);assert.match(config,/max_participants: 8/);
 assert.match(workflow,/fixture: direct-audio\s+peers: 2/);assert.match(workflow,/fixture: relay-audio\s+peers: 2/);assert.match(workflow,/fixture: eight-peer-av\s+peers: 8/);
});

test("fixed bridge forwards exact HTTP bytes only to reviewed target (synthetic local connector)",async()=>{
 const target="172.22.1.3",server=http.createServer((request,response)=>{assert.equal(request.headers.host,"127.0.0.1:19081");assert.equal(request.url,"/readyz");response.end("ready\n");});
 await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));let connections=0;
 const bridge=makeBridge(target,0,options=>{assert.deepEqual(options,{host:target,port:80,family:4});connections++;return net.createConnection({host:"127.0.0.1",port:server.address().port});});
 try{
  await bridge.start();assert.equal(bridge.address().address,"127.0.0.1");
  const text=await new Promise((resolve,reject)=>{http.get({host:"127.0.0.1",port:bridge.address().port,path:"/readyz",headers:{Host:"127.0.0.1:19081"},agent:false},res=>{let s="";res.on("data",chunk=>s+=chunk);res.on("end",()=>resolve(s));}).on("error",reject);});
  assert.equal(text,"ready\n");assert.equal(connections,1);
  assert.throws(()=>makeBridge("8.8.8.8"),/unexpected isolated/);
 }finally{await bridge.close();await new Promise(resolve=>server.close(resolve));}
});
