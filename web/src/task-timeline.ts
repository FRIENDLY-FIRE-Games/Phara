import { withIcon } from "./ui-icon.js";
import {emojiText} from "./emoji-picker.js";
import type { Request } from "./library.js";
import { setupUniversalDrag, placePendingDragGeometry } from "./universal-drag.js";
import { taskTypeIcon } from "./task-presentation.js";
import type { TaskKind } from "./task-hierarchy.js";

export type TimelineTask = {
  id: number; number: string; title: string; kind: TaskKind; parentId: number | null; version: number;
  status: string; completed: boolean; archived: boolean; start: string | null; end: string | null; context: boolean;
};
type Edge = { from: number; to: number; fromNumber: string; toNumber: string; fromTitle: string; toTitle: string };
type TimelineResponse = { tasks: TimelineTask[]; edges: Edge[]; next: number | null; today: string; writable: boolean };
export type TimelineAction = { kind: "range"; task: TimelineTask; start: string | null; end: string | null; sharedWholeMove?: true }
  | { kind: "dependency"; task: TimelineTask; target: number; direction: "blocks" | "blockedBy"; linked: boolean };
type TimelineScope = { route: string; search: string; revision: string; selected?: number };
type Range = { start: number; end: number };
type Positioned = { task: TimelineTask; depth: number; row: number; x: number; endX: number };
const DAY = 86_400_000;
const MIN = Math.round(Date.parse("0001-01-01T00:00:00Z") / DAY);
const MAX = Math.round(Date.parse("9999-12-31T00:00:00Z") / DAY);
const ROW_HEIGHT = 42;
const zooms = [{ label: "Дни", days: 56, unit: 32, tick: 1 }, { label: "Недели", days: 112, unit: 16, tick: 7 }, { label: "Месяцы", days: 365, unit: 7, tick: 7 }];
const kinds: Record<TaskKind, string> = { epic: "Эпик", task: "Задача", subtask: "Подзадача" };
const svgNS = "http://www.w3.org/2000/svg";
const dateFormatter = new Intl.DateTimeFormat("ru", { day: "numeric", month: "short", timeZone: "UTC" });
const monthFormatter = new Intl.DateTimeFormat("ru", { month: "long", year: "numeric", timeZone: "UTC" });
export const timelineDay = (iso: string) => Math.round(Date.parse(`${iso}T00:00:00Z`) / DAY);
export const timelineISO = (day: number) => new Date(day * DAY).toISOString().slice(0, 10);
const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));
const labelDate = (day: number) => dateFormatter.format(new Date(day * DAY));
const edgeKey = (edge: Pick<Edge, "from" | "to">) => `${edge.from}:${edge.to}`;
const sortTasks = (a: TimelineTask, b: TimelineTask) => Number(a.kind !== "epic") - Number(b.kind !== "epic")
  || a.number.localeCompare(b.number, undefined, { numeric: true }) || a.id - b.id;
export function timelineRange(task: Pick<TimelineTask, "start" | "end">): Range | undefined {
  if (!task.end) return;
  const end = timelineDay(task.end), start = Math.min(end, task.start ? timelineDay(task.start) : end);
  if (Number.isFinite(start) && Number.isFinite(end)) return { start, end };
}
export function timelineResize(range: Range, mode: "move" | "start" | "end", delta: number): Range {
  if (mode === "start") return { start: clamp(range.start + delta, MIN, range.end), end: range.end };
  if (mode === "end") return { start: range.start, end: clamp(range.end + delta, range.start, MAX) };
  const shift = clamp(delta, MIN - range.start, MAX - range.end);
  return { start: range.start + shift, end: range.end + shift };
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, className = "", text = ""): HTMLElementTagNameMap[K] {
  const element = document.createElement(tag); element.className = className; element.textContent = text; return element;
}
function button(text: string, action: () => void, label = text, className = "button-quiet") {
  const control = el("button", className, text); control.type = "button"; control.setAttribute("aria-label", label); control.addEventListener("click", action); return control;
}
function svg<K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number> = {}) {
  const element = document.createElementNS(svgNS, tag); for (const [key, value] of Object.entries(attrs)) element.setAttribute(key, String(value)); return element;
}

