import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
async function compiled(entry){const result=await build({entryPoints:[entry],bundle:true,format:"esm",platform:"node",write:false});return import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));}
const {reconcile,emptyPreferences,moveCategory,moveChannel,deleteCategory,shiftBefore,isUngrouped,ungroupedDestination}=await compiled("src/messenger/model.ts");
const {MessengerAPI,MessengerError}=await compiled("src/messenger/api.ts");
const channel=(id,kind,member=true)=>({id,kind,member,visibility:kind==="direct"?"direct":"public",name:id,description:"",emoji:"",creatorId:7,version:1,canManage:true});
const channels=[channel("a","text"),channel("b","voice"),channel("c","direct"),channel("private-revoked","text",false)];
test("reconcile stable membership, no duplicate or hidden ID, voice and DM defaults",()=>{
 const p={version:2,categories:[{id:"custom",name:"Проект",collapsed:true,channelIds:["a","a","c","private-revoked","missing"]},{id:"custom",name:"duplicate",channelIds:["b"]}],directOrder:["private-revoked","a","c","c"]};
 const result=reconcile(p,channels);assert.deepEqual(result.categories.map(c=>[c.id,c.channelIds]),[["custom",["a"]],["default-text",[]],["default-voice",["b"]]]);assert.deepEqual(result.directOrder,["c"]);assert.equal(result.categories[0].collapsed,true);assert.equal(result.version,2);assert.equal(p.categories[0].channelIds.length,5);
 const refreshed=reconcile(result,[...channels,channel("new","text")]);assert.deepEqual(refreshed.categories[1].channelIds,["new"]);
});
test("category and channel reorder, cross-category move, deletion preserves access, DM stays separate",()=>{
 const p=reconcile({...emptyPreferences(),categories:[...emptyPreferences().categories,{id:"custom",name:"X",collapsed:false,channelIds:[]}]},[...channels,channel("x","text"),channel("d","direct")]);
 let moved=moveChannel(p,"x","custom");assert.deepEqual(moved.categories.find(c=>c.id==="custom").channelIds,["x"]);
 moved=moveCategory(moved,"custom","default-text");assert.equal(moved.categories[0].id,"custom");
 moved=moveChannel(moved,"c","direct","d");assert.deepEqual(moved.directOrder,["c","d"]);
 moved=moveChannel(moved,"d","direct","c");assert.deepEqual(moved.directOrder,["d","c"]);
 assert.equal(moveChannel(moved,"d","custom"),moved);assert.equal(moveChannel(moved,"a","direct"),moved);
 const removed=deleteCategory(moved,"custom",[...channels,channel("x","text"),channel("d","direct")]);assert.ok(removed.categories.find(c=>c.id==="default-text").channelIds.includes("x"));assert.equal(deleteCategory(removed,"default-text",channels),removed);
 assert.equal(shiftBefore(["a","b","c"],"b",-1),"a");assert.equal(shiftBefore(["a","b","c"],"a",-1),null);assert.equal(shiftBefore(["a","b","c"],"b",1),undefined);
});
test("actual API request contract uses fixed local routes, version and account binding, rejects swapped session",async()=>{
 const calls=[];let identity=7,fail=false;
 const api=new MessengerAPI(async(url,init)=>{calls.push({url,init});if(url.endsWith("/session"))return Response.json({accountId:identity,serverScope:"server-a",platformAdmin:false,capabilities:[]});if(fail)return Response.json({error:"version"},{status:409});if(url.includes("/members/")&&init.method==="DELETE")return new Response(null,{status:204});if(url.includes("directory=public"))return Response.json({channels:[]});return Response.json({version:3,categories:[],directOrder:[]});});
 await assert.rejects(()=>api.channels(),e=>e.status===401);await api.session();await api.directory("a&b / привет");assert.equal(calls.at(-1).url,"/api/messenger/v1/channels?directory=public&q=a%26b+%2F+%D0%BF%D1%80%D0%B8%D0%B2%D0%B5%D1%82");
 assert.equal(calls.at(-1).init.headers.get("X-Phara-Account"),"7");assert.equal(calls.at(-1).init.credentials,"same-origin");assert.equal(calls.at(-1).init.headers.get("Authorization"),null);
 await api.savePreferences({...emptyPreferences(),version:2});assert.equal(calls.at(-1).init.method,"PUT");assert.equal(JSON.parse(calls.at(-1).init.body).version,2);
 await api.remove("channel-id",9);assert.equal(calls.at(-1).url,"/api/messenger/v1/channels/channel-id/members/9");assert.throws(()=>api.join("../secret"));await assert.rejects(()=>api.requestJSON("/../auth/session"));
 fail=true;await assert.rejects(()=>api.savePreferences(emptyPreferences()),e=>e instanceof MessengerError&&e.status===409);fail=false;
 identity=8;await assert.rejects(()=>api.session(),e=>e.status===401);await assert.rejects(()=>api.direct(9),e=>e.status===401);
});

