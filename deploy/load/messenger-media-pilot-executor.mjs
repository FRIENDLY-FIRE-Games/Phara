// Actual disposable hosted fixture adapter. Never imported by production.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {createHash} from "node:crypto";
import {spawnSync} from "node:child_process";
import {executeFixturePilot,plan} from "./messenger-media-pilot-executor-core.mjs";
const args=process.argv.slice(2);
if(args.length===1&&args[0]==="--check"){console.log(JSON.stringify(plan));process.exit(0);}
assert.deepEqual(args,["--fixture-run"]);
const fixture=process.env.PHARA_INGRESS_FIXTURE,project=process.env.PHARA_PILOT_PROJECT;
assert.equal(process.platform,"linux");
assert.equal(process.env.GITHUB_ACTIONS,"true");assert.equal(process.env.RUNNER_ENVIRONMENT,"github-hosted");
assert.match(fixture||"",/^\/tmp\/phara-pilot-ci\.[A-Za-z0-9]{8}$/);
assert.match(project||"",/^phara-pilot-ci-[a-f0-9]{12}$/);
assert.ok(fs.lstatSync(fixture).isDirectory()&&!fs.lstatSync(fixture).isSymbolicLink());
assert.equal(fs.realpathSync(fixture),fixture);assert.equal(fs.statSync(fixture).uid,process.getuid());
assert.equal(fs.realpathSync("/proc/self/fd/9"),fixture+"/lock");
assert.ok(!process.env.DOCKER_HOST||process.env.DOCKER_HOST==="unix:///var/run/docker.sock");
assert.ok(!process.env.DOCKER_CONTEXT||process.env.DOCKER_CONTEXT==="default");
const here=path.dirname(fileURLToPath(import.meta.url)),root=path.resolve(here,"../..");
const composeFiles=["messenger-media-ingress.compose.yaml","messenger-media-pilot-executor.common.yaml"].map(file=>path.join(here,file));
const baselineFiles=[...composeFiles,path.join(here,"messenger-media-pilot-executor.baseline.yaml")];
const digest=file=>createHash("sha256").update(fs.readFileSync(file)).digest("hex");
const configPath=fixture+"/Caddyfile",originalPath=fixture+"/original.Caddyfile",pilotPath=fixture+"/pilot.Caddyfile";
for(const f of [configPath,originalPath,pilotPath]){const st=fs.lstatSync(f);assert.ok(st.isFile()&&!st.isSymbolicLink()&&st.uid===process.getuid());}
const originalSHA=digest(originalPath),pilotSHA=digest(pilotPath);
assert.notEqual(originalSHA,pilotSHA);
const markerNames=[".voice-pilot.transition",".voice-pilot.enabled",".voice-pilot.rollback"];
const markerPath=name=>{assert.ok(markerNames.includes(name));return fixture+"/"+name;};
const hasMarker=name=>{try{fs.lstatSync(markerPath(name));return true;}catch(error){if(error.code==="ENOENT")return false;throw error;}};
function createMarker(name){fs.writeFileSync(markerPath(name),"fixture-v1\n",{flag:"wx",mode:0o600});}
function verifyMarker(name){const f=markerPath(name),st=fs.lstatSync(f);assert.ok(st.isFile()&&!st.isSymbolicLink()&&st.uid===process.getuid()&&(st.mode&0o777)===0o600);assert.equal(fs.readFileSync(f,"utf8"),"fixture-v1\n");}
function fixedConfig(source,expectedBefore) {
  assert.ok([originalPath,pilotPath].includes(source));assert.ok(expectedBefore.includes(digest(configPath)));
  const temp=fixture+"/config.next";
  const fd=fs.openSync(temp,"wx",0o444);
  // The runner umask is deliberately 077; open's mode alone becomes 0400.
  // Caddy has no DAC override capability and its uid is not the runner uid.
  // Explicit read-only synthetic mount mode is needed, never broader write access.
  try{fs.writeFileSync(fd,fs.readFileSync(source));fs.fchmodSync(fd,0o444);fs.fsyncSync(fd);}finally{fs.closeSync(fd);}
  fs.renameSync(temp,configPath);
  assert.equal(fs.statSync(configPath).mode&0o777,0o444);
}
const images={
 mux:"haproxy:3.2.31-alpine@sha256:8599e41b8a250dbec0e12c70f3a824cd3e447354aacc0083c27cfbec8cd0bcf5",
 gateway:"caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0",
 turn:"livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c",
 probe:"node:24.13.0-alpine@sha256:cd6fb7efa6490f039f3471a189214d5f548c11df1ff9e5b181aa49e22c14383e"
};
function docker(command,{quiet=true}={}) {
  const result=spawnSync("docker",["--context","default",...command],{cwd:root,encoding:"utf8",timeout:120000,maxBuffer:2*1024*1024,
     env:{PATH:process.env.PATH,HOME:process.env.HOME,PHARA_INGRESS_FIXTURE:fixture}});
  if(result.status!==0){
    const stderr=(result.stderr||"").toLowerCase();
    const categories=["address already in use","port is already allocated","invalid endpoint settings","network not found","permission denied","no such container","failed to create","failed to start","conflict","not running"];
    const category=categories.find(value=>stderr.includes(value))||"unclassified";
    console.log("PILOT_FIXTURE_DOCKER_FAILURE "+category);
    throw Error("isolated-fixture-command-failed");
  }
  if(!quiet&&result.stdout)process.stdout.write(result.stdout);
  return result.stdout.trim();
}
function compose(base,command,options) {
  return docker(["compose","--env-file","/dev/null","--project-directory",root,"--project-name",project,
    ...(base?baselineFiles:composeFiles).flatMap(f=>["-f",f]),...command],options);
}
function sorted(values){return [...values].sort();}
function verifyCompose(base){
  const c=JSON.parse(compose(base,["config","--format","json"]));
  assert.equal(c.name,project);assert.deepEqual(sorted(Object.keys(c.services)),sorted(Object.keys(images)));
  assert.deepEqual(sorted(Object.keys(c.networks)),["front","gateway","turn"]);
  for(const [name,n] of Object.entries(c.networks))assert.ok(n.internal===true&&!n.external&&n.name===project+"_"+name);
  assert.deepEqual(sorted(Object.keys(c.volumes)),["gateway-config","gateway-data"]);
  for(const [name,v] of Object.entries(c.volumes))assert.ok(!v.external&&v.name===project+"_"+name);
  for(const [name,s] of Object.entries(c.services)){
    assert.equal(s.image,images[name]);assert.ok(!s.ports?.length&&!s.privileged&&!s.network_mode&&!s.devices?.length&&!s.cap_add?.length&&s.pid!=="host"&&s.ipc!=="host");
    assert.ok(s.cap_drop.includes("ALL")&&s.security_opt.includes("no-new-privileges:true"));
    for(const v of s.volumes||[]){
      if(v.type==="bind")assert.ok(v.source.startsWith(fixture+"/")&&path.dirname(v.source)===fixture&&v.read_only);
      else assert.ok(v.type==="volume"&&name==="gateway"&&["gateway-data","gateway-config"].includes(v.source));
    }
  }
  const front=base?{"front":"10.77.89.2"}:{"gateway":"10.77.90.3"};
    const expected={gateway:front,mux:{front:"10.77.89.2",gateway:"10.77.90.2",turn:"10.77.91.2"},turn:{turn:"10.77.91.3"},probe:{front:"10.77.89.3"}};
  for(const [name,networks] of Object.entries(expected))assert.deepEqual(Object.fromEntries(Object.entries(c.services[name].networks).map(([key,value])=>[key,value.ipv4_address])),networks);
}
function checkConfig(image,config,command,cert=false){
  const mounts=["-v",config+":/fixture/Caddyfile:ro"];
  if(cert)mounts.push("-v",fixture+"/app.crt:/fixture/app.crt:ro","-v",fixture+"/app.key:/fixture/app.key:ro");
  else mounts.splice(1,1,config+":/fixture/haproxy.cfg:ro");
  docker(["run","--rm","--label","com.docker.compose.project="+project,"--label","com.docker.compose.service=fixture-validator","--network","none","--cap-drop","ALL","--security-opt","no-new-privileges",...mounts,image,...command]);
}
function container(base,service){
    const id=compose(base,["ps","--all","--quiet",service]);assert.match(id,/^[a-f0-9]{64}$/);
    const fmt='{"id":{{json .Id}},"project":{{json (index .Config.Labels "com.docker.compose.project")}},"service":{{json (index .Config.Labels "com.docker.compose.service")}},"image":{{json .Image}},"running":{{json .State.Running}},"ports":{{json .HostConfig.PortBindings}},"mounts":{{json .Mounts}},"networks":{{json .NetworkSettings.Networks}}}';
    const c=JSON.parse(docker(["inspect","--format",fmt,id]));
    assert.equal(c.id,id);assert.equal(c.project,project);assert.equal(c.service,service);
    assert.ok(!c.ports||Object.keys(c.ports).length===0);
    return c;
}
function volumeProof(){
    return ["gateway-data","gateway-config"].map(n=>{
      const name=project+"_"+n;
      const v=JSON.parse(docker(["volume","inspect","--format",'{"name":{{json .Name}},"driver":{{json .Driver}},"mountpoint":{{json .Mountpoint}},"created":{{json .CreatedAt}},"project":{{json (index .Labels "com.docker.compose.project")}}}',name]));
      assert.equal(v.name,name);assert.equal(v.driver,"local");assert.equal(v.project,project);assert.ok(v.mountpoint.endsWith("/"+name+"/_data")&&v.created);
      return v;
    });
}
function gatewayProof(base,requireRunning=true){
    const c=container(base,"gateway");if(requireRunning)assert.equal(c.running,true);
    const mounts=c.mounts.map(m=>({type:m.Type,name:m.Name||"",source:m.Source,destination:m.Destination,rw:m.RW})).sort((a,b)=>a.destination.localeCompare(b.destination));
    assert.deepEqual(sorted(mounts.map(m=>m.destination)),["/config","/data","/fixture/Caddyfile","/fixture/app.crt","/fixture/app.key"]);
    for(const m of mounts){
      if(m.destination.startsWith("/fixture/"))assert.ok(m.name===""&&m.type==="bind"&&m.source===fixture+m.destination.slice("/fixture".length)&&!m.rw);
      else assert.ok(m.type==="volume"&&m.name===project+"_"+(m.destination==="/data"?"gateway-data":"gateway-config")&&m.rw);
    }
    const nets=Object.entries(c.networks).map(([name,net])=>({name,ip:net.IPAddress})).sort((a,b)=>a.name.localeCompare(b.name));
    if(requireRunning)assert.deepEqual(nets,[{name:project+"_"+(base?"front":"gateway"),ip:base?"10.77.89.2":"10.77.90.3"}]);
    return {image:c.image,mounts,nets,volumes:volumeProof(),configSHA:digest(configPath)};
}
function samePreserved(baseline,actual){assert.equal(actual.image,baseline.image);assert.deepEqual(actual.mounts,baseline.mounts);assert.deepEqual(actual.volumes,baseline.volumes);}
function runningServices(){
    const text=docker(["ps","--filter","label=com.docker.compose.project="+project,"--format",'{{.Label "com.docker.compose.service"}}']);
    return text?sorted(text.split(/\r?\n/)):[];
}
function baselineProbe(){compose(true,["run","--rm","--no-deps","probe","node","/fixture/baseline-probe.mjs"],{quiet:false});}
function sentinelCheck(){
    compose(true,["exec","-T","gateway","/bin/sh","-ec",'test "$(cat /data/pilot-fixture-sentinel)" = retained-data && test "$(cat /config/pilot-fixture-sentinel)" = retained-config']);
}
assert.equal(docker(["context","inspect","default","--format","{{.Endpoints.docker.Host}}"]),"unix:///var/run/docker.sock");
assert.equal(docker(["ps","-aq","--filter","label=com.docker.compose.project="+project]),"");
assert.equal(docker(["volume","ls","-q","--filter","label=com.docker.compose.project="+project]),"");
assert.equal(docker(["network","ls","-q","--filter","label=com.docker.compose.project="+project]),"");
verifyCompose(true);verifyCompose(false);
checkConfig(images.gateway,originalPath,["caddy","validate","--adapter","caddyfile","--config","/fixture/Caddyfile"],true);
checkConfig(images.gateway,pilotPath,["caddy","validate","--adapter","caddyfile","--config","/fixture/Caddyfile"],true);
checkConfig(images.mux,fixture+"/haproxy.cfg",["haproxy","-c","-f","/fixture/haproxy.cfg"]);
compose(true,["up","-d","gateway"]);
baselineProbe();
compose(true,["exec","-T","gateway","/bin/sh","-ec",'printf retained-data > /data/pilot-fixture-sentinel; printf retained-config > /config/pilot-fixture-sentinel']);
const firstProof=gatewayProof(true);
assert.equal(firstProof.configSHA,originalSHA);
function makeAdapter(forceFailure=false){
 return {
  observeStage(method){console.log("PILOT_FIXTURE_STAGE "+method);},
  observeFailure(error){console.log("PILOT_FIXTURE_FAILURE "+(error?.code==="ERR_ASSERTION"?"identity-assertion":error?.message==="intentional-fixture-gate-failure"?"intentional-gate":error?.message==="isolated-fixture-command-failed"?"isolated-command":"other"));},
  async validate(){assert.ok(markerNames.every(name=>!hasMarker(name)));verifyCompose(true);verifyCompose(false);assert.deepEqual(runningServices(),["gateway"]);},
  async captureBaseline(){const b=gatewayProof(true);assert.deepEqual(b,firstProof);return b;},
  async verifyBaseline(b){assert.deepEqual(runningServices(),["gateway"]);assert.deepEqual(gatewayProof(true),b);sentinelCheck();baselineProbe();},
  async writeTransition(){createMarker(".voice-pilot.transition");},
  async stagePilotConfig(){verifyMarker(".voice-pilot.transition");fixedConfig(pilotPath,[originalSHA]);},
  async moveCaddyPrivate(){compose(false,["up","-d","--no-deps","--force-recreate","gateway"]);const p=gatewayProof(false);samePreserved(firstProof,p);assert.equal(p.configSHA,pilotSHA);},
  async startTurn(){compose(false,["up","-d","--no-deps","turn"]);},
  async startMux(){compose(false,["up","-d","--no-deps","mux"]);},
  async verifySharedTLS(){assert.deepEqual(runningServices(),["gateway","mux","turn"]);compose(false,["run","--rm","--no-deps","probe"],{quiet:false});if(forceFailure)throw Error("intentional-fixture-gate-failure");},
  async markEnabled(){verifyMarker(".voice-pilot.transition");assert.ok(!hasMarker(".voice-pilot.enabled"));fs.renameSync(markerPath(".voice-pilot.transition"),markerPath(".voice-pilot.enabled"));},
  async writeRollback(){createMarker(".voice-pilot.rollback");},
  async stopTurn(){verifyMarker(".voice-pilot.rollback");compose(false,["stop","-t","5","turn"]);},
  async stopMux(){verifyMarker(".voice-pilot.rollback");compose(false,["stop","-t","5","mux"]);},
  async restoreOriginalConfig(b){samePreserved(b,gatewayProof(false,false));fixedConfig(originalPath,[pilotSHA,originalSHA]);},
  async restoreOriginalCaddy(b){compose(true,["up","-d","--no-deps","--force-recreate","gateway"]);samePreserved(b,gatewayProof(true));},
  async clearMarkers(){for(const name of markerNames.filter(hasMarker))verifyMarker(name);for(const name of markerNames.filter(hasMarker))fs.unlinkSync(markerPath(name));}
 };
}
const success=await executeFixturePilot(makeAdapter(false));
assert.deepEqual(success,{activated:true,rolledBack:true,activationError:null,rollbackError:null});
console.log("PASS actual isolated synthetic 443 handoff and original Caddy/image/mount/network/volume identity rollback");
const failure=await executeFixturePilot(makeAdapter(true));
assert.deepEqual(failure,{activated:false,rolledBack:true,activationError:"pilot-activation-failed",rollbackError:null});
assert.ok(markerNames.every(name=>!hasMarker(name)));
console.log("PASS actual failed synthetic acceptance gate restored original Caddy and preserved named volume contents; no host ports");
