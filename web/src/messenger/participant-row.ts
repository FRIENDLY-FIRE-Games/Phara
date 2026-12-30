import {personName,sameChannelAuthority,type Channel,type Person} from "./model.js";

/** A row is interactive only for the existing verified member-profile capability. */
export function participantProfileTarget(rendered:Channel,current:Channel|undefined,mode:string|undefined,members:readonly Person[]|undefined,accountId:number,available:boolean):Person|undefined {
  if(!available||mode!=="members"||!current||!sameChannelAuthority(rendered,current)||!Number.isSafeInteger(accountId)||accountId<=0)return;
  return members?.find(person=>person.accountId===accountId);
}

/** Native button semantics for mouse, touch and keyboard; plain row on old servers. */
export function renderParticipantRow(person:Person,image:HTMLElement,activate?:()=>void):HTMLElement {
  const name=personName(person),handle=person.handle?"@"+person.handle:"";
  const row=activate?document.createElement("button"):document.createElement("div");
  row.className="messenger-participant-row";row.dataset.memberId=String(person.accountId);row.title=[name,handle].filter(Boolean).join(" · ");
  if(row instanceof HTMLButtonElement&&activate){row.type="button";row.setAttribute("aria-label","Рабочий профиль: "+row.title);row.addEventListener("click",()=>{if(row.isConnected)activate();});}
  const identity=document.createElement("span");identity.className="messenger-participant-identity";
  const title=document.createElement("strong");title.textContent=name;identity.append(title);
  if(handle){const tag=document.createElement("small");tag.textContent=handle;identity.append(tag);}
  row.append(image,identity);return row;
}
