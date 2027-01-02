import {emojiText} from "./emoji-picker.js";
import { uiIcon } from "./ui-icon.js";
import type { Card } from "./task-card.js";
import {setupUniversalDrag,placePendingDragNode,type DragTarget} from "./universal-drag.js";

export type BoardStatus = { id: number; name: string; completed: boolean; start?: boolean };
export type BoardWorkflow = {
  version: number;
  restricted: boolean;
  statuses: BoardStatus[];
  transitions: { from: number; to: number }[];
};

export type BoardRankItem={id:number;version:number};
export type BoardRankPage={statusId:number;revision:number;items:BoardRankItem[]};
export type BoardRankView={accountId:number;space:string;complete:boolean;unfiltered:boolean;pages:BoardRankPage[]};
export type BoardRankCommand={statusId:number;expectedRevision:number;expected:BoardRankItem[];source:BoardRankItem;anchor:BoardRankItem;side:"before"|"after"};
type BoardCrossRankBucket={statusId:number;expectedRevision:number;expected:BoardRankItem[]};
export type BoardCrossRankCommand={from:BoardCrossRankBucket;to:BoardCrossRankBucket;workflowVersion:number;source:BoardRankItem;anchor:BoardRankItem;side:"before"|"after"};
export type BoardCrossRankResult={source:BoardRankPage;target:BoardRankPage;card:Card;workflowVersion:number};
// Dormant host-supplied transport, no production mounting/route activation.
export type BoardRankTransport={move(view:BoardRankView,command:BoardRankCommand):Promise<BoardRankPage>;ack(view:BoardRankView,page:BoardRankPage):void;refresh(view:BoardRankView):Promise<void>;crossMove?(view:BoardRankView,command:BoardCrossRankCommand):Promise<BoardCrossRankResult>;ackCross?(view:BoardRankView,result:BoardCrossRankResult):void};
const safeId=(n:unknown):n is number=>Number.isSafeInteger(n)&&Number(n)>0;
const rankIdentity=(p:BoardRankPage)=>JSON.stringify([p.statusId,p.revision,p.items.map(i=>[i.id,i.version])]);
function rankItemsMatch(page:BoardRankPage,group:Card[]){return safeId(page.statusId)&&safeId(page.revision)&&Array.isArray(page.items)&&page.items.length===group.length&&page.items.every(i=>i&&safeId(i.id)&&safeId(i.version)&&group.some(c=>c.id===i.id&&c.version===i.version))&&new Set(page.items.map(i=>i.id)).size===page.items.length;}
const forbiddenMove = "Переход запрещён текущими правилами. Выберите доступный статус.";

