"use strict";
// Opt-in fixture only. Never imported by product main or preload. No generic URL,
// renderer access, cookie jar, redirect or fallback to an insecure transport.
const {randomUUID}=require("node:crypto");
const PATH="/fixture/workspace-restoration-proof-v1",MAX=4096;
const denied=()=>({status:"denied"});
async function boundedJSON(response){
 if(response.headers.get("content-type")!=="application/json"||response.headers.get("cache-control")!=="no-store"||!response.body)throw Error("restoration-response");
 const reader=response.body.getReader(),chunks=[];let total=0;
 try{while(true){const {done,value}=await reader.read();if(done)break;total+=value.length;if(total>MAX)throw Error("restoration-size");chunks.push(value);}return JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(Buffer.concat(chunks)));}finally{await reader.cancel();reader.releaseLock();}
}
function createWorkspaceFixtureVerifier({enabled=false,codec,origin}){
 if(enabled!==true||!codec||codec.canonicalCacheOrigin(origin)!==origin)return;
 return async request=>{
  const {operation,phase,workspaceView,profileId,tabId,subject,metadata,accountHint,cookie,signal,assertCurrent}=request;
  if(request.origin!==origin||subject?.kind!=="workspace-ui"||!codec.validCacheInteger(subject.spaceId)||!codec.validCacheUUID(profileId)||!codec.validCacheUUID(tabId)||!codec.validCacheInteger(accountHint)||!['overview','documents','tasks'].includes(workspaceView)||!['before','after'].includes(phase)||!['remember','restore'].includes(operation)||typeof cookie!=="string"||!/^[A-Za-z0-9_-]{43}$/.test(cookie))return denied();
  const nonce=randomUUID(),enroll=operation==="remember"&&phase==="before",body={nonce,operation:enroll?"enroll":"inspect",profileId,tabId,view:workspaceView,spaceId:subject.spaceId};
  if(enroll){
   const m=codec.decodeUIRestoration(codec.encodeUIRestoration(metadata));if(!m||m.type!=="workspace"||m.view!==workspaceView||m.spaceId!==subject.spaceId)return denied();
   if(m.documentId!==undefined)body.documentId=m.documentId;if(m.folderId!==undefined)body.folderId=m.folderId;if(m.tasks?.cardId!==undefined)body.taskId=m.tasks.cardId;if(m.tasks?.layout!==undefined)body.layout=m.tasks.layout;
   // Exact server subset only. No digest supplied by host, even for validation.
   const expected={schema:1,type:"workspace",view:workspaceView,spaceId:subject.spaceId,...(body.documentId===undefined?{}:{documentId:body.documentId}),...(body.folderId===undefined?{}:{folderId:body.folderId}),...(body.layout===undefined?{}:{tasks:{layout:body.layout,...(body.taskId===undefined?{}:{cardId:body.taskId})}})};
   if(codec.encodeUIRestoration(m)!==codec.encodeUIRestoration(expected))return denied();
  }
  assertCurrent();const response=await fetch(origin+PATH,{method:"POST",headers:{Origin:origin,"X-Phara-Account":String(accountHint),Cookie:`__Host-phara_session=${cookie}`,"Content-Type":"application/json","Accept-Encoding":"identity"},body:JSON.stringify(body),credentials:"omit",redirect:"error",cache:"no-store",signal});assertCurrent();
  if(response.url!==origin+PATH||response.redirected)throw Error("restoration-origin");
  if(response.status===403){await response.body?.cancel();return denied();}if(response.status!==200){await response.body?.cancel();throw Error("restoration-unavailable");}
  const p=codec.strictCacheObject(await boundedJSON(response),["nonce","origin","serverScope","profileId","tabId","accountId","view","spaceId","sessionBinding","sessionEpoch","permissionLineage","permissionEpoch","sessionExpiresAt","receiptExpiresAt","metadataDigest"]);assertCurrent();
  if(!p||p.nonce!==nonce||p.origin!==origin||p.accountId!==accountHint||p.profileId!==profileId||p.tabId!==tabId||p.spaceId!==subject.spaceId||p.view!==workspaceView)throw Error("restoration-scope");
  return {status:"authorized",key:{scope:{origin:p.origin,serverInstance:p.serverScope,profile:{platform:"windows",id:p.profileId},accountId:p.accountId,authGeneration:p.sessionEpoch},tabId:p.tabId,subject:{kind:"workspace-ui",spaceId:p.spaceId}},sessionBinding:p.sessionBinding,sessionEpoch:p.sessionEpoch,permissionEpoch:p.permissionEpoch,permissionLineage:p.permissionLineage,sessionExpiresAt:p.sessionExpiresAt,receiptExpiresAt:p.receiptExpiresAt,metadataDigest:p.metadataDigest,previouslyAuthorized:true};
 };
}
module.exports={createWorkspaceFixtureVerifier};
