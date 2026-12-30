import {CustomEmojiText} from "./emoji-rich-text.js";
import {deviceShortcutLabel,deviceShortcutMatches,observeDeviceShortcuts} from "./device-shortcuts.js";
import type {ShortcutId} from "./device-shortcut-model.js";
import { Extension, Mark, markInputRule, type Editor, type Extensions } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import type { EditorView } from "@tiptap/pm/view";
import { documentStructures } from "./document-structures.js";

export type RichEditorProfile = "document" | "compact" | "message";
export type RichEditorActions = {
  openLink?: () => void;
  uploadImage?: () => void;
  createChildPage?: (editor: Editor) => void | Promise<void>;
  mentionPerson?: (editor: Editor) => void;
  mentionTask?: (editor: Editor) => void;
  pickEmoji?: (editor: Editor, anchor?: HTMLElement) => void;
};
export type RichEditorOptions = {
  profile?: RichEditorProfile;
  collaborative?: boolean;
  actions?: RichEditorActions;
  linkAllowed?: (url: string) => boolean;
  link?: false;
  extra?: Extensions;
};

const colorPattern = /^#[0-9a-f]{6}$/;
const alignment = new Set(["left", "center", "right", "justify"]);
const highlightDefault = "#f6d675";
function canonicalColor(value: unknown): string | null {
  if (typeof value !== "string") return null;
  const color = value.toLowerCase();
  if (colorPattern.test(color)) return color;
  const rgb = /^rgb\(\s*(\d{1,3}),\s*(\d{1,3}),\s*(\d{1,3})\s*\)$/.exec(color);
  if (!rgb || rgb.slice(1).some(part => Number(part) > 255)) return null;
  return "#" + rgb.slice(1).map(part => Number(part).toString(16).padStart(2, "0")).join("");
}
const TextColor = Mark.create({
  name: "textStyle",
  inclusive: true,
  addAttributes() { return { color: { default: null } }; },
  parseHTML() { return [{ tag: "span[style]", getAttrs: node => { const color = canonicalColor(node.style.color); return color ? {color} : false; } }]; },
  renderHTML({ mark }) { const color = canonicalColor(mark.attrs.color); return ["span", color ? {style: `color: ${color}`} : {}, 0]; },
});
const Highlight = Mark.create({
  name: "highlight",
  inclusive: false,
  addAttributes() { return { color: { default: highlightDefault } }; },
  parseHTML() { return [{ tag: "mark", getAttrs: node => ({color: canonicalColor(node.style.backgroundColor) ?? highlightDefault}) },
    {tag:"span[style]", getAttrs:node=>{ const color=canonicalColor(node.style.backgroundColor);return color?{color}:false; }}]; },
  renderHTML({mark}) { const color = canonicalColor(mark.attrs.color) ?? highlightDefault; return ["mark", {style: `background-color: ${color}; color: #242424`}, 0]; },
  addInputRules() { return [markInputRule({find: /(?:^|\s)(==([^=\s](?:[^=]*?[^=\s])?)==)$/, type:this.type, getAttributes:()=>({color:highlightDefault})})]; },
});
const TextAlignment = Extension.create({
  name: "pharaTextAlignment",
  addGlobalAttributes() { return [{types:["paragraph","heading"],attributes:{textAlign:{
    default:null,
    parseHTML:element=>alignment.has(element.style.textAlign)?element.style.textAlign:null,
    renderHTML:attrs=>alignment.has(attrs.textAlign)?{style:`text-align: ${attrs.textAlign}`}: {},
  }}}]; },
});

const defaultLinkAllowed = (url:string) => /^\/\?space=[1-9]\d*&document=[1-9]\d*$/.test(url);
export function richEditorExtensions(options: RichEditorOptions = {}): Extensions {
  const actions=options.actions??{},message=options.profile==="message";
  return [StarterKit.configure({
    undoRedo: options.collaborative ? false : {},
    ...(message?{heading:false as const,horizontalRule:false as const}:{}),
    link:options.link===false?false:{autolink:false, openOnClick:false, linkOnPaste:false,
      HTMLAttributes:{target:null,rel:null},isAllowedUri:options.linkAllowed??defaultLinkAllowed},
  }),...(message?[]:[TextColor,Highlight,TextAlignment]),CustomEmojiText,...(message?[]:documentStructures),richCommands(actions,options.profile??"document"),...(options.extra??[])];
}