test("untouched protocol buckets remain flat, renamed categories preserve contents and collapse",()=>{
 const p={version:3,categories:[{id:"default-text",name:"Team",collapsed:true,channelIds:["a"]},{id:"default-voice",name:"Голосовые",collapsed:false,channelIds:["b"]}],directOrder:["c"]};
 const r=reconcile(p,channels);const group=r.categories.find(c=>c.name==="Team");
 assert.equal(group.id,"legacy-default-text");assert.deepEqual(group.channelIds,["a"]);assert.equal(group.collapsed,true);assert.equal(isUngrouped(group),false);
 assert.equal(ungroupedDestination(r,"text"),"default-text");assert.ok(r.categories.filter(isUngrouped).every(c=>["default-text","default-voice"].includes(c.id)));
});
const {participantProfileTarget,renderParticipantRow,participantMatches,participantGroups,directPeerProfileTarget}=await compiled("src/messenger/participant-row.ts");
test("participant profile rows require current verified capability, membership and exact channel authority",()=>{
 const rendered=channel("channel-a","text"),member={accountId:8,displayName:"Colleague",handle:"colleague"};
 const current={...rendered},latest={...member,displayName:"Updated colleague"};
 assert.equal(participantProfileTarget(rendered,current,"members",[latest],8,true),latest);
 for(const c of [undefined,{...current,id:"channel-b"},{...current,version:2},{...current,member:false},{...current,canManage:false}])assert.equal(participantProfileTarget(rendered,c,"members",[member],8,true),undefined);
 for(const [mode,people,id,available] of [["info",[member],8,true],["members",undefined,8,true],["members",[],8,true],["members",[member],8,false],["members",[member],0,true],["members",[member],"8",true]])assert.equal(participantProfileTarget(rendered,current,mode,people,id,available),undefined);
});
test("participant row uses native button only when action exists, complete text and no detached activation",()=>{
 class Element {constructor(tag){this.tagName=tag.toUpperCase();this.dataset={};this.children=[];this.attrs={};this.listeners={};this.isConnected=false;}append(...nodes){this.children.push(...nodes);}setAttribute(key,value){this.attrs[key]=value;}addEventListener(key,fn){this.listeners[key]=fn;}}
 class Button extends Element {constructor(){super("button");}}
 const oldDocument=globalThis.document,oldButton=globalThis.HTMLButtonElement;
 try{globalThis.document={createElement:tag=>tag==="button"?new Button():new Element(tag)};globalThis.HTMLButtonElement=Button;const image=new Element("span"),person={accountId:8,displayName:"Administrator "+"A".repeat(80),handle:"long_tag"};let opened=0;
 const row=renderParticipantRow(person,image,()=>opened++);assert.equal(row.tagName,"BUTTON");assert.equal(row.type,"button");assert.equal(row.children.length,2);assert.equal(row.children[0],image);assert.equal(row.children[1].children[0].textContent,person.displayName);assert.equal(row.children[1].children[1].textContent,"@long_tag");assert.ok(row.attrs["aria-label"].includes(person.displayName));assert.ok(row.attrs["aria-label"].includes("@long_tag"));assert.equal(row.dataset.memberId,"8");row.listeners.click();assert.equal(opened,0);row.isConnected=true;row.listeners.click();assert.equal(opened,1);
 const plain=renderParticipantRow({...person,handle:""},image);assert.equal(plain.tagName,"DIV");assert.equal(plain.children[1].children.length,1);assert.equal(plain.listeners.click,undefined);assert.equal(plain.attrs["aria-label"],undefined);
 }finally{if(oldDocument===undefined)delete globalThis.document;else globalThis.document=oldDocument;if(oldButton===undefined)delete globalThis.HTMLButtonElement;else globalThis.HTMLButtonElement=oldButton;}
});

