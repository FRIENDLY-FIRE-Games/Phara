// Client-side durable recent-history record, deliberately separate from native
// storage and authorization. A host must establish a current scope/membership
// grant before loading this record. Never store receipt capabilities.
import {cacheScopeID,validateCacheKey,strictCacheObject,type CacheKey} from "../client-cache-domain.js";
import {validMessage,sequence,historyPage,acceptedEvents,mergeMessages,type Message,type HistoryPage,type EventPage} from "./message-model.js";
export const DURABLE_HISTORY_MAX = 2*1024*1024;
type DurableMessage=Omit<Message,"receiptToken"|"receiptSummary">;
export type DurableHistory={schema:1;key:string;cursor:number;more:boolean;messages:DurableMessage[]};
export type ReplayedHistory={record:DurableHistory;statusIDs:string[];pinChanged:boolean};
function identity(key:CacheKey):string|undefined {
 const k=validateCacheKey(key);
 if(!k||k.scope.profile.platform==="browser-memory"||k.subject.kind!=="message-history"||k.subject.before!==undefined||k.subject.limit!==50)return;
 // Data belongs to the account/profile, not the UI tab. The native broker
 // must authorize each requesting tab independently.
 return JSON.stringify([cacheScopeID(k.scope),k.subject.kind,k.subject.channelId,k.subject.limit,k.subject.membershipGeneration]);
}
function row(m:Message):DurableMessage {
 const {receiptToken,receiptSummary,...rest}=m;
 // Explicit projection is intentional: don't accidentally persist future
 // session-scoped capability fields or optimistic UI objects.
 const {id,channelId,messageSeq,authorId,clientMessageId,createdAt,version,schemaVersion,body,plainText,attachments}=rest;
 return JSON.parse(JSON.stringify({id,channelId,messageSeq,authorId,clientMessageId,createdAt,version,schemaVersion,body,plainText,attachments:attachments?.map(({id,filename,size,contentType,presentation})=>({id,filename,size,contentType,presentation}))}));
}
const fits=(v:unknown)=>new TextEncoder().encode(JSON.stringify(v)).length<=DURABLE_HISTORY_MAX;
export function seedDurableHistory(key:CacheKey,page:HistoryPage):DurableHistory|undefined {
 const id=identity(key); if(!id||key.subject.kind!=="message-history")return;
 try {
  const validated=historyPage(page,key.subject.channelId);
  if(validated.messages.length>50||validated.messages.some(m=>m.threadRootId))return;
  const record:DurableHistory={schema:1,key:id,cursor:validated.serverCursor,more:validated.more,messages:validated.messages.map(row)};
  return readDurableHistory(key,record);
 }catch{return;}
}
export function readDurableHistory(key:CacheKey,raw:unknown):DurableHistory|undefined {
 const id=identity(key); if(!id||key.subject.kind!=="message-history")return;
 try{
  const v=strictCacheObject(raw,["schema","key","cursor","more","messages"]);
  if(!v||v.schema!==1||v.key!==id||!sequence(v.cursor)||typeof v.more!=="boolean"||!Array.isArray(v.messages)||v.messages.length>50||v.more&&!v.messages.length||!fits(v))return;
  const rows:DurableMessage[]=[];let previous=0;const ids=new Set<string>();
  for(const m of v.messages){
   if(!strictCacheObject(m,["id","channelId","messageSeq","authorId","createdAt","version","schemaVersion","body","plainText"],["clientMessageId","attachments"])||!validMessage(m,key.subject.channelId)||m.messageSeq<=previous||ids.has(m.id))return;
   previous=m.messageSeq;ids.add(m.id);rows.push(row(m));
  }
  return {schema:1,key:id,cursor:v.cursor,more:v.more,messages:rows};
 }catch{return;}
}
// The caller must pass the complete authenticated event replay. Partial replay,
// revocation, expired cursor, or a gap must not advance committed disk state.
// The caller should fall back to a live snapshot when this function refuses.
export function reconcileDurableHistory(key:CacheKey,raw:unknown,pages:readonly EventPage[]):ReplayedHistory|undefined {
 const initial=readDurableHistory(key,raw);
 if(!initial||key.subject.kind!=="message-history"||pages.length===0||pages.length>4)return;
 let cursor=initial.cursor,rows=initial.messages,more=initial.more,pinChanged=false;
 const status=new Set<string>(),removed=new Set<string>();
 try{
  for(const [index,page] of pages.entries()){
   const delta=acceptedEvents(page,key.subject.channelId,cursor);
   if(delta.more!==(index<pages.length-1))return;
   cursor=delta.cursor;pinChanged||=delta.pinChanged;
   delta.statusIDs.forEach(id=>status.add(id));
   delta.removedIDs.forEach(id=>removed.add(id));
   rows=mergeMessages(rows,delta.messages.filter(m=>!m.threadRootId&&!removed.has(m.id)).map(row)).filter(m=>!removed.has(m.id));

  }
  if(rows.length>50){more=true;rows=rows.slice(-50);}
  if(more&&!rows.length)return;
  const record={...initial,cursor,more,messages:rows};
  if(!readDurableHistory(key,record))return;
  return {record,statusIDs:[...status].filter(id=>!removed.has(id)),pinChanged};
 }catch{return;}
}
// Tokens must be acquired fresh for any read-receipt action. This view cannot
// acknowledge previous messages just because they were cached on disk.
export function durableHistoryView(record:DurableHistory):HistoryPage {
 const messages=record.messages.map(row);
 return {messages,serverCursor:record.cursor,more:record.more,before:record.more?messages[0]?.messageSeq:undefined};
}

// A narrow orchestration seam for the authorized native broker: the broker
// derives key from current live account/route/membership and owns encrypted
// atomic I/O, not renderer-selected files. Cache failures are disposable.
export type DurableHistoryTransport={
 current():void;
 read():Promise<unknown>;
 write(record:DurableHistory):Promise<void>;
 remove():Promise<void>;
 history():Promise<HistoryPage>;
 events(after:number):Promise<EventPage>;
 isCursorReset(error:unknown):boolean;
 isDenied(error:unknown):boolean;
};
export async function syncDurableRecentHistory(key:CacheKey,transport:DurableHistoryTransport):Promise<{source:"snapshot"|"replay";page:HistoryPage;record?:DurableHistory;statusIDs:string[];pinChanged:boolean}>{
 const current=()=>transport.current();
 const remove=async()=>{try{current();await transport.remove();}catch{}};
 const save=async(record:DurableHistory)=>{current();try{await transport.write(record);}catch{}current();};
 current();let raw:unknown;try{raw=await transport.read();}catch{}current();
 const initial=readDurableHistory(key,raw);
 try{
  if(initial){
   const pages:EventPage[]=[];let cursor=initial.cursor;
   try{
    for(let i=0;i<4;i++){
     current();const page=await transport.events(cursor);current();pages.push(page);
     const delta=acceptedEvents(page,key.subject.kind==="message-history"?key.subject.channelId:"",cursor);
     cursor=delta.cursor;if(!delta.more)break;
    }
   }catch(error){if(!transport.isCursorReset(error))throw error;pages.length=0;}
   const next=reconcileDurableHistory(key,initial,pages);
   if(next){await save(next.record);return {source:"replay",page:durableHistoryView(next.record),...next};}
   await remove();current();
  }else if(raw!==undefined){await remove();current();}
  const page=await transport.history();current();
  const record=seedDurableHistory(key,page);
  if(record)await save(record);
  return {source:"snapshot",page,record,statusIDs:[],pinChanged:false};
 }catch(error){if(transport.isDenied(error))await remove();throw error;}
}