type Category = "Текст" | "Списки" | "Вставка" | "Навигация" | "Редактирование";
type Command = { id:string; title:string; description:string; category:Category; icon:string; aliases?:string; shortcut?:string; key?:string; run:(editor:Editor,actions:RichEditorActions)=>void; active?:(editor:Editor)=>boolean; available?:(editor:Editor,actions:RichEditorActions)=>boolean; slash?:boolean };
const textCommand=(id:string,title:string,description:string,icon:string,shortcut:string,key:string,run:(editor:Editor)=>void,active:(editor:Editor)=>boolean,aliases?:string):Command=>({id,title,description,icon,shortcut,key,category:"Текст",run,active,aliases});
const markCommand=(id:string,title:string,description:string,icon:string,shortcut:string,key:string):Command=>textCommand(id,title,description,icon,shortcut,key,e=>{e.chain().focus().toggleMark(id).run();},e=>e.isActive(id));
function alignText(editor:Editor,value:string){
  const {state,view}=editor;const tr=state.tr;const {from,to,$from}=state.selection;
  const apply=(node:typeof state.doc,pos:number)=>{if(node.type.name==="paragraph"||node.type.name==="heading")tr.setNodeMarkup(pos,undefined,{...node.attrs,textAlign:value});};
  if(from===to){for(let depth=$from.depth;depth>0;depth--){const node=$from.node(depth);if(node.type.name==="paragraph"||node.type.name==="heading"){apply(node,$from.before(depth));break;}}}
  else state.doc.nodesBetween(from,to,(node,pos)=>apply(node,pos));
  if(tr.docChanged)view.dispatch(tr);view.focus();
}
const commands:Command[]=[
 {id:"paragraph",title:"Обычный текст",description:"Абзац без заголовка",category:"Текст",icon:"paragraph",aliases:"paragraph text p",run:e=>{e.chain().focus().setParagraph().run();},active:e=>e.isActive("paragraph")},
 ...([1,2,3,4,5,6] as const).map(level=>({id:level===2?"heading":`heading${level}`,title:`Заголовок ${level}`,description:`Заголовок уровня ${level} · ${"#".repeat(level)} пробел`,category:"Текст" as Category,icon:`h${level}`,shortcut:`Ctrl+Alt+${level}`,key:`Mod-Alt-${level}`,aliases:`heading h${level}`,run:(e:Editor)=>{e.chain().focus().setHeading({level}).run();},active:(e:Editor)=>e.isActive("heading",{level})})),
 markCommand("bold","Полужирный","Выделить текст жирным","bold","Ctrl+B","Mod-b"),
 markCommand("italic","Курсив","Наклонный текст","italic","Ctrl+I","Mod-i"),
 markCommand("underline","Подчёркнутый","Подчеркнуть текст","underline","Ctrl+U","Mod-u"),
 markCommand("strike","Зачёркнутый","Зачеркнуть текст","strike","Ctrl+Shift+S","Mod-Shift-s"),
 markCommand("code","Код в строке","Моноширинный фрагмент","code","Ctrl+E","Mod-e"),
 {id:"quote",title:"Цитата",description:"Отдельный блок цитаты · > пробел",category:"Текст",icon:"quote",shortcut:"Ctrl+Shift+.",key:"Mod-Shift-.",aliases:"blockquote quote",run:e=>{e.chain().focus().toggleBlockquote().run();},active:e=>e.isActive("blockquote")},
 {id:"codeBlock",title:"Блок кода",description:"Многострочный код · ```",category:"Текст",icon:"codeBlock",shortcut:"Ctrl+Alt+C",key:"Mod-Alt-c",aliases:"code block",run:e=>{e.chain().focus().toggleCodeBlock().run();},active:e=>e.isActive("codeBlock")},
 {id:"horizontalRule",title:"Разделитель",description:"Горизонтальная линия · ---",category:"Текст",icon:"rule",aliases:"separator divider hr",run:e=>{e.chain().focus().setHorizontalRule().run();}},
 ...(["left","center","right","justify"] as const).map((value,index)=>({id:`align-${value}`,title:["По левому краю","По центру","По правому краю","По ширине"][index],description:"Выравнивание абзаца",category:"Текст" as Category,icon:`align-${value}`,run:(e:Editor)=>alignText(e,value),active:(e:Editor)=>e.isActive({textAlign:value}),slash:false})),
 {id:"clear",title:"Очистить форматирование",description:"Убрать стили и вернуть обычный текст",category:"Текст",icon:"clear",shortcut:"Ctrl+\\",key:"Mod-\\",run:e=>{e.chain().focus().unsetAllMarks().clearNodes().run();},slash:false},
 {id:"bulletList",title:"Маркированный список",description:"Список с маркерами · - пробел",category:"Списки",icon:"bulletList",shortcut:"Ctrl+Shift+8",key:"Mod-Shift-8",aliases:"bullet list unordered",run:e=>{e.chain().focus().toggleBulletList().run();},active:e=>e.isActive("bulletList")},
 {id:"orderedList",title:"Нумерованный список",description:"Упорядоченные шаги · 1. пробел",category:"Списки",icon:"orderedList",shortcut:"Ctrl+Shift+7",key:"Mod-Shift-7",aliases:"ordered numbered list",run:e=>{e.chain().focus().toggleOrderedList().run();},active:e=>e.isActive("orderedList")},
 {id:"checklist",title:"Чек-лист",description:"Список с флажками · [ ] пробел",category:"Списки",icon:"checklist",shortcut:"Ctrl+Shift+9",key:"Mod-Shift-9",aliases:"todo task checklist",run:e=>{e.chain().focus().toggleTaskList().run();},active:e=>e.isActive("taskList")},
 {id:"table",title:"Таблица",description:"Таблица 3 × 2 с заголовком",category:"Вставка",icon:"table",aliases:"table grid",run:e=>{e.chain().focus().insertTable({rows:3,cols:2,withHeaderRow:true}).run();},available:e=>!e.isActive("table")},
 ...([ ["addRow","Строка ниже","addRowAfter"],["addColumn","Столбец справа","addColumnAfter"],["deleteRow","Удалить строку","deleteRow"],["deleteColumn","Удалить столбец","deleteColumn"],["deleteTable","Удалить таблицу","deleteTable"] ] as const).map(([id,title,method])=>({id,title,description:title,category:"Вставка" as Category,icon:"table",run:(e:Editor)=>{e.chain().focus()[method]().run();},available:(e:Editor)=>e.isActive("table"),slash:false})),
 {id:"image",title:"Изображение",description:"Загрузить изображение с устройства",category:"Вставка",icon:"image",aliases:"image photo screenshot",run:(_e,a)=>a.uploadImage?.(),available:(_e,a)=>Boolean(a.uploadImage)},
 {id:"link",title:"Ссылка",description:"Вставить ссылку или найти документ",category:"Навигация",icon:"link",shortcut:"Ctrl+K",key:"Mod-k",aliases:"link wiki document",run:(_e,a)=>a.openLink?.(),available:(_e,a)=>Boolean(a.openLink)},
 {id:"mentionPerson",title:"Упомянуть человека",description:"Найти сотрудника по имени или @тегу",category:"Навигация",icon:"at",aliases:"person user mention @",run:(e,a)=>a.mentionPerson?.(e),available:(_e,a)=>Boolean(a.mentionPerson)},
 {id:"mentionTask",title:"Упомянуть задачу",description:"Найти задачу по номеру или названию",category:"Навигация",icon:"task",aliases:"task issue mention #",run:(e,a)=>a.mentionTask?.(e),available:(_e,a)=>Boolean(a.mentionTask)},
 {id:"childPage",title:"Создать дочернюю страницу",description:"Превратить выделенный текст в ссылку на дочернюю страницу",category:"Навигация",icon:"child",shortcut:"Ctrl+Alt+N",key:"Mod-Alt-n",aliases:"child page",run:(e,a)=>{void a.createChildPage?.(e);},available:(e,a)=>Boolean(a.createChildPage)&&!e.state.selection.empty,slash:false},
 {id:"emoji",title:"Эмодзи",description:"Вставить эмодзи в текст",category:"Вставка",icon:"emoji",aliases:"emoji smile",available:(_e,a)=>!!a.pickEmoji,run:(e,a)=>a.pickEmoji?.(e)},
 {id:"undo",title:"Отменить",description:"Отменить последнее изменение",category:"Редактирование",icon:"undo",shortcut:"Ctrl+Z",run:e=>{e.chain().focus().undo().run();},available:e=>e.can().undo(),slash:false},
 {id:"redo",title:"Повторить",description:"Вернуть отменённое изменение",category:"Редактирование",icon:"redo",shortcut:"Ctrl+Shift+Z",run:e=>{e.chain().focus().redo().run();},available:e=>e.can().redo(),slash:false},
 {id:"help",title:"Горячие клавиши и Markdown",description:"Справочник форматирования",category:"Редактирование",icon:"help",shortcut:"Ctrl+Shift+/",key:"Mod-Shift-/",run:(_e,a)=>showRichHelp(a),slash:false},
];
const commandMap=new Map(commands.map(c=>[c.id,c]));
function mappedDocumentShortcut(command:Command,profile:RichEditorProfile):ShortcutId|undefined{return profile==="document"?(command.id==="link"?"shortcuts.document.link":command.id==="childPage"?"shortcuts.document.child-page":undefined):undefined;}
function liveShortcut(command:Command,profile:RichEditorProfile){const id=mappedDocumentShortcut(command,profile);return id?deviceShortcutLabel(id):command.shortcut;}
function commandLabel(command:Command,profile:RichEditorProfile){const key=liveShortcut(command,profile);return command.title+(key?` (${key})`:"");}
const messageCommands=new Set(["paragraph","bold","italic","underline","strike","code","quote","codeBlock","clear","bulletList","orderedList","link","mentionPerson","emoji","undo","redo"]);
const commandInProfile=(command:Command,profile:RichEditorProfile)=>profile!=="message"||messageCommands.has(command.id);
function enabled(command:Command,editor:Editor,actions:RichEditorActions){return editor.isEditable&&(!command.available||command.available(editor,actions));}
function runCommand(command:Command,editor:Editor,actions:RichEditorActions){if(!enabled(command,editor,actions))return false;command.run(editor,actions);return true;}

