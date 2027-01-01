/** Review-only typed channel mention; never a recipient or presence authority. */
export type ChannelMentionKind="all"|"here";
export type ChannelMentionAttrs={kind:ChannelMentionKind;serverScope:string};
const scopePattern=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export function channelMentionReviewAttrs(value:unknown,scope:string):ChannelMentionAttrs|undefined{
  if(!value||typeof value!=="object"||(Object.getPrototypeOf(value)!==Object.prototype&&Object.getPrototypeOf(value)!==null)||!scopePattern.test(scope)||scope==="00000000-0000-0000-0000-000000000000")return;
  const a=value as Record<string,unknown>;
  if(Object.keys(a).length!==2||(a.kind!=="all"&&a.kind!=="here")||a.serverScope!==scope)return;
  return {kind:a.kind,serverScope:scope};
}
export function channelMentionReviewLiteral(value:unknown,scope:string):string|undefined{
  const a=channelMentionReviewAttrs(value,scope);return a?"@"+a.kind:undefined;
}
export type ChannelMentionReviewContext={
  enabled:boolean;writer:boolean;kind:string;visibility:string;presenceReady:boolean;
  literal?:boolean;link?:boolean;quoted?:boolean;forwardSource?:boolean;composing?:boolean;
};
export function channelMentionReviewQuery(before:string,after:string,context:ChannelMentionReviewContext){
  if(!context.enabled||!context.writer||!(context.kind==="text"||context.kind==="voice")||!(context.visibility==="private"||context.visibility==="public")||context.literal||context.link||context.quoted||context.forwardSource||context.composing)return;
  const match=/(?:^|[\s(\[{])(@[a-z]*)$/u.exec(before);
  if(!match||/^[\p{L}\p{N}._-]/u.test(after))return;
  const query=match[1].slice(1),choices:ChannelMentionKind[]=["all"];
  if(context.presenceReady)choices.push("here");
  const filtered=choices.filter(k=>k.startsWith(query));
  return filtered.length?{from:before.length-match[1].length,to:before.length,choices:filtered}:undefined;
}
