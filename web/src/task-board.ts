import type { Card } from "./tasks.js";
import { taskDeadlineLabel } from "./task-fields.js";
import { taskAssignee, taskTypeIcon } from "./task-presentation.js";

type BoardStatus = { id: number; name: string; completed: boolean; start?: boolean };
export type BoardWorkflow = {
  version: number;
  restricted: boolean;
  statuses: BoardStatus[];
  transitions: { from: number; to: number }[];
};

const forbiddenMove = "Переход запрещён текущими правилами. Выберите доступный статус.";

export function setupTaskBoard(
  openCard: (id: number) => void,
  moveCard: (card: Card, status: number) => void,
  kindLabel: (card: Card) => string,
) {
  const board = document.querySelector<HTMLElement>("#task-board")!;
  const feedback = document.querySelector<HTMLElement>("#task-board-message")!;
  let dragged: { card: Card; targets: Set<number> } | undefined;
  let highlighted: HTMLElement | undefined;
  let busy = false;

  function clearHighlight() {
    if (highlighted) delete highlighted.dataset.drop;
    highlighted = undefined;
  }

  function showMessage(text: string) {
    feedback.hidden = !text;
    if (feedback.textContent !== text) feedback.textContent = text;
  }

  function renderCard(card: Card, targets: BoardStatus[], selected: number | undefined) {
    const row = document.createElement("li");
    row.className = "task-board-card";
    row.dataset.taskId = String(card.id);
    const label = document.createElement("span");
    label.className = "task-number";
    label.textContent = card.number;
    const name = document.createElement("span");
    name.className = "task-board-title";
    name.textContent = card.title;
    const detail = document.createElement("span");
    detail.className = "task-board-card-footer";
    const key = document.createElement("span");
    key.className = "task-board-card-key";
    key.append(taskTypeIcon(card.kind, kindLabel(card)), label);
    detail.append(key, taskAssignee(card.assigneeEmail, true));
    const open = document.createElement("button");
    open.type = "button";
    open.className = "button-quiet";
    if (selected === card.id) open.setAttribute("aria-current", "true");
    open.append(name);
    if (card.dueDate) {
      const deadline = document.createElement("small");
      deadline.className = card.overdue ? "task-note task-overdue" : "task-note";
      deadline.textContent = taskDeadlineLabel(card.dueDate, card.overdue);
      open.append(deadline);
    }
    open.append(detail);
    open.addEventListener("click", () => openCard(card.id));
    row.append(open);

    if (targets.length > 0) {
      row.dataset.movable = "";
      row.draggable = !busy;
      row.addEventListener("dragstart", event => {
        if (busy || !event.dataTransfer) {
          event.preventDefault();
          return;
        }
        dragged = { card, targets: new Set(targets.map(status => status.id)) };
        event.dataTransfer.effectAllowed = "move";
        event.dataTransfer.setData("text/plain", card.number);
        showMessage("");
      });
      row.addEventListener("dragend", () => {
        dragged = undefined;
        clearHighlight();
      });
      const move = document.createElement("details");
      move.className = "task-board-move";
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
          if (!busy && targets.some(target => target.id === status)) moveCard(card, status);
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
    column.addEventListener("dragover", event => {
      if (!dragged || busy || dragged.card.statusId === status.id) {
        clearHighlight();
        return;
      }
      event.preventDefault();
      if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
      if (highlighted === column) return;
      clearHighlight();
      highlighted = column;
      const allowed = dragged.targets.has(status.id);
      column.dataset.drop = allowed ? "allowed" : "forbidden";
      showMessage(allowed ? "" : forbiddenMove);
    });
    column.addEventListener("dragleave", event => {
      if (highlighted === column && !(event.relatedTarget instanceof Node && column.contains(event.relatedTarget))) clearHighlight();
    });
    column.addEventListener("drop", event => {
      if (!dragged || busy) return;
      event.preventDefault();
      const { card, targets } = dragged;
      dragged = undefined;
      clearHighlight();
      if (targets.has(status.id)) moveCard(card, status.id);
      else if (card.statusId !== status.id) showMessage(forbiddenMove);
    });
    return column;
  }

  return {
    feedback,
    showMessage,
    focusCard(id: number) {
      if (board.hidden) return;
      const control = board.querySelector<HTMLButtonElement>(`[data-task-id="${id}"] > button`);
      (control ?? feedback).focus();
    },
    setBusy(next: boolean) {
      busy = next;
      for (const row of board.querySelectorAll<HTMLElement>("[data-movable]")) row.draggable = !busy;
      for (const control of board.querySelectorAll<HTMLSelectElement | HTMLButtonElement>("form select, form button")) {
        control.disabled = busy;
      }
    },
    render(rules: BoardWorkflow | undefined, cards: Card[], selected: number | undefined, writable: boolean) {
      board.hidden = !rules;
      dragged = undefined;
      clearHighlight();
      if (!rules) {
        board.replaceChildren();
        showMessage("");
        return;
      }
      const grouped = new Map<number, Card[]>();
      for (const card of cards) {
        const group = grouped.get(card.statusId);
        if (group) group.push(card);
        else grouped.set(card.statusId, [card]);
      }
      const transitions = new Set(rules.transitions.map(transition => `${transition.from}:${transition.to}`));
      const scroll = board.scrollLeft;
      board.replaceChildren(...rules.statuses.map(status => {
        const group = grouped.get(status.id) ?? [];
        const column = makeColumn(status, group.length);
        const allowed = writable ? rules.statuses.filter(target => target.id !== status.id &&
          (!rules.restricted || transitions.has(`${status.id}:${target.id}`))) : [];
        const list = document.createElement("ul");
        list.append(...group.map(card => renderCard(card, allowed, selected)));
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
