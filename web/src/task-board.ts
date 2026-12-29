import {emojiText} from "./emoji-picker.js";
import type { Card } from "./task-card.js";
import {setupUniversalDrag,type DragTarget} from "./universal-drag.js";

export type BoardStatus = { id: number; name: string; completed: boolean; start?: boolean };
export type BoardWorkflow = {
  version: number;
  restricted: boolean;
  statuses: BoardStatus[];
  transitions: { from: number; to: number }[];
};

const forbiddenMove = "Переход запрещён текущими правилами. Выберите доступный статус.";

export function setupTaskBoard(
  openCard: (id: number) => void,
  moveCard: (card: Card, status: number) => Promise<boolean>,
  renderFields: (row: HTMLElement, card: Card, targets: BoardStatus[], writable: boolean) => void,
  canStart:()=>boolean, flushRender:()=>void,
) {
  const board = document.querySelector<HTMLElement>("#task-board")!;
  const feedback = document.querySelector<HTMLElement>("#task-board-message")!;
  type BoardDrag={card:Card;committing:boolean;forbidden:boolean};
  let dragging:BoardDrag|undefined,busy=false,pending=false,rules:BoardWorkflow|undefined,writable=false;
  let cards=new Map<number,Card>();board.setAttribute("aria-busy","false");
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
    if(targets.length&&!card.archived)open.dataset.dragHandle="";
    if (selected === card.id) open.setAttribute("aria-current", "true");
    open.append(name);
    open.addEventListener("click", () => openCard(card.id));
    row.append(open);
    renderFields(row, card, targets, writable);

    if (targets.length > 0 && !card.archived) {
      row.dataset.movable = "";
      row.addEventListener("dragstart",event=>event.preventDefault());
      const move = document.createElement("details");
      move.className = "task-board-move";move.dataset.dragExclude="";
      const summary = document.createElement("summary");
      summary.textContent = "Сменить статус";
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
        form.append(select, submit);
        form.addEventListener("submit", event => {
          event.preventDefault();
          const status = Number(select.value);
          if (!busy && targets.some(target => target.id === status)) void moveCard(card, status);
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

  function allowed(card:Card,status:number){
    const current=cards.get(card.id);
    return Boolean(rules&&writable&&current&&!current.archived&&current.version===card.version&&current.statusId===card.statusId&&status!==card.statusId&&rules.statuses.some(item=>item.id===status)&&(!rules.restricted||rules.transitions.some(item=>item.from===card.statusId&&item.to===status)));
  }
  function focusCard(id:number){
    if(board.hidden)return;
    const control=board.querySelector<HTMLButtonElement>(`[data-task-id="${id}"] > button`);
    (control??feedback).focus({preventScroll:true});
  }
  function resetDrag(){dragging=undefined;pending=false;drag.reset();}
  const live=document.createElement("div");live.dataset.universalDragLive="";live.setAttribute("role","status");live.setAttribute("aria-live","polite");board.insertAdjacentElement("afterend",live);
  const drag=setupUniversalDrag<BoardDrag,number>({
    source(element){
      if(busy||board.hidden||!canStart()||!rules||!writable)return;
      const row=element.closest<HTMLElement>(".task-board-card[data-movable]");if(!row||!board.contains(row))return;
      const card=cards.get(Number(row.dataset.taskId));if(!card||card.archived||!rules.statuses.some(status=>allowed(card,status.id)))return;
      return {element:row,value:{card:{...card},committing:false,forbidden:false},label:card.number+" "+card.title};
    },
    target(value,_p,hit):DragTarget<number>|undefined{
      value.forbidden=false;
      if(busy||board.hidden||!canStart())return;
      const column=hit?.closest<HTMLElement>(".task-board-column");if(!column||!board.contains(column))return;
      const status=Number(column.dataset.statusId);
      if(!allowed(value.card,status)){value.forbidden=status!==value.card.statusId;return;}
      // Task order is server-assigned by task number; this is a status container
      // rather than a claimed insertion position.
      const r=column.getBoundingClientRect(),b=board.getBoundingClientRect();
      const left=Math.max(0,r.left,b.left),top=Math.max(0,r.top,b.top),right=Math.min(innerWidth,r.right,b.right),bottom=Math.min(innerHeight,r.bottom,b.bottom);
      if(right<=left||bottom<=top)return;
      return {value:status,key:String(status),rect:{left,top,width:right-left,height:bottom-top},kind:"container"};
    },
    onStart(value){dragging=value;},
    onSettled(value,outcome){
      if(dragging!==value)return;
      dragging=undefined;const refresh=pending;pending=false;
      if(refresh)flushRender();
      if(outcome==="invalid"&&value.forbidden)showMessage(forbiddenMove);
      if(cards.has(value.card.id))focusCard(value.card.id);
    },
    commit:async(value,status)=>{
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
    announce(phase,title){const text={grabbed:"Перенос:",target:"Доступный статус для:",cancelled:"Перенос отменён:",moved:"Статус изменён:",failed:"Не удалось изменить статус:"};live.textContent=text[phase]+" "+title;}
  });
  return {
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
    render(nextRules: BoardWorkflow | undefined, nextCards: Card[], selected: number | undefined, nextWritable: boolean) {
      rules=nextRules;cards=new Map(nextCards.map(card=>[card.id,card]));writable=nextWritable;
      if(dragging){
        const current=cards.get(dragging.card.id);
        if(!rules||!writable||(!dragging.committing&&(!current||current.archived||current.version!==dragging.card.version||current.statusId!==dragging.card.statusId)))resetDrag();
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
        const group = grouped.get(status.id) ?? [];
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