const iconPaths:Record<string,string>={
 paragraph:"M3 4h10M3 8h10M3 12h7",bold:"M5 3h4a2.5 2.5 0 0 1 0 5H5m0-5v10h5a2.5 2.5 0 0 0 0-5H5",italic:"M7 3h6M3 13h6M10 3L6 13",underline:"M4 3v5a4 4 0 0 0 8 0V3M3 14h10",strike:"M4 5c0-3 8-3 8 1M4 11c0 3 8 3 8-1M2 8h12",code:"M5 4 2 8l3 4m6-8 3 4-3 4M9 3 7 13",codeBlock:"M2 3h12v10H2zM5 6 3.5 8 5 10m6-4 1.5 2L11 10",quote:"M3 4h4v4H3zm6 0h4v4H9zM3 12l3-4m3 4 3-4",rule:"M2 8h12",bulletList:"M2 4h1m-1 4h1m-1 4h1M5 4h9M5 8h9M5 12h9",orderedList:"M2 3h1v3m-1 5 2-2v3H2m3-8h9M5 8h9M5 12h9",checklist:"M1.5 3h4v4h-4zM1.5 9h4v4h-4zM2.4 4.7l1.2 1.2L6 3.5M8 5h6M8 11h6",table:"M2 3h12v10H2zM2 7h12M6 3v10M10 3v10",image:"M2 3h12v10H2zM3 11l4-4 3 3 2-2 2 2M11 5h.2",link:"M6 10l4-4m-5 5-1 1a3 3 0 0 1-4-4l4-4a3 3 0 0 1 4 0m3 1 1-1a3 3 0 0 1 4 4l-4 4a3 3 0 0 1-4 0",at:"M13 11c-2 4-9 4-11-1a6 6 0 1 1 11-2c0 3-4 3-4 0V5m0 1C4 3 4 11 8 10l1-2",task:"M3 2h10v12H3zM5 8l2 2 4-4",child:"M3 2v12m0-6h7m-2-2 2 2-2 2M12 2h2v4",emoji:"M8 2a6 6 0 1 0 0 12 6 6 0 1 0 0-12M5 6h.1M11 6h.1M5 9c1 3 5 3 6 0",undo:"M2 6h7a4 4 0 0 1 0 8M2 6l4-4M2 6l4 4",redo:"M14 6H7a4 4 0 0 0 0 8M14 6l-4-4m4 4-4 4",help:"M8 2a6 6 0 1 0 0 12 6 6 0 1 0 0-12M6 6c0-3 5-2 4 0-.2 1.2-2 1.5-2 3M8 12h.1",more:"M3 8h.1m4.9 0h.1m4.9 0h.1",chevron:"m5 6 3 3 3-3",plus:"M8 3v10M3 8h10",clear:"M2 10l6-8 6 5-5 7H6zM9 14h5",color:"M2 12 7 2l5 10M4 8h6M2 15h12",highlight:"m3 9 7-7 4 4-7 7H3zM2 15h12", "align-left":"M2 3h12M2 6h8M2 9h12M2 12h8", "align-center":"M2 3h12M4 6h8M2 9h12M4 12h8", "align-right":"M2 3h12M6 6h8M2 9h12M6 12h8", "align-justify":"M2 3h12M2 6h12M2 9h12M2 12h12",
};
function icon(name:string):HTMLElement|SVGSVGElement{
 if(/^h[1-6]$/.test(name)){const span=document.createElement("span");span.className="rich-heading-icon";span.textContent=name.toUpperCase();span.setAttribute("aria-hidden","true");return span;}
 const svg=document.createElementNS("http://www.w3.org/2000/svg","svg");svg.setAttribute("viewBox","0 0 16 16");svg.setAttribute("aria-hidden","true");svg.classList.add("rich-icon");
 const path=document.createElementNS(svg.namespaceURI,"path");path.setAttribute("d",iconPaths[name]??iconPaths.paragraph);path.setAttribute("fill","none");path.setAttribute("stroke","currentColor");path.setAttribute("stroke-width",name==="more"?"2.5":"1.45");path.setAttribute("stroke-linecap","round");path.setAttribute("stroke-linejoin","round");svg.append(path);return svg;
}
function makeButton(label:string,name:string){const button=document.createElement("button");button.type="button";button.className="rich-tool";button.title=label;button.setAttribute("aria-label",label);button.append(icon(name));return button;}
function placePopup(popup:HTMLElement,anchor:{left:number;top:number;bottom:number}){
 popup.style.left=`${Math.max(4,Math.min(anchor.left,innerWidth-popup.offsetWidth-8))}px`;
 popup.style.top=`${Math.max(4,anchor.bottom+popup.offsetHeight+6<innerHeight?anchor.bottom+5:anchor.top-popup.offsetHeight-5)}px`;
}
function commandRow(command:Command,description:boolean,profile:RichEditorProfile){const row=document.createElement("button");row.type="button";row.className="rich-menu-row";row.setAttribute("role","option");row.tabIndex=-1;row.append(icon(command.icon));const copy=document.createElement("span");const title=document.createElement("strong");title.textContent=command.title;copy.append(title);if(description){const help=document.createElement("small");help.textContent=command.description;copy.append(help);}row.append(copy);const shortcut=liveShortcut(command,profile);if(shortcut&&!description){const key=document.createElement("kbd");key.textContent=shortcut;row.append(key);}return row;}

