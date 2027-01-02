import {androidMemberListPort,readAndroidMemberList} from "./android-member-list-cache.js";
import {androidDiscussionPagePort,readAndroidDiscussionPage} from "./android-discussion-page-cache.js";
import {DISCUSSIONS_CAPABILITY,decodeDiscussionPage,type DiscussionPage} from "./discussion-model.js";
import {androidHistoryPort,readAndroidHistory,readAndroidOlderHistory} from "./android-history-cache.js";
import {sameChannelAuthority,validChannelAuthority,type Channel,type Person,type Preferences,type Session} from "./model.js";
import {historyPage,sequence,UUID,type HistoryPage} from "./message-model.js";
import {ATTACHMENT_CAPABILITY,IMAGE_CAPABILITY,MAX_ATTACHMENT_BYTES} from "./attachment-model.js";
export class MessengerError extends Error {constructor(readonly status:number,readonly code:string,readonly retryAfterSeconds?:number){super(code);}}
const base="/api/messenger/v1";
const safeId=(value:string)=>{if(!/^[A-Za-z0-9_-]{1,100}$/.test(value))throw new Error("Invalid channel ID");return value;};
const accountId=(value:number)=>{if(!Number.isSafeInteger(value)||value<1)throw new Error("Invalid account ID");return String(value);};
export type ChannelInput = Pick<Channel,"kind"|"visibility"|"name"|"description"|"emoji">;
export type ChannelEdit = Pick<Channel,"version"|"name"|"description"|"emoji">;
// The gateway owns capability injection. Never forward a bearer or arbitrary route.
export class MessengerAPI {
  private bound?:Session;private bindingGeneration=0;private readonly historyFlights=new Set<{channel:Channel;key:string;invalidated:boolean}>();
  private listGeneration=0;private listMemory?:{tag:string;raw:string};
  private historyMemory=new Map<string,{channel:Channel;tag:string;raw:string}>();
  private static readonly historyTag=/^"phara-history-v1-[a-f0-9]{64}"$/;
  private static readonly historyMaxBytes=2*1024*1024;
  private static readonly historyMaxPages=8;
  constructor(private readonly request:typeof fetch=(...args)=>fetch(...args)){}
  clear(){this.bound=undefined;this.bindingGeneration++;this.invalidateHistory();this.invalidateChannelList();}
  invalidateChannelList(){this.listGeneration++;this.listMemory=undefined;}
  invalidateHistory(channelId?:string){for(const flight of this.historyFlights)if(!channelId||flight.channel.id===channelId){flight.invalidated=true;this.historyFlights.delete(flight);}for(const [key,value] of this.historyMemory)if(!channelId||value.channel.id===channelId)this.historyMemory.delete(key);}
  pruneHistory(channels:readonly Channel[]){const current=new Map(channels.map(c=>[c.id,c]));const invalid=new Set<string>();for(const value of [...this.historyMemory.values(),...this.historyFlights]){const channel=current.get(value.channel.id);if(!channel||!sameChannelAuthority(channel,value.channel))invalid.add(value.channel.id);}for(const id of invalid)this.invalidateHistory(id);}
  // Only process-local, already-authorized history representations; never browser or disk storage.
  private historyCacheSessionMatches(identity:Session){const bound=this.bound;return !!bound&&bound.accountId===identity.accountId&&bound.serverScope===identity.serverScope&&bound.platformAdmin===identity.platformAdmin&&JSON.stringify([...bound.capabilities].sort())===JSON.stringify([...identity.capabilities].sort());}
  inactiveHistoryCount(identity:Session,activeChannel?:string):number|undefined{if(!this.historyCacheSessionMatches(identity)||activeChannel!==undefined&&!UUID.test(activeChannel))return undefined;let count=0;for(const value of this.historyMemory.values())if(value.channel.id!==activeChannel)count++;return count;}
  clearInactiveHistory(identity:Session,activeChannel?:string):number|undefined{const count=this.inactiveHistoryCount(identity,activeChannel);if(count===undefined)return;const ids=new Set<string>();for(const value of [...this.historyMemory.values(),...this.historyFlights])if(value.channel.id!==activeChannel)ids.add(value.channel.id);for(const id of ids)this.invalidateHistory(id);return count;}
  async history(channel:Channel,before?:number,signal?:AbortSignal):Promise<HistoryPage>{
    const bound=this.bound;if(!bound)throw new MessengerError(401,"messenger-session");
    if(!UUID.test(channel.id)||!channel.member||!validChannelAuthority(channel)||before!==undefined&&!sequence(before,1))throw Error("invalid-history-request");
    const binding=this.bindingGeneration,key=channel.id+":"+(before??0),flight={channel:{...channel,peer:channel.peer?{...channel.peer}:undefined},key,invalidated:false};
    // A newer identical request wins over an older delayed response. Different pages
    // remain independent, unless the observed channel authority has changed.
    for(const previous of this.historyFlights)if(previous.channel.id===channel.id&&(previous.key===key||!sameChannelAuthority(previous.channel,flight.channel))){previous.invalidated=true;this.historyFlights.delete(previous);}
    for(const [oldKey,value] of this.historyMemory)if(value.channel.id===channel.id&&!sameChannelAuthority(value.channel,flight.channel))this.historyMemory.delete(oldKey);
    const entry=this.historyMemory.get(key);
    const cached=entry&&sameChannelAuthority(flight.channel,entry.channel)?entry:undefined;
    if(entry&&!cached)this.historyMemory.delete(key);
    const route=base+`/channels/${flight.channel.id}/messages?${before===undefined?"":`before=${before}&`}limit=50`;
    const headers=new Headers({Accept:"application/json","X-Phara-Account":accountId(bound.accountId)});if(cached)headers.set("If-None-Match",cached.tag);
    const active=()=>!signal?.aborted&&!flight.invalidated&&binding===this.bindingGeneration&&this.bound?.accountId===bound.accountId&&this.bound.serverScope===bound.serverScope;
    const current=()=>{if(!active())throw new DOMException("Aborted","AbortError");};
    const parse=(raw:string)=>{const page=historyPage(JSON.parse(raw),flight.channel.id);if(page.messages.some(m=>m.threadRootId||before!==undefined&&m.messageSeq>=before))throw Error("invalid-history-page");return page;};
    try{
      this.historyFlights.add(flight);
      // Native bridge chooses exact selected channel and current host identity.
      // Recent history uses replay; older history only passes a checked numeric
      // before sequence, not a URL, renderer body, identity or membership.
      if(typeof window!=="undefined"){
        const native=(window as Window&{pharaMessengerHistoryCache?:{read:()=>Promise<unknown>;readOlder?:(before:number)=>Promise<unknown>}}).pharaMessengerHistoryCache;
        const android=androidHistoryPort();
        const read=before===undefined?(native&&typeof native.read==="function"?()=>native.read():android?()=>readAndroidHistory(android,signal):undefined)
          :(native&&typeof native.readOlder==="function"?()=>native.readOlder!(before):android?()=>readAndroidOlderHistory(android,before,signal):undefined);
        if(read){
          let result:unknown;try{result=await read();}catch{/* ordinary authorized route remains available */}
          current();
          if(result&&typeof result==="object"){
            const v=result as {accountId?:unknown;serverScope?:unknown;channelId?:unknown;source?:unknown;before?:unknown;page?:unknown};
            const matching=before===undefined?(v.source==="snapshot"||v.source==="replay")&&v.before===undefined:
              (v.source==="older-200"||v.source==="older-304")&&v.before===before;
            if(v.accountId===bound.accountId&&v.serverScope===bound.serverScope&&v.channelId===flight.channel.id&&matching){
              try{const page=historyPage(v.page as HistoryPage,flight.channel.id);if(!page.messages.some(m=>m.threadRootId||before!==undefined&&m.messageSeq>=before)){current();return page;}}catch{/* malformed bridge response: ordinary request */}
            }
          }
        }
      }
      const r=await this.request(route,{method:"GET",headers,credentials:"same-origin",cache:"no-store",redirect:"error",signal});current();
      const tag=r.headers.get("ETag");
      if(r.status===304){if(!cached||tag!==cached.tag||this.historyMemory.get(key)!==cached||r.headers.get("Cache-Control")!=="no-store")throw Error("invalid-history-validator");const page=parse(cached.raw);current();this.historyMemory.delete(key);this.historyMemory.set(key,cached);return page;}
      if(!r.ok){let code="request";try{const error=await r.json();if(typeof error?.error==="string")code=error.error;}catch{}current();throw new MessengerError(r.status,code);}
      if(r.status!==200)throw Error("invalid-history-status");
      const raw=await r.text();current();const page=parse(raw);this.historyMemory.delete(key);
      if(tag&&MessengerAPI.historyTag.test(tag)&&r.headers.get("Cache-Control")==="no-store"&&raw.length*2<=MessengerAPI.historyMaxBytes){
        this.historyMemory.set(key,{channel:flight.channel,tag,raw});
        while(this.historyMemory.size>MessengerAPI.historyMaxPages||[...this.historyMemory.values()].reduce((sum,v)=>sum+v.raw.length*2,0)>MessengerAPI.historyMaxBytes)this.historyMemory.delete(this.historyMemory.keys().next().value!);
      }
      return page;
    }catch(error){if(active()){if(error instanceof MessengerError&&error.status===401)this.invalidateHistory();else this.invalidateHistory(flight.channel.id);}throw error;}finally{this.historyFlights.delete(flight);}
  }
  requestJSON<T>(route:string,method="GET",body?:unknown,signal?:AbortSignal,channelVersion?:number):Promise<T>{return this.json<T>(route,method,body,signal,false,channelVersion); }
  private async json<T>(route:string,method="GET",body?:unknown,signal?:AbortSignal,session=false,channelVersion?:number):Promise<T>{
    if(!route.startsWith("/")||route.startsWith("//")||route.includes("\\")||route.includes("#"))throw new Error("Invalid messenger route");
    if(!new URL(base+route,"https://api.invalid").pathname.startsWith(base+"/"))throw new Error("Invalid messenger route");
    if(!session&&!this.bound)throw new MessengerError(401,"messenger-session");
    const multipart=typeof FormData!=="undefined"&&body instanceof FormData;
    if(multipart&&(method!=="POST"||!/^\/channels\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\/messages$/.test(route)||!this.bound?.capabilities.includes(ATTACHMENT_CAPABILITY)))throw new MessengerError(503,"attachments-disabled");
    if(multipart&&body.has("images")&&!this.bound?.capabilities.includes(IMAGE_CAPABILITY))throw new MessengerError(503,"attachment-images-disabled");
    const headers=new Headers({Accept:"application/json"});
    if(multipart){if(typeof channelVersion!=="number"||!Number.isSafeInteger(channelVersion)||channelVersion<1)throw Error("invalid-attachment-channel-version");headers.set("X-Phara-Channel-Version",String(channelVersion));}else if(channelVersion!==undefined)throw Error("unexpected-attachment-channel-version");
    if(body!==undefined&&!multipart)headers.set("Content-Type","application/json");
    if(!session&&this.bound)headers.set("X-Phara-Account",accountId(this.bound.accountId));
    const r=await this.request(base+route,{method,headers,credentials:"same-origin",cache:"no-store",redirect:"error",signal,body:body===undefined?undefined:multipart?body:JSON.stringify(body)});
    if(!r.ok){let code="request";try{const error=await r.json();if(typeof error?.error==="string")code=error.error;}catch{/* No JSON response. */}const retry=r.headers.get("Retry-After"),seconds=retry&&/^\d{1,3}$/.test(retry)?Math.min(300,Number(retry)):undefined;throw new MessengerError(r.status,code,seconds);}
    return r.status===204?undefined as T:await r.json() as T;
  }
  async downloadAttachment(channelId:string,messageId:string,attachmentId:string,expectedSize:number,signal?:AbortSignal):Promise<Blob>{
    const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
    if(![channelId,messageId,attachmentId].every(v=>uuid.test(v))||!Number.isSafeInteger(expectedSize)||expectedSize<1||expectedSize>MAX_ATTACHMENT_BYTES)throw Error("invalid-attachment");
    const bound=this.bound,generation=this.bindingGeneration;if(!bound)throw new MessengerError(401,"messenger-session");
    const route=base+"/channels/"+channelId+"/messages/"+messageId+"/attachments/"+attachmentId;
    const r=await this.request(route,{method:"GET",headers:{Accept:"application/octet-stream","X-Phara-Account":accountId(bound.accountId)},credentials:"same-origin",cache:"no-store",redirect:"error",signal});
    if(!r.ok){const retry=r.headers.get("Retry-After"),seconds=retry&&/^\d{1,3}$/.test(retry)?Math.min(300,Number(retry)):undefined;throw new MessengerError(r.status,"attachment-download",seconds);}
    const length=r.headers.get("Content-Length");
    if(r.headers.get("Content-Type")?.toLowerCase()!=="application/octet-stream"||length!==null&&length!==String(expectedSize)||!r.body){try{await r.body?.cancel();}catch{}throw Error("invalid-attachment-response");}
    const reader=r.body.getReader(),bytes=new Uint8Array(expectedSize);let received=0;
    try{for(;;){const {done,value}=await reader.read();if(done)break;if(!value||received+value.length>expectedSize)throw Error("invalid-attachment-size");bytes.set(value,received);received+=value.length;}}
    finally{try{await reader.cancel();}catch{}reader.releaseLock();}
    if(received!==expectedSize)throw Error("invalid-attachment-size");if(signal?.aborted)throw new DOMException("Aborted","AbortError");if(generation!==this.bindingGeneration||this.bound?.accountId!==bound.accountId||this.bound.serverScope!==bound.serverScope)throw new MessengerError(401,"attachment-scope-changed");
    return new Blob([bytes],{type:"application/octet-stream"});
  }
  async session(signal?:AbortSignal):Promise<Session>{
    const generation=this.bindingGeneration;const s=await this.json<Session>("/session","GET",undefined,signal,true);
    if(signal?.aborted||generation!==this.bindingGeneration)throw new DOMException("Aborted","AbortError");
    accountId(s.accountId);
    if(typeof s.serverScope!=="string"||!s.serverScope)throw new MessengerError(401,"messenger-session");
    if(this.bound&&(this.bound.accountId!==s.accountId||this.bound.serverScope!==s.serverScope)){this.clear();throw new MessengerError(401,"messenger-session-changed");}
    if(this.bound&&(this.bound.platformAdmin!==s.platformAdmin||JSON.stringify([...this.bound.capabilities].sort())!==JSON.stringify([...s.capabilities].sort()))){this.invalidateHistory();this.invalidateChannelList();}
    this.bound=s;return s;
  }
  async channels(signal?:AbortSignal):Promise<Channel[]>{
    const bound=this.bound;if(!bound)throw new MessengerError(401,"messenger-session");
    const generation=++this.listGeneration,binding=this.bindingGeneration,cached=this.listMemory;
    const headers=new Headers({Accept:"application/json","X-Phara-Account":accountId(bound.accountId)});if(cached)headers.set("If-None-Match",cached.tag);
    const live=()=>generation===this.listGeneration&&binding===this.bindingGeneration&&this.bound?.accountId===bound.accountId&&this.bound.serverScope===bound.serverScope;
    const active=()=>!signal?.aborted&&live();
    const current=()=>{if(!active())throw new DOMException("Aborted","AbortError");};
    const parse=(raw:string)=>{const list=JSON.parse(raw)?.channels,ids=new Set<string>();if(!Array.isArray(list)||list.length>1000)throw Error("messenger-channel-list");for(const c of list){if(!c||!UUID.test(c.id)||ids.has(c.id)||typeof c.member!=="boolean"||!validChannelAuthority(c))throw Error("messenger-channel-list");ids.add(c.id);}return list as Channel[];};
    try{
      if(typeof window!=="undefined"){
        const native=(window as Window&{pharaMessengerMemberListCache?:{read:()=>Promise<unknown>}}).pharaMessengerMemberListCache;
        const android=androidMemberListPort();
        if(native&&typeof native.read==="function"||android){
          let result:unknown;try{result=await (native&&typeof native.read==="function"?native.read():readAndroidMemberList(android!,signal));}catch{/* ordinary authorized route remains available */}
          current();
          if(result&&typeof result==="object"){
            const v=result as {accountId?:unknown;serverScope?:unknown;channels?:unknown;source?:unknown};
            if(v.accountId===bound.accountId&&v.serverScope===bound.serverScope&&(v.source==="live-200"||v.source==="live-304")){
              try{const list=parse(JSON.stringify({channels:v.channels}));if(list.every(c=>c.member)){current();return list;}}catch{/* malformed bridge result */}
            }
          }
        }
      }
      const r=await this.request(base+"/channels",{method:"GET",headers,credentials:"same-origin",cache:"no-store",redirect:"error",signal});current();
      const tag=r.headers.get("ETag");
      if(r.status===304){if(!cached||this.listMemory!==cached||tag!==cached.tag||r.headers.get("Cache-Control")!=="no-store")throw Error("invalid-channel-list-validator");const list=parse(cached.raw);current();return list;}
      if(!r.ok){let code="request";try{const error=await r.json();if(typeof error?.error==="string")code=error.error;}catch{}current();throw new MessengerError(r.status,code);}
      if(r.status!==200)throw Error("invalid-channel-list-status");const raw=await r.text();current();const list=parse(raw);this.listMemory=undefined;
      if(tag&&/^"phara-member-list-v1-[a-f0-9]{64}"$/.test(tag)&&r.headers.get("Cache-Control")==="no-store"&&raw.length*2<=1024*1024&&list.every(c=>c.member))this.listMemory={tag,raw};return list;
    }catch(error){if(live())this.invalidateChannelList();throw error;}
  }
  async discussions(unreadOnly:boolean,offset:number,signal?:AbortSignal):Promise<DiscussionPage>{
    const bound=this.bound;if(!bound||!bound.capabilities.includes(DISCUSSIONS_CAPABILITY))throw new MessengerError(401,"messenger-session");
    if(typeof unreadOnly!=="boolean"||!Number.isSafeInteger(offset)||offset<0||offset>5000)throw Error("discussion-page-request");
    const generation=this.bindingGeneration,current=()=>{if(signal?.aborted||generation!==this.bindingGeneration||this.bound?.accountId!==bound.accountId||this.bound.serverScope!==bound.serverScope||!this.bound.capabilities.includes(DISCUSSIONS_CAPABILITY))throw new DOMException("Aborted","AbortError");};
    const route="/discussions?unread="+Number(unreadOnly)+"&offset="+offset;
    if(offset===0&&typeof window!=="undefined"){
      const native=(window as Window&{pharaMessengerDiscussionCache?:{read:(unreadOnly:boolean)=>Promise<unknown>}}).pharaMessengerDiscussionCache,android=androidDiscussionPagePort();
      if(native&&typeof native.read==="function"||android){let result:unknown;try{result=await (native&&typeof native.read==="function"?native.read(unreadOnly):readAndroidDiscussionPage(android!,unreadOnly,signal));}catch{/* only ordinary current authorized request may follow */}current();
        if(result&&typeof result==="object"){const r=result as {page?:unknown;source?:unknown;accountId?:unknown;serverScope?:unknown;unreadOnly?:unknown};
          if(r.accountId===bound.accountId&&r.serverScope===bound.serverScope&&r.unreadOnly===unreadOnly&&(r.source==="live-200"||r.source==="live-304")){const page=decodeDiscussionPage(r.page);if(page&&(!unreadOnly||page.rows.every(row=>row.unread>0))){current();return page;}}
        }
      }
    }
    const raw=await this.requestJSON<unknown>(route,"GET",undefined,signal);current();const page=decodeDiscussionPage(raw);if(!page||unreadOnly&&page.rows.some(row=>row.unread===0))throw Error("discussion-page");return page;
  }
  directory(query:string,signal?:AbortSignal){return this.requestJSON<{channels:Channel[]}>("/channels?"+new URLSearchParams({directory:"public",q:query}),"GET",undefined,signal).then(r=>r.channels);}
  create(body:ChannelInput){this.invalidateChannelList();return this.requestJSON<Channel>("/channels","POST",body);}
  join(id:string){this.invalidateChannelList();return this.requestJSON<Channel>(`/channels/${safeId(id)}/join`,"POST",{});}
  edit(id:string,body:ChannelEdit){this.invalidateChannelList();return this.requestJSON<Channel>(`/channels/${safeId(id)}`,"PUT",body);}
  members(id:string,signal?:AbortSignal){return this.requestJSON<{people:Person[]}>(`/channels/${safeId(id)}/members`,"GET",undefined,signal).then(r=>r.people);}
  invite(id:string,person:number){this.invalidateChannelList();return this.requestJSON<void>(`/channels/${safeId(id)}/members/${accountId(person)}`,"PUT",{});}
  remove(id:string,person:number){this.invalidateChannelList();return this.requestJSON<void>(`/channels/${safeId(id)}/members/${accountId(person)}`,"DELETE");}
  people(q:string,signal?:AbortSignal){return this.requestJSON<{people:Person[]}>("/people?"+new URLSearchParams({q}),"GET",undefined,signal).then(r=>r.people);}
  direct(id:number){this.invalidateChannelList();return this.requestJSON<Channel>(`/direct/${accountId(id)}`,"POST",{});}
  preferences(signal?:AbortSignal){return this.requestJSON<Preferences>("/navigation/preferences","GET",undefined,signal);}
  savePreferences(value:Preferences){return this.requestJSON<Preferences>("/navigation/preferences","PUT",value);}
}
