// Pure client-side model for the personal-settings vertical slice. The
// authoritative descriptors and effective values are supplied by the settings
// service (synthetic fixture only at this stage). No storage or fetch here.
export type Value=boolean|number|string|number[];
export type Scope="profile"|"user";
export type Kind="boolean"|"integer"|"choice"|"text"|"weekdays";
export type FieldDescriptor={id:string;section:string;title:string;description:string;scope:Scope;kind:Kind;default?:Value;choices?:string[];min?:number;max?:number;exportable:boolean;policy:boolean;danger:"ordinary"};
export type Effective={value:Value;source:"builtin"|"explicit"|"server-default"|"server-mandatory";locked:boolean;reason?:string;policyVersion:number};
export type SettingsField={descriptor:FieldDescriptor;effective:Effective};
export type SectionSnapshot={id:string;version:number;policyVersion:number;fields:SettingsField[]};
export type Snapshot={schemaVersion:1;serverScope:string;accountId:number;sections:SectionSnapshot[]};
export type SaveRequest={serverScope:string;accountId:number;section:string;expectedVersion:number;expectedPolicyVersion:number;values:Record<string,Value>};
export type SaveResponse={ok:true;serverScope:string;accountId:number;section:SectionSnapshot}|{ok:false;serverScope:string;accountId:number;code:"conflict"|"invalid"|"offline"|"forbidden";current?:SectionSnapshot};
export type SaveSettings=(request:SaveRequest,signal:AbortSignal)=>Promise<SaveResponse>;
type Status="idle"|"dirty"|"saving"|"saved"|"error"|"conflict";
type SectionState={confirmed:SectionSnapshot;draft:Map<string,Value>;invalid:Set<string>;status:Status;timer?:ReturnType<typeof setTimeout>;request?:AbortController};
const ID=/^[a-z][a-z0-9.-]{1,80}$/;
const uuid=/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i;
const sections=new Set(["profile","appearance","notifications"]);
const kinds=new Set<Kind>(["boolean","integer","choice","text","weekdays"]);
const sources=new Set(["builtin","explicit","server-default","server-mandatory"]);
const obj=(value:unknown):value is Record<string,unknown>=>!!value&&typeof value==="object"&&!Array.isArray(value);
const positive=(n:unknown):n is number=>Number.isSafeInteger(n)&&Number(n)>0;
const version=(n:unknown):n is number=>Number.isSafeInteger(n)&&Number(n)>=0;
const text=(v:unknown,n:number):v is string=>typeof v==="string"&&v.length>0&&[...v].length<=n&&!/[\u0000-\u001f\u007f]/u.test(v);
const equal=(a:Value|undefined,b:Value|undefined)=>Array.isArray(a)&&Array.isArray(b)?a.length===b.length&&a.every((v,i)=>v===b[i]):a===b;
const copy=<T>(value:T):T=>structuredClone(value);

