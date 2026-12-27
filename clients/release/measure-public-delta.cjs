"use strict";
const {createHash}=require("node:crypto");
const fs=require("node:fs/promises");
const {validateRelease}=require("../desktop/release.cjs"),{scanBlocks}=require("../desktop/delta-blockmap.cjs"),{planBlocks}=require("../desktop/delta-update.cjs");
const REPO="FRIENDLY-FIRE-Games/Phara", PUBLIC_KEY_SHA="7c00db28c9872ac6d191294f5ff48790eef988d4e931864ad5db0ebe1a5a509e";
// Verified GitHub immutable stable release metadata and the independently
// verified, small signed catalogs (not a trust-on-first-download instruction).
const PAIR=[
 {version:"1.0.4801",releaseID:499061499,catalog:{id:949678678,size:1461,sha256:"3841724826d47c35dbab87b09edb8d32b8ee34ef84645707d06a03a83d5297cf"},installer:{id:949678679,size:121486772,sha256:"47bdc8cdc0fd13f38e611c99c41d86f3d413e8d16418558481d064e77b830eaa"}},
 {version:"1.0.5201",releaseID:499083890,catalog:{id:949801184,size:1461,sha256:"8663da219dca2ab1367e50948339497c1292ec4964dbeadfbda906827cac0655"},installer:{id:949801182,size:121486814,sha256:"b0720ef70ee95b4dea96bb936369a88dde8690ad7cd0f88f2da1fd9b0ce37829"}},
];
const hash=bytes=>createHash("sha256").update(bytes).digest("hex");
const downloadURL=(pin,name)=>`https://github.com/${REPO}/releases/download/v${pin.version}/${name}`;
function hosted(env){return env.GITHUB_ACTIONS==="true"&&env.RUNNER_ENVIRONMENT==="github-hosted"&&env.GITHUB_REPOSITORY?.toLowerCase()===REPO.toLowerCase()&&env.GITHUB_EVENT_NAME==="pull_request"&&env.GITHUB_HEAD_REF==="feat/windows-delta-updates"&&env.GITHUB_RUN_ATTEMPT==="1"&&env.PHARA_MEASURE_PUBLIC_DELTA==="1"&&env.PHARA_BENCHMARK_EVENT_ACTION==="opened";}
function permitted(url,api){return url.protocol==="https:"&&!url.username&&!url.password&&!url.port&&!url.hash&&(api?url.hostname==="api.github.com":["github.com","release-assets.githubusercontent.com","objects.githubusercontent.com"].includes(url.hostname));}
async function request(start,api=false,fetcher=fetch){
 let url=new URL(start);const signal=AbortSignal.timeout(api?30000:180000);
 for(let retry=0;retry<5;retry++){
  if(!permitted(url,api))throw Error("untrusted public asset redirect");
  const response=await fetcher(url,{headers:{"Accept-Encoding":"identity","User-Agent":"Phara-public-delta-measurement",...(api?{Accept:"application/vnd.github+json"}:{})},redirect:"manual",credentials:"omit",cache:"no-store",signal});
  if([301,302,303,307,308].includes(response.status)){const location=response.headers.get("location");await response.body?.cancel();if(!location)throw Error("missing public asset redirect");url=new URL(location,url);continue;}
  if(response.status!==200||!response.body){await response.body?.cancel();throw Error("public benchmark asset unavailable");}return response;
 }
 throw Error("too many public asset redirects");
}
async function small(response,max){const parts=[];let size=0;for await(const chunk of response.body){size+=chunk.length;if(size>max)throw Error("public metadata exceeds bound");parts.push(Buffer.from(chunk));}return Buffer.concat(parts);}
function confirmMetadata(pin,value){
 if(value.id!==pin.releaseID||value.tag_name!==`v${pin.version}`||value.immutable!==true||value.draft!==false||value.prerelease!==false||!Array.isArray(value.assets))throw Error("public release identity changed");
 for(const [name,expected] of [["latest.json",pin.catalog],["Phara-Setup.exe",pin.installer]]){
  const matches=value.assets.filter(x=>x.name===name),asset=matches[0];if(matches.length!==1||asset.id!==expected.id||asset.size!==expected.size||asset.digest!==`sha256:${expected.sha256}`||asset.browser_download_url!==downloadURL(pin,name))throw Error("public release asset pin changed");
 }
}
async function measure(pin,key){
 const metadata=JSON.parse(await small(await request(`https://api.github.com/repos/${REPO}/releases/tags/v${pin.version}`,true),65536));confirmMetadata(pin,metadata);
 const body=await small(await request(downloadURL(pin,"latest.json")),pin.catalog.size);if(body.length!==pin.catalog.size||hash(body)!==pin.catalog.sha256)throw Error("public catalog hash changed");
 const windows=JSON.parse(body).windows,release=validateRelease({...windows,downloadPath:`/api/client-releases/windows/${pin.version}/download`},pin.version,0,key);
 if(release.sha256!==pin.installer.sha256||release.size!==pin.installer.size)throw Error("signed installer pin changed");
 // Actual full bytes of two public files streamed on the hosted runner for
 // measurement only. There is deliberately no filesystem artifact or spawn.
 const response=await request(downloadURL(pin,"Phara-Setup.exe")),encoding=response.headers.get("content-encoding"),length=response.headers.get("content-length");
 if(encoding&&encoding.toLowerCase()!=="identity"||length!==null&&length!==String(release.size)){await response.body.cancel();throw Error("unexpected public installer transport metadata");}
 const result=await scanBlocks(response.body,release.size);if(result.sha256!==release.sha256)throw Error("public installer hash changed");return result.blocks;
}
function summarize(oldPin,nextPin,old,body){const {missing,ranges}=planBlocks(body,old),eligible=missing<=nextPin.installer.size*.5&&ranges<=64;return {from:oldPin.version,to:nextPin.version,oldBytes:oldPin.installer.size,targetBytes:nextPin.installer.size,reusedBytes:nextPin.installer.size-missing,missingBytes:missing,rangeRequests:ranges,eligible,estimatedTransferBytes:eligible?missing:nextPin.installer.size,estimatedSavingsPercent:Number((100*(eligible?1-missing/nextPin.installer.size:0)).toFixed(2))};}
async function main(){
 if(!hosted(process.env))throw Error("measurement restricted to the reviewed first hosted PR attempt");
 const input=process.env.PHARA_RELEASE_PUBLIC_KEY||"",key=Buffer.from(input.trim(),"base64");if(hash(key)!==PUBLIC_KEY_SHA)throw Error("stable independent public signing key mismatch");
 const a=await measure(PAIR[0],key),b=await measure(PAIR[1],key),report=summarize(PAIR[0],PAIR[1],a,b);
 const line=`Phara ${report.from} → ${report.to}: real immutable signed compressed NSIS files verified; ${report.reusedBytes}/${report.targetBytes} bytes reusable, ${report.missingBytes} missing in ${report.rangeRequests} ranges. ${report.eligible?"Eligible delta":"Would fall back to full transfer"}; estimated installer transfer ${report.estimatedTransferBytes} bytes (${report.estimatedSavingsPercent}% saved). This is a byte-plan measurement, not an installer execution or a live update.`;
 console.log(line);console.log(JSON.stringify(report));if(process.env.GITHUB_STEP_SUMMARY)await fs.appendFile(process.env.GITHUB_STEP_SUMMARY,`\n### Windows incremental update benchmark\n\n${line}\n`);
}
module.exports={PAIR,hosted,permitted,confirmMetadata,summarize,request};
if(require.main===module)main().catch(error=>{console.error(error.message);process.exitCode=1;});