let floatingClose:(()=>void)|undefined;
function floatingMenu(anchor:HTMLElement|{left:number;top:number;bottom:number}, label:string,rows:HTMLElement[],focus=false,owner?:HTMLElement){
 floatingClose?.();const popup=document.createElement("div");popup.className="rich-popup";popup.setAttribute("role","listbox");popup.setAttribute("aria-label",label);popup.append(...rows);const host=(anchor instanceof HTMLElement?anchor:owner)?.closest("dialog[open]")??document.body;host.append(popup);placePopup(popup,anchor instanceof HTMLElement?anchor.getBoundingClientRect():anchor);
 const outside=(event:PointerEvent)=>{if(event.target instanceof Node&&!popup.contains(event.target)&&!(anchor instanceof HTMLElement&&anchor.contains(event.target)))close();};
 const scroll=(event:Event)=>{if(event.target instanceof Node&&popup.contains(event.target))return;close();};
 const key=(event:KeyboardEvent)=>{if(event.key==="Escape"){event.preventDefault();close();if(anchor instanceof HTMLElement)anchor.focus();return;}const items=Array.from(popup.querySelectorAll<HTMLButtonElement>("button:not(:disabled)"));if(!items.length||!["ArrowDown","ArrowUp","Home","End"].includes(event.key))return;event.preventDefault();const current=items.indexOf(document.activeElement as HTMLButtonElement);const next=event.key==="Home"?0:event.key==="End"?items.length-1:(current+(event.key==="ArrowDown"?1:items.length-1)+items.length)%items.length;items[next].focus();};
 function close(){popup.remove();document.removeEventListener("pointerdown",outside,true);window.removeEventListener("resize",close);window.removeEventListener("scroll",scroll,true);popup.removeEventListener("keydown",key);if(floatingClose===close)floatingClose=undefined;if(anchor instanceof HTMLElement)anchor.setAttribute("aria-expanded","false");}
 floatingClose=close;document.addEventListener("pointerdown",outside,true);window.addEventListener("resize",close);window.addEventListener("scroll",scroll,true);popup.addEventListener("keydown",key);if(anchor instanceof HTMLElement)anchor.setAttribute("aria-expanded","true");if(focus)popup.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus({preventScroll:true});return close;
}