const {nextChannelPanel}=await compiled("src/messenger/channel-info-navigation.ts");
test("one channel panel: two direct entries, nested members and pins back to Info, root back and close dismiss",()=>{
 const open=(mode,toggle=true)=>({kind:"open",mode,toggle});
 assert.equal(nextChannelPanel(undefined,open("info")),"info");assert.equal(nextChannelPanel(undefined,open("members")),"members");assert.equal(nextChannelPanel("info",open("members",false)),"members");assert.equal(nextChannelPanel("members",{kind:"back"}),"info");assert.equal(nextChannelPanel("info",{kind:"back"}),undefined);
 assert.equal(nextChannelPanel("info",open("pins",false)),"pins");assert.equal(nextChannelPanel("pins",{kind:"back"}),"info");assert.equal(nextChannelPanel("info",open("files",false)),"files");assert.equal(nextChannelPanel("files",{kind:"back"}),"info");assert.equal(nextChannelPanel("pins",open("members")),"members");
 for(const mode of ["info","members","pins","files"]){assert.equal(nextChannelPanel(mode,{kind:"close"}),undefined);assert.equal(nextChannelPanel(mode,open(mode)),undefined);assert.equal(nextChannelPanel(mode,open(mode,false)),mode);}
 assert.equal(nextChannelPanel("members",open("info")),"info");assert.equal(nextChannelPanel(undefined,{kind:"back"}),undefined);
});

const {channelInfoIdentifier,channelInfoLink,channelMemberAction,currentVisiblePinCount}=await compiled("src/messenger/channel-info-details.ts");
test("Info displays only real authorized channel UUID and copies exact same-origin deep link without grants",()=>{
 const uuid="00000000-0000-4000-8000-000000000022",current=channel(uuid,"text"),origin="https://server.example.test:8443";
 assert.equal(channelInfoIdentifier(current),uuid);assert.equal(channelInfoLink(current,origin),origin+"/messenger/?channel="+uuid);assert.equal(channelInfoLink(channel(uuid,"direct"),"http://127.0.0.1:8081"),"http://127.0.0.1:8081/messenger/?channel="+uuid);
 for(const c of [undefined,{...current,id:"@invented"},{...current,id:"../other"},{...current,member:false},{...current,version:0},{...current,visibility:"direct"}]){assert.equal(channelInfoIdentifier(c),undefined);assert.equal(channelInfoLink(c,origin),undefined);}
 for(const bad of ["https://user:secret@server.example.test","https://server.example.test/path","https://server.example.test?token=x","javascript:alert(1)","https://server.example.test/#private"])assert.equal(channelInfoLink(current,bad),undefined);
});

test("panel member actions use real private invite and current manager authority",()=>{
 const id="aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",c={...channel(id,"text"),visibility:"private",canManage:true};
 assert.equal(channelMemberAction(c,c,"info","invite"),c);assert.equal(channelMemberAction(c,c,"members","manage"),c);
 const pub={...c,visibility:"public"};assert.equal(channelMemberAction(pub,pub,"members","manage"),pub);assert.equal(channelMemberAction(pub,pub,"info","invite"),undefined);
 for(const disallowed of [{...c,kind:"direct",visibility:"direct"},{...c,canManage:false},{...c,member:false}])assert.equal(channelMemberAction(disallowed,disallowed,"members","manage"),undefined);
 for(const changed of [{...c,version:c.version+1},{...c,id:"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"},{...c,canManage:false},undefined])assert.equal(channelMemberAction(c,changed,"info","invite"),undefined);
 assert.equal(channelMemberAction(c,c,undefined,"invite"),undefined);
});

test("local authorized member search is case-insensitive, stable, unique and creator-first",()=>{
 const p=[{accountId:8,displayName:"Alice",handle:"alpha"},{accountId:7,displayName:"Zed",handle:"creator"},{accountId:9,displayName:"Alice",handle:"beta"},{accountId:8,displayName:"Duplicate",handle:"duplicate"}];
 const ids=q=>participantMatches(p,q,7).map(x=>x.accountId);
 assert.deepEqual(ids(""),[7,8,9]);assert.deepEqual(ids(" ALICE "),[8,9]);assert.deepEqual(ids("@BETA"),[9]);assert.deepEqual(ids("@alice"),[]);assert.deepEqual(ids("@"),[]);assert.deepEqual(ids("missing"),[]);assert.equal(p.length,4);assert.deepEqual(participantMatches(p,"",undefined).map(x=>x.accountId),[8,9,7]);
});

