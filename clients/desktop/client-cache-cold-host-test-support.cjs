"use strict";
// Synthetic exact host graph and independent authority callbacks shared by
// ordinary Node tests and actual hosted no-window DPAPI process fixture.
const assert=require("node:assert/strict"),{createHash,createCipheriv,createDecipheriv,randomBytes}=require("node:crypto");
const {createColdPrivateFixtureHost,sealColdFixture}=require("./client-cache-cold-host-fixture.cjs");
const {PURPOSE,encodeSnapshot}=require("./client-cache-private-draft.cjs");
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const now=1_800_000_000_000;
function syntheticProtector(){
 const key=randomBytes(32);
 return {available:async()=>true,wrap:async plain=>{const iv=randomBytes(12),c=createCipheriv("aes-256-gcm",key,iv);return Buffer.concat([iv,c.update(plain),c.final(),c.getAuthTag()]);},
  unwrap:async sealed=>{const d=createDecipheriv("aes-256-gcm",key,sealed.subarray(0,12));d.setAuthTag(sealed.subarray(-16));return Buffer.concat([d.update(sealed.subarray(12,-16)),d.final()]);},
  destroy:()=>key.fill(0)};
}
function fixture(codec,provider=syntheticProtector(),backing){
 const server={id:id(70),origin:"https://cold-fixture.invalid:8443",profileId:id(2)},tab={id:id(3)},channelId=id(20),frame={processId:11,routingId:22,url:server.origin+"/messenger/?channel="+channelId};
 const target={kind:"message",channelId,messageId:id(21),version:1},value={schema:1,target,messageSeq:1,text:"synthetic cold fixture only"};
 const contents={mainFrame:frame,isDestroyed:()=>false},entry={server,tab,view:{webContents:contents},documentGeneration:1,context:{signedIn:true,accountId:7,service:"messenger"}};
 const event={sender:contents,senderFrame:frame},registry={get:v=>v===server.id?server:undefined,tab:(s,v)=>s===server&&v===tab.id?tab:undefined};
 const state={activeEntry:entry,target:{...target},cookie:"A".repeat(43),epoch:1,selectionGeneration:1,available:true,validated:true,delta:0,bootId:id(99),
  recovery:{scope:id(1),incarnation:id(50),generation:1,phase:"active",workspaceLineage:id(51),messengerLineage:id(52),attempt:id(53)},
  sessionBinding:id(5),sessionEpoch:3,authorityLineage:id(40),authorityEpoch:8,receiptExpiresAt:now+30_000,sessionExpiresAt:now+60_000,
  witnessOverride:null,echoOverride:null,liveOverride:null,readOverride:null,unwrapOverride:null,bytes:undefined,calls:{witness:0,echoes:0,live:0,read:0,purge:0,wrap:0,unwrap:0}};
 let session={cookies:{get:async({url,name})=>{assert.equal(url,server.origin);assert.equal(name,"__Host-phara_session");return state.cookie?[{secure:true,httpOnly:true,hostOnly:true,path:"/",value:state.cookie}]:[];}}};
 const clock=()=>({bootId:state.bootId,wallMs:now+state.delta,monoMs:1000+state.delta});
 const proof=()=>({purpose:PURPOSE,status:"authorized",key:{scope:{origin:server.origin,serverInstance:state.recovery.scope,profile:{platform:"windows",id:server.profileId},accountId:entry.context.accountId,authGeneration:state.sessionEpoch},tabId:tab.id,target:state.target},
  sessionBinding:state.sessionBinding,sessionEpoch:state.sessionEpoch,authorityLineage:state.authorityLineage,authorityEpoch:state.authorityEpoch,sessionExpiresAt:state.sessionExpiresAt,receiptExpiresAt:state.receiptExpiresAt,
  payloadDigest:createHash("sha256").update(encodeSnapshot(codec,value)).digest("hex")});
 const readContext=()=>({entry,registry,activeEntry:state.activeEntry,available:state.available,validated:state.validated,session,epoch:state.epoch,selectionGeneration:state.selectionGeneration,target:state.target});
 const readWitness=async req=>{state.calls.witness++;const reply={challenge:req.challenge,recovery:{...state.recovery}};return state.witnessOverride?state.witnessOverride(req,reply):reply;};
 const readEchoes=async req=>{state.calls.echoes++;assert.equal(req.scope,state.recovery.scope);const reply={challenge:req.challenge,echoes:["workspace","messenger"].map(service=>({service,scope:state.recovery.scope,incarnation:state.recovery.incarnation,generation:state.recovery.generation,lineage:state.recovery[service+"Lineage"]}))};
  return state.echoOverride?state.echoOverride(req,reply):reply;};
 const verifyLive=async req=>{state.calls.live++;assert.equal(req.cookie,state.cookie);assert.equal(req.origin,server.origin);assert.equal(req.accountHint,entry.context.accountId);assert.equal(req.profileId,server.profileId);assert.equal(req.tabId,tab.id);assert.equal(req.session,session);assert.deepEqual(req.target,state.target);req.assertCurrent();
  const reply={status:"authorized",challenge:req.challenge,recovery:{...state.recovery},proof:proof()};return state.liveOverride?state.liveOverride(req,reply):reply;};
 const storage={
  read:async()=>{state.calls.read++;if(state.readOverride)await state.readOverride();return backing?backing.read():state.bytes&&Buffer.from(state.bytes);},
  purge:async()=>{state.calls.purge++;if(backing)return backing.purge();state.bytes?.fill(0);state.bytes=undefined;},
 };
 const counted={available:()=>provider.available(),wrap:async k=>{state.calls.wrap++;return provider.wrap(k);},unwrap:async sealed=>{state.calls.unwrap++;if(state.unwrapOverride)await state.unwrapOverride();return provider.unwrap(sealed);}};
 const options={enabled:true,codec,readContext,readWitness,readEchoes,verifyLive,storage,protector:counted,clock};
 const make=extras=>createColdPrivateFixtureHost({...options,...extras});
 async function seed(){
  const bytes=await sealColdFixture({enabled:true,codec,proof:proof(),recovery:state.recovery,value,protector:counted,clock});
  assert.ok(!bytes.includes(Buffer.from(value.text))&&!bytes.includes(Buffer.from(state.cookie))&&!bytes.includes(Buffer.from(state.recovery.scope)));
  if(backing){try{await backing.write(bytes);}finally{bytes.fill(0);}}else{state.bytes?.fill(0);state.bytes=bytes;}
 }
 return {state,server,entry,tab,event,frame,value,clock,proof,make,seed,provider,rotateProfile:()=>{session={cookies:session.cookies};}};
}
module.exports={fixture,syntheticProtector,id,now};
