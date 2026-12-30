import { test } from "node:test";
import assert from "node:assert/strict";
import { browserCLIApproval, localCLIApproval, validCLICallback } from "./src/cli-link.ts";
const origin = "https://server.example.test:8443", token="A".repeat(43);
const request = {redirectURI:"http://127.0.0.1:12345/callback",challenge:token,state:token};
const url = origin + "/?" + new URLSearchParams({cli:"1",redirect_uri:request.redirectURI,challenge:token,state:token});
test("native CLI link and callback require exact server, loopback, challenge and state",()=>{
  assert.deepEqual(localCLIApproval(url,origin),request);
  for(const candidate of [url+"&state="+token,url.replace("127.0.0.1","localhost"),url.replace("8443","8444"),url.replace("12345","99999"),url.replace("callback","other"),url+"#unexpected",url.replace("https:","http:")]) assert.equal(localCLIApproval(candidate,origin),undefined);
  const callback=request.redirectURI+"?code="+token+"&state="+token;
  assert.equal(validCLICallback(callback,request),true);
  for(const candidate of [callback+"&state="+token,callback.replace("12345","12346"),callback.replace("callback","other"),callback.replace("127.0.0.1","localhost"),callback.replace("state="+token,"state="+"B".repeat(43)),callback+"#unexpected"]) assert.equal(validCLICallback(candidate,request),false);
});

test("explicit browser CLI approval accepts only complete unique loopback parameters",()=>{
 const search=new URL(url).search;assert.deepEqual(browserCLIApproval(search),request);assert.deepEqual(browserCLIApproval(search+"&nativeInstance=fixture"),request);
 for(const candidate of [search+"&state="+token,search.replace("127.0.0.1","localhost"),search.replace("cli=1","cli=0"),"?cli=1",search.replace("12345","99999")])assert.equal(browserCLIApproval(candidate),undefined);
});
