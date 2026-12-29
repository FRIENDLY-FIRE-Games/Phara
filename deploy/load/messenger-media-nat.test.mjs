import {test} from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import {verifyNatTopology} from "./messenger-media-nat-topology.mjs";
import {verifyNamespace} from "./messenger-media-netns.mjs";
import {fixtureCaddyConfig} from "./messenger-media-nat-sni-config.mjs";
const project="phara-media-ci-012345abcdef",cn=project+"_voice-control",mn=project+"_voice-media";
function fixture(){const id=n=>String(n).repeat(64),row=(n,service,networkMode,networks)=>({id:id(n),project,service,running:true,pid:100+n,privileged:false,networkMode,portBindings:{},ports:{},networks:Object.fromEntries(networks.map(([k,ip])=>[k,{IPAddress:ip}]))});
 const s=row(1,"livekit",cn,[[cn,"172.19.0.2"],[mn,"10.77.88.2"]]),g=row(2,"caddy",project+"_default",[[project+"_default","172.17.0.2"],[project+"_messenger-control","172.18.0.2"],[mn,"10.77.88.4"]]),m=row(3,"messenger",cn,[[project+"_messenger-control","172.18.0.3"],[project+"_messenger-data","172.20.0.2"],[cn,"172.19.0.3"]]),r=row(4,"nat-router",mn,[[mn,"10.77.88.3"]]),c=row(5,"nat-client","none",[["none",""]]);
 const net=(name,subnet,attached)=>({name:project+"_"+name,project,network:name,internal:true,driver:"bridge",subnets:[{Subnet:subnet}],containers:Object.fromEntries(attached.map(x=>[x.id,{IPv4Address:x.networks[project+"_"+name].IPAddress+"/"+subnet.split("/")[1]}]))});return[s,g,m,r,c,net("voice-control","172.19.0.0/16",[s,m]),net("voice-media","10.77.88.0/29",[s,g,r])];}
test("NAT fixture topology admits only exact labelled isolated router/client and no host ports",()=>{
 assert.deepEqual(verifyNatTopology(project,...fixture()),{sfu:101,router:104,client:105,sfuControl:"172.19.0.2"});
 for(const modify of [a=>a[3].privileged=true,a=>a[4].networkMode="host",a=>a[4].networks[cn]={IPAddress:"172.19.0.8"},a=>a[6].internal=false,a=>a[1].portBindings={"80/tcp":[{HostPort:"8080"}]},a=>a[0].networks[mn].IPAddress="10.77.88.7",a=>a[6].containers["a".repeat(64)]={IPv4Address:"10.77.88.5/29"}]){const a=fixture();modify(a);assert.throws(()=>verifyNatTopology(project,...a),/unexpected isolated NAT topology/);}
});
test("shared SNI variant verifies exact isolated mux, rejects host ports and extra networks",()=>{
 const a=fixture(),mux={id:"6".repeat(64),project,service:"nat-sni",running:true,pid:106,privileged:false,networkMode:mn,portBindings:{},ports:{},networks:{[mn]:{IPAddress:"10.77.88.5"}}};
 a[6].containers[mux.id]={IPv4Address:"10.77.88.5/29"};
 assert.deepEqual(verifyNatTopology(project,...a,mux),{sfu:101,router:104,client:105,sfuControl:"172.19.0.2",mux:106});
 assert.throws(()=>verifyNatTopology(project,...a),/unexpected isolated NAT topology/);
 for(const edit of [{networkMode:"host"},{pid:104},{portBindings:{"443/tcp":[{HostPort:"443"}]}},{networks:{[mn]:{IPAddress:"10.77.88.6"}}},{networks:{[mn]:{IPAddress:"10.77.88.5"},[cn]:{IPAddress:"172.19.0.4"}}}]) assert.throws(()=>verifyNatTopology(project,...a,{...mux,...edit}),/unexpected isolated NAT topology/);
});
test("SNI Caddy generator retains exact real gateway routes and credentials filtering",()=>{
 const original=fs.readFileSync(new URL("../Caddyfile.messenger",import.meta.url),"utf8").replace(/\r\n/g,"\n");
 const cfg=fixtureCaddyConfig(original);
 assert.ok(cfg.includes(original.substring(original.indexOf("{$PHARA_SITE} {")+"{$PHARA_SITE} {".length)));
 assert.match(cfg,/allow 10\.77\.88\.5\/32/);
 assert.match(cfg,/https:\/\/app\.fixture\.invalid/);
 assert.match(cfg,/import fixture_routes/g);
 assert.throws(()=>fixtureCaddyConfig("unrecognized"));
});
test("NAT unprivileged namespace verifies only one exact client address and no default route",()=>{
 const status="CapInh:\t0000\nCapPrm:\t0000\nCapEff:\t0000\nCapBnd:\t0000\nCapAmb:\t0000\nNoNewPrivs:\t1\n",base={nat:true,uid:1001,gid:1001,expectedUid:1001,expectedGid:1001,namespace:"net:[22]",hostNamespace:"net:[21]",expectedNamespace:"net:[22]",status,interfaces:{lo:[{family:"IPv4",address:"127.0.0.1",internal:true}],veth:[{family:"IPv4",address:"198.18.0.2",internal:false}]},expectedAddresses:["198.18.0.2"],routes4:[],routes6:[],natRoutes4:[{dst:"198.18.0.0/30",dev:"veth",scope:"link"}],natRoutes6:[]};
 verifyNamespace(base);for(const edit of [{routes4:[{}]},{natRoutes4:[{dst:"192.168.0.0/16"}]},{namespace:"net:[21]"},{expectedAddresses:["192.168.1.1"]},{status:status.replace("CapEff:\t0000","CapEff:\t0001")}])assert.throws(()=>verifyNamespace({...base,...edit}),/unexpected isolated voice namespace/);
});
test("fixture-only config advertises synthetic IP, exact TURN private peer and no public host ports",()=>{
 const yaml=fs.readFileSync(new URL("./messenger-media-nat.livekit.yaml",import.meta.url),"utf8"),overlay=fs.readFileSync(new URL("./messenger-media-nat.overlay.yaml",import.meta.url),"utf8"),setup=fs.readFileSync(new URL("./messenger-media-nat-setup.sh",import.meta.url),"utf8");
 assert.match(yaml,/node_ip: 198\.18\.0\.1/);assert.match(yaml,/^  allow_restricted_peer_cidrs: \[198\.18\.0\.1\/32\]$/m);assert.doesNotMatch(yaml,/allow_restricted_peer_cidrs:.*10\.77\.88\.2/);assert.match(yaml,/tls_port: 5349/);assert.match(yaml,/domain: turn\.fixture\.invalid/);assert.match(overlay,/ports: !reset \[\]/);assert.match(overlay,/network_mode: none/);assert.match(setup,/nat_router_run \/usr\/sbin\/sysctl -q -w net\.ipv4\.ip_forward=1/);assert.doesNotMatch(setup,/sudo -n \/usr\/sbin\/iptables/);
});