test("participant groups show actual creator and ordinary members independently, never invent admins",()=>{
 const people=[{accountId:7,displayName:"Creator"},{accountId:8,displayName:"Colleague"},{accountId:9,displayName:"Alice"}];
 const groups=(q,creator=7,grouped=true)=>participantGroups(participantMatches(people,q,creator),creator,grouped).map(g=>[g.heading,g.people.map(p=>p.accountId)]);
 assert.deepEqual(groups(""),[["Создатель канала",[7]],["Участники",[9,8]]]);
 assert.deepEqual(groups("Colleague"),[["Участники",[8]]]);assert.deepEqual(groups("Creator"),[["Создатель канала",[7]]]);
 assert.deepEqual(groups("",99),[["Участники",[9,8,7]]]);assert.deepEqual(groups("missing"),[]);
 assert.deepEqual(groups("",99,false),[[undefined,[9,8,7]]]);
});

test("only confirmed visible pin counts in exact current actor and channel authority are displayed",()=>{
 const c=channel("channel-a","text"),s={accountId:7,serverScope:"server-a",capabilities:["message-actions-v1"]},receipt={channel:c,accountId:7,serverScope:"server-a",count:0};
 assert.equal(currentVisiblePinCount(receipt,c,s),0);assert.equal(currentVisiblePinCount({...receipt,count:100},c,s),100);
 for(const count of [-1,101,NaN,1.5,"1"])assert.equal(currentVisiblePinCount({...receipt,count},c,s),undefined);
 for(const actual of [undefined,{...c,id:"channel-b"},{...c,version:2},{...c,member:false},{...c,canManage:false}])assert.equal(currentVisiblePinCount(receipt,actual,s),undefined);
 for(const session of [undefined,{...s,accountId:8},{...s,serverScope:"server-b"},{...s,capabilities:[]}])assert.equal(currentVisiblePinCount(receipt,c,session),undefined);
 assert.equal(currentVisiblePinCount(undefined,c,s),undefined);
});

test("direct peer shortcut requires actual current peer, actor membership and profile capability",()=>{
 const self={accountId:7,displayName:"Owner"},peer={accountId:8,displayName:"Actual peer"},other={accountId:9,displayName:"Other"},dm={...channel("dm","direct"),canManage:false,peer};
 assert.equal(directPeerProfileTarget(dm,dm,[self,peer],7,true),peer);
 for(const c of [undefined,{...dm,id:"other"},{...dm,version:2},{...dm,member:false},{...dm,peer:other},{...dm,kind:"text",visibility:"public"}])assert.equal(directPeerProfileTarget(dm,c,[self,peer,other],7,true),undefined);
 for(const people of [undefined,[],[self],[peer],[self,other]])assert.equal(directPeerProfileTarget(dm,dm,people,7,true),undefined);
 for(const actor of [undefined,0,8,9])assert.equal(directPeerProfileTarget(dm,dm,[self,peer],actor,true),undefined);
 assert.equal(directPeerProfileTarget(dm,dm,[self,peer],7,false),undefined);
});

const {matchesSidebarChannel,sidebarFilterActive}=await compiled("src/messenger/sidebar-filter.ts");
test("sidebar search and unread toggle expose only current memberships without changing read state or order",()=>{
 const fixture=[{...channel("zero","text"),name:"Общий чат",unread:0},{...channel("one","voice"),name:"Голосовой канал",unread:3},{...channel("two","direct"),name:"Roman",peer:{accountId:7,displayName:"Роман Борик",handle:"noiha"},unread:1},{...channel("revoked","text",false),name:"Голосовой секретный",unread:99},{...channel("unknown","text"),name:"Общий канал"}];
 const before=JSON.stringify(fixture),select=(query,unreadOnly=false)=>fixture.filter(c=>matchesSidebarChannel(c,{query,unreadOnly})).map(c=>c.id);
 assert.deepEqual(select(""),["zero","one","two","unknown"]);assert.deepEqual(select("  КАНАЛ  "),["one","unknown"]);assert.deepEqual(select("роман борик"),["two"]);assert.deepEqual(select("@NOIHA"),["two"]);assert.deepEqual(select("",true),["one","two"]);assert.deepEqual(select("канал",true),["one"]);assert.deepEqual(select("секретный"),[]);assert.equal(JSON.stringify(fixture),before);assert.equal(sidebarFilterActive({query:"  ",unreadOnly:false}),false);assert.equal(sidebarFilterActive({query:"",unreadOnly:true}),true);
});