import type {JSONContent} from "@tiptap/core";
import type {Channel,Session} from "./model.js";
import {validChannelAuthority} from "./model.js";
import {prepareMessage,prepareChannelMentionReviewMessage,type MessageReferenceInput} from "./message-model.js";
import type {ChannelMentionEditorContext} from "./channel-mention-review-editor.js";

export const CHANNEL_MENTION_READ="channel-mention-read-v1",CHANNEL_MENTION_SEND="channel-mention-send-v1",CHANNEL_MENTION_HERE="channel-mention-here-v1";
export const channelMentionReadAvailable=(session?:Session)=>!!session?.capabilities.includes(CHANNEL_MENTION_READ);
export const channelMentionSendAvailable=(session?:Session)=>!!session?.capabilities.includes(CHANNEL_MENTION_SEND);
export function channelMentionKinds(body?:JSONContent):string[]{
 const kinds:string[]=[];let nodes=0;
 function walk(n:JSONContent,depth:number){if(!n||depth>12||++nodes>512)return;if(n.type==="channelMention")kinds.push(typeof n.attrs?.kind==="string"?n.attrs.kind:"");for(const c of n.content??[])walk(c,depth+1);}
 if(body)walk(body,0);return kinds;
}
export function channelMentionContext(session:Session|undefined,channel:Channel|undefined,generation:number,ready:boolean,reference?:MessageReferenceInput):ChannelMentionEditorContext{
 const writer=!!channel&&channel.member===true&&validChannelAuthority(channel)&&ready;
 return {enabled:channelMentionSendAvailable(session),writer,scope:session?.serverScope??"",accountId:session?.accountId??0,channel:channel?.id??"",contextGeneration:generation,kind:channel?.kind??"",visibility:channel?.visibility??"",presenceReady:channelMentionSendAvailable(session)&&!!session?.capabilities.includes(CHANNEL_MENTION_HERE),quoted:reference?.kind==="quote",forwardSource:reference?.kind==="forward"};
}
export function channelMentionBodyAllowed(body:JSONContent,c:ChannelMentionEditorContext):boolean{
 const kinds=channelMentionKinds(body);
 if(!kinds.length)return true;
 return c.enabled&&c.writer&&(c.kind==="text"||c.kind==="voice")&&(c.visibility==="public"||c.visibility==="private")&&!c.forwardSource&&!c.quoted&&kinds.every(k=>k==="all"||k==="here"&&c.presenceReady)&&prepareChannelMentionReviewMessage(body,c.scope).valid;
}
export function prepareCapabilityMessage(body:JSONContent,scope:string,c:ChannelMentionEditorContext){
 return channelMentionKinds(body).length&&c.scope===scope&&channelMentionBodyAllowed(body,c)?prepareChannelMentionReviewMessage(body,scope):prepareMessage(body,scope);
}
