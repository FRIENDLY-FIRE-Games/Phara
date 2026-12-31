import {UUID} from "./message-model.js";
/** Review-stage wire contract; no server capability advertised by ordinary runtime. */
export type PreferenceReviewScope={accountId:number;origin:string;serverScope:string;channelId:string;epoch:number;capabilities:readonly string[]};
export type PreferenceReviewReceipt={accountId:number;serverScope:string;channelId:string;membershipProof:string;version:number;favorite:boolean;muteRequested:boolean};
export type PreferenceReviewSnapshot={scope:PreferenceReviewScope;value:PreferenceReviewReceipt};
export type PreferenceReviewChange={version:number;membershipProof:string;favorite?:boolean;muteRequested?:boolean};
const favoriteCapability="channel-favorites-v1",muteCapability="channel-mute-v1";
const proof=/^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/;
function validOrigin(origin:string){try{const url=new URL(origin);return url.origin===origin&&["http:","https:"].includes(url.protocol)&&!url.username&&!url.password;}catch{return false;}}
export function validPreferenceReviewScope(scope:PreferenceReviewScope){return validOrigin(scope.origin)&&Number.isSafeInteger(scope.accountId)&&scope.accountId>0&&UUID.test(scope.serverScope)&&UUID.test(scope.channelId)&&Number.isSafeInteger(scope.epoch)&&scope.epoch>=0&&scope.capabilities.includes(favoriteCapability);}
function sameScope(a:PreferenceReviewScope,b:PreferenceReviewScope){return validPreferenceReviewScope(a)&&validPreferenceReviewScope(b)&&a.accountId===b.accountId&&a.origin===b.origin&&a.serverScope===b.serverScope&&a.channelId===b.channelId&&a.epoch===b.epoch;}
export function decodePreferenceReview(scope:PreferenceReviewScope,raw:unknown):PreferenceReviewSnapshot|undefined{
 if(!validPreferenceReviewScope(scope)||!raw||typeof raw!=="object"||Array.isArray(raw))return;
 const r=raw as PreferenceReviewReceipt;
 if(Object.keys(r).length!==7||r.accountId!==scope.accountId||r.serverScope!==scope.serverScope||r.channelId!==scope.channelId||typeof r.membershipProof!=="string"||!proof.test(r.membershipProof)||!Number.isSafeInteger(r.version)||r.version<0||typeof r.favorite!=="boolean"||typeof r.muteRequested!=="boolean"||r.version===0&&(r.favorite||r.muteRequested))return;
 return {scope:{...scope,capabilities:[...scope.capabilities]},value:{...r}};
}
export function preferenceReviewChange(snapshot:PreferenceReviewSnapshot,current:PreferenceReviewScope,field:"favorite"|"muteRequested",desired:boolean):PreferenceReviewChange|undefined{
 if(!sameScope(snapshot.scope,current)||typeof desired!=="boolean"||(field==="muteRequested"&&!current.capabilities.includes(muteCapability)))return;
 return {version:snapshot.value.version,membershipProof:snapshot.value.membershipProof,[field]:desired};
}
/** An ACK proves persistence, never effective notification delivery suppression. */
export function preferenceReviewAck(before:PreferenceReviewSnapshot,current:PreferenceReviewScope,change:PreferenceReviewChange,raw:unknown):PreferenceReviewSnapshot|undefined{
 if(!sameScope(before.scope,current)||(change.favorite!==undefined&&typeof change.favorite!=="boolean")||(change.muteRequested!==undefined&&typeof change.muteRequested!=="boolean")||change.version!==before.value.version||change.membershipProof!==before.value.membershipProof||change.muteRequested!==undefined&&!current.capabilities.includes(muteCapability)||change.favorite===undefined&&change.muteRequested===undefined)return;
 const next=decodePreferenceReview(current,raw);if(!next||next.value.membershipProof!==before.value.membershipProof)return;
 const favorite=change.favorite??before.value.favorite,mute=change.muteRequested??before.value.muteRequested,changed=favorite!==before.value.favorite||mute!==before.value.muteRequested;
 if(next.value.favorite!==favorite||next.value.muteRequested!==mute||next.value.version!==before.value.version+Number(changed))return;
 return next;
}
