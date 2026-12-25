import { personLabel, setupMentionPicker, type PersonRef } from "./person.js";
export type DescriptionAnchor = { start:number; end:number; accountId:number; handleSnapshot:string };
export type DescriptionPeople = Record<string,PersonRef>;
const handleChar=(value:string|undefined)=>Boolean(value&&/^[a-zA-Z0-9._-]$/.test(value));
function valid(text:string[],a:DescriptionAnchor) {
  return a.start>=0 && a.end>a.start && a.end<=text.length && text.slice(a.start,a.end).join("")==="@"+a.handleSnapshot && !handleChar(text[a.end]) && !handleChar(text[a.start-1]) && text[a.start-1]!=="@";
}
export function moveDescriptionAnchors(oldValue:string,newValue:string,anchors:DescriptionAnchor[]):DescriptionAnchor[] {
  if(oldValue===newValue)return anchors;
  const old=[...oldValue],next=[...newValue];let start=0,endOld=old.length,endNew=next.length;
  while(start<old.length&&start<next.length&&old[start]===next[start])start++;
  while(endOld>start&&endNew>start&&old[endOld-1]===next[endNew-1]){endOld--;endNew--;}
  const delta=endNew-endOld;
  return anchors.flatMap(a=> a.end<=start ? [a] : a.start>=endOld ? [{...a,start:a.start+delta,end:a.end+delta}] : []).filter(a=>valid(next,a));
}
export function sameDescriptionAnchors(a:DescriptionAnchor[]|undefined,b:DescriptionAnchor[]|undefined){return JSON.stringify(a??[])===JSON.stringify(b??[]);}
function fragments(value:string,anchors:DescriptionAnchor[]|undefined,people:DescriptionPeople|undefined){
  const chars=[...value],result:{text:string;mention?:DescriptionAnchor;person?:PersonRef}[]=[];let at=0;
  for(const a of anchors??[]){if(a.start<at||!valid(chars,a))continue;result.push({text:chars.slice(at,a.start).join("")});const person=people?.[String(a.accountId)];result.push({text:"@"+personLabel(person),mention:a,person});at=a.end;}
  result.push({text:chars.slice(at).join("")});return result;
}
export function descriptionDisplayText(value:string,anchors?:DescriptionAnchor[],people?:DescriptionPeople){return fragments(value,anchors,people).map(part=>part.text).join("");}
export function renderTaskDescription(container:HTMLElement,value:string,anchors?:DescriptionAnchor[],people?:DescriptionPeople){
  container.replaceChildren(...fragments(value,anchors,people).map(part=>{
    if(!part.mention)return document.createTextNode(part.text);
    const node=document.createElement("span");node.className="task-description-person";node.textContent=part.text;
    node.title=part.person?"@"+part.person.handle:"Пользователь недоступен";return node;
  }));
}
export function setupDescriptionMentions(input:HTMLTextAreaElement,lookup:(q:string)=>Promise<PersonRef[]>){
  let value=input.value,anchors:DescriptionAnchor[]=[],people:DescriptionPeople={};
  const summary=document.createElement("small");summary.className="task-description-mention-summary";summary.hidden=true;input.insertAdjacentElement("afterend",summary);
  function sync(){anchors=moveDescriptionAnchors(value,input.value,anchors);value=input.value;render();}
  function render(){summary.hidden=!anchors.length;summary.replaceChildren(...anchors.map(a=>{const span=document.createElement("span");span.className="task-description-person";span.textContent="@"+personLabel(people[String(a.accountId)]);return span;}));}
  input.addEventListener("input",sync);
  const picker=setupMentionPicker(input,lookup,(person,start,end)=>{
    if(anchors.length>=64)return;
    sync();const offset=[...input.value.slice(0,start)].length;
    const token="@"+person.handle;
    const trailing=input.value[end]&&!/\s/.test(input.value[end])?" ":input.value[end]?"":" ";
    input.setRangeText(token+trailing,start,end,"end");
    sync();const anchor={start:offset,end:offset+[...token].length,accountId:person.id,handleSnapshot:person.handle};
    anchors=anchors.filter(a=>a.end<=anchor.start||a.start>=anchor.end);if(valid([...value],anchor)){anchors.push(anchor);anchors.sort((a,b)=>a.start-b.start);people[String(person.id)]=person;}
    render();input.dispatchEvent(new Event("input",{bubbles:true}));picker.clear();
  });
  input.form?.addEventListener("reset",()=>{anchors=[];people={};value="";picker.clear();render();});
  return {
    set(text:string,next?:DescriptionAnchor[],refs?:DescriptionPeople){picker.clear();input.value=value=text;anchors=(next??[]).map(a=>({...a}));people={...refs};render();},
    clear(){picker.clear();anchors=[];people={};value=input.value;render();},
    value(){sync();const trimmed=value.trim();const offset=[...value].length-[...value.trimStart()].length;return {description:trimmed,descriptionMentions:anchors.map(a=>({...a,start:a.start-offset,end:a.end-offset})).filter(a=>valid([...trimmed],a))};},
  };
}