export function validateValue(field:FieldDescriptor,value:unknown):value is Value {
 switch(field.kind){
 case "boolean":return typeof value==="boolean";
 case "integer":return Number.isSafeInteger(value)&&Number(value)>=field.min!&&Number(value)<=field.max!;
 case "choice":return typeof value==="string"&&!!field.choices?.includes(value);
 case "text":return typeof value==="string"&&[...value.trim()].length>=field.min!&&[...value].length<=field.max!&&!/[\u0000-\u001f\u007f\ufffd]/u.test(value);
 case "weekdays":return Array.isArray(value)&&value.length<=7&&new Set(value).size===value.length&&value.every(day=>Number.isInteger(day)&&day>=1&&day<=7);
 }
}
function parseSection(raw:unknown):SectionSnapshot {
 if(!obj(raw)||typeof raw.id!=="string"||!sections.has(raw.id)||!positive(raw.version)||!version(raw.policyVersion)||!Array.isArray(raw.fields)||!raw.fields.length||raw.fields.length>40)throw Error("Invalid settings section");
 const seen=new Set<string>(),fields:SettingsField[]=[];
 for(const item of raw.fields){
  if(!obj(item)||!obj(item.descriptor)||!obj(item.effective))throw Error("Invalid settings field");
  const d=item.descriptor,e=item.effective;
  if(typeof d.id!=="string"||!ID.test(d.id)||!d.id.startsWith(raw.id+".")||seen.has(d.id)||d.section!==raw.id||!text(d.title,140)||!text(d.description,400)||d.scope!==(raw.id==="profile"?"profile":"user")||typeof d.kind!=="string"||!kinds.has(d.kind as Kind)||d.danger!=="ordinary"||typeof d.exportable!=="boolean"||typeof d.policy!=="boolean"||d.scope==="profile"&&(d.exportable||d.policy))throw Error("Invalid settings descriptor");
  const descriptor:FieldDescriptor={id:d.id,section:raw.id,title:d.title,description:d.description,scope:d.scope as Scope,kind:d.kind as Kind,exportable:d.exportable,policy:d.policy,danger:"ordinary"};
  if(descriptor.kind==="integer"||descriptor.kind==="text"){
   if(!version(d.min)||!version(d.max)||d.max<d.min||d.max>(descriptor.kind==="text"?4096:1_000_000))throw Error("Invalid settings bounds");descriptor.min=d.min;descriptor.max=d.max;
  }
  if(descriptor.kind==="choice"){
   if(!Array.isArray(d.choices)||!d.choices.length||d.choices.length>30||!d.choices.every(c=>text(c,80))||new Set(d.choices).size!==d.choices.length)throw Error("Invalid settings choices");descriptor.choices=[...d.choices];
  }
  if(d.default!==undefined){if(!validateValue(descriptor,d.default))throw Error("Invalid settings default");descriptor.default=copy(d.default);}
  if(typeof e.source!=="string"||!sources.has(e.source)||typeof e.locked!=="boolean"||e.policyVersion!==raw.policyVersion||e.locked!==(e.source==="server-mandatory")||e.locked&&(e.reason!=="server-policy"||!descriptor.policy)||!validateValue(descriptor,e.value))throw Error("Invalid effective setting");
  seen.add(d.id);fields.push({descriptor,effective:{value:copy(e.value),source:e.source as Effective["source"],locked:e.locked,...(e.locked?{reason:"server-policy"}:{}),policyVersion:raw.policyVersion}});
 }
 return {id:raw.id,version:raw.version,policyVersion:raw.policyVersion,fields};
}
export function parseSnapshot(raw:unknown):Snapshot {
 if(!obj(raw)||raw.schemaVersion!==1||typeof raw.serverScope!=="string"||!uuid.test(raw.serverScope)||!positive(raw.accountId)||!Array.isArray(raw.sections)||!raw.sections.length||raw.sections.length>sections.size)throw Error("Invalid settings session");
 const results=raw.sections.map(parseSection),ids=new Set(results.map(s=>s.id));
 if(ids.size!==results.length||results[0].id!=="profile")throw Error("Invalid settings sections");
 return {schemaVersion:1,serverScope:raw.serverScope,accountId:raw.accountId,sections:results};
}
export function searchSettings(snapshot:Snapshot,query:string){
 const terms=query.trim().toLocaleLowerCase("ru").split(/\s+/).filter(Boolean);if(!terms.length)return [];
 return snapshot.sections.flatMap(section=>section.fields.filter(({descriptor:d})=>terms.every(t=>(d.title+" "+d.description).toLocaleLowerCase("ru").includes(t))).map(({descriptor:d})=>({section:section.id,field:d.id,title:d.title,description:d.description}))).slice(0,40);
}
// A UI grant is a representation of a verified server response only, not an
// authorization mechanism. The real registry and endpoint must enforce the
// server-admin gate independently. Unknown/arbitrary routes are never opened.
export function consoleTileAllowed(grant:unknown):boolean{
 return obj(grant)&&grant.verified===true&&grant.serverAdmin===true&&obj(grant.service)&&grant.service.id==="system-console"&&grant.service.route==="/console/"&&grant.service.enabled===true&&grant.service.availability==="available";
}