export function setupTaskBoard(
  openCard: (id: number) => void,
  moveCard: (card: Card, status: number) => Promise<boolean>,
  renderFields: (row: HTMLElement, card: Card, targets: BoardStatus[], writable: boolean) => void,
  canStart:()=>boolean, flushRender:()=>void, ranked?:BoardRankTransport,
) {
  const board = document.querySelector<HTMLElement>("#task-board")!;
  const feedback = document.querySelector<HTMLElement>("#task-board-message")!;
  type BoardDrag={card:Card;committing:boolean;forbidden:boolean;reorder?:boolean;rank?:BoardRankPage;rankPages?:BoardRankPage[];workflowVersion?:number;scope?:string};
  type Target={status:number}|{rank:BoardRankCommand}|{crossRank:BoardCrossRankCommand};
  let dragging:BoardDrag|undefined,busy=false,pending=false,rules:BoardWorkflow|undefined,writable=false;
  let cards=new Map<number,Card>(),rankView:BoardRankView|undefined,rankKeyboardBusy=false;board.setAttribute("aria-busy","false");
  function showMessage(text: string) {
    feedback.hidden = !text;
    if (feedback.textContent !== text) feedback.textContent = text;
  }

  function renderCard(card: Card, targets: BoardStatus[], selected: number | undefined, writable: boolean) {
    const row = document.createElement("li");
    row.className = "task-board-card";
    row.dataset.taskId = String(card.id);
    const name = document.createElement("span");
    name.className = "task-board-title";
    emojiText(name,card.title);
    const open = document.createElement("button");
    open.type = "button";
    open.className = "button-quiet";
    if((targets.length||(rankFor(card.statusId)?.items.length??0)>=2)&&!card.archived&&writable)open.dataset.dragHandle="";
    if (selected === card.id) open.setAttribute("aria-current", "true");
    open.append(name);
    open.addEventListener("click", () => openCard(card.id));
    row.append(open);
    renderFields(row, card, targets, writable);

    if (open.hasAttribute("data-drag-handle")) { row.dataset.movable = "";row.addEventListener("dragstart",event=>event.preventDefault()); }
    if (targets.length > 0 && !card.archived) {
      const move = document.createElement("details");
      move.className = "task-board-move";move.dataset.dragExclude="";
      const summary = document.createElement("summary");
      summary.textContent = summary.title = "Сменить статус";
      summary.prepend(uiIcon("swap"));
      move.append(summary);
      // The board can contain many cards; build the keyboard move controls only when requested.
      move.addEventListener("toggle", () => {
        if (!move.open || move.querySelector("form")) return;
        const form = document.createElement("form");
        const select = document.createElement("select");
        select.required = true;
        select.disabled = busy;
        select.setAttribute("aria-label", `Новый статус для ${card.number}`);
        select.append(new Option("Новый статус", ""), ...targets.map(status => new Option(status.name, String(status.id))));
        const submit = document.createElement("button");
        submit.type = "submit";
        submit.disabled = busy;
        submit.textContent = "Переместить";
        submit.setAttribute("aria-label", `Переместить ${card.number}`);
        const placement=document.createElement("select");placement.dataset.kanbanRankPlacement="";placement.setAttribute("aria-label","Положение в новом статусе");placement.hidden=true;let placementSource:BoardDrag|undefined;
        select.addEventListener("change",()=>{placement.hidden=true;placement.replaceChildren();placementSource=undefined;const status=Number(select.value),p=rankFor(status),from=rankFor(card.statusId);if(!p||!from||!ranked?.crossMove||!ranked.ackCross||!rules||!allowed(card,status))return;const value={card:{...card},committing:false,forbidden:false,rank:structuredClone(from),rankPages:rankView?structuredClone(rankView.pages):undefined,workflowVersion:rules.version,scope:rankScope()};placement.append(new Option("В колонку (в конец)",""));for(const item of p.items){const anchor=cards.get(item.id);if(!anchor)continue;for(const side of ["before","after"] as const)if(crossRankCommand(value,anchor,side))placement.append(new Option((side==="before"?"Перед: ":"После: ")+anchor.number+" "+anchor.title,anchor.id+":"+side));}if(placement.options.length>1){placement.hidden=false;placementSource=value;}});
        if(ranked?.crossMove&&ranked.ackCross)form.append(select,placement,submit);else form.append(select,submit);
        form.addEventListener("submit", event => {
          event.preventDefault();
          const status = Number(select.value);
          if(busy||rankKeyboardBusy||!targets.some(target=>target.id===status))return;
          if(!placement.hidden&&placement.value){const [id,edge]=placement.value.split(":"),anchor=cards.get(Number(id)),value=placementSource,command=value&&anchor&&crossRankCommand(value,anchor,edge==="before"?"before":"after");if(!command||!value||command.to.statusId!==status){showMessage("Порядок карточек изменился. Обновите доску.");return;}rankKeyboardBusy=true;void commitCrossRank(value,command).finally(()=>{rankKeyboardBusy=false;const refresh=pending;pending=false;if(refresh)flushRender();if(value.scope===rankScope())focusCard(card.id);});}else void moveCard(card,status);
        });
        move.append(form);
      });
      row.append(move);
    }
    return row;
  }

  function makeColumn(status: BoardStatus, count: number) {
    const column = document.createElement("section");
    column.className = "task-board-column";
    column.dataset.statusId = String(status.id);
    const heading = document.createElement("h3");
    heading.id = `task-board-status-${status.id}`;
    heading.textContent = status.name;
    const badge = document.createElement("span");
    badge.className = "task-column-count";
    badge.textContent = String(count);
    badge.title = "Загруженные карточки";
    heading.append(badge);
    column.dataset.completed = String(status.completed);
    column.setAttribute("aria-labelledby", heading.id);
    column.append(heading);
    return column;
  }

  const rankScope=(v=rankView)=>v?`${v.accountId}:${v.space}`:undefined;
  function rankFor(status:number){return rankView?.pages.find(p=>p.statusId===status);}
  function verifiedRankView(view:BoardRankView|undefined){
    if(!ranked||!view?.complete||!view.unfiltered||!safeId(view.accountId)||!view.space||cards.size>50||!rules||!Array.isArray(view.pages)||cards.size===0||Array.from(cards.values()).some(c=>c.archived))return;
    if(view.pages.length!==rules.statuses.length||view.pages.some(p=>!p)||new Set(view.pages.map(p=>p.statusId)).size!==view.pages.length||Array.from(cards.values()).some(c=>!rules!.statuses.some(s=>s.id===c.statusId)))return;
    if(!rules.statuses.every(s=>{const p=view.pages.find(p=>p.statusId===s.id);return p&&rankItemsMatch(p,Array.from(cards.values()).filter(c=>c.statusId===s.id));}))return;
    return view;
  }
  function rankCommand(value:BoardDrag,anchor:Card,side:"before"|"after"):BoardRankCommand|undefined{
    const p=rankFor(value.card.statusId),current=cards.get(value.card.id);if(!ranked||!rankView||!p||!value.rank||value.scope!==rankScope()||rankIdentity(p)!==rankIdentity(value.rank)||!writable||!current||current.version!==value.card.version||current.statusId!==value.card.statusId||current.archived||anchor.archived||anchor.id===current.id||anchor.statusId!==current.statusId)return;
    const source={id:current.id,version:current.version},target={id:anchor.id,version:anchor.version},old=p.items.map(i=>i.id),next=old.filter(id=>id!==source.id);if(!next.includes(target.id)||!old.includes(source.id))return;next.splice(next.indexOf(target.id)+(side==="after"?1:0),0,source.id);if(next.every((id,i)=>id===old[i]))return;
    return {statusId:p.statusId,expectedRevision:p.revision,expected:p.items.map(i=>({...i})),source,anchor:target,side};
  }
  async function commitRank(value:BoardDrag,c:BoardRankCommand){const anchor=cards.get(c.anchor.id),command=anchor&&rankCommand(value,anchor,c.side),view=rankView;if(!command||!view||!ranked||busy||!canStart())return false;
    const ids=command.expected.filter(i=>i.id!==command.source.id);ids.splice(ids.findIndex(i=>i.id===command.anchor.id)+(command.side==="after"?1:0),0,command.source);value.committing=true;value.reorder=true;
    try{const p=await ranked.move(view,command);if(rankScope()!==value.scope||!rankView)return false;if(!rankItemsMatch(p,Array.from(cards.values()).filter(i=>i.statusId===c.statusId))||p.statusId!==c.statusId||p.revision!==c.expectedRevision+1||JSON.stringify(p.items)!==JSON.stringify(ids))throw Error("task-version-conflict");ranked.ack(view,p);pending=true;return true;}
    catch{if(rankScope()===value.scope){showMessage("Card order changed. Refreshing board.");try{await ranked.refresh(view);}catch{rankView=undefined;}pending=true;}return false;}
  }
  function crossRankCommand(value:BoardDrag,anchor:Card,side:"before"|"after"):BoardCrossRankCommand|undefined{
    const from=rankFor(value.card.statusId),to=rankFor(anchor.statusId),current=cards.get(value.card.id),capturedTarget=value.rankPages?.find(p=>p.statusId===anchor.statusId);
    if(!ranked?.crossMove||!ranked.ackCross||!rankView||!rules||!from||!to||!value.rank||!capturedTarget||value.scope!==rankScope()||value.workflowVersion!==rules.version||rankIdentity(from)!==rankIdentity(value.rank)||rankIdentity(to)!==rankIdentity(capturedTarget)||!current||!allowed(value.card,anchor.statusId)||anchor.archived||anchor.id===current.id||anchor.statusId===current.statusId)return;
    if(!from.items.some(i=>i.id===current.id&&i.version===current.version)||!to.items.some(i=>i.id===anchor.id&&i.version===anchor.version))return;
    const bucket=(p:BoardRankPage):BoardCrossRankBucket=>({statusId:p.statusId,expectedRevision:p.revision,expected:p.items.map(i=>({...i}))});
    return {from:bucket(from),to:bucket(to),workflowVersion:rules.version,source:{id:current.id,version:current.version},anchor:{id:anchor.id,version:anchor.version},side};
  }
  async function commitCrossRank(value:BoardDrag,c:BoardCrossRankCommand){const anchor=cards.get(c.anchor.id),command=anchor&&crossRankCommand(value,anchor,c.side),view=rankView;if(!command||JSON.stringify(command)!==JSON.stringify(c)||!view||!ranked?.crossMove||!ranked.ackCross||busy||!canStart())return false;
    const from=command.from.expected.filter(i=>i.id!==command.source.id),to=command.to.expected.map(i=>({...i}));to.splice(to.findIndex(i=>i.id===command.anchor.id)+(command.side==="after"?1:0),0,{id:command.source.id,version:command.source.version+1});value.committing=true;value.reorder=true;
    try{const response=await ranked.crossMove(view,command);if(rankScope()!==value.scope||!rankView)return false;const updated=response?.card;
      if(!updated||updated.id!==command.source.id||updated.statusId!==command.to.statusId||updated.version!==command.source.version+1||updated.archived||response.workflowVersion!==command.workflowVersion||response.source?.statusId!==command.from.statusId||response.target?.statusId!==command.to.statusId||response.source.revision!==command.from.expectedRevision+1||response.target.revision!==command.to.expectedRevision+1||JSON.stringify(response.source.items)!==JSON.stringify(from)||JSON.stringify(response.target.items)!==JSON.stringify(to))throw Error("task-version-conflict");
      const next=Array.from(cards.values()).map(card=>card.id===updated.id?updated:card);if(!rankItemsMatch(response.source,next.filter(i=>i.statusId===command.from.statusId))||!rankItemsMatch(response.target,next.filter(i=>i.statusId===command.to.statusId)))throw Error("task-version-conflict");ranked.ackCross(view,response);pending=true;return true;
    }catch{if(rankScope()===value.scope){showMessage("Card order or status changed. Refreshing board.");try{await ranked.refresh(view);}catch{rankView=undefined;}pending=true;}return false;}
  }
  function rankTargetRow(column:HTMLElement,hit:Element|null,p:{x:number;y:number}){let row=hit?.closest<HTMLElement>(".task-board-card[data-task-id]");const list=column.querySelector(":scope > ul");if(!row&&hit&&list?.contains(hit)){row=Array.from(list.querySelectorAll<HTMLElement>(":scope > .task-board-card[data-task-id]" )).map(element=>({element,distance:Math.min(Math.abs(p.y-element.getBoundingClientRect().top),Math.abs(p.y-element.getBoundingClientRect().bottom))})).filter(x=>x.distance<=12).sort((a,b)=>a.distance-b.distance)[0]?.element;}return row;}
  function allowed(card:Card,status:number){
    const current=cards.get(card.id);
    return Boolean(rules&&writable&&current&&!current.archived&&current.version===card.version&&current.statusId===card.statusId&&status!==card.statusId&&rules.statuses.some(item=>item.id===status)&&(!rules.restricted||rules.transitions.some(item=>item.from===card.statusId&&item.to===status)));
  }
  function focusCard(id:number){
    if(board.hidden)return;
    const control=board.querySelector<HTMLButtonElement>(`[data-task-id="${id}"] > button`);
    (control??feedback).focus({preventScroll:true});
  }
  function pendingCard(value:BoardDrag,column:HTMLElement,before?:ChildNode|null){
    const row=board.querySelector<HTMLElement>(`[data-task-id="${value.card.id}"]`),list=column.querySelector<HTMLElement>(":scope > ul");
    if(!row||!list||!board.contains(column)||dragging!==value||!writable)return;
    const empty=list.querySelector<HTMLElement>(":scope > .task-board-empty");
    return placePendingDragNode(row,list,before??empty??null,()=>{const was=empty?.hidden;if(empty)empty.hidden=true;return ()=>{if(empty&&was!==undefined)empty.hidden=was;};});
  }
  function resetDrag(){dragging=undefined;pending=false;drag.reset();}
  const live=document.createElement("div");live.dataset.universalDragLive="";live.setAttribute("role","status");live.setAttribute("aria-live","polite");board.insertAdjacentElement("afterend",live);
  const drag=setupUniversalDrag<BoardDrag,Target>({
    source(element){
      if(busy||board.hidden||!canStart()||!rules||!writable||rankKeyboardBusy)return;
      const row=element.closest<HTMLElement>(".task-board-card[data-movable]");if(!row||!board.contains(row))return;
      const card=cards.get(Number(row.dataset.taskId));if(!card||card.archived||(!rules.statuses.some(status=>allowed(card,status.id))&&(rankFor(card.statusId)?.items.length??0)<2))return;
      return {element:row,value:{card:{...card},committing:false,forbidden:false,rank:rankFor(card.statusId)?structuredClone(rankFor(card.statusId)):undefined,rankPages:rankView?structuredClone(rankView.pages):undefined,workflowVersion:rules.version,scope:rankScope()},label:card.number+" "+card.title};
    },
    target(value,p,hit):DragTarget<Target>|undefined{
      value.forbidden=false;value.reorder=false;
      if(busy||board.hidden||!canStart())return;
      const column=hit?.closest<HTMLElement>(".task-board-column");if(!column||!board.contains(column))return;
      const status=Number(column.dataset.statusId);
      if(status===value.card.statusId){const row=rankTargetRow(column,hit,p),anchor=row&&cards.get(Number(row.dataset.taskId));if(!row||!anchor)return;const r=row.getBoundingClientRect(),side=p.y<r.top+r.height/2?"before":"after",command=rankCommand(value,anchor,side);if(!command)return;value.reorder=true;const b=board.getBoundingClientRect(),left=Math.max(0,r.left,b.left),right=Math.min(innerWidth,r.right,b.right),y=side==="before"?r.top:r.bottom;if(right<=left||y<Math.max(0,b.top)||y>Math.min(innerHeight,b.bottom))return;return {value:{rank:command},key:"rank:"+anchor.id+":"+side,rect:{left,top:y-1,width:right-left,height:2},kind:"line",visual:()=>pendingCard(value,column,side==="before"?row:row.nextSibling)};}
      if(!allowed(value.card,status)){value.forbidden=status!==value.card.statusId;return;}
      // A precise cross-status insertion exists only on card edge/gap, with
      // complete validated boards and a current allowed workflow. Card center
      // and empty column remain the existing ordinary status container.
      const row=rankTargetRow(column,hit,p),anchor=row&&cards.get(Number(row.dataset.taskId));
      if(row&&anchor){const r=row.getBoundingClientRect(),side=p.y-r.top<r.height*.25?"before":r.bottom-p.y<r.height*.25?"after":undefined,command=side&&crossRankCommand(value,anchor,side);if(command){const b=board.getBoundingClientRect(),left=Math.max(0,r.left,b.left),right=Math.min(innerWidth,r.right,b.right),y=side==="before"?r.top:r.bottom;if(right>left&&y>=Math.max(0,b.top)&&y<=Math.min(innerHeight,b.bottom)){value.reorder=true;return {value:{crossRank:command},key:"cross-rank:"+anchor.id+":"+side,rect:{left,top:y-1,width:right-left,height:2},kind:"line",visual:()=>pendingCard(value,column,side==="before"?row:row.nextSibling)};}}}
      // Task order is server-assigned by task number; this is a status container
      // rather than a claimed insertion position.
      const r=column.getBoundingClientRect(),b=board.getBoundingClientRect();
      const left=Math.max(0,r.left,b.left),top=Math.max(0,r.top,b.top),right=Math.min(innerWidth,r.right,b.right),bottom=Math.min(innerHeight,r.bottom,b.bottom);
      if(right<=left||bottom<=top)return;
      return {value:{status},key:String(status),rect:{left,top,width:right-left,height:bottom-top},kind:"container",visual:()=>pendingCard(value,column)};
    },
    onStart(value){dragging=value;},
    onSettled(value,outcome){
      if(dragging!==value)return;
      const keepFocus=document.activeElement===document.body||board.querySelector(`[data-task-id="${value.card.id}"]`)?.contains(document.activeElement);dragging=undefined;const refresh=pending;pending=false;
      if(refresh)flushRender();
      if(outcome==="invalid"&&value.forbidden)showMessage(forbiddenMove);
      if(keepFocus&&cards.has(value.card.id))focusCard(value.card.id);
    },
    commit:async(value,target)=>{
      if("rank" in target)return commitRank(value,target.rank);if("crossRank" in target)return commitCrossRank(value,target.crossRank);const status=target.status;
      if(busy||!canStart()||!allowed(value.card,status))return false;
      value.committing=true;return moveCard(value.card,status);
    },
    scrollContainers(_p,hit){
      if(!hit||!board.contains(hit))return [];
      const list:HTMLElement[]=[];
      for(let candidate:HTMLElement|null=hit instanceof HTMLElement?hit:hit.parentElement;candidate&&candidate!==document.body;candidate=candidate.parentElement){
        const style=getComputedStyle(candidate);
        if((/auto|scroll/.test(style.overflowX)&&candidate.scrollWidth>candidate.clientWidth)||(/auto|scroll/.test(style.overflowY)&&candidate.scrollHeight>candidate.clientHeight))list.push(candidate);
      }
      const page=document.scrollingElement;if(page instanceof HTMLElement&&page.scrollHeight>page.clientHeight&&!list.includes(page)&&getComputedStyle(page).overflowY!=="hidden")list.push(page);
      return list;
    },
    announce(phase,title){if(dragging?.reorder&&(phase==="target"||phase==="moved"||phase==="failed")){live.textContent=({target:"Место в порядке:",moved:"Порядок сохранён:",failed:"Не удалось сохранить порядок:"})[phase]+" "+title;return;}const text={grabbed:"Перенос:",target:"Доступный статус для:",cancelled:"Перенос отменён:",moved:"Статус изменён:",failed:"Не удалось изменить статус:"};live.textContent=text[phase]+" "+title;}
  });
  board.addEventListener("keydown",e=>{if(!e.altKey||!['ArrowUp','ArrowDown'].includes(e.key)||busy||rankKeyboardBusy||dragging||!canStart())return;const row=(e.target as Element)?.closest<HTMLElement>(".task-board-card[data-task-id]"),card=row&&cards.get(Number(row.dataset.taskId));if(!card)return;const p=rankFor(card.statusId);if(!p)return;const side=e.key==="ArrowUp"?"before":"after",at=p.items.findIndex(i=>i.id===card.id),anchor=cards.get(p.items[at+(side==="before"?-1:1)]?.id);if(!anchor)return;const value={card,committing:false,forbidden:false,rank:p,scope:rankScope()},cmd=rankCommand(value,anchor,side);if(!cmd)return;e.preventDefault();rankKeyboardBusy=true;void commitRank(value,cmd).finally(()=>{rankKeyboardBusy=false;const refresh=pending;pending=false;if(refresh)flushRender();if(value.scope===rankScope())focusCard(card.id);});});
  return {
    setRankTransport(value?:BoardRankTransport){resetDrag();ranked=value;rankView=undefined;},
    feedback,
    showMessage,
    focusCard,
    setBusy(next: boolean) {
      busy = next;board.setAttribute("aria-busy",String(next));
      if(next&&!dragging?.committing)resetDrag();
      for (const control of board.querySelectorAll<HTMLSelectElement | HTMLButtonElement>("form select, form button, form input, form textarea, .task-board-field-chip:is(button)")) {
        control.disabled = busy;
      }
    },
    dragging:()=>Boolean(dragging),
    resetDrag,
    render(nextRules: BoardWorkflow | undefined, nextCards: Card[], selected: number | undefined, nextWritable: boolean,nextRank?:BoardRankView) {
      rules=nextRules;cards=new Map(nextCards.map(card=>[card.id,card]));writable=nextWritable;rankView=nextCards.length===cards.size?verifiedRankView(nextRank):undefined;board.toggleAttribute("data-rank-ready",Boolean(rankView));
      if(dragging){
        const current=cards.get(dragging.card.id);
        if(!rules||!writable||dragging.scope!==rankScope()||(!dragging.committing&&(!current||current.archived||current.version!==dragging.card.version||current.statusId!==dragging.card.statusId)))resetDrag();
        else{pending=true;return;}
      }
      board.hidden = !rules;
      if (!rules) {
        board.replaceChildren();
        showMessage("");
        return;
      }
      const grouped = new Map<number, Card[]>();
      for (const card of cards.values()) {
        const group = grouped.get(card.statusId);
        if (group) group.push(card);
        else grouped.set(card.statusId, [card]);
      }
      const transitions = new Set(rules.transitions.map(transition => `${transition.from}:${transition.to}`));
      const scroll = board.scrollLeft;
      board.replaceChildren(...rules.statuses.map(status => {
        const group = grouped.get(status.id) ?? [];const placement=rankFor(status.id);if(placement)group.sort((a,b)=>placement.items.findIndex(i=>i.id===a.id)-placement.items.findIndex(i=>i.id===b.id));
        const column = makeColumn(status, group.length);
        const allowed = writable ? rules!.statuses.filter(target => target.id !== status.id &&
          (!rules!.restricted || transitions.has(`${status.id}:${target.id}`))) : [];
        const list = document.createElement("ul");
        list.append(...group.map(card => renderCard(card, allowed, selected, writable)));
        if (!group.length) {
          const empty = document.createElement("li");
          empty.className = "task-board-empty";
          empty.textContent = "Нет карточек";
          list.append(empty);
        }
        column.append(list);
        return column;
      }));
      board.scrollLeft = scroll;
    },
  };
}
