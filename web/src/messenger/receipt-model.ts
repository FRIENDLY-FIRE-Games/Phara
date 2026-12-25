export type ReactionSummary={emoji:string;count:number;reacted:boolean};
export type ReceiptSummary={expectedRecipientCount:number;deliveredCount:number;readCount:number;reactions:ReactionSummary[]};
export type ReceiptProof={messageId:string;token:string};
export type ReceiptActor={accountId:number;displayName:string;handle:string;at:string;expected?:boolean};
export type ReactionDetails={emoji:string;people:ReceiptActor[]};
export type MessageDetails={delivered:ReceiptActor[];read:ReceiptActor[];reactions:ReactionDetails[];nextCursor?:number};
export type StatusItem={messageId:string;receiptSummary:ReceiptSummary};
export type UnreadCounts={channels:{channelId:string;unread:number}[];unread:number};
const UUID=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const proofPattern=/^[A-Za-z0-9_-]{43}$/;
const nonnegative=(n:unknown):n is number=>Number.isSafeInteger(n)&&Number(n)>=0;
export const validReceiptToken=(value:unknown):value is string=>typeof value==="string"&&proofPattern.test(value);
export function validSummary(value:unknown):value is ReceiptSummary{
  if(!value||typeof value!=="object")return false;const s=value as ReceiptSummary;
  if(!nonnegative(s.expectedRecipientCount)||!nonnegative(s.deliveredCount)||!nonnegative(s.readCount)||s.deliveredCount>s.expectedRecipientCount||s.readCount>s.deliveredCount||!Array.isArray(s.reactions)||s.reactions.length>50)return false;
  const seen=new Set<string>();return s.reactions.every(r=>{if(typeof r.emoji!=="string"||!r.emoji||r.emoji.length>80||!nonnegative(r.count)||!r.count||typeof r.reacted!=="boolean"||seen.has(r.emoji))return false;seen.add(r.emoji);return true;});
}
export function senderStatus(summary?:ReceiptSummary):{symbol:string;label:string;readAll:boolean;partial?:string}{
  if(!summary||!validSummary(summary)||summary.expectedRecipientCount===0)return {symbol:"✓",label:"Отправлено",readAll:false};
  const n=summary.expectedRecipientCount,d=summary.deliveredCount,r=summary.readCount;
  const readAll=r===n,deliveredAll=d===n;
  return {symbol:deliveredAll?"✓✓":"✓",label:readAll?"Прочитано всеми":deliveredAll?`Доставлено всем · Прочитано ${r} из ${n}`:`Доставлено ${d} из ${n} · Прочитано ${r} из ${n}`,readAll,partial:readAll?undefined:d||r?`${d}/${n} · ${r}/${n}`:undefined};
}
export function validatedUnread(value:unknown):UnreadCounts|undefined{
  if(!value||typeof value!=="object")return;const r=value as UnreadCounts;if(!Array.isArray(r.channels)||!nonnegative(r.unread))return;
  const seen=new Set<string>();for(const c of r.channels){if(typeof c.channelId!=="string"||!UUID.test(c.channelId)||!nonnegative(c.unread)||seen.has(c.channelId))return;seen.add(c.channelId);}if(r.channels.reduce((sum,c)=>sum+c.unread,0)!==r.unread)return;return r;
}
export function validActor(a:unknown):a is ReceiptActor{
  if(!a||typeof a!=="object")return false;const p=a as ReceiptActor;return nonnegative(p.accountId)&&p.accountId>0&&typeof p.displayName==="string"&&typeof p.handle==="string"&&typeof p.at==="string"&&Number.isFinite(Date.parse(p.at));
}
export class ReceiptQueue {
  private issued=new Map<string,string>();private delivery=new Map<string,string>();private reads=new Map<string,string>();private delivered=new Set<string>();private read=new Set<string>();
  received(proof:ReceiptProof){if(!UUID.test(proof.messageId)||!validReceiptToken(proof.token))return;this.issued.set(proof.messageId,proof.token);if(this.issued.size>4000)for(const id of this.issued.keys()){if(this.issued.size<=3000)break;if(!this.delivery.has(id)&&!this.reads.has(id)&&id!==proof.messageId){this.issued.delete(id);this.delivered.delete(id);this.read.delete(id);}}if(!this.delivered.has(proof.messageId)&&!this.read.has(proof.messageId))this.delivery.set(proof.messageId,proof.token);}
  visible(proof:ReceiptProof){if(!UUID.test(proof.messageId)||!validReceiptToken(proof.token)||this.issued.get(proof.messageId)!==proof.token||this.read.has(proof.messageId))return;this.reads.set(proof.messageId,proof.token);}
  next(kind:"delivery"|"read"):ReceiptProof[]{return [...(kind==="delivery"?this.delivery:this.reads).entries()].slice(0,100).map(([messageId,token])=>({messageId,token}));}
  confirmed(kind:"delivery"|"read",proofs:readonly ReceiptProof[]){for(const p of proofs){this.delivered.add(p.messageId);this.delivery.delete(p.messageId);if(kind==="read"){this.read.add(p.messageId);this.reads.delete(p.messageId);}}}
  discard(kind:"delivery"|"read",proofs:readonly ReceiptProof[]){const queue=kind==="delivery"?this.delivery:this.reads;for(const p of proofs)if(queue.get(p.messageId)===p.token)queue.delete(p.messageId);}
  forget(ids:readonly string[]){for(const id of ids){this.issued.delete(id);this.delivery.delete(id);this.reads.delete(id);this.delivered.delete(id);this.read.delete(id);}}
  clear(){this.issued.clear();this.delivery.clear();this.reads.clear();this.delivered.clear();this.read.clear();}
  get pending(){return this.delivery.size+this.reads.size>0;}
  hasRead(id:string){return this.read.has(id);}
}
