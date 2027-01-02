import { withIcon } from "./ui-icon.js";

export type EmojiAPI = <T>(route: string, body?: Record<string, unknown>, method?: string) => Promise<T>;
type UnicodeEmoji = { value: string; label: string; keywords: string; group: number; variants?: {value:string; label:string}[] };
type CustomEmoji = { id: string; name: string; canManage: boolean; archived: boolean };
type Category = { id: string; name: string; items: string[] };
type Catalog = { custom: CustomEmoji[]; categories: Category[]; recent: {value:string;uses:number}[]; tone:number };
type Choice = { value: string; label: string; keywords?: string; custom?: CustomEmoji };
export type EmojiPickerOptions = { anchor: HTMLElement; api: EmojiAPI; accountId?:number; onSelect(value:string):void; onClose?(focus:boolean):void };

const tokenPattern = /^:emoji:([A-Za-z0-9_-]{22}):$/;
export const isCustomEmoji = (value:string) => tokenPattern.test(value);
export const emojiTokens = (text:string) => text.matchAll(/:emoji:([A-Za-z0-9_-]{22}):/g);
const token = (id:string) => ":emoji:" + id + ":";
export const emojiImageURL=(value:string)=>{const match=tokenPattern.exec(value);return match?"/api/emojis/"+match[1]+"/image":undefined;};
export function emojiImage(value:string, label = "Пользовательский эмодзи") {
  const url=emojiImageURL(value);
  if (!url) return undefined;
  const image=document.createElement("img");
  image.className="phara-custom-emoji";
  image.src=url;
  image.alt=label;
  image.loading="lazy";
  image.decoding="async";
  image.addEventListener("error",()=>{const fallback=document.createElement("span");fallback.textContent="🖼️";fallback.title=label;image.replaceWith(fallback);},{once:true});
  return image;
}
export function renderEmoji(target:HTMLElement,value:string,label?:string) {
  target.replaceChildren(emojiImage(value,label)??document.createTextNode(value));
}
export function appendEmojiText(target:HTMLElement|DocumentFragment,text:string) {
  let index=0;
  for (const match of emojiTokens(text)) {
    target.append(document.createTextNode(text.slice(index,match.index)),emojiImage(match[0])!);
    index=match.index!+match[0].length;
  }
  target.append(document.createTextNode(text.slice(index)));
}
export function emojiText(target:HTMLElement,text:string){target.replaceChildren();appendEmojiText(target,text);}
export function emojiTextFallback(text:string){return text.replace(/:emoji:[A-Za-z0-9_-]{22}:/g,"🖼️");}
export function attachEmojiInput(input:HTMLInputElement,api:EmojiAPI):HTMLElement{
  const existing=input.closest<HTMLElement>(".emoji-input-group");if(existing)return existing;
  const label=input.labels?.[0]?.textContent?.trim();
  if(label&&!input.getAttribute("aria-label")&&!input.getAttribute("aria-labelledby"))input.setAttribute("aria-label",label);
  const group=document.createElement("span");group.className="emoji-input-group";
  const control=document.createElement("button");control.type="button";control.className="button-quiet emoji-input-button";control.textContent="☺";
  control.title="Вставить эмодзи";control.setAttribute("aria-label","Вставить эмодзи");
  control.disabled=input.disabled||input.readOnly;
  const sync=()=>{control.disabled=input.disabled||input.readOnly;};new MutationObserver(sync).observe(input,{attributes:true,attributeFilter:["disabled","readonly"]});
  if(input.parentNode)input.replaceWith(group);group.append(input,control);
  input.addEventListener("input",()=>input.setCustomValidity(""));
  control.addEventListener("click",()=>{
    if(input.disabled||input.readOnly)return;
    const original=input.value,start=input.selectionStart??original.length,end=input.selectionEnd??start;
    openEmojiPicker({anchor:control,api,onSelect(value){
      if(!input.isConnected||input.disabled||input.readOnly)return;
      input.focus();
      const from=input.value===original?start:input.selectionStart??input.value.length,to=input.value===original?end:input.selectionEnd??from;
      const next=input.value.slice(0,from)+value+input.value.slice(to);
      if(input.maxLength>=0&&next.length>input.maxLength){input.setCustomValidity("Недостаточно места для эмодзи.");input.reportValidity();return;}
      input.setRangeText(value,from,to,"end");input.dispatchEvent(new Event("input",{bubbles:true}));
    }});
  });
  return group;
}
const groups = [
  ["Недавние","◷",-2],["Свои эмодзи","✦",-1],["Лица","☺",0],["Люди","👋",1],
  ["Природа","🌿",3],["Еда и напитки","🍔",4],["Путешествия","🌍",5],["Занятия","⚽",6],
  ["Предметы","💡",7],["Символы","♥",8],["Флаги","⚑",9],
] as const;
const popular = ["😀","😂","❤️","👍","🔥","😍","👏","🎉","😊","✅","🚀","🙏","⭐","💡","🤔","🙌","😎","💯","💪","🥳","🤝","💻","📁","📝"];
const toneLabels=["Без оттенка","Светлый","Средне-светлый","Средний","Средне-тёмный","Тёмный","Все оттенки"];
const normalize=(value:string)=>value.normalize("NFKC").toLocaleLowerCase("ru").replace(/ё/g,"е").replace(/[_-]/g," ");
let dataPromise:Promise<UnicodeEmoji[]>|undefined;
function loadUnicode() {
  dataPromise ||= fetch("/emoji-catalog.json?v=18.0.0", {redirect:"error"}).then(async response=>{
    if (!response.ok) throw new Error("emoji catalog");
    return (await response.json() as {entries:UnicodeEmoji[]}).entries;
  }).catch(error=>{dataPromise=undefined;throw error;});
  return dataPromise;
}
function make<K extends keyof HTMLElementTagNameMap>(tag:K, className="",text?:string) {
  const element=document.createElement(tag);element.className=className;
  if(text!==undefined)element.textContent=text;
  return element;
}
function button(text:string,label=text,className="emoji-quiet") {
  const node=make("button",className,text);node.type="button";node.setAttribute("aria-label",label);node.title=label;return node;
}
function choiceFor(item:UnicodeEmoji, tone:number):Choice[] {
  const base={value:item.value,label:item.label,keywords:item.keywords};
  if(!item.variants?.length || tone===0)return [base];
  if(tone===6)return [base,...item.variants.map(skin=>({...skin,keywords:item.keywords+" "+item.label}))];
  const wanted=String.fromCodePoint(0x1f3fa+tone);
  const variant=item.variants.find(skin=>{
    const modifiers=[...skin.value].filter(char=>char.codePointAt(0)!>=0x1f3fb&&char.codePointAt(0)!<=0x1f3ff);
    return modifiers.length && modifiers.every(value=>value===wanted);
  });
  return [variant?{...variant,keywords:item.keywords+" "+item.label}:base];
}
function customChoice(item:CustomEmoji):Choice {return {value:token(item.id),label:":"+item.name+":",keywords:item.name,custom:item};}
let currentClose:((focus?:boolean)=>void)|undefined;
export function closeEmojiPicker(){currentClose?.(false);}
export function openEmojiPicker({anchor,api,onSelect,onClose}:EmojiPickerOptions):()=>void {
  // A single popover works in the workspace, a modal form, or a compact editor.
  currentClose?.(false);
  let live=true,busy=false;
  let unicode:UnicodeEmoji[]=[];
  let catalog:Catalog={custom:[],categories:[],recent:[],tone:0};
  let active:string="-2",mode:"pick"|"upload"|"manage"|"category"="pick",editCategory:string|undefined,collection:string|undefined,removing=false;
  const root=make("div","phara-emoji-picker");
  root.setAttribute("role","dialog");root.setAttribute("aria-label","Выбор эмодзи");
  const modal=anchor.closest("dialog[open]");
  (modal??document.body).append(root);
  if(typeof root.showPopover==="function"){root.setAttribute("popover","manual");root.showPopover();}
  anchor.setAttribute("aria-expanded","true");anchor.setAttribute("aria-haspopup","dialog");
  const top=make("div","emoji-picker-top"),search=make("input","emoji-search");
  search.type="search";search.placeholder="Поиск эмодзи…";search.setAttribute("aria-label","Поиск эмодзи");search.autocomplete="off";
  const tone=make("select","emoji-tone");tone.setAttribute("aria-label","Оттенок кожи");tone.title="Оттенок кожи";
  toneLabels.forEach((label,index)=>{const option=make("option","",index===6?"Все ✋":index===0?"✋": "✋"+String.fromCodePoint(0x1f3fa+index));option.value=String(index);option.title=label;option.setAttribute("aria-label",label);tone.append(option);});
  const exit=withIcon(button("","Закрыть эмодзи","emoji-quiet emoji-exit"), "close");top.append(search,tone,exit);
  const tabs=make("div","emoji-picker-tabs");tabs.setAttribute("aria-label","Категории эмодзи");
  const body=make("div","emoji-picker-scroll"),footer=make("div","emoji-picker-footer"),status=make("p","emoji-picker-status","Загрузка…");status.setAttribute("role","status");
  root.append(top,tabs,body,status,footer);
  function close(focus=true){
    if(!live)return;live=false;
    if(currentClose===close)currentClose=undefined;
    document.removeEventListener("pointerdown",outside,true);
    window.removeEventListener("resize",position);window.removeEventListener("scroll",position,true);
    window.visualViewport?.removeEventListener("resize",position);
    if(typeof root.hidePopover==="function"&&root.matches(":popover-open"))root.hidePopover();
    root.remove();anchor.setAttribute("aria-expanded","false");
    if(focus&&anchor.isConnected)anchor.focus({preventScroll:true});
    onClose?.(focus);
  }
  currentClose=close;
  function outside(event:PointerEvent){if(event.target instanceof Node&&!root.contains(event.target)&&!anchor.contains(event.target))close(false);}
  function position(){
    if(!anchor.isConnected){close(false);return;}
    const r=anchor.getBoundingClientRect(),vw=window.visualViewport?.width??window.innerWidth,vh=window.visualViewport?.height??window.innerHeight;
    const px=window.visualViewport?.offsetLeft??0,py=window.visualViewport?.offsetTop??0;
    root.style.maxWidth=Math.max(160,vw-16)+"px";
    root.style.maxHeight=Math.max(120,vh-16)+"px";
    const p=root.getBoundingClientRect();
    const left=Math.max(px+8,Math.min(r.left,px+vw-p.width-8));
    let y=r.bottom+8;if(y+p.height>py+vh-8&&r.top>py+vh-r.bottom)y=r.top-8-p.height;
    root.style.left=left+"px";root.style.top=Math.max(py+8,Math.min(y,py+vh-p.height-8))+"px";
  }
  document.addEventListener("pointerdown",outside,true);
  window.addEventListener("resize",position);window.addEventListener("scroll",position,true);
  window.visualViewport?.addEventListener("resize",position);
  exit.addEventListener("click",()=>close());
  root.addEventListener("keydown",event=>{
    if(event.key==="Escape"){event.preventDefault();event.stopPropagation();close();return;}
    // Prevent Enter inside the picker from submitting a containing form.
    if(event.key==="Enter"&&event.target instanceof HTMLInputElement){event.preventDefault();if(event.target===search)focusEmoji(0);return;}
    if(event.target===search&&event.key==="ArrowDown"){event.preventDefault();focusEmoji(0);return;}
    if(!(event.target instanceof HTMLButtonElement)||!event.target.dataset.emojiValue)return;
    const choices=[...body.querySelectorAll<HTMLButtonElement>("button[data-emoji-value]")];
    const index=choices.indexOf(event.target);let next=index;
    const grid=event.target.parentElement!;
    const cols=Math.max(1,Math.floor(grid.clientWidth/(event.target.getBoundingClientRect().width+4)));
    switch(event.key){case "ArrowRight":next++;break;case "ArrowLeft":next--;break;case "ArrowDown":next+=cols;break;case "ArrowUp":next-=cols;break;case "Home":next=0;break;case "End":next=choices.length-1;break;default:return;}
    event.preventDefault();focusEmoji(Math.max(0,Math.min(choices.length-1,next)));
  });
  function focusEmoji(index:number){
    const choices=[...body.querySelectorAll<HTMLButtonElement>("button[data-emoji-value]")];
    choices.forEach((choice,i)=>choice.tabIndex=i===index?0:-1);choices[index]?.focus();
  }
  function message(value:string){if(live)status.textContent=value;}
  async function perform(action:()=>Promise<void>){
    if(busy||!live)return;busy=true;message("Сохранение…");
    try{await action();if(live)message("");}catch(error){const code=error instanceof Error?error.message:"";message(code==="emoji-name-taken"?"Такое название уже занято.":code==="emoji-limit"?"Достигнут лимит эмодзи или категорий.":code==="emoji-upload-busy"?"Сервер занят, повторите загрузку.":"Не удалось сохранить. Проверьте имя, размер файла и доступ.");}finally{busy=false;}
  }
  function go(id:string) {
    active=id;mode="pick";search.value="";removing=false;render();
  }
  function renderTabs(){
    tabs.replaceChildren(...groups.map(([label,icon,id])=>{
      const control=button(icon,label);control.classList.add("emoji-category-tab");
      control.setAttribute("aria-pressed",String(mode==="pick"&&active===String(id)&&!search.value));
      control.addEventListener("click",()=>go(String(id)));return control;
    }),...catalog.categories.map(category=>{
      const control=button("▱ "+category.name,category.name);control.classList.add("emoji-category-tab","emoji-personal-tab");
      control.setAttribute("aria-pressed",String(mode==="pick"&&active==="c"+category.id&&!search.value));
      control.addEventListener("click",()=>go("c"+category.id));return control;
    }));
  }
  function byValue(value:string):Choice|undefined {
    const match=tokenPattern.exec(value);
    if(match){const custom=catalog.custom.find(item=>item.id===match[1]&&!item.archived);return custom?customChoice(custom):undefined;}
    const item=unicode.find(entry=>entry.value===value||entry.variants?.some(variant=>variant.value===value));
    if(item){const variant=item.variants?.find(variant=>variant.value===value);return {value,label:variant?.label??item.label,keywords:item.keywords};}
    return undefined;
  }
  function grid(label:string,items:Choice[]){
    if(!items.length)return;
    const heading=make("h3","emoji-section-label",label),grid=make("div","emoji-grid");
    for(const entry of items){
      const option=button("",entry.label,"emoji-cell");option.dataset.emojiValue=entry.value;option.tabIndex=-1;
      renderEmoji(option,entry.value,entry.label);
      if(collection&&catalog.categories.find(c=>c.id===collection)?.items.includes(entry.value))option.setAttribute("aria-pressed","true");
      option.addEventListener("click",()=>select(entry));grid.append(option);
    }
    body.append(heading,grid);
  }
  function unicodeChoices(group?:number):Choice[]{return unicode.filter(item=>group===undefined||item.group===group).flatMap(item=>choiceFor(item,catalog.tone));}
  function select(entry:Choice){
    if(collection||removing){
      const category=collection??active.slice(1);
      void perform(async()=>{
        const result=await api<Category>("/api/emojis/categories/"+category+"/items",{value:entry.value,remove:removing},"PUT");
        if(!live)return;catalog.categories=catalog.categories.map(c=>c.id===result.id?result:c);render();
      });return;
    }
    void api("/api/emojis/used",{value:entry.value}).catch(()=>{});
    close();onSelect(entry.value);
  }
  function renderChoices(){
    const typed=normalize(search.value.trim()).replace(/^:|:$/g,"");
    if(typed){
      const terms=typed.split(/\s+/).filter(Boolean);
      const entries=[...catalog.custom.filter(item=>!item.archived).map(customChoice),...unicodeChoices()].filter(entry=>{
        const words=normalize(entry.label+" "+(entry.keywords??"")+" "+entry.value);return terms.every(term=>words.includes(term));
      });
      grid("Результаты",entries);if(!entries.length)body.append(make("p","emoji-empty","Ничего не найдено"));
    }else if(active==="-2"){
      grid("Недавние",catalog.recent.slice(0,16).flatMap(item=>byValue(item.value)??[]));
      const favourites=[...catalog.recent].sort((a,b)=>b.uses-a.uses).map(item=>item.value);
      grid("Популярные",[...new Set([...favourites,...popular])].slice(0,24).flatMap(value=>byValue(value)??[]));
      grid("Лица",unicodeChoices(0));
    }else if(active==="-1"){
      const custom=catalog.custom.filter(item=>!item.archived).map(customChoice);grid("Свои эмодзи",custom);
      if(!custom.length)body.append(make("p","emoji-empty","Загрузите первый собственный эмодзи."));
    }else if(active.startsWith("c")){
      const category=catalog.categories.find(c=>"c"+c.id===active);
      if(category){const entries=category.items.flatMap(value=>byValue(value)??(removing&&isCustomEmoji(value)?[{value,label:"Архивированный эмодзи"}]:[]));grid(category.name,entries);if(!entries.length)body.append(make("p","emoji-empty","Добавьте сюда любимые эмодзи."));}
    }else {
      const group=groups.find(g=>String(g[2])===active);
      if(group)grid(group[0],unicodeChoices(group[2]));
    }
    body.querySelector<HTMLButtonElement>("button[data-emoji-value]")?.setAttribute("tabindex","0");
  }
  function field(label:string,input:HTMLElement){const wrapper=make("label","emoji-field");input.setAttribute("aria-label",label);wrapper.append(make("span","",label),input);return wrapper;}
  function action(text:string,handler:()=>void,primary=false){const control=button(text,text,primary?"emoji-primary":"emoji-quiet");control.addEventListener("click",handler);footer.append(control);return control;}
  function switchMode(next:typeof mode,category?:string){mode=next;editCategory=category;search.value="";render();(next==="pick"?search:body.querySelector<HTMLElement>("input,button"))?.focus();}
  function management(){
    if(mode==="upload"){
      const name=make("input","");name.placeholder="логотип";name.maxLength=32;
      const file=make("input");file.type="file";file.accept="image/png,image/jpeg";
      body.append(make("h3","","Добавить эмодзи"),make("p","emoji-hint","PNG или JPEG до 1 МБ. Эмодзи будет доступен всем вошедшим пользователям этого сервера."),field("Название (буквы, цифры, _ или -)",name),field("Изображение",file));
      let category:HTMLSelectElement|undefined;
      if(catalog.categories.length){category=make("select");category.append(new Option("Без категории",""));for(const c of catalog.categories)category.append(new Option(c.name,c.id));body.append(field("Моя категория",category));}
      action("Назад",()=>switchMode("pick"));action("Загрузить",()=>{
        const selected=file.files?.[0];
        if(!/^[\p{L}\p{N}][\p{L}\p{N}_-]{0,31}$/u.test(name.value.trim())||!selected||selected.size>1048576){message("Укажите название и PNG/JPEG до 1 МБ.");return;}
        void perform(async()=>{
          const bytes=new Uint8Array(await selected.arrayBuffer());let binary="";
          for(let offset=0;offset<bytes.length;offset+=32768)binary+=String.fromCharCode(...bytes.subarray(offset,offset+32768));
          const item=await api<CustomEmoji>("/api/emojis",{name:name.value,image:btoa(binary)});
          if(!live)return;catalog.custom.push(item);go("-1");
          if(category?.value){
            const result=await api<Category>("/api/emojis/categories/"+category.value+"/items",{value:token(item.id),remove:false},"PUT");
            if(live){catalog.categories=catalog.categories.map(c=>c.id===result.id?result:c);render();}
          }
        })
      },true);
    }else if(mode==="manage"){
      body.append(make("h3","","Мои эмодзи и управление"));
      const managed=catalog.custom.filter(item=>item.canManage);
      if(!managed.length)body.append(make("p","emoji-empty","Нет эмодзи, которыми вы можете управлять."));
      for(const item of managed){
        const row=make("div","emoji-manage-row"),icon=make("span"),name=make("input");renderEmoji(icon,token(item.id),item.name);name.value=item.name;name.maxLength=32;name.setAttribute("aria-label","Имя "+item.name);
        const rename=button("✓","Сохранить имя "+item.name),archive=button(item.archived?"Вернуть":"Архив",item.archived?"Вернуть "+item.name:"Архивировать "+item.name);
        function update(body:Record<string,unknown>){void perform(async()=>{const result=await api<CustomEmoji>("/api/emojis/"+item.id,body,"PUT");if(live){catalog.custom=catalog.custom.map(c=>c.id===result.id?result:c);render();}});}
        rename.addEventListener("click",()=>update({name:name.value}));archive.addEventListener("click",()=>update({archived:!item.archived}));
        if(item.archived)row.classList.add("emoji-archived");row.append(icon,name,rename,archive);body.append(row);
      }
      body.append(make("p","emoji-hint","Архив скрывает эмодзи из выбора. Уже вставленные изображения сохраняются."));
      action("Назад",()=>switchMode("pick"));action("Добавить эмодзи",()=>switchMode("upload"),true);
    }else if(mode==="category"){
      const existing=catalog.categories.find(c=>c.id===editCategory),name=make("input");name.maxLength=48;name.value=existing?.name??"";name.placeholder="Любимые";
      body.append(make("h3","",existing?"Изменить мою категорию":"Новая категория"),field("Название",name),make("p","emoji-hint","Категории и их содержимое видны только вам."));
      action("Назад",()=>switchMode("pick"));
      if(existing)action("Удалить категорию",()=>{void perform(async()=>{await api("/api/emojis/categories/"+existing.id,undefined,"DELETE");if(live){catalog.categories=catalog.categories.filter(c=>c.id!==existing.id);collection=undefined;go("-2");}});});
      action("Сохранить",()=>{if(!name.value.trim()){message("Укажите название категории.");return;}void perform(async()=>{
        const result=await api<Category>("/api/emojis/categories"+(existing?"/"+existing.id:""),{name:name.value},existing?"PUT":"POST");
        if(live){catalog.categories=catalog.categories.filter(c=>c.id!==result.id);catalog.categories.push(result);go("c"+result.id);}
      });},true);
    }
  }
  function render(){
    if(!live)return;
    body.replaceChildren();footer.replaceChildren();tone.value=String(catalog.tone);
    renderTabs();search.disabled=mode!=="pick";tone.disabled=mode!=="pick";
    if(mode!=="pick")management();else{
      renderChoices();
      if(collection){footer.append(make("span","emoji-hint","Добавление в "+(catalog.categories.find(c=>c.id===collection)?.name??"категорию")));action("Готово",()=>{const selected=collection;collection=undefined;go("c"+selected);},true);}
      else if(removing){footer.append(make("span","emoji-hint","Выберите эмодзи для удаления из категории"));action("Готово",()=>{removing=false;render();},true);}
      else{
        const category=catalog.categories.find(c=>"c"+c.id===active);
        if(category&&!search.value){
          withIcon(action("",()=>{collection=category.id;go("-2");}),"plus","Добавить");
          action("Убрать",()=>{removing=true;render();});
          withIcon(action("",()=>switchMode("category",category.id)),"more");
          footer.lastElementChild?.setAttribute("aria-label","Настройки категории");
        }else{
          action("Добавить эмодзи",()=>switchMode("upload"));
          withIcon(action("",()=>switchMode("category")),"plus","Категория");
          if(catalog.custom.some(item=>item.canManage))withIcon(action("",()=>switchMode("manage")),"more").setAttribute("aria-label","Управление эмодзи");
        }
      }
    }
    position();
  }
  search.addEventListener("input",()=>{mode="pick";render();});
  tone.addEventListener("change",()=>{
    const desired=Number(tone.value);catalog.tone=desired;render();
    void api("/api/emojis/tone",{tone:desired},"PUT").catch(()=>message("Выбранный оттенок не удалось сохранить."));
  });
  position();search.focus();
  void Promise.allSettled([loadUnicode(),api<Catalog>("/api/emojis")]).then(([standard,personal])=>{
    if(!live)return;
    if(standard.status==="fulfilled")unicode=standard.value;
    if(personal.status==="fulfilled")catalog=personal.value;
    message(standard.status==="rejected"?"Не удалось загрузить каталог Unicode.":personal.status==="rejected"?"Не удалось загрузить свои эмодзи.":"");
    render();
  });
  return ()=>close(false);
}