export function setupTaskTimeline(api: Request, openTask: (id: number) => void, mutate: (action: TimelineAction) => Promise<boolean>) {
  const root = document.querySelector<HTMLElement>("#task-timeline")!;
  const toolbar = el("div", "timeline-toolbar");
  const heading = el("div", "timeline-heading");
  const caption = el("strong", "timeline-caption");
  const feedback = el("p", "feedback timeline-feedback"); feedback.setAttribute("role", "status"); feedback.tabIndex = -1; feedback.hidden = true;
  const viewport = el("div", "timeline-viewport"); viewport.tabIndex = 0; viewport.setAttribute("aria-label", "Календарная сетка задач");
  const surface = el("div", "timeline-surface"); viewport.append(surface);
  const legend = el("div", "timeline-legend", "Перетаскивайте карточку для переноса срока, края — для изменения дат, кружок справа — для связи с другой карточкой.");
  const linkPanel = el("section", "timeline-links"); linkPanel.hidden = true;
  const linkHeading = el("h3", "", "Связи"); const linkList = el("ul", "timeline-link-list"); const linkForm = el("form", "timeline-link-form");
  const linkSelect = el("select"); linkSelect.required = true; linkSelect.setAttribute("aria-label", "Целевая задача");
  const linkSubmit = el("button", "", "Связать"); linkSubmit.type = "submit"; linkForm.append(linkSelect, linkSubmit);
  linkPanel.append(linkHeading, linkList, linkForm);
  const expand = withIcon(button("", () => { expanded = new Set(tasks.map(task => task.id)); draw(); }, "Развернуть все", "icon-button"), "expand-all"); expand.title = "Развернуть все";
  const collapse = withIcon(button("", () => { expanded.clear(); draw(); }, "Свернуть все", "icon-button"), "collapse-all"); collapse.title = "Свернуть все";
  const back = withIcon(button("", () => jump(origin - Math.ceil(config().days / 2)), "Предыдущий период"), "chevron-left");
  const forward = withIcon(button("", () => jump(origin + Math.ceil(config().days / 2)), "Следующий период"), "chevron-right");
  const todayButton = button("Сегодня", () => jump(today - 7));
  const zoom = el("select", "timeline-zoom"); zoom.setAttribute("aria-label", "Масштаб таймлайна"); zoom.append(...zooms.map((item, index) => new Option(item.label, String(index))));
  const dateJump = el("input", "timeline-jump"); dateJump.type = "date"; dateJump.min = "0001-01-01"; dateJump.max = "9999-12-31"; dateJump.setAttribute("aria-label", "Перейти к дате");
  const more = button("Показать ещё задачи", () => void fetchPage(true)); more.hidden = true;
  const retry = button("Повторить", () => void fetchPage(false)); retry.hidden = true;
  const dates = el("div", "timeline-date-controls"); dates.append(back, todayButton, forward, zoom, dateJump);
  const hierarchyControls = el("div", "timeline-tree-controls"); hierarchyControls.append(expand, collapse);
  heading.append(caption, dates); toolbar.append(heading, hierarchyControls);
  root.append(toolbar, feedback, retry, viewport, legend, more, linkPanel);
  const dialog = el("dialog", "timeline-editor"); dialog.setAttribute("aria-labelledby", "timeline-editor-title");
  const dialogTitle = el("h3"); dialogTitle.id = "timeline-editor-title";
  const rangeForm = el("form"); const startInput = el("input"); const endInput = el("input");
  startInput.type = endInput.type = "date"; startInput.required = endInput.required = true;
  for (const input of [startInput, endInput]) { input.min = "0001-01-01"; input.max = "9999-12-31"; }
  const startLabel = el("label", "", "Дата начала"); startLabel.append(startInput);
  const endLabel = el("label", "", "Дата окончания"); endLabel.append(endInput);
  const submit = el("button", "", "Сохранить"); submit.type = "submit";
  const clear = button("Убрать даты", () => { if (editingTask) { const task = editingTask; dialog.close(); void perform({ kind: "range", task, start: null, end: null }); } });
  const cancel = button("Отмена", () => dialog.close()); const dialogActions = el("div", "timeline-dialog-actions"); dialogActions.append(clear, cancel, submit);
  const dialogMessage = el("p", "feedback"); dialogMessage.setAttribute("role", "status"); rangeForm.append(startLabel, endLabel, dialogMessage, dialogActions); dialog.append(dialogTitle, rangeForm); root.append(dialog);

  let scope: TimelineScope | undefined, tasks: TimelineTask[] = [], edges: Edge[] = [], next: number | null = null;
  let expanded = new Set<number>(), writable = false, today = timelineDay(new Date().toISOString().slice(0,10));
  let origin = today - 7, scale = 0, selected: number | undefined, editingTask: TimelineTask | undefined;
  let suppressClickUntil = 0;
  let generation = 0, loading = false, busy = false, mutating = false, initialized = false;
  let overlay: SVGSVGElement | undefined, body: HTMLElement | undefined, positioned: Positioned[] = [];
  let drag: { pointer: number; control: HTMLElement; task: TimelineTask; mode: "start" | "end" | "link" | "create";
    at: number; y: number; startScroll: number; original?: Range; range?: Range; target?: TimelineTask; moved: boolean } | undefined;
  const config = () => zooms[scale];
  const canEdit = (task: TimelineTask) => writable && !loading && !busy && !mutating && !task.archived;
  const maxDay = () => origin + config().days - 1;
  const width = () => config().days * config().unit;
  const currentTask = (id: number) => tasks.find(task => task.id === id);
  type ScheduledMove = {task: TimelineTask; bar: HTMLElement; track: HTMLElement; initialX: number; initialTrackX: number; original: Range; scope: TimelineScope; unit: number; origin: number; committing?:boolean};
  let scheduledActive=false;
  const moveLive=el("span");moveLive.dataset.universalDragLive="";moveLive.setAttribute("role","status");moveLive.setAttribute("aria-live","polite");root.append(moveLive);
  const scheduledMove = setupUniversalDrag<ScheduledMove,Range>({
    source(element,point) {
      const handle=element.closest<HTMLElement>(".timeline-bar-label[data-drag-handle]");
      const bar=handle?.closest<HTMLElement>(".timeline-bar"),track=bar?.closest<HTMLElement>(".timeline-track");
      const task=bar&&currentTask(Number(bar.dataset.taskId)),original=task&&timelineRange(task);
      if(!handle||!bar||!track||!task||!original||!scope||root.hidden||!root.contains(bar)||!canEdit(task)||drag) return;
      return {element:bar,label:task.number+" "+task.title,value:{task,bar,track,initialX:point.x,initialTrackX:track.getBoundingClientRect().left,original,scope,unit:config().unit,origin}};
    },
    target(value,point,hit) {
      const {task,track,original}=value;
      if(!scope||scope.route!==value.scope.route||scope.search!==value.scope.search||origin!==value.origin||config().unit!==value.unit||currentTask(task.id)?.version!==task.version||!canEdit(task)||!track.isConnected||hit?.closest(".timeline-track")!==track) return;
      const t=track.getBoundingClientRect(),v=viewport.getBoundingClientRect(),label=track.previousElementSibling?.getBoundingClientRect();
      const left=Math.max(0,v.left,t.left,label?.right??0),right=Math.min(innerWidth,v.right,t.right);
      const top=Math.max(0,v.top,t.top),bottom=Math.min(innerHeight,v.bottom,t.bottom);
      if(point.x<left||point.x>=right||point.y<top||point.y>=bottom) return;
      const delta=Math.round((point.x-value.initialX+value.initialTrackX-t.left)/value.unit);
      const range=timelineResize(original,"move",delta);
      if(range.start===original.start&&range.end===original.end) return;
      const start=Math.max(left,t.left+xDate(range.start)),end=Math.min(right,t.left+xDate(range.end+1));
      const barTop=Math.max(top,t.top+8),barBottom=Math.min(bottom,t.top+34);
      if(end<=start||barBottom<=barTop) return;
      return {value:range,key:`range:${range.start}:${range.end}`,kind:"container",rect:{left:start,top:barTop,width:end-start,height:barBottom-barTop},visual:()=>placePendingDragGeometry(value.bar,`${clamp(xDate(range.start),0,width())}px`,`${Math.max(3,clamp(xDate(range.end+1),0,width())-clamp(xDate(range.start),0,width()))}px`)};
    },
    commit(value,range) {
      if(!scope||scope.route!==value.scope.route||scope.search!==value.scope.search||currentTask(value.task.id)?.version!==value.task.version||!canEdit(value.task))return false;
      value.committing=true;
      return perform({kind:"range",task:value.task,start:timelineISO(range.start),end:timelineISO(range.end),sharedWholeMove:true},false);
    },
    onStart(){scheduledActive=true;},
    onSettled(value,outcome){scheduledActive=false; if(outcome!=="reset"&&value.committing&&scope?.route===value.scope.route&&scope.search===value.scope.search){void fetchPage(false,true).then(()=>focusCard(value.task.id));}},
    scrollContainers(point) {const r=viewport.getBoundingClientRect();return point.x>=r.left&&point.x<=r.right&&point.y>=r.top&&point.y<=r.bottom?[viewport]:[];},
    announce(phase,label) {moveLive.textContent=({grabbed:"Перенос срока:",target:"Новый срок:",cancelled:"Перенос отменён:",moved:"Срок сохранён:",failed:"Подтверждение переноса срока не получено:"})[phase]+" "+label;}
  });
  function showMessage(text: string) { feedback.hidden = !text; feedback.textContent = text; }
  function jump(day: number) { origin = clamp(day, MIN, MAX - config().days + 1); viewport.scrollLeft = 0; draw(); }
  zoom.addEventListener("change", () => { scale = Number(zoom.value); jump(origin); });
  dateJump.addEventListener("change", () => { const day = timelineDay(dateJump.value); if (Number.isFinite(day)) jump(day); });
  function openEditor(task: TimelineTask, suggested?: Range) {
    if (!canEdit(task)) return;
    editingTask = task; const range = suggested ?? timelineRange(task) ?? { start: today, end: today };
    emojiText(dialogTitle,`${task.number} · ${task.title}`); startInput.value = timelineISO(range.start); endInput.value = timelineISO(range.end);
    clear.hidden = !task.start && !task.end; dialogMessage.textContent = ""; dialog.showModal(); startInput.focus();
  }
  dialog.addEventListener("close", () => { editingTask = undefined; });
  rangeForm.addEventListener("submit", event => {
    event.preventDefault(); const task = editingTask;
    if (!task || !canEdit(task)) return;
    if (startInput.value > endInput.value) { dialogMessage.textContent = "Дата окончания не может быть раньше начала."; return; }
    const start = startInput.value, end = endInput.value; dialog.close(); void perform({ kind: "range", task, start, end });
  });
  linkForm.addEventListener("submit", event => {
    event.preventDefault(); const task = selected === undefined ? undefined : currentTask(selected);
    const target = currentTask(Number(linkSelect.value)); if (task && target && canEdit(task) && !target.archived) void addLink(task, target);
  });
  function choose(task: TimelineTask) { selected = task.id; renderLinks(); }
  function addLink(task: TimelineTask, target: TimelineTask) {
    if (task.id === target.id || edges.some(edge => edge.from === task.id && edge.to === target.id)) { showMessage("Такая связь уже существует или ведёт к этой же карточке."); return; }
    return perform({ kind: "dependency", task, target: target.id, direction: "blocks", linked: true });
  }
  async function perform(action: TimelineAction, refresh=true) {
    if (!scope || !canEdit(action.task)) return false;
    const source = scope.route; mutating = true; cancelDrag(false); updateControls();
    try { return await mutate(action); }
    finally { mutating = false; if (refresh&&scope?.route === source) { await fetchPage(false, true); updateControls(); focusCard(action.task.id); } }
  }
  function renderLinks() {
    const task = selected === undefined ? undefined : currentTask(selected); linkPanel.hidden = !task;
    if (!task) { linkList.replaceChildren(); return; }
    emojiText(linkHeading,`Связи · ${task.number} ${task.title}`);
    const relevant = edges.filter(edge => edge.from === task.id || edge.to === task.id);
    linkList.replaceChildren(...relevant.map(edge => {
      const outgoing = edge.from === task.id, target = outgoing ? edge.to : edge.from;
      const row = el("li"); const title = `${outgoing ? "Блокирует" : "Заблокирована"} · ${outgoing ? edge.toNumber : edge.fromNumber} ${outgoing ? edge.toTitle : edge.fromTitle}`;
      row.append(button(title, () => openTask(target), title, "timeline-linked-task button-quiet"));
      if (writable && !task.archived) { const remove = button("Убрать", () => void perform({ kind: "dependency", task, target, direction: outgoing ? "blocks" : "blockedBy", linked: false }), `Убрать связь ${edge.fromNumber} → ${edge.toNumber}`); remove.className = "icon-button icon-button-danger"; remove.title = "Убрать связь"; withIcon(remove, "unlink"); remove.disabled = loading || busy || mutating; row.append(remove); }
      return row;
    }));
    if (!relevant.length) linkList.append(el("li", "task-note", "Нет связанных задач."));
    const targets = tasks.filter(candidate => candidate.id !== task.id && !candidate.archived && !edges.some(edge => edge.from === task.id && edge.to === candidate.id)).sort(sortTasks);
    linkForm.hidden = !writable || task.archived; linkSelect.replaceChildren(new Option("Выбрать задачу", ""), ...targets.map(candidate => new Option(`${candidate.number} ${candidate.title}`, String(candidate.id))));
    linkSelect.disabled = linkSubmit.disabled = !canEdit(task) || !targets.length;
  }
  function visibleRows() {
    const byId = new Map(tasks.map(task => [task.id, task]));
    const children = new Map<number, TimelineTask[]>(); const roots: TimelineTask[] = [];
    for (const task of tasks) {
      if (task.parentId && byId.has(task.parentId)) { const list = children.get(task.parentId) ?? []; list.push(task); children.set(task.parentId, list); }
      else roots.push(task);
    }
    const rows: { task: TimelineTask; depth: number; children: TimelineTask[] }[] = [], visited = new Set<number>();
    function walk(task: TimelineTask, depth: number) { if (visited.has(task.id)) return; visited.add(task.id); const descendants = (children.get(task.id) ?? []).sort(sortTasks);
      rows.push({ task, depth, children: descendants }); if (expanded.has(task.id)) descendants.forEach(child => walk(child, depth + 1)); }
    roots.sort(sortTasks).forEach(task => walk(task, 0)); return rows;
  }
  function xDate(day: number) { return (day - origin) * config().unit; }
  function drawBar(task: TimelineTask, track: HTMLElement, row: number) {
    const range = timelineRange(task);
    if (!range) {
      track.classList.add("timeline-unscheduled");
      if (writable && !task.archived) {
        const plan = button("+ Назначить даты", () => openEditor(task), `Назначить даты ${task.number}`, "timeline-plan button-quiet"); plan.disabled = !canEdit(task); track.append(plan);
        track.addEventListener("pointerdown", event => { if (event.target === track) beginDrag(event, task, "create", track); });
      } else track.append(el("span", "timeline-offscreen", "Без дат"));
      return;
    }
    if (range.end < origin || range.start > maxDay()) {
      const off = button(`${range.end < origin ? "‹" : "›"} ${labelDate(range.start)} – ${labelDate(range.end)}`, () => jump(range.start - 2), `Перейти к датам ${task.number}`, "timeline-offscreen button-quiet"); track.append(off); return;
    }
    const start = clamp(xDate(range.start), 0, width()), end = clamp(xDate(range.end + 1), 0, width());
    const bar = el("div", `timeline-bar timeline-${task.kind}`); bar.dataset.taskId = String(task.id); bar.dataset.start = timelineISO(range.start); bar.dataset.end = timelineISO(range.end);
    bar.style.left = `${start}px`; bar.style.width = `${Math.max(3, end - start)}px`; bar.classList.toggle("timeline-completed", task.completed); bar.classList.toggle("timeline-archived", task.archived);
    bar.title = `${task.number} ${task.title}\n${labelDate(range.start)} – ${labelDate(range.end)} · ${task.status}${task.start && task.end && task.start > task.end ? " · Срок раньше начала, исправьте диапазон" : ""}`;
    const center = el("button", "timeline-bar-label", ""); emojiText(center,task.title);center.type = "button"; center.setAttribute("aria-label", `${task.number}: ${task.title}, ${labelDate(range.start)} — ${labelDate(range.end)}. Открыть карточку`); center.addEventListener("click", () => openTask(task.id));
    if(writable&&!task.archived) center.dataset.dragHandle="";
    bar.addEventListener("dragstart",event=>event.preventDefault());
    bar.append(center); bar.dataset.linkTarget = String(task.id);
    if (writable && !task.archived) {
      for (const side of ["start", "end"] as const) if (side === "start" ? range.start >= origin : range.end <= maxDay()) {
        const handle = el("button", `timeline-resize timeline-resize-${side}`); handle.type = "button"; handle.dataset.timelineResize = side;
        handle.title = side === "start" ? "Изменить начало" : "Изменить окончание"; handle.setAttribute("aria-label", `${handle.title} ${task.number}`); handle.disabled = !canEdit(task);
        handle.addEventListener("pointerdown", event => beginDrag(event, task, side, handle)); handle.addEventListener("click", () => openEditor(task)); bar.append(handle);
      }
      if (range.end <= maxDay()) {
        const port = el("button", "timeline-port"); port.type = "button"; port.dataset.timelineLink = String(task.id); port.dataset.linkTarget = String(task.id); port.title = "Протяните к другой задаче для создания связи"; port.setAttribute("aria-label", `Создать связь из ${task.number}`); port.disabled = !canEdit(task);
        port.addEventListener("pointerdown", event => beginDrag(event, task, "link", port)); port.addEventListener("click", () => { choose(task); linkSelect.focus(); }); bar.append(port);
      }
    }
    track.append(bar); positioned.push({ task, depth: 0, row, x: start, endX: end });
  }
  function drawArrows() {
    if (!overlay) return; const defs = svg("defs"); const marker = svg("marker", { id: "timeline-arrow", markerWidth: 7, markerHeight: 7, refX: 6, refY: 3.5, orient: "auto", markerUnits: "strokeWidth" });
    marker.append(svg("path", { d: "M0,0 L7,3.5 L0,7 Z", class: "timeline-arrow-head" })); defs.append(marker); overlay.replaceChildren(defs);
    const points = new Map(positioned.map(item => [item.task.id, item]));
    edges.forEach((edge, index) => {
      const from = points.get(edge.from), to = points.get(edge.to); if (!from || !to) return;
      const x1 = from.endX, x2 = to.endX, y1 = from.row * ROW_HEIGHT + ROW_HEIGHT / 2, y2 = to.row * ROW_HEIGHT + ROW_HEIGHT / 2;
      const lane = Math.min(width()-2, Math.max(x1, x2)+12+(index%5)*7);
      const path = svg("path", { d: `M${x1} ${y1} H${lane} V${y2} H${x2}`, class: "timeline-arrow", "marker-end": "url(#timeline-arrow)", "data-timeline-edge": edgeKey(edge) });
      if (selected === edge.from || selected === edge.to) path.classList.add("timeline-arrow-selected"); overlay!.append(path);
    });
  }
  function draw() {
    if (!scope) return;
    const oldX = viewport.scrollLeft, oldY = viewport.scrollTop;
    caption.textContent = `${monthFormatter.format(new Date(origin * DAY))} – ${monthFormatter.format(new Date(maxDay() * DAY))}`;
    dateJump.value = timelineISO(origin); surface.style.setProperty("--timeline-width", `${width()}px`); surface.style.setProperty("--timeline-unit", `${config().unit}px`);
    surface.style.setProperty("--timeline-week", `${config().unit * 7}px`);
    const header = el("div", "timeline-grid-header"); header.append(el("div", "timeline-row-label timeline-header-label", "Эпики и задачи"));
    const ruler = el("div", "timeline-ruler");
    for (let i = 0; i < config().days; i++) {
      const date = new Date((origin + i) * DAY); if (i % config().tick !== 0 && date.getUTCDate() !== 1) continue;
      const tick = el("span", "timeline-tick", scale === 2 ? (date.getUTCDate() === 1 || i === 0 ? monthFormatter.format(date) : "") : scale === 0 ? String(date.getUTCDate()) : labelDate(origin + i));
      tick.title = labelDate(origin + i); tick.style.left = `${i * config().unit}px`; if (date.getUTCDate() === 1) tick.classList.add("timeline-month"); ruler.append(tick);
    }
    header.append(ruler); body = el("div", "timeline-grid-body"); positioned = [];
    const rows = visibleRows();
    rows.forEach(({task,depth,children},row) => {
      const line = el("div", "timeline-row"); line.dataset.timelineRow = String(task.id); line.dataset.depth = String(depth); if (task.context) line.dataset.context = "true";
      const text = el("div", "timeline-row-label"); text.style.setProperty("--timeline-depth", String(depth));
      const toggle = button("", () => { if (expanded.has(task.id)) expanded.delete(task.id); else expanded.add(task.id); draw(); }, `${expanded.has(task.id) ? "Свернуть" : "Развернуть"} ${task.number}`, "timeline-disclosure");
      if (children.length) withIcon(toggle, expanded.has(task.id) ? "chevron-down" : "chevron-right");
      toggle.disabled = !children.length; toggle.tabIndex = children.length ? 0 : -1; if (children.length) toggle.setAttribute("aria-expanded", String(expanded.has(task.id)));
      const name = button("", () => openTask(task.id), `${kinds[task.kind]} ${task.number} ${task.title}`, "timeline-task-name button-quiet"); name.dataset.timelineOpen = String(task.id); name.title = `${task.number} ${task.title}${task.archived ? " · В архиве" : ""}`; const caption=el("span","timeline-task-caption");emojiText(caption,task.title);name.append(taskTypeIcon(task.kind,kinds[task.kind]),caption);
      if (scope?.selected === task.id) name.setAttribute("aria-current", "true");
      const links = withIcon(button("", () => choose(task), `Связи ${task.number}`, "timeline-row-action"), "links"); links.title = "Связи задачи";
      text.append(toggle,name,links);
      if (writable && !task.archived) { const edit = withIcon(button("", () => openEditor(task), `Изменить даты ${task.number}`, "timeline-row-action"), "calendar"); edit.title = "Изменить даты"; edit.disabled = !canEdit(task); text.append(edit); }
      const track = el("div", "timeline-track"); track.dataset.timelineTrack = String(task.id); drawBar(task, track, row); line.append(text, track); body!.append(line);
    });
    if (!rows.length) body.append(el("p", "timeline-empty task-note", loading ? "Загружаем задачи…" : "Нет задач по выбранным фильтрам."));
    overlay = svg("svg", { class: "timeline-overlay", width: width(), height: rows.length * ROW_HEIGHT, "aria-hidden": "true" }); body.append(overlay);
    if (today >= origin && today <= maxDay()) { const now = el("div", "timeline-today"); now.style.left = `calc(var(--timeline-label-width) + ${xDate(today)}px)`; now.title = `Сегодня ${timelineISO(today)}`; body.append(now); }
    surface.replaceChildren(header, body); drawArrows(); viewport.scrollLeft = oldX; viewport.scrollTop = oldY; renderLinks(); updateControls();
  }
  function updateControls() {
    more.hidden = !next; more.disabled = loading || busy || mutating;
    expand.disabled = collapse.disabled = !tasks.length || loading;
    legend.hidden = !writable;
    for (const control of root.querySelectorAll<HTMLButtonElement>(".timeline-resize,.timeline-port,.timeline-plan,.timeline-row-action:last-child[title='Изменить даты']")) control.disabled = loading || busy || mutating;
    renderLinks();
  }
  async function fetchPage(append: boolean, preserve = false) {
    const current = scope;
    if (!current || (append && (!next || loading))) return;
    const ticket = ++generation; loading = true; retry.hidden = true; updateControls();
    try {
      const search = new URLSearchParams(current.search); if (append && next) search.set("before", String(next));
      const page = await api<TimelineResponse>(`${current.route}/timeline?${search}`);
      if (ticket !== generation || scope?.route !== current.route) return;
      const map = new Map((append ? tasks : []).map(task => [task.id, task]));
      for (const task of page.tasks ?? []) { const prior = map.get(task.id); map.set(task.id, prior && !prior.context ? { ...task, context: false } : task); }
      tasks = [...map.values()]; edges = [...new Map([...(append ? edges : []), ...(page.edges ?? [])].map(edge => [edgeKey(edge), edge])).values()];
      writable = page.writable; next = page.next; today = timelineDay(page.today);
      if (!initialized) { const ranges = tasks.flatMap(task => { const range = timelineRange(task); return range ? [range] : []; });
        const near = ranges.some(range => range.start <= today + config().days - 7 && range.end >= today - 7);
        origin = clamp(!near && ranges.length ? Math.min(...ranges.map(range => range.start)) - 3 : today - 7, MIN, MAX - config().days + 1); initialized = true;
      }
      if (!append && current.search && !preserve) for (const task of tasks) if (task.context) expanded.add(task.id);
      if (selected !== undefined && !currentTask(selected)) selected = undefined;
      draw();
    } catch (error) {
      if (ticket !== generation) return;
      if (!append) { tasks = []; edges = []; writable = false; next = null; draw(); }
      retry.hidden = false; showMessage(error instanceof Error && error.message === "task-field-filter-unavailable" ? "Проверьте фильтр задач." : "Не удалось загрузить таймлайн. Повторите попытку.");
    } finally { if (ticket === generation) { loading = false; updateControls(); } }
  }
  function cancelDrag(redraw = true) {
    if (!drag) return; const current = drag; drag = undefined;
    if (current.control.hasPointerCapture(current.pointer)) current.control.releasePointerCapture(current.pointer);
    root.removeAttribute("data-timeline-dragging"); if (redraw) draw();
  }
  function beginDrag(event: PointerEvent, task: TimelineTask, mode: NonNullable<typeof drag>["mode"], control: HTMLElement) {
    if (!canEdit(task) || loading || event.button !== 0 || drag || scheduledActive) return;
    const original = timelineRange(task); if (mode !== "create" && !original) return;
    const at = event.clientX; drag = { pointer: event.pointerId, control, task, mode, at, y: event.clientY, startScroll: viewport.scrollLeft, original, range: original, moved: false };
    control.setPointerCapture(event.pointerId); root.dataset.timelineDragging = mode;
    event.preventDefault(); event.stopPropagation();
  }
  document.addEventListener("pointermove", event => {
    const action = drag; if (!action || action.pointer !== event.pointerId || !scope) return;
    if (Math.abs(event.clientX - action.at) + Math.abs(event.clientY - action.y) >= 5) action.moved = true;
    if (!action.moved) return; event.preventDefault();
    const bounds = viewport.getBoundingClientRect(); if (event.clientX > bounds.right - 28) viewport.scrollLeft += 12; else if (event.clientX < bounds.left + 28) viewport.scrollLeft -= 12;
    const delta = Math.round((event.clientX - action.at + viewport.scrollLeft - action.startScroll) / config().unit);
    const bar = surface.querySelector<HTMLElement>(`.timeline-bar[data-task-id="${action.task.id}"]`);
    if (action.mode === "link") {
      const target = document.elementFromPoint(event.clientX,event.clientY)?.closest<HTMLElement>("[data-link-target]");
      const other = target?.dataset.linkTarget ? currentTask(Number(target.dataset.linkTarget)) : undefined;
      action.target = other && other.id !== action.task.id && !other.archived ? other : undefined;
      for (const element of surface.querySelectorAll(".timeline-link-hover")) element.classList.remove("timeline-link-hover");
      if (action.target) surface.querySelector(`.timeline-bar[data-task-id="${action.target.id}"]`)?.classList.add("timeline-link-hover");
      drawArrows(); if (overlay) { const rect = overlay.getBoundingClientRect(), from = positioned.find(item => item.task.id === action.task.id);
        if (from) overlay.append(svg("path", { d: `M${from.endX} ${from.row*ROW_HEIGHT+ROW_HEIGHT/2} L${event.clientX-rect.left} ${event.clientY-rect.top}`, class: "timeline-drag-arrow" })); }
      return;
    }
    if (action.mode === "create") { const track = action.control, rect = track.getBoundingClientRect(); const first = clamp(origin + Math.floor((action.at - rect.left + action.startScroll - viewport.scrollLeft) / config().unit), origin, maxDay()); const last = clamp(first + delta, origin, maxDay()); action.range = { start: Math.min(first,last), end: Math.max(first,last) };
      let preview = track.querySelector<HTMLElement>(".timeline-preview"); if (!preview) { preview=el("div","timeline-preview"); track.append(preview); } preview.style.left = `${xDate(action.range.start)}px`; preview.style.width = `${(action.range.end-action.range.start+1)*config().unit}px`; return; }
    if (action.original) { action.range = timelineResize(action.original, action.mode, delta); if (bar) { const start = clamp(xDate(action.range.start),0,width()), end=clamp(xDate(action.range.end+1),0,width()); bar.style.left = `${start}px`; bar.style.width = `${Math.max(3,end-start)}px`; bar.dataset.start = timelineISO(action.range.start); bar.dataset.end = timelineISO(action.range.end); bar.title=`${labelDate(action.range.start)} – ${labelDate(action.range.end)}`; const point=positioned.find(item=>item.task.id===action.task.id); if(point){point.x=start;point.endX=end;} drawArrows(); } }
  }, { passive: false });
  document.addEventListener("pointerup", event => {
    const action = drag; if (!action || action.pointer !== event.pointerId) return;
    if (!action.moved) { cancelDrag(false); return; }
    event.preventDefault(); cancelDrag();
    if (action.mode === "link") { if (action.target) void addLink(action.task,action.target); else showMessage("Протяните связь до полосы другой задачи."); }
    else if (action.range && (action.mode === "create" || action.original?.start !== action.range.start || action.original?.end !== action.range.end)) void perform({ kind: "range", task: action.task, start: timelineISO(action.range.start), end: timelineISO(action.range.end) });
    // Prevent the synthetic click following a pointer drag from opening a card.
    suppressClickUntil = performance.now() + 180;
  });
  root.addEventListener("click", event => { if (event.detail > 0 && performance.now() < suppressClickUntil && event.target instanceof Element && Boolean(event.target.closest(".timeline-track"))) { event.preventDefault(); event.stopImmediatePropagation(); } }, { capture: true });
  document.addEventListener("pointercancel", event => { if (drag?.pointer === event.pointerId) cancelDrag(); });
  document.addEventListener("keydown", event => { if (event.key === "Escape" && drag) { event.preventDefault(); cancelDrag(); } });
  function focusCard(id: number) { if (!root.hidden) (surface.querySelector<HTMLElement>(`[data-timeline-open="${id}"]`) ?? feedback).focus({preventScroll:true}); }
  return {
    feedback, showMessage, focusCard,
    location() { return initialized ? { expanded: [...expanded], origin, scale } : undefined; },
    restoreLocation(value: {expanded: number[]; origin: number; scale: number}) { expanded = new Set(value.expanded); scale = value.scale; zoom.value = String(scale); initialized = true; jump(value.origin); },
    setBusy(value: boolean) { busy=value; if(value){scheduledMove.cancel();cancelDrag();} updateControls(); },
    render(value?: TimelineScope) {
      root.hidden = !value;
      if (!value) { if (scope) { generation++; scope=undefined; loading=false; writable=false; tasks=[]; edges=[]; next=null; selected=undefined; initialized=false; expanded.clear(); scheduledMove.reset();cancelDrag(false); if(dialog.open)dialog.close(); surface.replaceChildren(); showMessage(""); } return; }
      const previous = scope; scope=value;
      if (!previous || previous.route !== value.route || previous.search !== value.search) { generation++; writable=false; tasks=[];edges=[];next=null;selected=undefined;expanded.clear();initialized=false;scheduledMove.reset();cancelDrag(false);if(dialog.open)dialog.close();showMessage("");draw();void fetchPage(false); }
      else if (previous.revision !== value.revision) { if (!mutating) void fetchPage(false,true); }
      else if (previous.selected !== value.selected && !drag && !scheduledActive) draw();
    },
  };
}
