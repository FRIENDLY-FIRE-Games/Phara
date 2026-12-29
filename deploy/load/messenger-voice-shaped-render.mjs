// Exact historical template render for parser-only and disposable boot.
// This renderer is intentionally restricted to a hosted fixture /tmp path.
import fs from "node:fs";
import {fileURLToPath} from "node:url";
import {templateReceipt,checkAllocation} from "./messenger-media-manual-optin-review.mjs";
const check=v=>{if(!v)throw Error("invalid rotation fixture template receipt")};
export const reviewedTemplateBundle="1a421db82f36b425f16a9785419e12b0fbabb3605acd39350f89dc36ef2f76f3";
export const topology=Object.freeze({control:{cidr:"10.253.10.0/29",gateway:"10.253.10.1",messenger:"10.253.10.2",livekit:"10.253.10.3"},media:{cidr:"10.253.10.8/29",gateway:"10.253.10.9",livekit:"10.253.10.10",mux:"10.253.10.11"},caddyTLS:{cidr:"10.253.10.16/29",gateway:"10.253.10.17",caddy:"10.253.10.18",mux:"10.253.10.19"},edge:{cidr:"10.253.10.24/29",gateway:"10.253.10.25",mux:"10.253.10.26"}});
export const pins=Object.freeze({caddy:"caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0",mux:"haproxy:3.2.31-alpine@sha256:8599e41b8a250dbec0e12c70f3a824cd3e447354aacc0083c27cfbec8cd0bcf5",livekit:"livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c",node:"node:24.13.0-alpine@sha256:cd6fb7efa6490f039f3471a189214d5f548c11df1ff9e5b181aa49e22c14383e"});
const names=["compose.voice-pilot.review-template.txt","Caddyfile.review-template.txt","haproxy.review-template.txt","livekit.review-template.txt"];
const read=name=>fs.readFileSync(new URL("../review/voice-manual-optin/"+name,import.meta.url),"utf8").replace(/\r\n/g,"\n");
const replaceOnce=(text,old,next)=>{check(text.split(old).length===2);return text.replace(old,next);};
export function render(work){
 check(/^\/tmp\/phara-shape-ci\.[a-zA-Z0-9]{8}$/.test(work)&&templateReceipt().bundleSHA===reviewedTemplateBundle&&checkAllocation(topology,["172.20.0.0/16"]));
 const t=topology;
 const values={MESSENGER_CONTROL_IP:t.control.messenger,CADDY_TLS_IP:t.caddyTLS.caddy,MUX_CADDY_IP:t.caddyTLS.mux,MUX_MEDIA_IP:t.media.mux,MUX_EDGE_IP:t.edge.mux,LIVEKIT_CONTROL_IP:t.control.livekit,LIVEKIT_MEDIA_IP:t.media.livekit,CONTROL_CIDR:t.control.cidr,CONTROL_GATEWAY:t.control.gateway,MEDIA_CIDR:t.media.cidr,MEDIA_GATEWAY:t.media.gateway,CADDY_TLS_CIDR:t.caddyTLS.cidr,CADDY_TLS_GATEWAY:t.caddyTLS.gateway,EDGE_CIDR:t.edge.cidr,EDGE_GATEWAY:t.edge.gateway,ORIGINAL_HTTP_BIND:"127.0.0.1",ORIGINAL_HTTP_PORT:"80",ORIGINAL_HTTPS_BIND:"127.0.0.1",APPROVED_LAN_IPV4:"192.168.254.254",APPROVED_ACME_WEBROOT_HOST:work+"/acme",APPROVED_HAPROXY_CONFIG_HOST:work+"/haproxy.cfg",APPROVED_LIVEKIT_CONFIG_HOST:work+"/livekit.yaml",APPROVED_LIVEKIT_KEY_FILE_HOST:work+"/keys.yaml",APPROVED_TURN_CERT_HOST:work+"/turn-v1/tls.crt",APPROVED_TURN_KEY_HOST:work+"/turn-v1/tls.key",VERIFIED_CURRENT_WAN_IPV4:t.media.livekit};
 const rendered=names.map(name=>{const s=read(name),nl=s.indexOf("\n");check(nl>0&&s.startsWith("REVIEW_ONLY_NOT_A_"));const result=s.slice(nl+1).replace(/@@([A-Z0-9_]+)@@/g,(_,key)=>{check(Object.hasOwn(values,key));return values[key];});check(!result.includes("@@")&&!result.includes("REVIEW_ONLY_NOT_A_"));return result;});
 const [compose,caddy,haproxy,livekit]=rendered;
 // Exact old render is parsed without external network. The actual boot copy
 // inserts ONLY current deployed redactions and synthetic static certs/admin
 // off/ACME-disabled. No route, proxy wrapper, SNI or SFU config edits.
 const currentRedactions=["                request>headers>Cookie delete","                request>headers>Authorization delete","                request>headers>Proxy-Authorization delete","                resp_headers>Set-Cookie delete","                response>headers>Set-Cookie delete"].join("\n")+"\n";
 let boot=replaceOnce(caddy,"{\n    servers ","{\n    admin off\n    auto_https disable_certs\n    servers ");
 boot=replaceOnce(boot,"                request>headers>X-Phara-Capability delete",currentRedactions+"                request>headers>X-Phara-Capability delete");
 boot=replaceOnce(boot,`    bind ${t.caddyTLS.caddy}\n    route {`,`    bind ${t.caddyTLS.caddy}\n    tls /fixture/app.crt /fixture/app.key\n    route {`);
 return {compose,caddy,haproxy,livekit,boot};
}
// Compose parser receipt must be the exact full base+messenger+historical
// render, but this config is NEVER used for docker compose up or run.
export function verifyParsedCompose(p){
 const ports=x=>(x||[]).map(v=>`${v.host_ip}:${v.published}:${v.target}/${v.protocol}`).sort();
 const same=(a,b)=>a.length===b.length&&a.every((v,i)=>v===b.slice().sort()[i]);
 check(same(ports(p.services.caddy.ports),["127.0.0.1:80:80/tcp"])&&same(ports(p.services["voice-mux"].ports),["127.0.0.1:443:443/tcp"])&&same(ports(p.services.livekit.ports),["192.168.254.254:3478:3478/udp","192.168.254.254:7881:7881/tcp","192.168.254.254:7882:7882/udp"]));
 check(p.services.messenger.environment.PHARA_VOICE_ENABLED==="false"&&p.networks["voice-control"].internal===true&&p.networks["voice-tls-caddy"].internal===true&&p.networks["voice-edge"].internal!==true&&p.networks["voice-media"].internal!==true&&p.services["voice-mux"].networks["voice-edge"].gw_priority===200&&p.services.livekit.networks["voice-media"].gw_priority===200);
 check(p.services["voice-mux"].image===pins.mux&&p.services.livekit.image===pins.livekit&&p.services["voice-mux"].user==="10001:10001"&&p.services.livekit.user==="10001:10001");
 return true;
}
if(process.argv[1]===fileURLToPath(import.meta.url)){
 try{check(process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.PHARA_SHAPE_FIXTURE==="1");
  if(process.argv.length===4&&process.argv[2]==="--render"){const w=process.argv[3];check(fs.lstatSync(w).isDirectory()&&!fs.lstatSync(w).isSymbolicLink()&&fs.realpathSync(w)===w);const r=render(w);for(const [name,value] of Object.entries({"PARSE-ONLY.compose.yaml":r.compose,"Caddyfile.exact":r.caddy,"Caddyfile.boot":r.boot,"haproxy.cfg":r.haproxy,"livekit.yaml":r.livekit}))fs.writeFileSync(w+"/"+name,value,{flag:"wx",mode:0o444});}
  else if(process.argv.length===3&&process.argv[2]==="--verify-parse-only"){let input="";for await(const s of process.stdin){input+=s;check(input.length<1048576);}verifyParsedCompose(JSON.parse(input));console.log("PASS historical exact production-shaped Compose parser, disabled flags, exact bindings (not executed)");}
  else throw Error();
 }catch{console.error("Refusing unsafe or drifted template render/parse receipt");process.exitCode=1;}
}
