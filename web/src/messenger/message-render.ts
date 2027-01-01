import {channelMentionReviewLiteral} from "./channel-mention-review-contract.js";
import type { JSONContent } from "@tiptap/core";
import { emojiTokens,emojiImage } from "../emoji-picker.js";
import { openExternalMedia } from "../editor-media.js";
import { personName, type Person } from "./model.js";
import { messageURL, sequence, type TimelineItem } from "./message-model.js";
const dateFormatter=new Intl.DateTimeFormat("ru-RU",{dateStyle:"long"});
const timeFormatter=new Intl.DateTimeFormat("ru-RU",{hour:"2-digit",minute:"2-digit"});
type Span={start:number;end:number;atomic?:boolean};
const indexes=new WeakMap<HTMLElement,{projection:string;spans:WeakMap<Node,Span>;valid:boolean}>();
const codePoints=(value:string)=>Array.from(value).length;
export type QuoteRange={start:number;end:number};
export function renderMessageBody(body:JSONContent,people:ReadonlyMap<number,Person>,scope:string):HTMLElement {
  const host=document.createElement("div");host.className="messenger-message-body";let nodes=0,blocks=0,projection="",position=0,valid=true;const spans=new WeakMap<Node,Span>();
  function advance(value:string){const start=position;position+=codePoints(value);projection+=value;return {start,end:position};}
  function mappedText(value:string){const node=document.createTextNode(value);spans.set(node,advance(value));return node;}
  function renderText(value:string,literal:boolean){const fragment=document.createDocumentFragment(),start=position;if(literal)fragment.append(mappedText(value));else{let index=0;for(const match of emojiTokens(value)){if(match.index!>index)fragment.append(mappedText(value.slice(index,match.index)));const token=match[0],atom=document.createElement("span");atom.className="messenger-quote-emoji";atom.append(emojiImage(token)??document.createTextNode(token));spans.set(atom,{...advance(token),atomic:true});fragment.append(atom);index=match.index!+token.length;}if(index<value.length)fragment.append(mappedText(value.slice(index)));}spans.set(fragment,{start,end:position});return fragment;}
  function render(node:JSONContent,depth=0,literal=false):Node{
    if(depth>12||++nodes>512){valid=false;return document.createTextNode("[Фрагмент недоступен]");}
    if(node.type==="paragraph"||node.type==="codeBlock")if(blocks++)advance("\n");const start=position;
    if(node.type==="text"){
      let result:Node=renderText(node.text??"",literal||!!node.marks?.some(m=>m.type==="code"));
      for(const mark of [...(node.marks??[])].reverse()){
        const tag=({bold:"strong",italic:"em",underline:"u",strike:"s",code:"code",link:"a"} as Record<string,string>)[mark.type];if(!tag){valid=false;continue;}const el=document.createElement(tag);
        if(el instanceof HTMLAnchorElement){const href=messageURL(mark.attrs?.href);if(!href){valid=false;continue;}el.href=href;el.target="_blank";el.rel="noopener noreferrer";el.title=href;el.addEventListener("click",event=>{event.preventDefault();openExternalMedia(href,event);});}
        el.append(result);spans.set(el,{start,end:position});result=el;
      }return result;
    }
    if(node.type==="hardBreak"){const br=document.createElement("br");spans.set(br,{...advance("\n"),atomic:true});return br;}
    if(node.type==="channelMention"){const value=channelMentionReviewLiteral(node.attrs,scope);if(!value)valid=false;const span=document.createElement("span");span.className="messenger-mention messenger-channel-mention";span.textContent=value??"[Invalid mention]";spans.set(span,{...advance(value??""),atomic:true});return span;}
    if(node.type==="userMention"){
      const person=node.attrs?.serverScope===scope&&sequence(node.attrs?.accountId,1)?people.get(node.attrs.accountId):undefined;const span=document.createElement("span");span.className="messenger-mention person-mention-chip";span.textContent=personName(person);span.title=person?`@${person.handle}`:"Пользователь недоступен";const handle=node.attrs?.handleSnapshot;if(typeof handle!=="string")valid=false;spans.set(span,{...advance("@"+(typeof handle==="string"?handle:"")),atomic:true});return span;
    }
    const tag=({doc:"div",paragraph:"p",blockquote:"blockquote",bulletList:"ul",orderedList:"ol",listItem:"li",codeBlock:"pre"} as Record<string,string>)[node.type??""];
    if(!tag){valid=false;return document.createTextNode("[Фрагмент недоступен]");}const el=document.createElement(tag);
    if(el instanceof HTMLOListElement){if(sequence(node.attrs?.start,1)&&node.attrs.start<=1_000_000)el.start=node.attrs.start;if(["1","a","A","i","I"].includes(node.attrs?.type))el.type=node.attrs!.type;}
    const target=node.type==="codeBlock"?document.createElement("code"):el;target.append(...(node.content??[]).slice(0,512).map(child=>render(child,depth+1,literal||node.type==="codeBlock")));if(target!==el){spans.set(target,{start,end:position});el.append(target);}spans.set(el,{start,end:position});return el;
  }
  host.append(render(body));spans.set(host,{start:0,end:position});indexes.set(host,{projection,spans,valid});return host;
}
// DOM ranges are UTF-16 and rendered mentions/emoji are visual atoms. Convert
// only an exact canonical projection and never search repeated text by value.
export function quoteRange(host:HTMLElement,range:Range,plainText:string):QuoteRange|undefined{
  const index=indexes.get(host);if(!index?.valid||range.collapsed||!host.contains(range.startContainer)||!host.contains(range.endContainer)||index.projection.trim()!==plainText)return;
  function boundary(node:Node,offset:number,end:boolean):number|undefined{
    let ancestor:Node|null=node;while(ancestor&&host.contains(ancestor)){const span=index!.spans.get(ancestor);if(span?.atomic)return end?span.end:span.start;if(ancestor===host)break;ancestor=ancestor.parentNode;}
    const span=index!.spans.get(node);if(!span)return;
    if(node.nodeType===Node.TEXT_NODE){const text=node.nodeValue??"";if(offset<0||offset>text.length||offset>0&&offset<text.length&&/[\uD800-\uDBFF]/.test(text[offset-1])&&/[\uDC00-\uDFFF]/.test(text[offset]))return;return span.start+codePoints(text.slice(0,offset));}
    const child=node.childNodes[end?offset-1:offset],mapped=child&&index!.spans.get(child);if(mapped)return end?mapped.end:mapped.start;return end?offset===0?span.start:span.end:offset===node.childNodes.length?span.end:span.start;
  }
  const rawStart=boundary(range.startContainer,range.startOffset,false),rawEnd=boundary(range.endContainer,range.endOffset,true);if(rawStart===undefined||rawEnd===undefined)return;
  const leading=codePoints(index.projection)-codePoints(index.projection.trimStart()),length=codePoints(plainText),start=Math.max(0,Math.min(length,rawStart-leading)),end=Math.max(0,Math.min(length,rawEnd-leading));
  if(end<=start||!Array.from(plainText).slice(start,end).join("").trim())return;return {start,end};
}
export function sameMessageDay(a:TimelineItem,b:TimelineItem){return new Date(a.createdAt).toDateString()===new Date(b.createdAt).toDateString();}
export function displayDate(timestamp:string){return dateFormatter.format(new Date(timestamp));}
export function displayTime(timestamp:string){return timeFormatter.format(new Date(timestamp));}
export function grouped(item:TimelineItem,previous?:TimelineItem){return !!previous&&item.authorId===previous.authorId&&sameMessageDay(item,previous)&&Math.abs(Date.parse(item.createdAt)-Date.parse(previous.createdAt))<5*60_000;}
