// TEST ONLY: proposed stable-preview contract. Actual production Electron
// transport/compositor is deliberately not changed or claimed verified.
const test=require("node:test"),assert=require("node:assert/strict");
const fs=require("node:fs/promises"),path=require("node:path"),{randomUUID}=require("node:crypto");
const Dock=require("./dock-layout.cjs"),{Registry,partition}=require("./registry.cjs"),{SHELL_URL,verifyShell}=require("./ipc-security.cjs");
const clone=structuredClone,inside=(p,r)=>p.x>=r.x&&p.x<r.x+r.width&&p.y>=r.y&&p.y<r.y+r.height;
const frame=(url,processId)=>({url,processId,routingId:1});
const contents=mainFrame=>({mainFrame,isDestroyed:()=>false});
const event=sender=>({sender,senderFrame:sender.mainFrame});
const rect=(x,y,width,height)=>({x,y,width,height});
class Contract {
 constructor(registry,server,tab){
  this.registry=registry;this.serverId=server.id;this.tabId=tab.id;this.width=1000;this.height=700;this.epoch=1;this.account=7;this.signedIn=true;
  this.shell=contents(frame(SHELL_URL,1));this.guest=contents(frame(server.origin+"/",2));this.shellEvent=event(this.shell);
  this.guestEntry={serverId:server.id,tabId:server.activeTabId,contents:this.guest};this.writes=0;
 }
 get server(){return this.registry.get(this.serverId);}
 geometry(){return Dock.computeLayout(this.server.layout,this.width,this.height,58,this.server.activeTabId);}
 scope(){return JSON.stringify([this.registry.state.activeServerId,this.server.profileId,this.epoch,this.account,this.signedIn,this.width,this.height,this.server.layout]);}
 press(e,point,grip){
  verifyShell(e,this.shell);if(this.drag)return;
  this.drag={phase:"pressed",token:randomUUID(),scope:this.scope(),geometry:this.geometry(),point,grip,offset:{x:point.x-grip.x,y:point.y-grip.y},held:false,ambiguous:false};
  return this.drag.token;
 }
 valid(token){return this.drag?.token===token&&this.drag.scope===this.scope()&&!!Dock.groupForTab(this.server.layout,this.tabId);}
 cancel(token){if(this.drag?.token===token){this.drag=undefined;this.visual=undefined;return true;}return false;}
 target(point){
  const g=this.drag;if(!g)return;
  const geometry=g.geometry,primary=geometry.groups.find(x=>x.primary);
  // Fixture's original title strip: one 100-DIP tab per slot, no scrolling.
  if(point.y>=0&&point.y<40&&point.x>=0&&point.x<primary.tabs.length*100){
    const index=Math.min(primary.tabs.length,Math.floor((point.x+50)/100));
    const own=primary.tabs.indexOf(this.tabId);if(own>=0&&(index===own||index===own+1))return;
    return {group:primary.id,placement:"center",index,kind:"slot",indicator:rect(index*100,0,g.grip.width,g.grip.height)};
  }
  const pane=geometry.panes.find(p=>inside(point,p.rect));if(!pane)return;
  const {x,y,width,height}=pane.rect,dx=Math.min(90,width*.25),dy=Math.min(90,height*.25);
  const distances=[["left",(point.x-x)/dx],["right",(x+width-point.x)/dx],["top",(point.y-y)/dy],["bottom",(y+height-point.y)/dy]].sort((a,b)=>a[1]-b[1]);
  const placement=distances[0][1]<=1?distances[0][0]:"center";
  const group=geometry.groups.find(g=>g.id===pane.id),index=group.tabs.length,own=group.tabs.indexOf(this.tabId);
  if(placement==="center"&&own===index-1)return;
  let next;try{next=Dock.moveTab(this.server.layout,this.tabId,group.id,placement,index);}catch{return;}
  if(placement!=="center"&&!Dock.fits(next,this.width,this.height-58))return;
  const indicator={...pane.rect};
  if(placement==="left"||placement==="right"){indicator.width=(width-geometry.gap)/2;if(placement==="right")indicator.x=x+width-indicator.width;}
  if(placement==="top"||placement==="bottom"){indicator.height=(height-geometry.gap)/2;if(placement==="bottom")indicator.y=y+height-indicator.height;}
  return {group:group.id,placement,index,kind:"pane",indicator};
 }
 move(e,token,point,held){
  verifyShell(e,this.shell);return this.heldMove(token,point,held);
 }
 heldMove(token,point,held){
  if(!this.valid(token)||this.drag.phase==="committing")return;
  const g=this.drag;
  if(!held){g.ambiguous=true;g.target=undefined;g.phase="recovering";this.visual=undefined;return;}
  g.held=true;g.ambiguous=false;
  if(g.phase==="pressed"&&Math.hypot(point.x-g.point.x,point.y-g.point.y)<=5)return;
  g.phase="dragging";g.target=this.target(point);
  this.visual={preview:rect(point.x-g.offset.x,point.y-g.offset.y,g.grip.width,g.grip.height),placeholder:clone(g.grip),indicator:g.target?.indicator};
 }
 captureLost(token){if(this.valid(token)&&this.drag.phase!=="committing"){this.drag.phase="recovering";this.drag.ambiguous=true;this.drag.target=undefined;this.visual=undefined;}}
 async release(e,token,point,ack=async()=>true){
  verifyShell(e,this.shell);return this.realRelease(token,point,ack);
 }
 async guestRelease(entry,input,ack){
  // Test stand-in for actual Electron before-mouse-event; the native marker is
  // fixture provenance, never an externally exposed renderer argument/API.
  if(entry!==this.guestEntry||input.origin!=="host-pre-dispatch"||input.button!=="left"||!this.valid(input.token))return false;
  const pane=this.drag.geometry.panes.find(p=>p.activeTabId===entry.tabId);
  if(entry.serverId!==this.serverId||!pane||!inside({x:input.x,y:input.y},rect(0,0,pane.content.width,pane.content.height)))return false;
  return this.realRelease(input.token,{x:pane.content.x+input.x,y:pane.content.y+input.y},ack);
 }
 async realRelease(token,point,ack=async()=>true){
  if(!this.valid(token))return false;
  const g=this.drag;if(g.phase==="committing")return false;
  if(!g.held||g.ambiguous||g.phase!=="dragging"){this.cancel(token);return false;}
  const target=this.target(point);if(!target){this.cancel(token);return false;}
  const next=Dock.moveTab(this.server.layout,this.tabId,target.group,target.placement,target.index);
  g.phase="committing"; // Claim final release before awaiting the host ACK gate.
  let approved=false;try{approved=await ack();}catch{}
  if(!approved||!this.valid(token)||this.drag!==g){this.cancel(token);return false;}
  // Actual Registry serialization + write, but a separate staged fixture state:
  // the live geometry is still the old one until the durable write resolves.
  const writer=new Registry(this.registry.directory);writer.state=clone(this.registry.state);
  const staged=writer.get(this.serverId);staged.layout=next;writer.activate(staged,writer.tab(staged,this.tabId));
  await writer.save();this.registry.state=writer.state;this.writes++;this.cancel(token);return true;
 }
}
async function fixture(t){
 // Constrain the new fixture files to the checkout; clean only explicitly
 // created registry file and empty directory (no recursive deletion).
 const directory=await fs.mkdtemp(path.join(__dirname,".native-dock-contract-"));
 const resolved=await fs.realpath(directory);assert.equal(path.dirname(resolved),await fs.realpath(__dirname));
 t.after(async()=>{await fs.unlink(path.join(resolved,"multi-server-v1.json")).catch(error=>{if(error.code!=="ENOENT")throw error;});await fs.rmdir(resolved);});
 const registry=new Registry(directory);await registry.load();
 const server=registry.add({origin:"https://native-fixture.invalid:8443",name:"Fixture A"}),other=registry.add({origin:"https://native-fixture.invalid:8444",name:"Fixture B"});
 const first=server.tabs[0],second=registry.addTab(server);registry.activate(server,first);await registry.save();
 return {contract:new Contract(registry,server,second),registry,server,other,first,second,read:()=>fs.readFile(registry.file,"utf8")};
}
const grip=rect(100,0,100,30),press={x:125,y:15},left={x:12,y:300};
test("stable native strip preview follows the grip; actual registry reorder persists once only after ACK",async t=>{
 const {contract:c,registry,server,first,second,read}=await fixture(t),durable=await read(),initial=c.geometry();
 const token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,{x:127,y:15},true);assert.equal(c.visual,undefined);
 c.move(c.shellEvent,token,{x:20,y:15},true);assert.deepEqual(c.visual.preview,rect(-5,0,100,30));assert.deepEqual(c.visual.placeholder,grip);
 assert.deepEqual(c.visual.indicator,rect(0,0,100,30));assert.deepEqual(c.geometry(),initial);assert.equal(await read(),durable);
 let acknowledge;const pending=c.release(c.shellEvent,token,{x:20,y:15},()=>new Promise(resolve=>acknowledge=resolve));
 assert.equal(await c.release(c.shellEvent,token,{x:20,y:15}),false);assert.equal(await read(),durable);assert.deepEqual(c.geometry(),initial);
 acknowledge(true);assert.equal(await pending,true);assert.equal(c.writes,1);
 const restored=new Registry(registry.directory);await restored.load();assert.deepEqual(Dock.groupById(restored.get(server.id).layout,server.layout.primaryGroupId).tabs,[second.id,first.id]);assert.equal(partition(restored.get(server.id)),partition(server));assert.equal(c.visual,undefined);
});
test("four pane candidates remain visual only, Escape/invalid/no-op/fit are nonmutating",async t=>{
 const {contract:c,read}=await fixture(t),before=await read(),initial=c.geometry();
 for(const [point,placement] of [[left,"left"],[{x:988,y:300},"right"],[{x:500,y:70},"top"],[{x:500,y:688},"bottom"]]){
  const token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,point,true);assert.equal(c.drag.target.placement,placement);assert.ok(c.visual.indicator);assert.deepEqual(c.geometry(),initial);assert.equal(await read(),before);assert.equal(c.cancel(token),true);
 }
 let token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,{x:185,y:15},true);assert.equal(c.drag.target,undefined);assert.equal(await c.release(c.shellEvent,token,{x:185,y:15}),false);
 token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,left,true);assert.equal(await c.release(c.shellEvent,token,{x:1001,y:200}),false);assert.equal(await read(),before);
 c.width=430;token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,left,true);assert.equal(c.drag.target,undefined);assert.equal(await c.release(c.shellEvent,token,left),false);assert.equal(await read(),before);
});
test("trusted shell boundary, capture recovery and stale token cannot commit or cancel a newer gesture",async t=>{
 const {contract:c,read}=await fixture(t),before=await read();
 assert.throws(()=>c.press(event(c.guest),press,grip),/untrusted-shell/);
 assert.throws(()=>c.press({...c.shellEvent,senderFrame:{...c.shell.mainFrame,routingId:9}},press,grip),/untrusted-shell/);
 let token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,left,true);c.captureLost(token);assert.equal(c.visual,undefined);
 assert.equal(await c.release(c.shellEvent,token,left),false);assert.equal(await read(),before);
 const older=token;token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,left,true);c.captureLost(token);c.move(c.shellEvent,token,left,true);assert.equal(c.drag.token,token);assert.equal(c.cancel(older),false);assert.equal(await c.release(c.shellEvent,older,left),false);
 assert.equal(await c.release(c.shellEvent,token,left),true);assert.equal(c.writes,1);assert.equal(c.geometry().panes.length,2);
});
test("actual-domain host fixture rejects synthetic/wrong/hidden guest release, accepts original visible guest input once",async t=>{
 const {contract:c,second,read}=await fixture(t),before=await read(),token=c.press(c.shellEvent,press,grip);
 c.move(c.shellEvent,token,left,true);const pane=c.drag.geometry.panes[0],input={origin:"host-pre-dispatch",button:"left",token,x:left.x-pane.content.x,y:left.y-pane.content.y};
 assert.equal(await c.guestRelease(c.guestEntry,{...input,origin:"guest-dom-dispatch"}),false);
 assert.equal(await c.guestRelease({...c.guestEntry,serverId:"wrong"},input),false);
 assert.equal(await c.guestRelease({...c.guestEntry,tabId:second.id},input),false);assert.equal(await read(),before);
 assert.equal(await c.guestRelease(c.guestEntry,input),true);assert.equal(await c.guestRelease(c.guestEntry,input),false);assert.equal(c.writes,1);assert.equal(c.geometry().panes.length,2);
});
test("rejected and old-scope ACK preserve actual durable registry and guest geometry",async t=>{
 const {contract:c,registry,other,read}=await fixture(t),before=await read(),initial=c.geometry();
 let token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,left,true);assert.equal(await c.release(c.shellEvent,token,left,async()=>false),false);assert.equal(await read(),before);assert.deepEqual(c.geometry(),initial);
 token=c.press(c.shellEvent,press,grip);c.move(c.shellEvent,token,left,true);let approve;const pending=c.release(c.shellEvent,token,left,()=>new Promise(resolve=>approve=resolve));
 c.epoch++;c.account=8;registry.activate(other,other.tabs[0]);approve(true);assert.equal(await pending,false);assert.equal(await read(),before);assert.equal(c.writes,0);assert.equal(c.visual,undefined);
});
