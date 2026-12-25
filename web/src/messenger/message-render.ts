import type { JSONContent } from "@tiptap/core";
import { appendEmojiText } from "../emoji-picker.js";
import { openExternalMedia } from "../editor-media.js";
import { personName, type Person } from "./model.js";
import { messageURL, sequence, type TimelineItem } from "./message-model.js";
const dateFormatter=new Intl.DateTimeFormat("ru-RU",{dateStyle:"long"});
const timeFormatter=new Intl.DateTimeFormat("ru-RU",{hour:"2-digit",minute:"2-digit"});
export function renderMessageBody(body:JSONContent,people:ReadonlyMap<number,Person>,scope:string):HTMLElement {
  const host=document.createElement("div");host.className="messenger-message-body";let nodes=0;
  function render(node:JSONContent,depth=0,literal=false):Node{
    if(depth>12||++nodes>512)return document.createTextNode("[Фрагмент недоступен]");
    if(node.type==="text"){
      const fragment=document.createDocumentFragment();if(literal||node.marks?.some(m=>m.type==="code"))fragment.append(document.createTextNode(node.text??""));else appendEmojiText(fragment,node.text??"");let result:Node=fragment;
      for(const mark of [...(node.marks??[])].reverse()){
        const tag=({bold:"strong",italic:"em",underline:"u",strike:"s",code:"code",link:"a"} as Record<string,string>)[mark.type];if(!tag)continue;const el=document.createElement(tag);
        if(el instanceof HTMLAnchorElement){const href=messageURL(mark.attrs?.href);if(!href)continue;el.href=href;el.target="_blank";el.rel="noopener noreferrer";el.title=href;el.addEventListener("click",event=>{event.preventDefault();openExternalMedia(href,event);});}
        el.append(result);result=el;
      }return result;
    }
    if(node.type==="hardBreak")return document.createElement("br");
    if(node.type==="userMention"){
      const person=node.attrs?.serverScope===scope&&sequence(node.attrs?.accountId,1)?people.get(node.attrs.accountId):undefined;const span=document.createElement("span");span.className="messenger-mention person-mention-chip";span.textContent=personName(person);span.title=person?`@${person.handle}`:"Пользователь недоступен";return span;
    }
    const tag=({doc:"div",paragraph:"p",blockquote:"blockquote",bulletList:"ul",orderedList:"ol",listItem:"li",codeBlock:"pre"} as Record<string,string>)[node.type??""];
    if(!tag)return document.createTextNode("[Фрагмент недоступен]");const el=document.createElement(tag);
    if(el instanceof HTMLOListElement){if(sequence(node.attrs?.start,1)&&node.attrs.start<=1_000_000)el.start=node.attrs.start;if(["1","a","A","i","I"].includes(node.attrs?.type))el.type=node.attrs!.type;}
    const target=node.type==="codeBlock"?document.createElement("code"):el;target.append(...(node.content??[]).slice(0,512).map(child=>render(child,depth+1,literal||node.type==="codeBlock")));if(target!==el)el.append(target);return el;
  }
  host.append(render(body));return host;
}
export function sameMessageDay(a:TimelineItem,b:TimelineItem){return new Date(a.createdAt).toDateString()===new Date(b.createdAt).toDateString();}
export function displayDate(timestamp:string){return dateFormatter.format(new Date(timestamp));}
export function displayTime(timestamp:string){return timeFormatter.format(new Date(timestamp));}
export function grouped(item:TimelineItem,previous?:TimelineItem){return !!previous&&item.authorId===previous.authorId&&sameMessageDay(item,previous)&&Math.abs(Date.parse(item.createdAt)-Date.parse(previous.createdAt))<5*60_000;}
