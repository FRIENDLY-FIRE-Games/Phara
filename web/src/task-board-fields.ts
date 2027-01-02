import { uiIcon } from "./ui-icon.js";
import {compactDisplayText,type RichBody} from "./compact-editor.js";
import type {TaskMentionRef} from "./task-mentions.js";
import { personLabel,personAvatar,type PersonRef } from "./person.js";
import { attachEmojiInput,appendEmojiText } from "./emoji-picker.js";
import { setupDescriptionMentions, descriptionDisplayText, type DescriptionAnchor, type DescriptionPeople } from "./task-description-mentions.js";
import type { Request } from "./library.js";
import type { Card } from "./tasks.js";
import type { BoardStatus } from "./task-board.js";
import { taskAssignee, assigneeOptionLabel, taskStatusBadge, taskTypeIcon } from "./task-presentation.js";
import { taskCheckboxLabel, taskChoiceLabel, taskDateLabel, taskFieldInputs, type TaskField, type TaskFieldValue, type TypedFieldValue } from "./task-fields.js";
import { setupTaskParentPicker, taskReferenceLabel, type TaskReference } from "./task-hierarchy.js";

export type BoardSettings = { fields: string[]; version: number };
export type BoardCardData = {
  id: number; version: number; description: string; descriptionMentions?: DescriptionAnchor[]; descriptionBody?: RichBody|null; descriptionTasks?:Record<string,TaskMentionRef>; descriptionPeople?: DescriptionPeople; timelineStart: string | null; parent: TaskReference | null;
  children: number; documents: number; dependencies: number; attachments: number; comments: number;
  author: string; authorPerson?:PersonRef|null; createdAt: string | null; updatedAt: string | null; notificationsMuted: boolean;
  dateValues: TaskFieldValue[]; textValues: TaskFieldValue[]; numberValues: TaskFieldValue[];
  checkboxValues: TaskFieldValue[]; listValues: TaskFieldValue[]; employeeValues: TaskFieldValue[];
};
export type BoardData = BoardSettings & { assignees: {id:number;email:string;person?:PersonRef|null}[]; cards: BoardCardData[] };
export type BoardChange = { body: Record<string, unknown>; suffix?: "/watch" | "/notifications" | "/timeline" };
const defaults = ["parent","dueDate","number","kind","assignee"];
const labels: Record<string,string> = {
  number:"Номер",kind:"Тип",status:"Статус",parent:"Родитель",assignee:"Исполнитель",dueDate:"Срок",timelineStart:"Начало",
  description:"Описание",author:"Автор",createdAt:"Создано",updatedAt:"Обновлено",watching:"Отслеживание",
  notificationsMuted:"Уведомления",completed:"Завершено",archived:"Архив",version:"Версия",children:"Дочерние задачи",
  documents:"Документы",dependencies:"Зависимости",attachments:"Вложения",comments:"Комментарии",
};
const kindLabels = {task:"Задача",epic:"Эпик",subtask:"Подзадача"};
const dateTime = new Intl.DateTimeFormat("ru",{dateStyle:"short",timeStyle:"short"});
const yesNo = (value: boolean) => value ? "Да" : "Нет";
const valueKey: Record<string,string> = {date:"dateValues",text:"textValues",number:"numberValues",checkbox:"checkboxValues",list:"listValues",employee:"employeeValues"};
const fieldKey = (field: TaskField) => "field:" + field.id;
function activeFields(fields:TaskField[]) {return fields.filter(field=>!field.hidden&&!field.archived);}

