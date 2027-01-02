// Review-only self presence menu/badge component. Nothing imports or mounts
// this in ordinary Workspace/Messenger/native builds. No client activity,
// heartbeat, simulated online state, target user or global presence query.
export type OwnPresenceMode="available"|"away"|"dnd";
export type OwnPresenceStatus="online"|"away"|"dnd"|"offline";
export type OwnPresenceIdentity={serverScope:string;accountId:number;epoch:number};
export type OwnPresenceLabel={id:string;name:string;emoji:string};
export type OwnPresenceSnapshot={serverScope:string;accountId:number;version:number;catalogueVersion:number;mode:OwnPresenceMode;status:OwnPresenceStatus;selectedLabelId:string;catalogue:OwnPresenceLabel[]};
export type OwnPresenceChange={kind:"mode";expectedVersion:number;mode:OwnPresenceMode}|{kind:"label";expectedVersion:number;expectedCatalogue:number;labelId:string};
type Fetcher=typeof fetch;
class OwnPresenceTransportResult {readonly body:unknown;readonly dnd:boolean;constructor(body:unknown,dnd:boolean){this.body=body;this.dnd=dnd;}}
type Transport=(identity:OwnPresenceIdentity,change:OwnPresenceChange|undefined,signal:AbortSignal)=>Promise<unknown>;
const route="/api/auth/personal/presence-review";
const uuid=(v:unknown):v is string=>typeof v==="string"&&/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const pos=(v:unknown):v is number=>typeof v==="number"&&Number.isSafeInteger(v)&&v>0;
const mode=(v:unknown):v is OwnPresenceMode=>v==="available"||v==="away"||v==="dnd";
const status=(v:unknown):v is OwnPresenceStatus=>v==="online"||v==="away"||v==="dnd"||v==="offline";
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const exact=(v:Record<string,unknown>,keys:string[])=>Object.keys(v).length===keys.length&&keys.every(k=>Object.hasOwn(v,k));
const same=(a:OwnPresenceIdentity|undefined,b:OwnPresenceIdentity|undefined)=>!!a&&!!b&&a.serverScope===b.serverScope&&a.accountId===b.accountId&&a.epoch===b.epoch;
const validIdentity=(v:OwnPresenceIdentity|undefined):v is OwnPresenceIdentity=>!!v&&uuid(v.serverScope)&&pos(v.accountId)&&Number.isSafeInteger(v.epoch)&&v.epoch>=0;
const labelName=(v:unknown):v is string=>typeof v==="string"&&v.trim()===v&&[...v].length>=1&&[...v].length<=40&&!/[\p{Cc}\p{Cf}<>]/u.test(v);
const labelEmoji=(v:unknown):v is string=>typeof v==="string"&&v.length>0&&new TextEncoder().encode(v).length<=128;
export function parseOwnPresenceReviewSnapshot(raw:unknown,identity:OwnPresenceIdentity):OwnPresenceSnapshot{
 if(!validIdentity(identity)||!object(raw)||!exact(raw,["serverScope","accountId","version","catalogueVersion","mode","status","selectedLabelId","catalogue"])||raw.serverScope!==identity.serverScope||raw.accountId!==identity.accountId||!pos(raw.version)||!pos(raw.catalogueVersion)||!mode(raw.mode)||!status(raw.status)||raw.selectedLabelId!==""&&!uuid(raw.selectedLabelId)||!Array.isArray(raw.catalogue)||raw.catalogue.length>64)throw Error("presence-unavailable");
 if(raw.status!=="offline"&&((raw.mode==="dnd")!==(raw.status==="dnd")||raw.mode==="away"&&raw.status!=="away"||raw.status==="online"&&raw.mode!=="available"))throw Error("presence-unavailable");
 const seen=new Set<string>(),catalogue:OwnPresenceLabel[]=[];
 for(const row of raw.catalogue){if(!object(row)||!exact(row,["id","name","emoji"])||!uuid(row.id)||seen.has(row.id)||!labelName(row.name)||!labelEmoji(row.emoji))throw Error("presence-unavailable");seen.add(row.id);catalogue.push({id:row.id,name:row.name,emoji:row.emoji});}
 return {serverScope:identity.serverScope,accountId:identity.accountId,version:raw.version,catalogueVersion:raw.catalogueVersion,mode:raw.mode,status:raw.status,selectedLabelId:raw.selectedLabelId as string,catalogue};
}
// Same-origin exact self API only, canonical actor binding, never arbitrary URL.
export function ownPresenceReviewTransport(request:Fetcher=fetch):Transport{return async(identity,change,signal)=>{
 if(!validIdentity(identity))throw Error("presence-unavailable");const headers:Record<string,string>={"X-Phara-Account":String(identity.accountId),"X-Phara-Presence-Scope":identity.serverScope};if(change)headers["Content-Type"]="application/json";
 const response=await request(route,{method:change?"PUT":"GET",headers,credentials:"same-origin",cache:"no-store",redirect:"error",signal:AbortSignal.any([signal,AbortSignal.timeout(2000)]),...(change?{body:JSON.stringify(change)}:{})});
 if(!response.ok)throw Error(response.status===409?"presence-conflict":"presence-unavailable");return new OwnPresenceTransportResult(await response.json(),response.headers.get("X-Phara-Presence-DND")==="1");
};}
type State={snapshot?:OwnPresenceSnapshot;busy:boolean;dndAvailable?:boolean;error?:"presence-conflict"|"presence-unavailable"};
export function createOwnPresenceReviewModel(identity:()=>OwnPresenceIdentity|undefined,transport:Transport){
 let state:State={busy:false};let owner:OwnPresenceIdentity|undefined;let request:AbortController|undefined;let generation=0;let high:{version:number;catalogue:number}|undefined;const subscribers=new Set<(state:State)=>void>();
 const publish=()=>{for(const receive of subscribers)receive(state);};
 function clear(){generation++;request?.abort();request=undefined;owner=undefined;high=undefined;state={busy:false};publish();}
 async function run(change?:OwnPresenceChange){
  const source=identity();if(!validIdentity(source)){clear();return false;}const active={...source};if(change&&!same(owner,active)){clear();return false;}if(change&&(!state.snapshot||state.busy))return false;
  if(!change){request?.abort();if(!same(owner,active))high=undefined;owner={...active};state={busy:true};}else state={snapshot:state.snapshot,busy:true,dndAvailable:state.dndAvailable};
  const version=++generation,controller=new AbortController();request=controller;publish();
  try{const raw=await transport({...active},change,controller.signal);if(version!==generation||!same(active,identity())){if(version===generation)clear();return false;}const next=parseOwnPresenceReviewSnapshot(raw instanceof OwnPresenceTransportResult?raw.body:raw,active);if(high&&(next.version<high.version||next.catalogueVersion<high.catalogue))throw Error("presence-unavailable");high={version:next.version,catalogue:next.catalogueVersion};state={snapshot:next,busy:false,dndAvailable:raw instanceof OwnPresenceTransportResult&&raw.dnd};publish();return true;}
  catch(e){if(version===generation){if(!same(active,identity())){clear();return false;}state={busy:false,error:e instanceof Error&&e.message==="presence-conflict"?"presence-conflict":"presence-unavailable"};publish();}return false;}
  finally{if(request===controller)request=undefined;}
 }
 return {subscribe(receive:(state:State)=>void){subscribers.add(receive);receive(state);return()=>subscribers.delete(receive);},current(){return state;},clear,refresh:()=>run(),selectMode(value:OwnPresenceMode){const s=state.snapshot;if(!s||!mode(value))return Promise.resolve(false);return run({kind:"mode",expectedVersion:s.version,mode:value});},selectLabel(id:string){const s=state.snapshot;if(!s||id!==""&&!s.catalogue.some(x=>x.id===id))return Promise.resolve(false);return run({kind:"label",expectedVersion:s.version,expectedCatalogue:s.catalogueVersion,labelId:id});}};
}
const modeText:Record<OwnPresenceMode,string>={available:"Онлайн",away:"Нет на месте",dnd:"Не беспокоить"};
const statusText:Record<OwnPresenceStatus,string>={online:"Онлайн",away:"Нет на месте",dnd:"Не беспокоить",offline:"Офлайн"};
// Future shared profile-menu composition supplies an explicit dedicated slot,
// and avatar wrapper outside paintPersonAvatar (which replaces its children).
// Does not touch existing settings/profile/CLI/logout buttons or menu behavior.
export function mountOwnPresenceReview(options:{menuSlot:HTMLElement;avatarAnchor:HTMLElement;identity:()=>OwnPresenceIdentity|undefined;transport:Transport;onSnapshot?:(snapshot:OwnPresenceSnapshot|undefined)=>void}){
 const model=createOwnPresenceReviewModel(options.identity,options.transport),panel=document.createElement("section"),badge=document.createElement("span");
 panel.className="own-presence-review";panel.setAttribute("aria-label","Статус аккаунта");badge.className="own-presence-review-badge";badge.hidden=true;badge.setAttribute("role","img");options.avatarAnchor.classList.add("own-presence-review-anchor");options.avatarAnchor.append(badge);options.menuSlot.append(panel);
 const summary=document.createElement("p"),choices=document.createElement("div"),label=document.createElement("label"),select=document.createElement("select"),notice=document.createElement("p"),retry=document.createElement("button");summary.className="own-presence-review-summary";choices.className="own-presence-review-choices";label.textContent="Дополнительный статус";label.append(select);notice.setAttribute("role","status");notice.setAttribute("aria-live","polite");retry.type="button";retry.className="button-quiet";retry.textContent="Обновить статус";retry.addEventListener("click",()=>void model.refresh());
 const buttons=new Map<OwnPresenceMode,HTMLButtonElement>();for(const m of ["available","away","dnd"] as const){const b=document.createElement("button");b.type="button";b.className="button-quiet";b.textContent=modeText[m];b.addEventListener("click",()=>void model.selectMode(m));choices.append(b);buttons.set(m,b);}select.addEventListener("change",()=>void model.selectLabel(select.value));panel.append(summary,choices,label,notice,retry);
 function render(s:State){const v=s.snapshot;options.onSnapshot?.(v);badge.hidden=!v;if(v){badge.dataset.status=v.status;badge.setAttribute("aria-label",statusText[v.status]);badge.title=statusText[v.status];summary.textContent="Текущий статус: "+statusText[v.status];}else{delete badge.dataset.status;badge.removeAttribute("aria-label");badge.removeAttribute("title");summary.textContent="Статус недоступен";}for(const [m,b] of buttons){b.hidden=m==="dnd"&&!s.dndAvailable;b.disabled=!v||s.busy||b.hidden;b.setAttribute("aria-pressed",String(v?.mode===m));}select.disabled=!v||s.busy;select.replaceChildren();const opt=(value:string,text:string,disabled=false)=>{const o=document.createElement("option");o.value=value;o.textContent=text;o.disabled=disabled;select.append(o);};opt("","Без дополнительного статуса");for(const item of v?.catalogue??[]){const text=item.emoji.startsWith(":emoji:")?item.name:item.emoji+" "+item.name;opt(item.id,text);}if(v?.selectedLabelId&&!v.catalogue.some(l=>l.id===v.selectedLabelId))opt(v.selectedLabelId,"Шаблон недоступен",true);select.value=v?.selectedLabelId??"";notice.textContent=s.busy?"Загрузка…":s.error==="presence-conflict"?"Статус изменился в другой сессии. Обновите данные.":s.error?"Не удалось получить подтверждённый статус.":"";retry.disabled=s.busy;retry.hidden=!!v&&!s.error;}
 let refreshPending=false,disposed=false,refreshGeneration=0;
 function refreshIfIdle(){if(disposed)return;if(model.current().busy){refreshPending=true;return;}void model.refresh();}
 function clear(){refreshPending=false;refreshGeneration++;model.clear();}
 const unsubscribe=model.subscribe(s=>{render(s);if(!s.busy&&refreshPending){refreshPending=false;const g=refreshGeneration;queueMicrotask(()=>{if(g===refreshGeneration)refreshIfIdle();});}});
 return {refresh:model.refresh,refreshIfIdle,clear,dispose(){disposed=true;unsubscribe();clear();panel.remove();badge.remove();options.avatarAnchor.classList.remove("own-presence-review-anchor");}};
}
