import { defaultSidebarTabs, type SidebarTab, type View } from "./workspace-view.js";

export type SpaceRole = "" | "reader" | "editor";
export type SpaceSummary = { id: number; name: string; role: SpaceRole; canManage: boolean };
type Preferences = { visibleTabs: SidebarTab[]; recentSpaces: number[] };
type API = <T>(route: string, body?: Record<string, unknown>, method?: string) => Promise<T>;

const MAX_RECENT = 5;
const titles: Record<SidebarTab, string> = {
  overview: "Обзор", documents: "Документы", tasks: "Задачи",
  search: "Поиск", notifications: "Уведомления", settings: "Настройки",
};
const roleText = { "": "Управление пространством", reader: "Читатель", editor: "Редактор" };

export function setupSpaceNavigation(api: API, openSpace: (id: number, view: View) => void,
    applySidebarTabs: (tabs: SidebarTab[]) => void) {
  const toggle = document.querySelector<HTMLButtonElement>("#space-switcher-toggle")!;
  const menu = document.querySelector<HTMLElement>("#space-switcher-menu")!;
  const recentList = document.querySelector<HTMLUListElement>("#recent-spaces")!;
  const recentTitle = document.querySelector<HTMLElement>("#recent-spaces-title")!;
  const currentLabel = document.querySelector<HTMLElement>("#current-space-label")!;
  const empty = document.querySelector<HTMLElement>("#empty-spaces")!;
  const allSpaces = document.querySelector<HTMLButtonElement>("#all-spaces")!;
  const directoryList = document.querySelector<HTMLUListElement>("#space-directory-list")!;
  const directoryFilter = document.querySelector<HTMLInputElement>("#space-directory-filter")!;
  const directoryEmpty = document.querySelector<HTMLElement>("#space-directory-empty")!;
  const directoryCount = document.querySelector<HTMLElement>("#space-directory-count")!;
  const createSurface = document.querySelector<HTMLElement>("#space-create-surface")!;
  const configToggle = document.querySelector<HTMLButtonElement>("#sidebar-settings-toggle")!;
  const configPanel = document.querySelector<HTMLElement>("#sidebar-settings-panel")!;
  const configStatus = document.querySelector<HTMLElement>("#sidebar-settings-status")!;
  const inputs = Array.from(configPanel.querySelectorAll<HTMLInputElement>("input[name=sidebar-tab]"));
  let spaces: SpaceSummary[] = [];
  let recentIds: number[] = [];
  let selected: number | undefined;
  let expanded: number | undefined;
  let tasksEnabled = false;
  let active = false;
  let generation = 0;
  let ready: Promise<void> = Promise.resolve();
  let saveQueue = Promise.resolve();
  let visitQueue = Promise.resolve();
  let saveRevision = 0;
  let savedTabs = [...defaultSidebarTabs];

  function closeMenu(focus = false) {
    menu.hidden = true;
    toggle.setAttribute("aria-expanded", "false");
    if (focus) toggle.focus();
  }
  function closeConfig(focus = false) {
    configPanel.hidden = true;
    configToggle.setAttribute("aria-expanded", "false");
    if (focus) configToggle.focus();
  }
  function choose(id: number, view: View) {
    closeMenu();
    openSpace(id, view);
  }
  function button(label: string, id: number, view: View, className: string) {
    const control = document.createElement("button");
    control.type = "button";
    control.className = className;
    control.textContent = label;
    control.addEventListener("click", () => choose(id, view));
    return control;
  }
  function renderRecent() {
    const byId = new Map(spaces.map(space => [space.id, space]));
    const recent = recentIds.flatMap(id => byId.has(id) ? [byId.get(id)!] : []);
    const items = (recent.length ? recent : spaces).slice(0, MAX_RECENT);
    recentTitle.textContent = recent.length ? "Недавние разделы" : "Доступные разделы";
    empty.hidden = spaces.length !== 0;
    recentList.replaceChildren(...items.map(space => {
      const row = document.createElement("li");
      row.className = "space-tree-item";
      row.dataset.spaceId = String(space.id);
      if (space.id === selected) row.dataset.current = "true";
      const head = document.createElement("div");
      head.className = "space-tree-head";
      const select = button(space.name, space.id, space.role ? "overview" : "settings", "space-tree-select");
      select.dataset.recentSpace = String(space.id);
      select.title = space.name;
      if (space.id === selected) select.setAttribute("aria-current", "true");
      const disclosure = document.createElement("button");
      disclosure.type = "button";
      disclosure.className = "space-tree-disclosure";
      disclosure.setAttribute("aria-label", `Вкладки пространства ${space.name}`);
      const children = document.createElement("ul");
      children.className = "space-tree-children";
      children.id = `space-tree-children-${space.id}`;
      const isExpanded = expanded === space.id;
      disclosure.setAttribute("aria-expanded", String(isExpanded));
      disclosure.setAttribute("aria-controls", children.id);
      const chevron = document.createElement("span");
      chevron.className = "icon-chevron";
      chevron.setAttribute("aria-hidden", "true");
      disclosure.append(chevron);
      disclosure.addEventListener("click", () => {
        expanded = expanded === space.id ? undefined : space.id;
        // Update the existing tree without destroying keyboard focus.
        for (const other of recentList.querySelectorAll<HTMLButtonElement>(".space-tree-disclosure")) {
          const open = Number(other.closest<HTMLElement>("[data-space-id]")?.dataset.spaceId) === expanded;
          other.setAttribute("aria-expanded", String(open));
          const list = document.getElementById(other.getAttribute("aria-controls")!);
          if (list) list.hidden = !open;
        }
      });
      const views: SidebarTab[] = space.role ? ["overview", "documents", ...(tasksEnabled ? ["tasks" as const] : [])] : [];
      if (space.canManage) views.push("settings");
      for (const view of views) {
        const li = document.createElement("li");
        const link = button(titles[view], space.id, view, "space-tree-link");
        link.dataset.spaceChildView = view;
        li.append(link);
        children.append(li);
      }
      children.hidden = !isExpanded;
      head.append(disclosure, select);
      row.append(head, children);
      return row;
    }));
    const current = byId.get(selected ?? 0);
    currentLabel.textContent = current?.name ?? "Выбрать пространство";
    currentLabel.title = current?.name ?? "";
  }

  function renderDirectory() {
    const term = directoryFilter.value.trim().toLocaleLowerCase("ru");
    const filtered = spaces.filter(space => space.name.toLocaleLowerCase("ru").includes(term));
    directoryCount.textContent = `${filtered.length} из ${spaces.length}`;
    directoryEmpty.hidden = filtered.length !== 0;
    directoryList.replaceChildren(...filtered.map(space => {
      const row = document.createElement("li");
      row.className = "space-directory-row";
      if (space.id === selected) row.dataset.current = "true";
      const icon = document.createElement("span");
      icon.className = "space-directory-icon icon icon-grid";
      icon.setAttribute("aria-hidden", "true");
      const label = document.createElement("div");
      label.className = "space-directory-name";
      const control = button(space.name, space.id, space.role ? "overview" : "settings", "space-directory-open");
      control.dataset.directorySpace = String(space.id);
      if (space.id === selected) control.setAttribute("aria-current", "true");
      const role = document.createElement("small");
      role.textContent = roleText[space.role] + (space.canManage && space.role ? " · Управление" : "");
      label.append(control, role);
      const action = button("Открыть", space.id, space.role ? "overview" : "settings", "button-quiet space-directory-action");
      action.setAttribute("aria-label", `Открыть ${space.name}`);
      row.append(icon, label, action);
      return row;
    }));
  }
  function setTabs(tabs: SidebarTab[]) {
    for (const input of inputs) input.checked = tabs.includes(input.value as SidebarTab);
    applySidebarTabs(tabs);
  }
  function saveTabs() {
    if (!active) return;
    const tabs = inputs.filter(input => input.checked).map(input => input.value as SidebarTab);
    applySidebarTabs(tabs);
    configStatus.textContent = "Сохраняем…";
    const run = generation;
    const revision = ++saveRevision;
    // Serialize writes so rapid checkbox changes cannot persist out of order.
    saveQueue = saveQueue.catch(() => {}).then(async () => {
      if (!active || run !== generation) return;
      try {
        const result = await api<{ visibleTabs: SidebarTab[] }>("navigation/tabs", {visibleTabs: tabs}, "PUT");
        if (!active || run !== generation) return;
        savedTabs = result.visibleTabs;
        if (revision === saveRevision) configStatus.textContent = "Сохранено.";
      } catch {
        if (active && run === generation && revision === saveRevision) {
          setTabs(savedTabs);
          configStatus.textContent = "Не удалось сохранить настройки. Повторите.";
        }
      }
    });
  }
  for (const input of inputs) input.addEventListener("change", saveTabs);
  toggle.addEventListener("click", () => {
    if (!menu.hidden) { closeMenu(); return; }
    closeConfig();
    expanded = selected;
    renderRecent();
    menu.hidden = false;
    toggle.setAttribute("aria-expanded", "true");
  });
  configToggle.addEventListener("click", () => {
    if (!configPanel.hidden) { closeConfig(); return; }
    closeMenu();
    configPanel.hidden = false;
    configToggle.setAttribute("aria-expanded", "true");
  });
  allSpaces.addEventListener("click", () => closeMenu());
  directoryFilter.addEventListener("input", renderDirectory);
  document.addEventListener("click", event => {
    if (!(event.target instanceof Node)) return;
    if (!toggle.contains(event.target) && !menu.contains(event.target)) closeMenu();
    if (!configToggle.contains(event.target) && !configPanel.contains(event.target)) closeConfig();
  });
  document.addEventListener("keydown", event => {
    if (event.key !== "Escape") return;
    if (!menu.hidden) { event.preventDefault(); closeMenu(true); }
    else if (!configPanel.hidden) { event.preventDefault(); closeConfig(true); }
  });

  function clear() {
    active = false;
    generation++;
    spaces = [];
    recentIds = [];
    selected = expanded = undefined;
    savedTabs = [...defaultSidebarTabs];
    closeMenu(); closeConfig();
    directoryFilter.value = "";
    configStatus.textContent = "";
    setTabs(savedTabs);
    renderRecent(); renderDirectory();
  }
  return {
    clear,
    startAccount(admin: boolean, enabled: boolean) {
      clear();
      active = true;
      tasksEnabled = enabled;
      createSurface.hidden = !admin;
      const run = generation;
      for (const input of inputs) input.disabled = true;
      ready = api<Preferences>("navigation").then(prefs => {
        if (!active || run !== generation) return;
        savedTabs = prefs.visibleTabs;
        recentIds = prefs.recentSpaces;
        setTabs(savedTabs);
        renderRecent();
      }).catch(() => {
        if (active && run === generation) configStatus.textContent = "Не удалось загрузить сохранённые настройки.";
      }).finally(() => {
        if (active && run === generation) for (const input of inputs) input.disabled = false;
      });
    },
    async preferredSpace() {
      await ready;
      return recentIds[0];
    },
    setSpaces(items: SpaceSummary[]) {
      spaces = items;
      recentIds = recentIds.filter(id => spaces.some(space => space.id === id));
      renderRecent(); renderDirectory();
    },
    selected(id?: number) {
      selected = id;
      expanded = id;
      renderRecent(); renderDirectory();
    },
    clearFilter() { directoryFilter.value = ""; renderDirectory(); },
    visited(id: number, force = false) {
      if (!active || (!force && recentIds[0] === id) || !spaces.some(space => space.id === id)) return;
      recentIds = [id, ...recentIds.filter(value => value !== id)].slice(0, MAX_RECENT);
      renderRecent();
      const run = generation;
      visitQueue = visitQueue.catch(() => {}).then(async () => {
        if (active && run === generation) await api(`/api/spaces/${id}/visit`, {});
      }).catch(() => { /* Keep current navigation usable if the preference service is unavailable. */ });
    },
  };
}