export function setupBoardFieldSettings(save: (fields: string[], version: number) => void) {
  const panel = document.querySelector<HTMLElement>("#task-board-field-settings")!;
  const form = panel.querySelector<HTMLFormElement>("form")!;
  const list = form.querySelector<HTMLElement>(".task-board-field-options")!;
  const submit = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
  const message = panel.querySelector<HTMLElement>("[role=status]")!;
  let version=0,signature="";
  form.addEventListener("submit",event=>{
    event.preventDefault();
    if(submit.disabled)return;
    const fields=Array.from(list.querySelectorAll<HTMLInputElement>("input:checked")).map(input=>input.value);
    save(fields,version);
  });
  return {
    message,
    configure(enabled:boolean,fields:TaskField[],settings?:BoardSettings,busy=false) {
      panel.hidden=!enabled||!settings;
      submit.disabled=busy;
      if(!settings)return;
      version=settings.version;
      const options=[...Object.entries(labels),...activeFields(fields).map(field=>[fieldKey(field),field.name+" · "+kindLabels[field.kind]])];
      const next=JSON.stringify([settings,options]);
      if(signature!==next){
        signature=next;
        list.replaceChildren(...options.map(([key,label])=>{
          const row=document.createElement("label");row.className="checkbox";
          const check=document.createElement("input");check.type="checkbox";check.name="boardField";check.value=key;
          check.checked=settings.fields.includes(key);
          row.append(check,document.createTextNode(label));return row;
        }));
      }
      for(const check of list.querySelectorAll<HTMLInputElement>("input"))check.disabled=busy;
    },
  };
}

