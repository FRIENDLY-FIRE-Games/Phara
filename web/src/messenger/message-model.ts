import type { Channel } from "./model.js";
import type { JSONContent } from "@tiptap/core";
import {validReceiptToken,validSummary,type ReceiptSummary} from "./receipt-model.js";
import {channelMentionReviewAttrs} from "./channel-mention-review-contract.js";
import {validAttachments,type MessageAttachment} from "./attachment-model.js";
export type MessageReferenceInput={kind:"reply"|"quote"|"forward";channelId:string;messageId:string;version:number;quote?:{start:number;end:number}};
export type Message = { id:string;channelId:string;messageSeq:number;authorId:number;clientMessageId?:string;createdAt:string;version:number;schemaVersion:1;body:JSONContent;plainText:string;receiptToken?:string;receiptSummary?:ReceiptSummary;threadRootId?:string;attachments?:MessageAttachment[] };
export type MessageInput = {clientMessageId:string;schemaVersion:1;body:JSONContent;reference?:MessageReferenceInput;threadRootId?:string};
export type MessageResult = {message:Message;eventSeq:number;duplicate:boolean};
export type HistoryPage = {messages:Message[];before?:number;serverCursor:number;more:boolean};
export type EventItem = {eventSeq:number;type:"message.created";message:Message}|{eventSeq:number;type:"receipt.advanced"|"reaction.changed"|"pin.changed"|"message.hidden"|"message.deleted";messageIds:string[]};
export type EventPage = {events:EventItem[];cursor:number;more:boolean};
export type EventBatch = EventPage & {type:"events";channelId:string};
export type Pending = {clientMessageId:string;channelId:string;authorId:number;createdAt:string;body:JSONContent;plainText:string;status:"pending"|"queued"|"failed";error?:string;attempts:number;retryable:boolean;reference?:MessageReferenceInput;threadRootId?:string;files?:readonly File[];attachmentAuthority?:Channel};
export type TimelineItem=Message|Pending;
export const UUID=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export const messageID=(item:TimelineItem)=>"id" in item?item.id:"pending:"+item.clientMessageId;
export const sequence=(n:unknown,min=0):n is number=>Number.isSafeInteger(n)&&Number(n)>=min;
export const MESSAGE_MAX=4000, JSON_MAX=32*1024, HISTORY_LIMIT=1200;
export const EMPTY_MESSAGE:JSONContent={type:"doc",content:[{type:"paragraph"}]};
const marks=new Set(["bold","italic","strike","underline","code","link"]);
const blocks=new Set(["paragraph","codeBlock","blockquote","bulletList","orderedList"]);
const safeText=(value:string)=>!/[\u0000-\u0008\u000b-\u001f\u007f-\u009f]/u.test(value);
const handle=/^[a-z0-9][a-z0-9._-]{0,31}$/;
export function messageURL(raw:unknown):string|undefined{
  if(typeof raw!=="string"||raw.length>2048||!/^https?:\/\//i.test(raw)||/[\s\u0000-\u001f\u007f\\]/u.test(raw))return;
  try{const parsed=new URL(raw);if(parsed.hostname&&!parsed.username&&!parsed.password&&["https:","http:"].includes(parsed.protocol))return parsed.href;}catch{}
}
// Canonicalize the exact server schema; never silently drop unsupported content.
type PreparedMessage={body:JSONContent;text:string;length:number;valid:boolean;error?:string};
export function prepareMessage(body:JSONContent,scope:string):PreparedMessage{return prepareMessageWithReview(body,scope,false);}
export function prepareChannelMentionReviewMessage(body:JSONContent,scope:string):PreparedMessage{return prepareMessageWithReview(body,scope,true);}
function prepareMessageWithReview(body:JSONContent,scope:string,channelMentionReview:boolean):PreparedMessage{
  let nodes=0,refs=0,paragraphs=0,text="";const emojis=new Set<string>();
  const fail=()=>{throw Error("Формат сообщения не поддерживается");};
  function walk(node:JSONContent,depth:number,literal=false,specialExcluded=false):JSONContent {
    if(depth>12||++nodes>512||!node||typeof node.type!=="string")return fail();
    const kind=node.type,out:JSONContent={type:kind};const children=node.content??[];
    if(kind==="text"||kind==="hardBreak"){
      if(children.length||Object.keys(node.attrs??{}).length)return fail();
      if(kind==="text"){if(typeof node.text!=="string"||!node.text||!safeText(node.text))return fail();out.text=node.text;text+=node.text;}else{text+="\n";if(node.text)return fail();}
      if(node.marks?.length){if(literal)return fail();const seen=new Set<string>();out.marks=node.marks.map(m=>{if(!marks.has(m.type)||seen.has(m.type))return fail();seen.add(m.type);if(m.type==="link"){const href=messageURL(m.attrs?.href);if(!href||Object.entries(m.attrs??{}).some(([k,v])=>k!=="href"&&(!["target","rel","class","title"].includes(k)||v!=null)))return fail();return {type:"link",attrs:{href}};}if(Object.keys(m.attrs??{}).length)return fail();return {type:m.type};});if(seen.has("code")&&seen.size>1)return fail();}
      if(kind==="text"&&!literal&&!out.marks?.some(m=>m.type==="code"))for(const match of (out.text??"").matchAll(/:emoji:([A-Za-z0-9_-]{22}):/g))emojis.add(match[1]);
      return out;
    }
    if(node.marks?.length||node.text)return fail();
    if(kind==="userMention"){
      const a=node.attrs;if(literal||children.length||!a||Object.keys(a).length!==3||!sequence(a.accountId,1)||typeof a.handleSnapshot!=="string"||!handle.test(a.handleSnapshot)||channelMentionReview&&["all","everyone","here","channel","system","admin","phara"].includes(a.handleSnapshot)||a.serverScope!==scope||!UUID.test(scope)||++refs>50)return fail();
      text+="@"+a.handleSnapshot;out.attrs={accountId:a.accountId,handleSnapshot:a.handleSnapshot,serverScope:scope};return out;
    }
    if(kind==="channelMention"){const a=channelMentionReviewAttrs(node.attrs,scope);if(!channelMentionReview||literal||specialExcluded||children.length||!a||Object.keys(node).some(k=>!["type","attrs","content","marks","text"].includes(k))||++refs>50)return fail();text+="@"+a.kind;out.attrs=a;return out;}
    if(kind==="doc"||kind==="blockquote"||kind==="bulletList"||kind==="listItem"){if(Object.keys(node.attrs??{}).length||!children.length)return fail();}
    else if(kind==="orderedList"){
      if(!children.length)return fail();const a=node.attrs??{};if(Object.keys(a).some(k=>k!=="start"&&k!=="type")||(a.start!==undefined&&(!sequence(a.start,1)||a.start>1_000_000))||(a.type!=null&&!["1","a","A","i","I"].includes(a.type)))return fail();if(Object.keys(a).length)out.attrs=a;
    }else if(kind==="paragraph"){if(Object.keys(node.attrs??{}).length)return fail();}
    else if(kind==="codeBlock"){const a=node.attrs??{};if(Object.keys(a).some(k=>k!=="language")||(a.language!=null&&(typeof a.language!=="string"||new TextEncoder().encode(a.language).length>64||!safeText(a.language)||/[\n\t]/.test(a.language))))return fail();if(Object.keys(a).length)out.attrs=a;literal=true;}
    else return fail();
    if(kind==="paragraph"||kind==="codeBlock"){if(paragraphs++)text+="\n";}
    if(children.length)out.content=children.map((child,index)=>{
      const allowed=kind==="doc"||kind==="blockquote"||kind==="listItem"?blocks.has(child.type??"")&&(kind!=="listItem"||index!==0||child.type==="paragraph"):kind==="orderedList"||kind==="bulletList"?child.type==="listItem":kind==="paragraph"?(["text","hardBreak","userMention"].includes(child.type??"")||channelMentionReview&&child.type==="channelMention"):kind==="codeBlock"?child.type==="text":false;
      if(!allowed)return fail();return walk(child,depth+1,literal,specialExcluded||kind==="blockquote");
    });return out;
  }
  try{
    if(body.type!=="doc")return fail();const clean=walk(body,0);text=text.trim();const length=[...text].length;const size=new TextEncoder().encode(JSON.stringify(clean)).length;
    if(!text.trim())return {body:clean,text,length,valid:false,error:"Введите сообщение"};
    if(length>MESSAGE_MAX||size>JSON_MAX||emojis.size>50)return {body:clean,text,length,valid:false,error:"Сообщение превышает допустимый размер"};
    return {body:clean,text,length,valid:true};
  }catch(e){return {body,text,length:[...text].length,valid:false,error:e instanceof Error?e.message:"Некорректное сообщение"};}
}
export function validMessage(value:unknown,channel:string):value is Message{
  if(!value||typeof value!=="object")return false;const m=value as Message;
  return typeof m.id==="string"&&UUID.test(m.id)&&m.channelId===channel&&sequence(m.messageSeq,1)&&sequence(m.authorId,1)&&sequence(m.version,1)&&m.schemaVersion===1&&typeof m.createdAt==="string"&&Number.isFinite(Date.parse(m.createdAt))&&typeof m.plainText==="string"&&m.body?.type==="doc"&&validAttachments(m.attachments)&&(m.threadRootId===undefined||typeof m.threadRootId==="string"&&UUID.test(m.threadRootId))&&(m.receiptToken===undefined||validReceiptToken(m.receiptToken))&&(m.receiptSummary===undefined||validSummary(m.receiptSummary))&&(m.clientMessageId===undefined||typeof m.clientMessageId==="string"&&UUID.test(m.clientMessageId));
}
export function mergeMessages(previous:readonly Message[],incoming:readonly Message[]):Message[]{
  const map=new Map(previous.map(m=>[m.id,m]));for(const m of incoming){const old=map.get(m.id);if(!old||m.version>=old.version)map.set(m.id,m);}return [...map.values()].sort((a,b)=>a.messageSeq-b.messageSeq);
}
export function historyPage(value:HistoryPage,channel:string):HistoryPage{
  if(!value||!Array.isArray(value.messages)||value.messages.length>100||!sequence(value.serverCursor)||typeof value.more!=="boolean"||value.before!==undefined&&!sequence(value.before,1))throw Error("Некорректная история канала");
  let previous=0;for(const m of value.messages){if(!validMessage(m,channel)||m.messageSeq<=previous)throw Error("Некорректная история канала");previous=m.messageSeq;}
  if(value.more&&!value.messages.length)throw Error("Некорректный курсор истории");return value;
}
export function acceptedEvents(value:EventPage,channel:string,after:number):{cursor:number;messages:Message[];statusIDs:string[];removedIDs:string[];hiddenIDs:string[];deletedIDs:string[];pinChanged:boolean;more:boolean}{
  if(!value||!sequence(value.cursor)||value.cursor<after||!Array.isArray(value.events)||value.events.length>100||typeof value.more!=="boolean")throw Error("Некорректный поток событий");
  let previous=0;const messages:Message[]=[],statusIDs=new Set<string>(),removedIDs=new Set<string>(),hiddenIDs=new Set<string>(),deletedIDs=new Set<string>();let pinChanged=false;for(const item of value.events){
    if(!sequence(item.eventSeq,1)||item.eventSeq<=previous||item.eventSeq>value.cursor)throw Error("Некорректный поток событий");previous=item.eventSeq;
    if(item.type==="message.created"){if(!validMessage(item.message,channel))throw Error("Некорректный поток событий");if(item.eventSeq>after)messages.push(item.message);}
    else if(["receipt.advanced","reaction.changed","pin.changed","message.hidden","message.deleted"].includes(item.type)){
      if(!("messageIds" in item)||!Array.isArray(item.messageIds)||item.messageIds.length>100||item.messageIds.some(id=>typeof id!=="string"||!UUID.test(id)))throw Error("Некорректный поток событий");
      if(item.eventSeq>after){if(item.type==="message.hidden"||item.type==="message.deleted")item.messageIds.forEach(id=>{removedIDs.add(id);(item.type==="message.hidden"?hiddenIDs:deletedIDs).add(id);});else if(item.type==="pin.changed")pinChanged=true;else item.messageIds.forEach(id=>statusIDs.add(id));}
    }
    else throw Error("Некорректный поток событий");
  }
  if(value.more&&value.cursor===after)throw Error("Некорректный курсор событий");return {cursor:value.cursor,messages:messages.filter(m=>!removedIDs.has(m.id)&&!(m.threadRootId&&hiddenIDs.has(m.threadRootId))),statusIDs:[...statusIDs],removedIDs:[...removedIDs],hiddenIDs:[...hiddenIDs],deletedIDs:[...deletedIDs],pinChanged,more:value.more};
}
export function prefixHeights(keys:readonly string[],measured:ReadonlyMap<string,number>,estimate=76){const prefix=[0];for(const key of keys)prefix.push(prefix.at(-1)!+(measured.get(key)??estimate));return prefix;}
export function positionAt(prefix:readonly number[],offset:number){let low=0,high=Math.max(0,prefix.length-1);while(low<high){const mid=Math.floor((low+high+1)/2);if(prefix[mid]<=offset)low=mid;else high=mid-1;}return Math.min(low,Math.max(0,prefix.length-2));}
export function visibleRange(prefix:readonly number[],top:number,height:number,overscan=8){const count=prefix.length-1;if(!count)return {start:0,end:0};return {start:Math.max(0,positionAt(prefix,top)-overscan),end:Math.min(count,positionAt(prefix,top+height)+overscan+1)};}
