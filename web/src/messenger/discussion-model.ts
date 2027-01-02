import type {Channel,Person} from "./model.js";
import {UUID,sequence} from "./message-model.js";
export const DISCUSSIONS_CAPABILITY="discussions-review-v1";
const replyForms=new Intl.PluralRules("ru");
export function discussionReplyCount(count:number){const form=replyForms.select(count);return `${count} ${form==="one"?"ответ":form==="few"?"ответа":"ответов"}`;}
export type DiscussionRow={channelId:string;rootId:string;rootDeleted:boolean;authorId?:number;rootAt?:string;text?:string;replyCount:number;lastAt?:string;participantIds?:number[];unread:number;channelVersion:number};
export type DiscussionPage={rows:DiscussionRow[];people:Person[];more:boolean};
const object=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const date=(x:unknown):x is string=>typeof x==="string"&&Number.isFinite(Date.parse(x));
const id=(x:unknown):x is string=>typeof x==="string"&&UUID.test(x);
const text=(x:unknown,max:number):x is string=>typeof x==="string"&&[...x].length<=max;
export function decodeDiscussionPage(raw:unknown):DiscussionPage|undefined{
 if(!object(raw)||!Array.isArray(raw.rows)||raw.rows.length>50||!Array.isArray(raw.people)||raw.people.length>200||typeof raw.more!=="boolean")return;
 const rows:DiscussionRow[]=[],seen=new Set<string>(),allowed=new Set<number>();
 for(const v of raw.rows){
  if(!object(v)||!id(v.channelId)||!id(v.rootId)||seen.has(v.rootId)||typeof v.rootDeleted!=="boolean"||!sequence(v.channelVersion,1)||!sequence(v.replyCount)||!sequence(v.unread)||v.unread>v.replyCount)return;
  if(v.rootDeleted&&(v.authorId!==undefined||v.rootAt!==undefined||v.text!==undefined))return;
  if(!v.rootDeleted&&(!sequence(v.authorId,1)||!date(v.rootAt)||v.text!==undefined&&!text(v.text,240)))return;
  if(v.replyCount>0?!date(v.lastAt):v.lastAt!==undefined)return;
  if(v.participantIds!==undefined&&(!Array.isArray(v.participantIds)||v.participantIds.length>Math.min(v.replyCount,3)||!v.participantIds.every(x=>sequence(x,1))||new Set(v.participantIds).size!==v.participantIds.length))return;
  const row:DiscussionRow={channelId:v.channelId,rootId:v.rootId,rootDeleted:v.rootDeleted,replyCount:v.replyCount,unread:v.unread,channelVersion:v.channelVersion};
  if(!v.rootDeleted){row.authorId=v.authorId as number;row.rootAt=v.rootAt as string;row.text=v.text as string|undefined;allowed.add(row.authorId);}
  if(v.lastAt!==undefined)row.lastAt=v.lastAt as string;
  if(Array.isArray(v.participantIds)){row.participantIds=[...v.participantIds];for(const participant of row.participantIds)allowed.add(participant);}
  rows.push(row);seen.add(row.rootId);
 }
 const people:Person[]=[],seenPeople=new Set<number>();
 for(const v of raw.people){
  if(!object(v)||!sequence(v.accountId,1)||!allowed.has(v.accountId)||seenPeople.has(v.accountId)||!text(v.displayName,200)||!text(v.handle,100)||v.avatarUrl!==undefined&&!text(v.avatarUrl,250))return;
  people.push({accountId:v.accountId,displayName:v.displayName,handle:v.handle,...(typeof v.avatarUrl==="string"?{avatarUrl:v.avatarUrl}:{})});seenPeople.add(v.accountId);
 }
 return{rows,people,more:raw.more};
}
export function discussionAvailable(row:DiscussionRow,channel:Channel|undefined){return !!channel&&channel.member&&channel.id===row.channelId&&channel.version===row.channelVersion;}