const colors=["#242424","#5f6368","#ffffff","#b82f3d","#e27426","#b78312","#087b46","#237db5","#6750a4","#d6558b"];
const highlights=["#ffe8a0","#f6d675","#ffd4c5","#f3beda","#d3c3f1","#b9d9f9","#b8e4de","#bfe4ac","#e7e7e7","#ffffff"];
function openColors(anchor:HTMLElement,editor:Editor,mark:"textStyle"|"highlight"){
 const grid=document.createElement("div");grid.className="rich-color-grid";let close=()=>{};
 const clear=document.createElement("button");clear.className="rich-menu-row rich-color-clear";clear.type="button";clear.textContent="Сбросить цвет";clear.addEventListener("pointerdown",e=>e.preventDefault());clear.onclick=()=>{close();editor.chain().focus().unsetMark(mark).run();};
 for(const color of mark==="highlight"?highlights:colors){const button=document.createElement("button");button.type="button";button.className="rich-swatch";button.style.backgroundColor=color;button.title=color;button.setAttribute("aria-label",color);button.dataset.color=color;button.addEventListener("pointerdown",e=>e.preventDefault());button.onclick=()=>{close();if(!editor.isDestroyed&&editor.isEditable)editor.chain().focus().setMark(mark,{color}).run();};grid.append(button);}
 close=floatingMenu(anchor,mark==="highlight"?"Цвет выделения":"Цвет текста",[clear,grid],true);
}

