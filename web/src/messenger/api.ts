import type { Channel, Person, Preferences, Session } from "./model.js";
export class MessengerError extends Error {constructor(readonly status:number,readonly code:string){super(code);}}
const base="/api/messenger/v1";
const safeId=(value:string)=>{if(!/^[A-Za-z0-9_-]{1,100}$/.test(value))throw new Error("Invalid channel ID");return value;};
const accountId=(value:number)=>{if(!Number.isSafeInteger(value)||value<1)throw new Error("Invalid account ID");return String(value);};
export type ChannelInput = Pick<Channel,"kind"|"visibility"|"name"|"description"|"emoji">;
export type ChannelEdit = Pick<Channel,"version"|"name"|"description"|"emoji">;
// The gateway owns capability injection. Never forward a bearer or arbitrary route.
export class MessengerAPI {
  private bound?:Session;private bindingGeneration=0;
  constructor(private readonly request:typeof fetch=(...args)=>fetch(...args)){}
  clear(){this.bound=undefined;this.bindingGeneration++;}
  requestJSON<T>(route:string,method="GET",body?:unknown,signal?:AbortSignal):Promise<T>{return this.json<T>(route,method,body,signal,false);}
  private async json<T>(route:string,method="GET",body?:unknown,signal?:AbortSignal,session=false):Promise<T>{
    if(!route.startsWith("/")||route.startsWith("//")||route.includes("\\")||route.includes("#"))throw new Error("Invalid messenger route");
    if(!new URL(base+route,"https://api.invalid").pathname.startsWith(base+"/"))throw new Error("Invalid messenger route");
    if(!session&&!this.bound)throw new MessengerError(401,"messenger-session");
    const headers=new Headers({Accept:"application/json"});
    if(body!==undefined)headers.set("Content-Type","application/json");
    if(!session&&this.bound)headers.set("X-Phara-Account",accountId(this.bound.accountId));
    const r=await this.request(base+route,{method,headers,credentials:"same-origin",cache:"no-store",redirect:"error",signal,body:body===undefined?undefined:JSON.stringify(body)});
    if(!r.ok){let code="request";try{const error=await r.json();if(typeof error?.error==="string")code=error.error;}catch{/* No JSON response. */}throw new MessengerError(r.status,code);}
    return r.status===204?undefined as T:await r.json() as T;
  }
  async session(signal?:AbortSignal):Promise<Session>{
    const generation=this.bindingGeneration;const s=await this.json<Session>("/session","GET",undefined,signal,true);
    if(signal?.aborted||generation!==this.bindingGeneration)throw new DOMException("Aborted","AbortError");
    accountId(s.accountId);
    if(typeof s.serverScope!=="string"||!s.serverScope)throw new MessengerError(401,"messenger-session");
    if(this.bound&&(this.bound.accountId!==s.accountId||this.bound.serverScope!==s.serverScope)){this.clear();throw new MessengerError(401,"messenger-session-changed");}
    this.bound=s;return s;
  }
  channels(signal?:AbortSignal){return this.requestJSON<{channels:Channel[]}>("/channels","GET",undefined,signal).then(r=>r.channels);}
  directory(query:string,signal?:AbortSignal){return this.requestJSON<{channels:Channel[]}>("/channels?"+new URLSearchParams({directory:"public",q:query}),"GET",undefined,signal).then(r=>r.channels);}
  create(body:ChannelInput){return this.requestJSON<Channel>("/channels","POST",body);}
  join(id:string){return this.requestJSON<Channel>(`/channels/${safeId(id)}/join`,"POST",{});}
  edit(id:string,body:ChannelEdit){return this.requestJSON<Channel>(`/channels/${safeId(id)}`,"PUT",body);}
  members(id:string,signal?:AbortSignal){return this.requestJSON<{people:Person[]}>(`/channels/${safeId(id)}/members`,"GET",undefined,signal).then(r=>r.people);}
  invite(id:string,person:number){return this.requestJSON<void>(`/channels/${safeId(id)}/members/${accountId(person)}`,"PUT",{});}
  remove(id:string,person:number){return this.requestJSON<void>(`/channels/${safeId(id)}/members/${accountId(person)}`,"DELETE");}
  people(q:string,signal?:AbortSignal){return this.requestJSON<{people:Person[]}>("/people?"+new URLSearchParams({q}),"GET",undefined,signal).then(r=>r.people);}
  direct(id:number){return this.requestJSON<Channel>(`/direct/${accountId(id)}`,"POST",{});}
  preferences(signal?:AbortSignal){return this.requestJSON<Preferences>("/navigation/preferences","GET",undefined,signal);}
  savePreferences(value:Preferences){return this.requestJSON<Preferences>("/navigation/preferences","PUT",value);}
}
