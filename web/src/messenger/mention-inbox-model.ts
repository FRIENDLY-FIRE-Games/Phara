import {validChannelAuthority,type Channel,type Session} from "./model.js";
export const MENTION_INBOX_CAPABILITY="channel-mention-inbox-v1";
export type MentionCursor={before:number;id:string};
export type MentionRow={channelId:string;messageId:string;threadRootId?:string;channelVersion:number;authorId:number;createdAt:string;text:string;reasons:number};
export type MentionPage={serverScope:string;accountId:number;rows:MentionRow[];more:boolean;next?:MentionCursor};
const uuid=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const pos=(v:unknown):v is number=>typeof v==="number"&&Number.isSafeInteger(v)&&v>0;
const obj=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const exact=(v:Record<string,unknown>,keys:string[])=>Object.keys(v).length===keys.length&&keys.every(k=>Object.hasOwn(v,k));
function micros(v:unknown){if(typeof v!=="string")return 0;const m=/^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(?:\.(\d{1,6}))?Z$/.exec(v);if(!m)return 0;const at=Date.parse(m[1]+"Z")*1000+Number((m[2]??"").padEnd(6,"0"));return pos(at)?at:0;}
export function mentionRowAvailable(row:MentionRow,channel:Channel|undefined){return !!channel&&channel.id===row.channelId&&channel.member&&validChannelAuthority(channel)&&channel.version===row.channelVersion&&channel.kind!=="direct";}
export function mentionInboxRoute(cursor?:MentionCursor){if(!cursor)return "/mentions";if(!pos(cursor.before)||!uuid(cursor.id))throw Error("mention-cursor");return "/mentions?before="+cursor.before+"&id="+cursor.id;}
export function decodeMentionInbox(raw:unknown,session:Session,cursor?:MentionCursor):MentionPage{
 if(!obj(raw)||!exact(raw,["serverScope","accountId","rows","more",...(raw.more===true?["next"]:[])])||raw.serverScope!==session.serverScope||raw.accountId!==session.accountId||typeof raw.more!=="boolean"||!Array.isArray(raw.rows)||raw.rows.length>50||raw.more&&raw.rows.length!==50)throw Error("mention-page");
 const rows:MentionRow[]=[],seen=new Set<string>();let earlier=cursor?.before??Number.MAX_SAFE_INTEGER,lastId=cursor?.id??"";
 for(const v of raw.rows){
  if(!obj(v)||!exact(v,["channelId","messageId","channelVersion","authorId","createdAt","text","reasons",...(Object.hasOwn(v,"threadRootId")?["threadRootId"]:[])])||!uuid(v.channelId)||!uuid(v.messageId)||seen.has(v.messageId)||Object.hasOwn(v,"threadRootId")&&!uuid(v.threadRootId)||!pos(v.channelVersion)||!pos(v.authorId)||v.authorId===session.accountId||typeof v.text!=="string"||[...v.text].length>160||!pos(v.reasons)||v.reasons>3)throw Error("mention-row");
  const at=micros(v.createdAt);if(!at||at>earlier||at===earlier&&v.messageId>=lastId)throw Error("mention-order");
  earlier=at;lastId=v.messageId;seen.add(v.messageId);rows.push({channelId:v.channelId,messageId:v.messageId,...(uuid(v.threadRootId)?{threadRootId:v.threadRootId}:{}),channelVersion:v.channelVersion,authorId:v.authorId,createdAt:v.createdAt as string,text:v.text,reasons:v.reasons});
 }
 let next:MentionCursor|undefined;if(raw.more){const v=raw.next;if(!obj(v)||!exact(v,["before","id"])||v.before!==earlier||v.id!==lastId)throw Error("mention-cursor");next={before:earlier,id:lastId};}
 return {serverScope:session.serverScope,accountId:session.accountId,rows,more:raw.more,...(next?{next}:{})};
}