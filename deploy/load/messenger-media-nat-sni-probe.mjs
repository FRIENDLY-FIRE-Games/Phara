// Runs only inside the same verified, unprivileged client namespace as media.
import assert from "node:assert/strict";
import fs from "node:fs";
import net from "node:net";
import tls from "node:tls";
if(process.platform!=="linux"||process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted"||process.env.PHARA_MEDIA_COMPOSE_FIXTURE!=="1"||process.env.PHARA_MEDIA_NAT_MODE!=="tls"||process.env.PHARA_MEDIA_NAT_SNI!=="1")throw Error("isolated routed SNI fixture required");
const file=process.env.PHARA_MEDIA_NAT_CA;
if(!/^\/tmp\/phara-media-ci\.[A-Za-z0-9]{8}\/ca\.crt$/.test(file||"")||fs.lstatSync(file).isSymbolicLink()||fs.statSync(file).size>16384)throw Error("invalid fixture CA");
const ca=fs.readFileSync(file);
function exchange(name,path,{trust=true,plain=false}={}) {
    return new Promise(resolve=>{
        const opts={host:"198.18.0.1",port:443};
        const socket=plain?net.connect(opts):tls.connect({...opts,servername:name,rejectUnauthorized:true,...(trust?{ca}:{})});
        let data="",secure=false,done=false;
        const finish=code=>{if(done)return;done=true;clearTimeout(timer);socket.destroy();resolve({code,secure,data});};
        const timer=setTimeout(()=>finish("timeout"),7000);
        socket.on(plain?"connect":"secureConnect",()=>{
            secure=!plain;
            socket.write("GET "+path+" HTTP/1.1\r\nHost: app.fixture.invalid\r\nX-Forwarded-For: 8.8.8.8\r\nConnection: close\r\n\r\n");
        });
        socket.on("data",chunk=>{data+=chunk;if(data.length>8192)finish("oversize");});
        socket.on("error",error=>finish(error.code||"error"));
        socket.on("close",()=>finish("closed"));
    });
}
let result=await exchange("app.fixture.invalid","/__fixture_proxy_ip");
assert.ok(result.secure); assert.match(result.data,/^HTTP\/1\.1 200 /); assert.match(result.data,/\r\n\r\n198\.18\.0\.2$/);
result=await exchange("app.fixture.invalid","/readyz"); assert.ok(result.secure);assert.match(result.data,/^HTTP\/1\.1 200 /);assert.match(result.data,/ready\n$/);
result=await exchange("app.fixture.invalid","/internal/platform/ticket");assert.ok(result.secure);assert.match(result.data,/^HTTP\/1\.1 404 /);
for(const name of ["not-app.fixture.invalid",""]) {result=await exchange(name,"/readyz");assert.equal(result.secure,false);assert.notEqual(result.code,"timeout");assert.equal(result.data,"");}
result=await exchange("app.fixture.invalid","/readyz",{trust:false});assert.equal(result.secure,false);assert.ok(["UNABLE_TO_VERIFY_LEAF_SIGNATURE","SELF_SIGNED_CERT_IN_CHAIN","UNABLE_TO_GET_ISSUER_CERT_LOCALLY"].includes(result.code));
result=await exchange("","/readyz",{plain:true});assert.equal(result.data,"");assert.notEqual(result.code,"timeout");
console.log("PASS routed shared SNI real Caddy readiness, internal ACL, preserved client IP; invalid SNI/plain/untrusted CA denied");