function showRichHelp(actions:RichEditorActions){
 const dialog=document.createElement("dialog");dialog.className="rich-help";dialog.setAttribute("aria-label","Горячие клавиши и Markdown");
 const header=document.createElement("header");const title=document.createElement("h2");title.textContent="Горячие клавиши и Markdown";const close=document.createElement("button");close.type="button";close.textContent="Закрыть";close.onclick=()=>dialog.close();header.append(title,close);dialog.append(header);
 const tip=document.createElement("p");tip.textContent="Введите / для поиска команд. Стрелки выбирают пункт, Enter выполняет, Esc закрывает. На macOS вместо Ctrl используйте ⌘.";dialog.append(tip);
 const sections:Record<string,string[][]>={"Markdown при вводе":[["# … ###### + пробел","Заголовки 1–6"],["**текст**","Полужирный"],["*текст*","Курсив"],["~~текст~~","Зачёркнутый"],["==текст==","Выделить"],["`код` / ```","Код в строке / блок кода"],["> пробел","Цитата"],["- или 1. + пробел","Маркированный / нумерованный список"],["[ ] + пробел","Чек-лист"],["---","Разделитель"]]};
 for(const command of commands){if(!command.shortcut)continue;if(command.id==="link"&&!actions.openLink||command.id==="childPage"&&!actions.createChildPage)continue;(sections[command.category]??=[]).push([liveShortcut(command,actions.createChildPage?"document":"compact")??command.shortcut,command.title]);}
 if(actions.mentionPerson)(sections["Навигация"]??=[]).push(["@имя","Поиск сотрудника"]);if(actions.mentionTask)(sections["Навигация"]??=[]).push(["#номер","Поиск задачи"]);if(actions.openLink)(sections["Навигация"]??=[]).push(["[[","Поиск документа"]);
 for(const [name,entries] of Object.entries(sections)){const group=document.createElement("section");const heading=document.createElement("h3");heading.textContent=name;group.append(heading);for(const [key,text] of entries){const row=document.createElement("div");const label=document.createElement("span");label.textContent=text;const kbd=document.createElement("kbd");kbd.textContent=key;row.append(label,kbd);group.append(row);}dialog.append(group);}
 document.body.append(dialog);dialog.addEventListener("close",()=>dialog.remove(),{once:true});dialog.showModal();close.focus();
}

