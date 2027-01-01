import {Node as TiptapNode} from "@tiptap/core";
import type {EditorView} from "@tiptap/pm/view";
import type {Node as PMNode} from "@tiptap/pm/model";
import {personMentionExtension,type PeopleDirectory,type ReviewMentionOptions} from "../document-person-mentions.js";
import {channelMentionReviewAttrs,channelMentionReviewLiteral,channelMentionReviewQuery,type ChannelMentionReviewContext} from "./channel-mention-review-contract.js";

/** Unregistered review factory. No ordinary composer uses this; context must
 * come from an eventual authenticated channel/capability owner, not a setting. */
export type ChannelMentionEditorContext=ChannelMentionReviewContext&{scope:string;channel:string;accountId:number;contextGeneration:number};
const unavailable="[Invalid mention]";
export function channelMentionReviewExtension(scope:()=>string){
  return TiptapNode.create({
    name:"channelMention",group:"inline",inline:true,atom:true,selectable:true,marks:"",
    addAttributes(){return {kind:{default:null},serverScope:{default:null}};},
    // No HTML parse rule: copied/pasted, quoted or forwarded rich source stays literal text.
    parseHTML(){return [];},
    renderHTML({node}){return ["span",{class:"messenger-mention messenger-channel-mention"},channelMentionReviewLiteral(node.attrs,scope())??unavailable];},
    renderText({node}){return channelMentionReviewLiteral(node.attrs,scope())??unavailable;},
    addNodeView(){return ({node})=>{
      const dom=document.createElement("span");dom.className="messenger-mention messenger-channel-mention";dom.contentEditable="false";
      const paint=(attrs:unknown)=>{dom.textContent=channelMentionReviewLiteral(attrs,scope())??unavailable;};
      paint(node.attrs);return {dom,update(next:PMNode){if(next.type.name!=="channelMention")return false;paint(next.attrs);return true;},ignoreMutation(){return true;}};
    };},
  });
}
export function channelMentionReviewOptions(context:()=>ChannelMentionEditorContext,directory:PeopleDirectory):ReviewMentionOptions{
  return {options(view:EditorView){
    const c=context(),{selection,schema}=view.state,{$from}=selection;
    if(!view.editable||!selection.empty||!$from.parent.isTextblock||c.scope!==directory.scope||!Number.isSafeInteger(c.accountId)||c.accountId<=0||!Number.isSafeInteger(c.contextGeneration)||c.contextGeneration<=0||!channelMentionReviewAttrs({kind:"all",serverScope:c.channel},c.channel)||!schema.nodes.channelMention)return [];
    const marks=view.state.storedMarks??$from.marks();
    let quoted=false;for(let i=0;i<=$from.depth;i++)if($from.node(i).type.name==="blockquote")quoted=true;
    const before=$from.parent.textBetween(0,$from.parentOffset,"\n","\uFFFC"),after=$from.parent.textBetween($from.parentOffset,$from.parent.content.size,"\n","\uFFFC");
    const q=channelMentionReviewQuery(before,after,{...c,literal:c.literal||!!$from.parent.type.spec.code||marks.some(m=>m.type===schema.marks.code),link:c.link||marks.some(m=>m.type.name==="link"),quoted:c.quoted||quoted,composing:c.composing||view.composing});
    if(!q)return [];
    let excluded=false;view.state.doc.nodesBetween(selection.from-(q.to-q.from),selection.from,node=>{if(node.marks.some(m=>m.type.name==="code"||m.type.name==="link"))excluded=true;});
    if(excluded)return [];
    return q.choices.flatMap(kind=>{
      const attrs=channelMentionReviewAttrs({kind,serverScope:c.scope},c.scope);if(!attrs)return [];
      return [{key:c.scope+":"+c.channel+":"+c.accountId+":"+c.contextGeneration+":"+kind,label:kind==="all"?"Все участники канала":"Сейчас онлайн",literal:"@"+kind,node:schema.nodes.channelMention.create(attrs)}];
    });
  }};
}
export function channelMentionReviewEditorExtensions(directory:PeopleDirectory,context:()=>ChannelMentionEditorContext){
  return [personMentionExtension(directory,undefined,channelMentionReviewOptions(context,directory)),channelMentionReviewExtension(()=>context().scope)];
}