export function createSettingsModel(input:unknown,save:SaveSettings,delay=350){
 const initial=parseSnapshot(input),states=new Map(initial.sections.map(s=>[s.id,{confirmed:s,draft:new Map<string,Value>(),invalid:new Set<string>(),status:"idle"} as SectionState]));
 const listeners=new Set<()=>void>();let disposed=false;
 const emit=()=>{if(!disposed)for(const listener of listeners)listener();};
 const clearTimer=(s:SectionState)=>{if(s.timer!==undefined){clearTimeout(s.timer);s.timer=undefined;}};
 const schedule=(section:string,s:SectionState)=>{clearTimer(s);if(!disposed&&!s.request&&s.draft.size&&!s.invalid.size)s.timer=setTimeout(()=>void flush(section),delay);};
 const view=(section:string)=>{const s=states.get(section);if(!s)return;return {id:section,version:s.confirmed.version,policyVersion:s.confirmed.policyVersion,status:s.status,dirty:s.draft.size>0,invalid:s.invalid.size>0,pending:!!s.request,fields:s.confirmed.fields.map(field=>({...copy(field),value:copy(s.draft.get(field.descriptor.id)??field.effective.value),invalid:s.invalid.has(field.descriptor.id)}))};};
 function updateConfirmed(s:SectionState,raw:unknown,sent:Map<string,Value>,success:boolean){
  const next=parseSection(raw);if(next.id!==s.confirmed.id||next.version<s.confirmed.version||next.policyVersion<s.confirmed.policyVersion||(success&&next.version<=s.confirmed.version)||next.fields.length!==s.confirmed.fields.length)throw Error("Stale settings response");
  const old=new Map(s.confirmed.fields.map(f=>[f.descriptor.id,f.descriptor]));
  if(next.fields.some(({descriptor:d})=>{const before=old.get(d.id);return !before||before.kind!==d.kind||before.scope!==d.scope;}))throw Error("Invalid settings response");
  s.confirmed=next;
  for(const field of next.fields){const id=field.descriptor.id,value=s.draft.get(id);
   if(field.effective.locked||value!==undefined&&(equal(value,field.effective.value)||success&&equal(value,sent.get(id)))){s.draft.delete(id);s.invalid.delete(id);}
  }
 }
 async function flush(section:string){
  const s=states.get(section);if(!s||disposed||s.request||!s.draft.size||s.invalid.size)return false;
  clearTimer(s);const sent=new Map([...s.draft].map(([key,v])=>[key,copy(v)]));const controller=new AbortController();s.request=controller;s.status="saving";emit();
  try{
   const result=await save({serverScope:initial.serverScope,accountId:initial.accountId,section,expectedVersion:s.confirmed.version,expectedPolicyVersion:s.confirmed.policyVersion,values:Object.fromEntries(sent)},controller.signal);
   if(disposed||controller.signal.aborted||s.request!==controller)return false;
   if(!result||result.serverScope!==initial.serverScope||result.accountId!==initial.accountId)throw Error("Settings owner changed");
   if(result.ok===true){updateConfirmed(s,result.section,sent,true);s.status=s.draft.size?"dirty":"saved";return true;}
   if(result.ok!==false)throw Error("Invalid settings response");
   if(result.code==="conflict"){if(result.current)updateConfirmed(s,result.current,sent,false);s.status=s.draft.size?"conflict":"saved";}
   else{s.status="error";}
   return false;
  }catch{if(!disposed&&!controller.signal.aborted)s.status="error";return false;}
  finally{if(s.request===controller){s.request=undefined;if(!disposed){emit();if(s.status==="dirty")schedule(section,s);}}}
 }
 function edit(section:string,id:string,value:Value){
  const s=states.get(section),field=s?.confirmed.fields.find(f=>f.descriptor.id===id);if(!s||!field||field.effective.locked||disposed)return false;
  // Retain an invalid typed input as a draft, but never send it. Reject
  // objects/unknown types before copying them into the model.
  if(!(typeof value==="string"&&value.length<=8192||typeof value==="boolean"||typeof value==="number"||Array.isArray(value)&&value.length<=7&&value.every(v=>typeof v==="number")))return false;
  if(validateValue(field.descriptor,value))s.invalid.delete(id);else s.invalid.add(id);
  if(!s.request&&equal(value,field.effective.value)){s.draft.delete(id);s.invalid.delete(id);}else s.draft.set(id,copy(value));
  clearTimer(s);s.status=s.request?"saving":s.draft.size?"dirty":"idle";emit();if(!s.request)schedule(section,s);return true;
 }
 function discard(section:string){const s=states.get(section);if(!s||s.request||disposed)return false;clearTimer(s);s.draft.clear();s.invalid.clear();s.status="idle";emit();return true;}
 function dispose(){disposed=true;for(const s of states.values()){clearTimer(s);s.request?.abort();s.request=undefined;s.draft.clear();s.invalid.clear();}listeners.clear();states.clear();}
 return{snapshot:()=>copy({...initial,sections:[...states.values()].map(s=>s.confirmed)}),view,edit,flush,discard,retry:flush,hasUnsaved:()=>[...states.values()].some(s=>s.draft.size||s.request),subscribe(listener:()=>void){if(disposed)return()=>{};listeners.add(listener);return()=>listeners.delete(listener);},dispose};
}
export type SettingsModel=ReturnType<typeof createSettingsModel>;