type ToolbarOptions={profile?:RichEditorProfile;actions?:RichEditorActions;tableTools?:HTMLElement;emojiHost?:HTMLElement};
export function mountRichToolbar(host:HTMLElement,getEditor:()=>Editor|undefined,options:ToolbarOptions={}){
 const actions=options.actions??{},profile=options.profile??"document";const main=document.createElement("div");main.className="rich-toolbar-main";host.classList.add("rich-toolbar");host.setAttribute("role","toolbar");
 const tableTools=options.tableTools;host.replaceChildren(main,...(tableTools?[tableTools]:[]));
 const bindings:{button:HTMLButtonElement;command?:Command;availability?:()=>boolean}[]= [];let bound:Editor|undefined;const unlisten:(()=>void)[]=[];
 const group=(...children:HTMLElement[])=>{const el=document.createElement("div");el.className="rich-tool-group";el.append(...children);main.append(el);};
 function action(id:string){const command=commandMap.get(id)!;const button=makeButton(commandLabel(command,profile),command.icon);button.dataset.format=id;bindings.push({button,command});button.addEventListener("click",()=>{const editor=getEditor();if(!editor)return;if(id==="emoji"){actions.pickEmoji?.(editor,button);return;}runCommand(command,editor,actions);refresh();});return button;}
 function dropdown(label:string,name:string,ids:string[],data:string){const button=makeButton(label,name);button.dataset.format=data;button.append(icon("chevron"));button.setAttribute("aria-haspopup","listbox");button.setAttribute("aria-expanded","false");bindings.push({button,availability:()=>true});button.onclick=()=>{
  const editor=getEditor();if(!editor?.isEditable)return;if(button.getAttribute("aria-expanded")==="true"){floatingClose?.();return;}let close=()=>{};const rows=ids.map(id=>commandMap.get(id)!).filter(command=>command.id!=="childPage"||Boolean(actions.createChildPage)).map(command=>{const row=commandRow(command,false,profile);row.dataset.format=command.id;row.disabled=!enabled(command,editor,actions);row.setAttribute("aria-selected",String(Boolean(command.active?.(editor))));row.addEventListener("pointerdown",event=>event.preventDefault());row.onclick=()=>{close();runCommand(command,editor,actions);refresh();};return row;});close=floatingMenu(button,label,rows,true);
 };return button;}
 const type=dropdown("Тип текста","paragraph",["paragraph","heading1","heading","heading3","heading4","heading5","heading6"],"textType");type.classList.add("rich-text-type");const typeLabel=document.createElement("span");typeLabel.className="rich-type-label";typeLabel.textContent="Текст";type.insertBefore(typeLabel,type.lastChild);
 const palette=(mark:"textStyle"|"highlight",label:string)=>{const button=makeButton(label,mark==="textStyle"?"color":"highlight");button.dataset.format=mark;button.append(icon("chevron"));button.setAttribute("aria-haspopup","listbox");button.setAttribute("aria-expanded","false");bindings.push({button,availability:()=>true});button.onclick=()=>{const editor=getEditor();if(editor?.isEditable){if(button.getAttribute("aria-expanded")==="true")floatingClose?.();else openColors(button,editor,mark);}};return button;};
 if(profile==="message"){
  group(action("bold"),action("italic"),action("underline"),action("strike"),action("code"),action("quote"),dropdown("Дополнительно","more",["codeBlock","clear"],"more"));
  group(action("bulletList"),action("orderedList"));
  // Messages keep typed @ autocomplete and slash commands, not a duplicate @ toolbar button.
  group(...(actions.openLink?[action("link")]:[]),...(actions.pickEmoji&&!options.emojiHost?[action("emoji")]:[]));
  if(actions.pickEmoji&&options.emojiHost)options.emojiHost.append(action("emoji"));
 }else if(profile==="compact"){
  group(action("bold"),action("italic"),action("underline"),dropdown("Дополнительно","more",["strike","code","clear","quote","heading","codeBlock"],"more"));
  group(action("bulletList"),action("orderedList"),action("checklist"));
  group(...(actions.mentionPerson?[action("mentionPerson")]:[]),...(actions.mentionTask?[action("mentionTask")]:[]),action("emoji"),...(actions.openLink?[action("link")]:[]));
 }else{ group(type,action("bold"),action("italic"),action("underline"),dropdown("Дополнительно","more",["strike","code","clear","quote","horizontalRule","childPage"],"more"));
 group(action("bulletList"),action("orderedList"),action("checklist"),dropdown("Выравнивание","align-left",["align-left","align-center","align-right","align-justify"],"alignment"));
 group(palette("textStyle","Цвет текста"),palette("highlight","Цвет выделения"));
 if(profile==="document")group(action("codeBlock"),action("table"),...(actions.uploadImage?[action("image")]:[]));
 group(...(actions.mentionPerson?[action("mentionPerson")]:[]),...(actions.mentionTask?[action("mentionTask")]:[]),action("emoji"),...(actions.openLink?[action("link")]:[]));
 group(action("undo"),action("redo"),dropdown("Вставить","plus",["quote","codeBlock","horizontalRule","table","checklist",...(actions.uploadImage?["image"]:[]),...(actions.openLink?["link"]:[]),...(actions.mentionPerson?["mentionPerson"]:[]),...(actions.mentionTask?["mentionTask"]:[]),"emoji",...(actions.createChildPage?["childPage"]:[])],"insert"),action("help"));
 }
 if(tableTools)for(const button of tableTools.querySelectorAll<HTMLButtonElement>("button[data-format]")){const command=commandMap.get(button.dataset.format!);if(command){bindings.push({button,command});const click=()=>{const editor=getEditor();if(editor)runCommand(command,editor,actions);refresh();};button.addEventListener("click",click);unlisten.push(()=>button.removeEventListener("click",click));}}
 const pointer=(event:PointerEvent)=>{if(event.target instanceof Element&&event.target.closest("button"))event.preventDefault();};host.addEventListener("pointerdown",pointer);options.emojiHost?.addEventListener("pointerdown",pointer);
 function refresh(){const target=getEditor();const editor=target&&!target.isDestroyed?target:undefined;if(bound!==editor){bound?.off("transaction",refresh);bound?.off("destroy",refresh);bound=editor;bound?.on("transaction",refresh);bound?.on("destroy",refresh);}for(const {button,command,availability} of bindings){if(command&&mappedDocumentShortcut(command,profile)){button.title=commandLabel(command,profile);button.setAttribute("aria-label",button.title);}button.disabled=!editor||!editor.isEditable||Boolean(command&&!enabled(command,editor,actions))||Boolean(availability&&!availability());if(command?.active)button.setAttribute("aria-pressed",String(Boolean(editor&&command.active(editor))));}const level=editor?.isActive("heading")?editor.getAttributes("heading").level:undefined;typeLabel.textContent=level?`H${level}`:"Текст";type.title=level?`Заголовок ${level}`:"Обычный текст";if(!editor?.isEditable)floatingClose?.();}
 const unobserve=profile==="document"?observeDeviceShortcuts(refresh):()=>{};if(profile!=="document")refresh();return {refresh,destroy(){unobserve();floatingClose?.();bound?.off("transaction",refresh);bound?.off("destroy",refresh);bound=undefined;unlisten.forEach(remove=>remove());host.removeEventListener("pointerdown",pointer);options.emojiHost?.removeEventListener("pointerdown",pointer);main.remove();}};
}

