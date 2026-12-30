import {personName,sameChannelAuthority,type Channel,type Person} from "./model.js";

/** A row is interactive only for the existing verified member-profile capability. */
export function participantProfileTarget(rendered:Channel,current:Channel|undefined,mode:string|undefined,members:readonly Person[]|undefined,accountId:number,available:boolean):Person|undefined {
  if(!available||mode!=="members"||!current||!sameChannelAuthority(rendered,current)||!Number.isSafeInteger(accountId)||accountId<=0)return;
  return members?.find(person=>person.accountId===accountId);
}

/** A direct shortcut is only the actual other member in the current verified DM. */
export function directPeerProfileTarget(rendered:Channel|undefined,current:Channel|undefined,members:readonly Person[]|undefined,actor:number|undefined,available:boolean):Person|undefined {
  const peer=current?.peer?.accountId;if(!available||!rendered||!current||current.kind!=="direct"||!sameChannelAuthority(rendered,current)||!Number.isSafeInteger(actor)||!actor||actor<=0||!Number.isSafeInteger(peer)||!peer||peer<=0||peer===actor||!members?.some(person=>person.accountId===actor))return;
  return members.find(person=>person.accountId===peer);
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

/** Search only already authorized identities; never query the people directory. */
const memberOrder=new Intl.Collator("ru",{sensitivity:"base",numeric:true});
export function participantMatches(people:readonly Person[],query:string,creatorId?:number):Person[] {
  const unique=new Map<number,Person>();for(const person of people)if(Number.isSafeInteger(person.accountId)&&person.accountId>0&&!unique.has(person.accountId))unique.set(person.accountId,person);
  const term=query.trim().toLocaleLowerCase("ru"),tagOnly=term.startsWith("@"),needle=tagOnly?term.slice(1):term;
  return [...unique.values()].filter(person=>!term||(!!needle&&(person.handle?.toLocaleLowerCase("ru").includes(needle)||!tagOnly&&person.displayName?.toLocaleLowerCase("ru").includes(needle)))).sort((a,b)=>Number(b.accountId===creatorId)-Number(a.accountId===creatorId)||memberOrder.compare(personName(a),personName(b))||a.accountId-b.accountId);
}

/** A missing/filtered creator never removes the ordinary member group. DMs remain a flat list. */
export function participantGroups(matches:readonly Person[],creatorId:number|undefined,grouped:boolean):{heading?:string;people:readonly Person[]}[] {
  if(!matches.length)return [];
  if(!grouped)return [{people:matches}];
  const creator=matches.filter(person=>person.accountId===creatorId),members=matches.filter(person=>person.accountId!==creatorId);
  return [...(creator.length?[{heading:"Создатель канала",people:creator}]:[]),...(members.length?[{heading:"Участники",people:members}]:[])];
}
