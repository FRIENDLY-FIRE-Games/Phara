export type TaskWorkspaceTab = { id: string; label: string; icon: string; defaultVisible?: boolean };
type Preferences = { order: string[]; closed: string[] };
type Context = { scopeKey?: string; activeId: string; disabled: boolean; visible: boolean; availableIds?: string[]; suppressActive?: boolean };

const builtins: TaskWorkspaceTab[] = [
  { id: "table", label: "Список", icon: "icon-list", defaultVisible: true },
  { id: "board", label: "Доска", icon: "icon-board", defaultVisible: true },
];

function stored(key?: string): Preferences {
  try {
    const value = key && JSON.parse(localStorage.getItem(key) ?? "null");
    const strings = (list: unknown): string[] => Array.isArray(list) ? [...new Set(list.filter(item => typeof item === "string"))] : [];
    return { order: strings(value?.order), closed: strings(value?.closed) };
  } catch { return { order: [], closed: [] }; }
}

export function setupTaskWorkspaceTabs(onSelect: (id: string) => void) {
  const root = document.querySelector<HTMLElement>("#task-layout-field")!;
  const strip = root.querySelector<HTMLElement>("#task-tab-strip")!;
  const more = root.querySelector<HTMLButtonElement>("#task-tab-add")!;
  const menu = root.querySelector<HTMLElement>("#task-tab-menu")!;
  const registry = new Map(builtins.map(tab => [tab.id, tab]));
  let key: string | undefined;
  let preferences = stored();
  let context: Context = { activeId: "table", visible: false, disabled: false };
  let signature = "";
  let dragId: string | undefined;
  let visible: string[] = [];
  let available: string[] = [];
  let active = "table";

  const button = (label: string, text?: string) => {
    const result = document.createElement("button");
    result.type = "button";
    result.title = label;
    result.setAttribute("aria-label", label);
    if (text) result.textContent = text;
    return result;
  };
  function closeMenu(focus = false) {
    menu.hidden = true;
    more.setAttribute("aria-expanded", "false");
    if (focus) more.focus();
  }
  function save() {
    try { if (key) localStorage.setItem(key, JSON.stringify(preferences)); } catch { /* preferences remain usable this session */ }
  }
  function show(id: string) {
    preferences.closed = preferences.closed.filter(item => item !== id);
    if (!preferences.order.includes(id)) preferences.order.push(id);
    save();
  }
  function visibleIds() {
    available = [...registry.keys()].filter(id => !context.availableIds || context.availableIds.includes(id));
    const ordered = [...new Set([...preferences.order, ...available])].filter(id => available.includes(id));
    const shown = ordered.filter(id => !preferences.closed.includes(id) && (preferences.order.includes(id) || registry.get(id)?.defaultVisible !== false));
    return shown.length ? shown : ordered.slice(0, 1);
  }
  function update(id = context.activeId) {
    visible = visibleIds();
    active = visible.includes(id) ? id : visible[0] ?? "table";
    root.hidden = !context.visible;
    if (!context.visible || context.disabled) closeMenu();
    const next = JSON.stringify([key, visible, available, active, context.disabled, context.suppressActive]);
    if (next === signature) return active;
    signature = next;
    const elements = visible.map(tabId => {
      const tab = registry.get(tabId)!;
      const item = document.createElement("div");
      item.className = "task-workspace-tab";
      item.dataset.tabId = tabId;
      item.toggleAttribute("data-active", active === tabId && !context.suppressActive);
      item.draggable = !context.disabled;
      const select = button(tab.label);
      select.dataset.taskLayout = tabId;
      select.setAttribute("aria-pressed", String(active === tabId && !context.suppressActive));
      select.disabled = context.disabled;
      const icon = document.createElement("span");
      icon.className = "icon " + tab.icon;
      icon.setAttribute("aria-hidden", "true");
      select.append(icon, document.createTextNode(tab.label));
      select.addEventListener("click", () => { onSelect(tabId); focusTab(tabId); });
      select.addEventListener("keydown", event => {
        if (event.altKey && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
          event.preventDefault();
          move(tabId, visible[visible.indexOf(tabId) + (event.key === "ArrowLeft" ? -1 : 1)]);
        } else if (event.key === "Delete") {
          event.preventDefault();
          hide(tabId);
        }
      });
      const close = button("Закрыть вкладку «" + tab.label + "»", "×");
      close.className = "task-tab-close";
      close.disabled = context.disabled || visible.length === 1;
      close.addEventListener("click", () => hide(tabId));
      item.append(select, close);
      item.addEventListener("dragstart", event => {
        if (!event.dataTransfer || context.disabled) return;
        dragId = tabId;
        event.dataTransfer.setData("text/plain", tabId);
        event.dataTransfer.effectAllowed = "move";
      });
      item.addEventListener("dragend", () => { dragId = undefined; });
      item.addEventListener("dragover", event => { if (dragId && dragId !== tabId) event.preventDefault(); });
      item.addEventListener("drop", event => {
        if (!dragId) return;
        event.preventDefault();
        move(dragId, tabId);
        dragId = undefined;
      });
      return item;
    });
    strip.replaceChildren(...elements);
    more.disabled = context.disabled;
    if (!menu.hidden) renderMenu();
    return active;
  }
  function focusTab(id: string) {
    Array.from(strip.querySelectorAll<HTMLButtonElement>("[data-task-layout]")).find(item => item.dataset.taskLayout === id)?.focus();
  }
  function hide(id: string) {
    if (context.disabled || visible.length <= 1 || !visible.includes(id)) return;
    const fallback = visible[visible.indexOf(id) + 1] ?? visible[visible.indexOf(id) - 1];
    if (!preferences.closed.includes(id)) preferences.closed.push(id);
    save();
    const selected = update(active === id ? fallback : active);
    if (context.activeId !== selected) onSelect(selected);
    focusTab(selected);
  }
  function move(id: string, target?: string) {
    if (context.disabled || !target || target === id || !visible.includes(id) || !visible.includes(target)) return;
    const reordered = [...visible];
    reordered.splice(reordered.indexOf(id), 1);
    reordered.splice(visible.indexOf(target), 0, id);
    preferences.order = [...reordered, ...preferences.order.filter(item => !reordered.includes(item))];
    save();
    update(active);
    if (menu.hidden) focusTab(id);
    else menu.querySelector<HTMLButtonElement>("[data-tab-move]")?.focus();
  }
  function renderMenu() {
    const title = document.createElement("strong");
    title.textContent = "Вкладки задач";
    const rows = [...visible, ...available.filter(id => !visible.includes(id))].map(id => {
      const tab = registry.get(id)!;
      const row = document.createElement("div");
      row.className = "task-tab-option";
      const included = visible.includes(id);
      const label = document.createElement("span");
      label.textContent = tab.label;
      if (included) {
        row.append(label);
        for (const [direction, offset, text] of [["Влево", -1, "←"], ["Вправо", 1, "→"]] as const) {
          const moveButton = button(direction + ": " + tab.label, text);
          moveButton.dataset.tabMove = id;
          const target = visible[visible.indexOf(id) + offset];
          moveButton.disabled = !target;
          moveButton.addEventListener("click", () => move(id, target));
          row.append(moveButton);
        }
      } else {
        const open = button("Открыть вкладку «" + tab.label + "»", "＋ " + tab.label);
        open.dataset.taskTabOpen = id;
        open.addEventListener("click", () => {
          show(id);
          closeMenu();
          update(id);
          onSelect(id);
          focusTab(id);
        });
        row.append(open);
      }
      return row;
    });
    menu.replaceChildren(title, ...rows);
  }
  more.addEventListener("click", () => {
    if (!menu.hidden) { closeMenu(); return; }
    renderMenu();
    menu.hidden = false;
    more.setAttribute("aria-expanded", "true");
    menu.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
  });
  document.addEventListener("click", event => {
    if (event.target instanceof Node && !root.contains(event.target)) closeMenu();
  });
  root.addEventListener("keydown", event => {
    if (event.key === "Escape" && !menu.hidden) { event.stopPropagation(); closeMenu(true); }
  });

  return {
    register(tab: TaskWorkspaceTab) { registry.set(tab.id, tab); signature = ""; },
    reveal(id: string) { if (registry.has(id) && preferences.closed.includes(id)) show(id); },
    render(next: Context) {
      if (key !== next.scopeKey) {
        key = next.scopeKey;
        preferences = stored(key);
        closeMenu();
      }
      context = next;
      return update();
    },
    setBusy(busy: boolean) {
      context.disabled = busy;
      if (busy) closeMenu();
      more.disabled = busy;
      for (const control of strip.querySelectorAll<HTMLButtonElement>("button")) {
        control.disabled = busy || (control.classList.contains("task-tab-close") && visible.length === 1);
      }
      for (const item of strip.querySelectorAll<HTMLElement>(".task-workspace-tab")) item.draggable = !busy;
    },
  };
}