function slashQuery(view:EditorView):{from:number;to:number;query:string}|undefined{
 const {$from,empty}=view.state.selection;if(!view.editable||!view.hasFocus()||!empty||view.composing||!$from.parent.isTextblock||$from.parent.type.spec.code)return;
 if((view.state.storedMarks??$from.marks()).some(mark=>mark.type.name==="code"||mark.type.name==="link"))return;
 const before=$from.parent.textBetween(0,$from.parentOffset,"\n","\uFFFC");const match=/(?:^|\s)(\/[^/\n]{0,40})$/u.exec(before);if(!match)return;return {from:$from.pos-match[1].length,to:$from.pos,query:match[1].slice(1).trim().toLowerCase()};
}
let slashMenuSequence=0;
function richCommands(actions:RichEditorActions,profile:RichEditorProfile){
 return Extension.create({name:"pharaRichCommands",priority:1100,addKeyboardShortcuts(){const editor=this.editor;const bindings:Record<string,()=>boolean>={};for(const command of commands){if(command.key&&commandInProfile(command,profile)&&!mappedDocumentShortcut(command,profile))bindings[command.key]=()=>runCommand(command,editor,actions);}return bindings;},addProseMirrorPlugins(){
 const editor=this.editor,key=new PluginKey("pharaSlashMenu");let popup:HTMLElement|undefined,results:Command[]=[],active=0,query:ReturnType<typeof slashQuery>,dismissed="",activeView:EditorView|undefined;const menuID=`rich-slash-${++slashMenuSequence}`;
 const id=(value:ReturnType<typeof slashQuery>)=>value?`${value.from}:${value.to}:${value.query}`:"";
 function hide(){popup?.remove();popup=undefined;results=[];query=undefined;if(activeView){activeView.dom.removeAttribute("aria-controls");activeView.dom.removeAttribute("aria-activedescendant");activeView.dom.removeAttribute("aria-expanded");}}
 function select(index:number){active=index;const rows=popup?.querySelectorAll<HTMLButtonElement>(".rich-menu-row");rows?.forEach((row,i)=>row.setAttribute("aria-selected",String(i===index)));rows?.[index]?.scrollIntoView({block:"nearest"});if(rows?.[index])activeView?.dom.setAttribute("aria-activedescendant",rows[index].id);}
 function accept(view:EditorView,index:number){const command=results[index],range=query;if(!command||!range||id(range)!==id(slashQuery(view))){hide();return;}hide();editor.chain().focus().deleteRange({from:range.from,to:range.to}).run();runCommand(command,editor,actions);}
 function update(view:EditorView){activeView=view;const next=slashQuery(view);if(!next){dismissed="";hide();return;}const identity=id(next);if(identity===dismissed||identity===id(query))return;hide();query=next;
 const terms=next.query;const featured=new Set(["paragraph","heading1","heading","heading3","quote","codeBlock","horizontalRule","bulletList","orderedList","checklist","table","image","link","mentionPerson","mentionTask","emoji"]);results=commands.filter(command=>commandInProfile(command,profile)&&command.slash!==false&&(terms||featured.has(command.id))&&enabled(command,editor,actions)&&(profile==="document"||!['horizontalRule','table','image','childPage'].includes(command.id))&&terms.split(/\s+/).every(term=>`${command.title} ${command.description} ${command.id} ${command.aliases??""}`.toLowerCase().includes(term)));
 if(!results.length)return;const categoryOrder=terms?["Текст","Списки","Вставка","Навигация","Редактирование"]:["Вставка","Навигация","Списки","Текст","Редактирование"];results.sort((a,b)=>categoryOrder.indexOf(a.category)-categoryOrder.indexOf(b.category));popup=document.createElement("div");popup.id=menuID;popup.className="rich-popup rich-slash-menu";view.dom.setAttribute("aria-controls",menuID);view.dom.setAttribute("aria-expanded","true");popup.setAttribute("role","listbox");popup.setAttribute("aria-label","Команды редактора");const label=document.createElement("div");label.className="rich-popup-caption";label.textContent=terms?`Поиск: /${terms}`:"Вставить или форматировать";popup.append(label);let category="";
 results.forEach((command,index)=>{if(command.category!==category){category=command.category;const heading=document.createElement("div");heading.className="rich-command-category";heading.textContent=category;popup!.append(heading);}const row=commandRow(command,true,profile);row.id=`${menuID}-${index}`;row.dataset.command=command.id;row.addEventListener("pointerdown",event=>event.preventDefault());row.onclick=()=>accept(view,index);popup!.append(row);});(view.dom.closest("dialog[open]")??document.body).append(popup);placePopup(popup,view.coordsAtPos(next.from));select(0);}
 return [new Plugin({key,props:{handleKeyDown(view,event){if(profile==="document"&&!view.composing&&!event.defaultPrevented){for(const id of ["link","childPage"]){const command=commandMap.get(id)!,binding=mappedDocumentShortcut(command,profile)!;if(deviceShortcutMatches(binding,event)&&runCommand(command,editor,actions)){hide();return true;}}}if(!popup||!results.length)return false;if(event.key==="Escape"){dismissed=id(query);hide();return true;}if(event.key==="ArrowDown"||event.key==="ArrowUp"){select((active+(event.key==="ArrowDown"?1:results.length-1))%results.length);return true;}if(event.key==="Enter"||event.key==="Tab"){accept(view,active);return true;}return false;}},view(view){const blur=()=>hide();view.dom.addEventListener("blur",blur);return {update,destroy(){hide();view.dom.removeEventListener("blur",blur);floatingClose?.();}};}})];},});
}
