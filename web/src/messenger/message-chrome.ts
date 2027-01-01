import {renderEmoji} from "../emoji-picker.js";
import {personName,type Person} from "./model.js";
import type {OwnPresenceLabel,OwnPresenceStatus} from "../own-presence-menu-review.js";
export type MessagePresence={status?:OwnPresenceStatus;label?:OwnPresenceLabel};
const labels={online:"Онлайн",away:"Нет на месте",dnd:"Не беспокоить",offline:"Офлайн"};
export function messageAvatar(person:Person|undefined,fallback:string,className="messenger-message-avatar"){
 const avatar=document.createElement("span");avatar.className=className;avatar.setAttribute("aria-hidden","true");
 const initial=[...personName(person,fallback)].find(ch=>/[\p{L}\p{N}]/u.test(ch))?.toUpperCase()||"?";
 const icon=document.createElement("span");icon.className="messenger-avatar-image";icon.textContent=initial;avatar.append(icon);
 if(person?.avatarUrl&&Number.isSafeInteger(person.accountId)&&person.accountId>0&&new RegExp(`^/api/messenger/v1/people/${person.accountId}/avatar\\?rev=\\d+$`).test(person.avatarUrl)){
  const image=document.createElement("img");image.alt="";image.loading="lazy";image.addEventListener("error",()=>icon.textContent=initial,{once:true});image.src=person.avatarUrl;icon.replaceChildren(image);
 }
 return avatar;
}
export function paintMessagePresence(avatar:HTMLElement,meta:HTMLElement,value:MessagePresence|undefined){
 avatar.querySelector(".messenger-message-presence")?.remove();meta.querySelector(".messenger-message-custom-status")?.remove();meta.querySelector(".messenger-message-presence-text")?.remove();
 if(value?.status){const badge=document.createElement("span");badge.className="messenger-message-presence own-presence-review-badge";badge.dataset.status=value.status;badge.title=labels[value.status];avatar.append(badge);const accessible=document.createElement("span");accessible.className="visually-hidden messenger-message-presence-text";accessible.textContent=labels[value.status];meta.append(accessible);}
 if(value?.label){const label=document.createElement("span");label.className="messenger-message-custom-status";label.title=value.label.name;label.setAttribute("aria-label",value.label.name);label.setAttribute("role","img");renderEmoji(label,value.label.emoji);meta.querySelector("strong")?.after(label);}
}