export function setupBoardCardFields(api:Request,save:(card:Card,change:BoardChange)=>Promise<boolean>,canEdit:()=>boolean, draftChanged:(active:boolean)=>void) {
  let route="",fields:TaskField[]=[],data:BoardData|undefined;
  let metadata=new Map<number,BoardCardData>(),opened:HTMLElement|undefined,origin:HTMLButtonElement|undefined;
  const close=()=>{opened?.remove();opened=undefined;draftChanged(false);if(origin?.isConnected)origin.focus({preventScroll:true});origin=undefined;};
  function render(row:HTMLElement,card:Card,targets:BoardStatus[],writable:boolean) {
    const extra=metadata.get(card.id);
    const visible=data?.fields??defaults;
    const validFields=activeFields(fields).filter(field=>field.kind===card.kind);
    const deadline=validFields.find(field=>field.type==="date"&&field.deadline);
    const byID=new Map<number,TypedFieldValue>();
    if(extra)for(const [type,key] of Object.entries(valueKey)){
      const values=extra[key as keyof BoardCardData];
      if(Array.isArray(values))for(const value of values as TaskFieldValue[])byID.set(value.id,{...value,type:type as TypedFieldValue["type"]});
    }
    const grid=document.createElement("div");grid.className="task-board-field-grid";
    const footer=document.createElement("div");footer.className="task-board-card-footer task-board-field-footer";
    const keybox=document.createElement("span");keybox.className="task-board-card-key";
    const canWrite=writable&&!card.archived;
    const freshExtra=extra?.version===card.version;
    const chip=(key:string,label:string,content:string|Node,editor?:()=>{node:HTMLElement;read:()=>BoardChange})=>{
      const control=editor?document.createElement("button"):document.createElement("span");
      control.className="task-board-field-chip";control.dataset.boardField=key;
      control.title=label;
      if(control instanceof HTMLButtonElement){
        control.type="button";control.classList.add("button-quiet");control.setAttribute("aria-label","Изменить "+label+" · "+card.number);
        control.addEventListener("click",()=>{
          if(!canEdit()||control.disabled)return;
          if(origin===control){close();return;}
          close();
          const input=editor!(),form=document.createElement("form");form.className="task-board-inline-editor";
          form.dataset.editField=key;
          const heading=document.createElement("strong");heading.textContent=label;
          const actions=document.createElement("div");actions.className="action-row";
          const cancel=document.createElement("button");cancel.type="button";cancel.className="button-quiet";cancel.textContent="Отмена";
          const apply=document.createElement("button");apply.type="submit";apply.textContent="Сохранить";
          actions.append(cancel,apply);form.append(heading,input.node,actions);
          cancel.addEventListener("click",close);
          form.addEventListener("keydown",event=>{if(event.key==="Escape"){event.preventDefault();event.stopPropagation();close();}});
          form.addEventListener("submit",async event=>{
            event.preventDefault();
            if(apply.disabled||!canEdit())return;
            const change=input.read();
            apply.disabled=cancel.disabled=true;
            const complete=await save(card,change);
            if(complete)close();
            else if(form.isConnected)apply.disabled=cancel.disabled=false;
          });
          opened=form;origin=control;row.append(form);draftChanged(true);
          (form.querySelector<HTMLElement>(".compact-prosemirror")??form.querySelector<HTMLElement>("input,select,textarea"))?.focus({preventScroll:true});
        });
      }
      if(typeof content==="string")appendEmojiText(control,content);else control.append(content);
      return control;
    };
    function textEditor(value:string,description=false){
      const input=description?document.createElement("textarea"):document.createElement("input");
      input.value=value;input.maxLength=description?10000:100;input.required=!description;
      if(input instanceof HTMLTextAreaElement){
        input.rows=4;const holder=document.createElement("div");holder.append(input);
        const mentions=setupDescriptionMentions(input,async query=>{const current=route;const people=await api<PersonRef[]>(`${route.replace(/\/tasks$/,"")}/people/mention-targets?q=${encodeURIComponent(query)}`);return current===route&&holder.isConnected?people:[];},()=>route.match(/\/spaces\/(\d+)/)?.[1],api);
        mentions.set(value,extra?.descriptionMentions,extra?.descriptionPeople,extra?.descriptionBody);
        return {node:holder,read:()=>({body:mentions.value()})};
      }
      return {node:attachEmojiInput(input as HTMLInputElement,api),read:()=>({body:{title:input.value.trim()}})};
    }
    function selectEditor(options:HTMLOptionElement[],value:string,key:string){
      const input=document.createElement("select");input.append(...options);input.value=value;
      return {node:input,read:()=>({body:{[key]:Number(input.value)}})};
    }
    function parentEditor(){
      const node=document.createElement("div");
      const details=document.createElement("details");details.className="task-picker";details.open=true;
      const summary=document.createElement("summary");summary.textContent="Выбрать родителя";
      const query=document.createElement("input");query.type="search";query.placeholder="Номер или название";query.maxLength=100;
      const search=document.createElement("button");search.type="button";search.className="button-quiet";search.textContent="Найти";
      const select=document.createElement("select");select.dataset.taskTarget="";select.setAttribute("aria-label","Родительская карточка");
      const status=document.createElement("small");status.setAttribute("role","status");
      details.append(summary,query,search,select,status);node.append(details);
      // The shared picker searches the server and enforces the required parent kind.
      const picker=setupTaskParentPicker(node as unknown as HTMLFormElement,api);
      picker.configure(route,card.kind,extra?.parent);
      details.open=true;
      return {node,read:()=>({body:{parentId:picker.value()}})};
    }
    function rangeEditor(){
      const node=document.createElement("div");
      const date=(label:string,value:string|null|undefined)=>{
        const field=document.createElement("label"),input=document.createElement("input");input.type="date";input.value=value??"";
        field.append(label,input);node.append(field);return input;
      };
      const start=date("Начало",extra?.timelineStart),end=date("Срок",card.dueDate);
      return {node,read:()=>({suffix:"/timeline" as const,body:{start:start.value||end.value||null,end:end.value||start.value||null,clear:!start.value&&!end.value}})};
    }
    function customEditor(field:TaskField,value:TaskFieldValue["value"]){
      const node=document.createElement("div"),inputs=taskFieldInputs(node);
      const known=byID.get(field.id);
      inputs.render([{...field,...known,type:field.type,value,options:field.type==="employee"
        ? (data?.assignees??[]).map(person=>({id:person.id,name:person.email,person:person.person}))
        : known?.options??field.options}]);
      return {node,read:()=>({body:{[valueKey[field.type]]:inputs.values(field.type)}})};
    }
    function customLabel(field:TaskField,value:TaskFieldValue["value"]){
      const known=byID.get(field.id);
      if(Array.isArray(value)){
        const options=known?.options??field.options??[];
        return value.map(id=>{const option=options.find(option=>option.id===id);return option?taskChoiceLabel(option):String(id);}).join(", ")||"—";
      }
      if(!value)return "—";
      if(field.type==="date")return taskDateLabel(value);
      if(field.type==="checkbox")return taskCheckboxLabel(value);
      return value;
    }
    if(canWrite)grid.append(chip("title","Название",uiIcon("pencil"),()=>textEditor(card.title)));
    for(const key of visible){
      if(key.startsWith("field:")){
        const field=validFields.find(field=>fieldKey(field)===key);if(!field)continue;
        const value=byID.get(field.id)?.value??null;
        const text=customLabel(field,value);
        const priority=/^(priority|приоритет)$/i.test(field.name);
        const node=chip(key,field.name,priority?"↕ "+text:field.name+": "+text,canWrite&&freshExtra?()=>customEditor(field,value):undefined);
        if(priority)node.dataset.priority="";
        grid.append(node);continue;
      }
      switch(key){
        case "number":{const n=document.createElement("span");n.className="task-number";n.textContent=card.number;keybox.append(n);break;}
        case "kind":keybox.prepend(taskTypeIcon(card.kind,kindLabels[card.kind]));break;
        case "parent":if(card.kind!=="epic")grid.append(chip(key,labels[key],extra?.parent?taskReferenceLabel(extra.parent):"Родитель: —",canWrite&&freshExtra?parentEditor:undefined));break;
        case "assignee":footer.append(chip(key,labels[key],taskAssignee(card.assigneeEmail,true,card.assigneePerson),canWrite&&data?()=>selectEditor([new Option("Без исполнителя","0"),...(data?.assignees??[]).map(person=>new Option(assigneeOptionLabel(person),String(person.id)))],String(card.assigneeId??0),"assigneeId"):undefined));break;
        case "dueDate":{const node=chip(key,labels[key],card.dueDate?"Срок: "+taskDateLabel(card.dueDate):"Срок: —",canWrite?(deadline?()=>customEditor(deadline,card.dueDate):rangeEditor):undefined);if(card.overdue)node.classList.add("task-overdue");grid.append(node);break;}
        case "timelineStart":grid.append(chip(key,labels[key],extra?.timelineStart?"Начало: "+taskDateLabel(extra.timelineStart):"Начало: —",canWrite&&freshExtra?rangeEditor:undefined));break;
        case "status":grid.append(chip(key,labels[key],taskStatusBadge(card),canWrite&&targets.length?()=>selectEditor([new Option(card.status,String(card.statusId)),...targets.map(status=>new Option(status.name,String(status.id)))],String(card.statusId),"statusId"):undefined));break;
        case "description":grid.append(chip(key,labels[key],(extra?extra.descriptionBody?compactDisplayText(extra.descriptionBody,extra.descriptionPeople,extra.descriptionTasks):descriptionDisplayText(extra.description,extra.descriptionMentions,extra.descriptionPeople):"")||"Описание: —",canWrite&&freshExtra?()=>textEditor(extra!.description,true):undefined));break;
        case "watching":grid.append(chip(key,labels[key],card.watching?"Отслеживается":"Не отслеживается",()=>({node:document.createElement("span"),read:()=>({suffix:"/watch",body:{watching:!card.watchingManually}})})));break;
        case "notificationsMuted":if(extra)grid.append(chip(key,labels[key],extra.notificationsMuted?"Уведомления выключены":"Уведомления включены",()=>({node:document.createElement("span"),read:()=>({suffix:"/notifications",body:{muted:!extra.notificationsMuted}})})));break;
        case "completed":grid.append(chip(key,labels[key],"Завершено: "+yesNo(card.completed)));break;
        case "archived":grid.append(chip(key,labels[key],"Архив: "+yesNo(card.archived)));break;
        case "version":grid.append(chip(key,labels[key],"Версия: "+card.version));break;
        case "author":if(extra){const author=document.createElement("span");author.className="task-person";const label=personLabel(extra.authorPerson,extra.authorPerson===null?"Пользователь недоступен":extra.author);author.append(personAvatar(extra.authorPerson,label),document.createTextNode(label));grid.append(chip(key,labels[key],author));}break;
        case "createdAt":case "updatedAt":if(extra?.[key])grid.append(chip(key,labels[key],labels[key]+": "+dateTime.format(new Date(extra[key]!))));break;
        case "children":case "documents":case "dependencies":case "attachments":case "comments":
          if(extra)grid.append(chip(key,labels[key],labels[key]+": "+extra[key]));break;
      }
    }
    if(keybox.childElementCount)footer.prepend(keybox);
    if(grid.childElementCount)row.append(grid);
    if(footer.childElementCount)row.append(footer);
  }
  return {
    render,close,
    canLeave:()=>!opened?.isConnected,
    configure(nextRoute:string, nextFields:TaskField[],nextData?:BoardData){
      if(route!==nextRoute)close();
      route=nextRoute;fields=nextFields;data=nextData;
      metadata=new Map((nextData?.cards??[]).map(card=>[card.id,card]));
      if(opened&&!opened.isConnected){opened=undefined;origin=undefined;}
    },
  };
}