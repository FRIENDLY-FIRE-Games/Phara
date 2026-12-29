// Scoped profile details API, enabled only by a verified session capability.
export function verifiedProfileDetailsScope(value:unknown):string|undefined{return typeof value==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value)&&value!=="00000000-0000-0000-0000-000000000000"?value:undefined;}
export type DraftIdentity={accountId:number;serverScope:string;epoch:number;origin:string};
export const draftTextFields=[
 {name:"title",title:"Должность",max:100},{name:"team",title:"Команда",max:100},{name:"bio",title:"О себе",max:500},
 {name:"timezone",title:"Часовой пояс",max:128},{name:"status",title:"Статус",max:100},{name:"availability",title:"Доступность",max:16},
 {name:"workEmail",title:"Рабочий email",max:254},{name:"workPhone",title:"Рабочий телефон",max:48},{name:"workMessenger",title:"Рабочий мессенджер",max:120},
] as const;
export const draftContacts=[{name:"workEmail",visible:"workEmailVisible",title:"Рабочий email"},{name:"workPhone",visible:"workPhoneVisible",title:"Рабочий телефон"},{name:"workMessenger",visible:"workMessengerVisible",title:"Рабочий мессенджер"}] as const;
export const draftAvailability={"":"Не задана",available:"Доступен",away:"Отошёл",busy:"Занят",offline:"Не в сети"} as const;
export type TextField=typeof draftTextFields[number]["name"];
export type VisibilityField=typeof draftContacts[number]["visible"];
export type DraftValues=Record<TextField,string>&Record<VisibilityField,boolean>;
export type DraftOwner=DraftValues&{accountId:number;version:number};
export type DraftMember=Pick<DraftOwner,"accountId"|"title"|"team"|"bio"|"timezone"|"status"|"availability">&Partial<Pick<DraftOwner,"workEmail"|"workPhone"|"workMessenger">>;
export const draftDefaultValues=():DraftValues=>({title:"",team:"",bio:"",timezone:"",status:"",availability:"",workEmail:"",workPhone:"",workMessenger:"",workEmailVisible:false,workPhoneVisible:false,workMessengerVisible:false});
const id=(n:unknown):n is number=>typeof n==="number"&&Number.isSafeInteger(n)&&n>0;
const record=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const own=(v:object,k:string)=>Object.prototype.hasOwnProperty.call(v,k);
const keysExactly=(v:object,required:string[],optional:string[]=[])=>required.every(k=>own(v,k))&&Object.keys(v).every(k=>required.includes(k)||optional.includes(k));
function textField(name:TextField,value:unknown):string|undefined{
 if(typeof value!=="string")return;const field=draftTextFields.find(f=>f.name===name)!;const text=value.normalize("NFC").trim();
 if([...text].length>field.max||/[\uFFFD\p{Cs}]/u.test(text)||[...text].some(c=>(/\p{Cc}/u.test(c)&&!(name==="bio"&&(c==="\n"||c==="\t")))||(/\p{Cf}/u.test(c)&&c!=="\u200c"&&c!=="\u200d")))return;
 if(name==="timezone"&&text!==""&&text!=="UTC"&&!/^[A-Za-z0-9_+-]+(?:\/[A-Za-z0-9_+-]+)+$/.test(text))return;
 if(name==="availability"&&!own(draftAvailability,text))return;
 if(name==="workEmail"&&text!==""&&(!/^[\x21-\x7e]+@[^@]+$/.test(text)||text.split("@").length!==2||/[<>()\[\]",;:\\]/.test(text)||text.toLowerCase().endsWith("@service.phara.invalid")))return;
 if(name==="workPhone"&&text!==""&&(!/^\+?[0-9][0-9 ()-]*[0-9]$/.test(text)||text.replace(/\D/g,"").length<3||text.replace(/\D/g,"").length>20))return;
 if(name==="workMessenger"&&text!==""&&!/^(Telegram|Mattermost|Discord|Phara): @[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(text))return;
 return name==="workEmail"?text.toLowerCase():text;
}
const textNames=draftTextFields.map(f=>f.name),visibilityNames=draftContacts.map(f=>f.visible),valueNames=[...textNames,...visibilityNames];
export function normalizeDraftValues(raw:unknown):DraftValues|undefined{
 if(!record(raw)||!keysExactly(raw,valueNames))return;const out=draftDefaultValues();for(const name of textNames){const text=textField(name,raw[name]);if(text===undefined)return;out[name]=text;}
 for(const c of draftContacts){const visible=raw[c.visible];if(typeof visible!=="boolean"||(visible&&!out[c.name]))return;out[c.visible]=visible;}return out;
}
export function ownerValues(owner:DraftOwner):DraftValues {const out=draftDefaultValues();for(const f of textNames)out[f]=owner[f];for(const f of visibilityNames)out[f]=owner[f];return out;}
export function decodeDraftOwner(raw:unknown,actor:number):DraftOwner|undefined{
 if(!record(raw)||!keysExactly(raw,["accountId","version",...valueNames])||!id(actor)||raw.accountId!==actor||typeof raw.version!=="number"||!Number.isSafeInteger(raw.version)||raw.version<0)return;
 const {accountId,version,...fields}=raw;const values=normalizeDraftValues(fields);if(!values||Object.keys(values).some(k=>values[k as keyof DraftValues]!==fields[k])||(version===0&&JSON.stringify(values)!==JSON.stringify(draftDefaultValues())))return;
 return {accountId:actor,version,...values};
}
export function decodeDraftMember(raw:unknown,target:number):DraftMember|undefined{
 const workplace=textNames.filter(f=>!draftContacts.some(c=>c.name===f)),contacts=draftContacts.map(c=>c.name);
 if(!record(raw)||!id(target)||raw.accountId!==target||!keysExactly(raw,["accountId",...workplace],contacts))return;
 const out:Record<string,string|number>={accountId:target};for(const name of [...workplace,...contacts]){if(!own(raw,name))continue;const text=textField(name,raw[name]);if(text===undefined||text!==raw[name]||(contacts.some(c=>c===name)&&!text))return;out[name]=text;}
 return out as DraftMember;
}
export function newlyShared(before:DraftOwner,after:DraftValues){return draftContacts.filter(c=>after[c.visible]&&(!before[c.visible]||before[c.name]!==after[c.name])).map(c=>c.title);}
export class DraftProfileError extends Error{constructor(readonly status:number,readonly code:string){super(code);}}
export function draftIdentityKey(identity?:DraftIdentity,origin=globalThis.location?.origin):string|undefined{
 if(!identity||!id(identity.accountId)||!Number.isSafeInteger(identity.epoch)||identity.epoch<0||!verifiedProfileDetailsScope(identity.serverScope)||identity.origin!==origin)return;
 try{const u=new URL(identity.origin);if(u.origin!==identity.origin||!(u.protocol==="https:"||(u.protocol==="http:"&&["localhost","127.0.0.1"].includes(u.hostname))))return;}catch{return;}
 return JSON.stringify([identity.origin,identity.serverScope,identity.accountId,identity.epoch]);
}
/** Fixed routes, verified scope supplied by the authenticated shell, never a generic URL. */
export function makeProfileDetailsDraftAPI(scope:()=>DraftIdentity|undefined,onAuthLost:()=>void,request:typeof fetch=fetch,origin=globalThis.location?.origin){
 const key=()=>draftIdentityKey(scope(),origin);
 async function call(signal:AbortSignal,target?:number,input?:DraftValues,version?:number){
  const bound=scope(),initial=draftIdentityKey(bound,origin);if(!bound||!initial||signal.aborted||target!==undefined&&!id(target)||input!==undefined&&target!==undefined)throw new DraftProfileError(401,"scope");
  const actor=bound.accountId;let body:string|undefined,normalized:DraftValues|undefined;
  if(input!==undefined){normalized=normalizeDraftValues(input);if(!normalized||typeof version!=="number"||!Number.isSafeInteger(version)||version<0||version>=Number.MAX_SAFE_INTEGER)throw new DraftProfileError(400,"fields");body=JSON.stringify({version,...normalized});}
  const check=()=>{if(signal.aborted||key()!==initial)throw new DraftProfileError(401,"stale");};
  const response=await request("/api/auth/profile-details"+(target===undefined?"":"/"+target),{method:body===undefined?"GET":"PUT",headers:{"X-Phara-Account":String(actor),"X-Phara-Profile-Scope":bound.serverScope,...(body===undefined?{}:{"Content-Type":"application/json"})},credentials:"same-origin",cache:"no-store",redirect:"error",signal:AbortSignal.any([signal,AbortSignal.timeout(10000)]),body});check();
  if(response.status===401){onAuthLost();throw new DraftProfileError(401,"auth");}if(!response.ok)throw new DraftProfileError(response.status,"request");
  const raw:unknown=await response.json();check();if(record(raw)&&own(raw,"accountId")&&raw.accountId!==(target??actor))throw new DraftProfileError(502,"wrong-scope");const result=target===undefined?decodeDraftOwner(raw,actor):decodeDraftMember(raw,target);if(!result)throw new DraftProfileError(502,"malformed");
  if(normalized){const saved=result as DraftOwner;if(saved.version!==version!+1||JSON.stringify(ownerValues(saved))!==JSON.stringify(normalized))throw new DraftProfileError(502,"unconfirmed");}
  return result;
 }
 return {key,own:(signal:AbortSignal)=>call(signal) as Promise<DraftOwner>,save:(version:number,values:DraftValues,signal:AbortSignal)=>call(signal,undefined,values,version) as Promise<DraftOwner>,member:(target:number,signal:AbortSignal)=>call(signal,target) as Promise<DraftMember>};
}
export type ProfileDetailsDraftAPI=ReturnType<typeof makeProfileDetailsDraftAPI>;
