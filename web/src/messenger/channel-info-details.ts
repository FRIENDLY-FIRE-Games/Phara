import {sameChannelAuthority,validChannelAuthority,type Channel} from "./model.js";
import {UUID} from "./message-model.js";

/** No synthesized channel handles: the actual authorized UUID is the ID. */
export function channelInfoIdentifier(channel:Channel|undefined):string|undefined {
  return channel?.member===true&&validChannelAuthority(channel)&&UUID.test(channel.id)?channel.id:undefined;
}

/** Existing Messenger deep link; no invite, cookie, message ID, profile or grant. */
export function channelInfoLink(channel:Channel|undefined,origin:string):string|undefined {
  const id=channelInfoIdentifier(channel);if(!id)return;
  try{const base=new URL(origin);if(base.origin!==origin||!["https:","http:"].includes(base.protocol)||base.username||base.password)return;const url=new URL("/messenger/",base.origin);url.searchParams.set("channel",id);return url.href;}catch{return;}
}

/** Existing ChangeMember permits invite only to private non-direct channels. */
export function channelMemberAction(rendered:Channel|undefined,current:Channel|undefined,mode:string|undefined,action:"manage"|"invite"):Channel|undefined {
  if(!rendered||!current||!(mode==="info"||mode==="members")||!sameChannelAuthority(rendered,current)||!current.canManage||current.kind==="direct"||(action==="invite"&&current.visibility!=="private"))return;
  return current;
}
