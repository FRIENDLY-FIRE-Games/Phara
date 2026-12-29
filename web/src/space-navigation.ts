import { closeEmojiPicker, openEmojiPicker, renderEmoji } from "./emoji-picker.js";
import { defaultSidebarTabs, type SidebarTab, type View } from "./workspace-view.js";
import {setupWorkspaceRailOrder,type RailTransport} from "./workspace-rail-order.js";
import {spaceSelectionView} from "./workspace-refresh.js";

export type SpaceRole = "" | "reader" | "editor";
export type SpaceSummary = { id: number; name: string; role: SpaceRole; canManage: boolean; emoji: string };
type Preferences = { visibleTabs: SidebarTab[]; recentSpaces: number[] };
type API = <T>(route: string, body?: Record<string, unknown>, method?: string) => Promise<T>;

const MAX_RECENT = 5;
const DEFAULT_EMOJI = "📁";
const SPACE_EMOJIS = ["📁", "📚", "🎯", "💻", "🛠️", "🎮", "🎨", "🚀", "💡", "🧪", "📈", "🗂️", "💬", "📝", "📦", "🧩", "🏢", "🌐", "⭐", "🔥", "🍳", "🐙", "🌱", "🛒"];
const roleText = { "": "Управление пространством", reader: "Читатель", editor: "Редактор" };

export function setupSpaceNavigation(api: API, openSpace: (id: number, view: View) => void,
    applySidebarTabs: (tabs: SidebarTab[]) => void, onSpaceChanged: (space?: SpaceSummary) => void = () => {}) {
  const toggle = document.querySelector<HTMLButtonElement>("#space-switcher-toggle")!;
  const menu = document.querySelector<HTMLElement>("#space-switcher-menu")!;
  const recentList = document.querySelector<HTMLUListElement>("#recent-spaces")!;
  const recentTitle = document.querySelector<HTMLElement>("#recent-spaces-title")!;
  const currentEmoji = document.querySelector<HTMLElement>("#current-space-emoji")!;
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
  let emojiSpace: number | undefined;
  let active = false;
  let generation = 0;
  let ready: Promise<void> = Promise.resolve();
  let saveQueue = Promise.resolve();
  let visitQueue = Promise.resolve();
  let saveRevision = 0;
  let savedTabs = [...defaultSidebarTabs];
  let rail:ReturnType<typeof setupWorkspaceRailOrder>|undefined;
  let railTasks=false;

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
  function button(label: string, id: number, view: View|undefined, className: string) {
    const control = document.createElement("button");
    control.type = "button";
    control.className = className;
    control.textContent = label;
    control.disabled=!view;
    if(view)control.addEventListener("click", () => choose(id, view));
    return control;
  }
  function emojiIcon(space?: SpaceSummary) {
    const icon = document.createElement("span");
    icon.className = "space-emoji";
    icon.setAttribute("aria-hidden", "true");
    renderEmoji(icon,space?.emoji || DEFAULT_EMOJI);
    return icon;
  }
  function renderRecent() {
    const byId = new Map(spaces.map(space => [space.id, space]));
    const items = recentIds.flatMap(id => byId.has(id) ? [byId.get(id)!] : []).slice(0, MAX_RECENT);
    recentTitle.textContent = "Недавние пространства";
    empty.hidden = items.length !== 0;
    recentList.replaceChildren(...items.map(space => {
      const row = document.createElement("li");
      const select = button(space.name, space.id, spaceSelectionView("overview",space.role,space.canManage), "space-recent-select");
      select.dataset.recentSpace = String(space.id);
      select.title = space.name;
      if (space.id === selected) select.setAttribute("aria-current", "true");
      const label = document.createElement("span");
      label.className = "space-recent-name";
      label.textContent = space.name;
      select.replaceChildren(emojiIcon(space), label);
      row.append(select);
      return row;
    }));
    const current = byId.get(selected ?? 0);
    currentLabel.textContent = current?.name ?? "Выберите пространство";
    currentLabel.title = current?.name ?? "";
    renderEmoji(currentEmoji,current?.emoji || DEFAULT_EMOJI);
    toggle.title = current ? `Разделы: ${current.name}` : "Разделы: выберите пространство";
    toggle.setAttribute("aria-label", toggle.title);
    onSpaceChanged(current);
  }

  const emojiDialog = document.querySelector<HTMLDialogElement>("#space-emoji-dialog")!;
  const emojiForm = document.querySelector<HTMLFormElement>("#space-emoji-form")!;
  const emojiInput = document.querySelector<HTMLInputElement>("#space-emoji-input")!;
  const emojiPreview = document.querySelector<HTMLElement>("#space-emoji-preview")!;
  const emojiPresets = document.querySelector<HTMLElement>("#space-emoji-presets")!;
  const emojiTitle = document.querySelector<HTMLElement>("#space-emoji-title")!;
  const emojiStatus = document.querySelector<HTMLElement>("#space-emoji-status")!;
  const emojiSave = emojiForm.querySelector<HTMLButtonElement>("button[type=submit]")!;
  function updateEmojiPreview() {
    renderEmoji(emojiPreview,emojiInput.value.trim() || DEFAULT_EMOJI);
    for (const preset of emojiPresets.querySelectorAll<HTMLButtonElement>("button")) {
      preset.setAttribute("aria-pressed", String(preset.textContent === emojiInput.value.trim()));
    }
  }
  for (const emoji of SPACE_EMOJIS) {
    const preset = document.createElement("button");
    preset.type = "button";
    preset.className = "space-emoji-preset";
    preset.textContent = emoji;
    preset.setAttribute("aria-label", `Выбрать ${emoji}`);
    preset.addEventListener("click", () => { emojiInput.value = emoji; updateEmojiPreview(); });
    emojiPresets.append(preset);
  }
  function openEmoji(space: SpaceSummary) {
    if (!active || !space.canManage) return;
    emojiSpace = space.id;
    emojiTitle.textContent = `Эмодзи пространства «${space.name}»`;
    emojiInput.value = space.emoji || "";
    emojiStatus.textContent = "";
    emojiSave.disabled = false;
    updateEmojiPreview();
    emojiDialog.showModal();
  }
  const pickerButton = document.querySelector<HTMLButtonElement>("#space-emoji-picker-button")!;
  pickerButton.addEventListener("click", () => {
    if (!active || !emojiDialog.open) return;
    if (pickerButton.getAttribute("aria-expanded") === "true") { closeEmojiPicker(); return; }
    openEmojiPicker({anchor:pickerButton,api,onSelect(value){emojiInput.value=value;updateEmojiPreview();}});
  });
  emojiInput.addEventListener("input", updateEmojiPreview);
  document.querySelector<HTMLButtonElement>("#space-emoji-reset")!.addEventListener("click", () => { emojiInput.value = ""; updateEmojiPreview(); });
  document.querySelector<HTMLButtonElement>("#space-emoji-cancel")!.addEventListener("click", () => emojiDialog.close());
  emojiDialog.addEventListener("close", () => { if (!emojiDialog.open) { closeEmojiPicker(); emojiSpace = undefined; } });
  emojiForm.addEventListener("submit", async event => {
    event.preventDefault();
    const id = emojiSpace;
    const run = generation;
    const emoji = emojiInput.value.trim();
    if (!active || id === undefined || emojiSave.disabled) return;
    // The server validates the complete sequence. Limit the preview and request size in the client too.
    if (Array.from(emoji).length > 32) { emojiStatus.textContent = "Выберите один эмодзи."; return; }
    emojiSave.disabled = true;
    emojiStatus.textContent = "Сохраняем…";
    try {
      await api(`/api/spaces/${id}/emoji`, {emoji}, "PUT");
      if (!active || run !== generation) return;
      spaces = spaces.map(space => space.id === id ? {...space, emoji} : space);
      renderRecent(); renderDirectory();
      if (emojiSpace === id && emojiDialog.open) {
        emojiDialog.close();
        directoryList.querySelector<HTMLButtonElement>(`[data-space-emoji="${id}"]`)?.focus();
      }
    } catch {
      if (active && run === generation && emojiSpace === id) emojiStatus.textContent = "Не удалось сохранить. Введите один эмодзи или выберите из списка.";
    } finally {
      if (active && run === generation && emojiSpace === id) emojiSave.disabled = false;
    }
  });

  function renderDirectory() {
    const term = directoryFilter.value.trim().toLocaleLowerCase("ru");
    const filtered = spaces.filter(space => space.name.toLocaleLowerCase("ru").includes(term));
    directoryCount.textContent = term ? `${filtered.length} из ${spaces.length}` : "";
    directoryEmpty.hidden = filtered.length !== 0;
    directoryList.replaceChildren(...filtered.map(space => {
      const row = document.createElement("li");
      row.className = "space-directory-row";
      if (space.id === selected) row.dataset.current = "true";
      const icon = emojiIcon(space);
      icon.classList.add("space-directory-icon");
      let iconControl: HTMLElement = icon;
      if (space.canManage) {
        const edit = document.createElement("button");
        edit.type = "button";
        edit.className = "space-emoji-edit";
        edit.dataset.spaceEmoji = String(space.id);
        edit.title = `Изменить эмодзи: ${space.name}`;
        edit.setAttribute("aria-label", edit.title);
        edit.append(icon);
        edit.addEventListener("click", () => openEmoji(space));
        iconControl = edit;
      }
      const control = button(space.name, space.id, spaceSelectionView("overview",space.role,space.canManage), "space-directory-open");
      control.dataset.directorySpace = String(space.id);
      if (space.id === selected) control.setAttribute("aria-current", "true");
      const name = document.createElement("strong"), role = document.createElement("small");
      name.textContent = space.name;
      role.textContent = roleText[space.role] + (space.canManage && space.role ? " (управление)" : "");
      control.replaceChildren(name, role);
      control.title = `Открыть ${space.name}`;
      row.append(iconControl, control);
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
    rail?.invalidate();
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
        savedTabs = defaultSidebarTabs.filter(tab => result.visibleTabs.includes(tab));
        if (revision === saveRevision) configStatus.textContent = "Сохранено.";
      } catch {
        if (active && run === generation && revision === saveRevision) {
          setTabs(savedTabs);
          configStatus.textContent = "Не удалось сохранить настройки. Повторите.";
        }
      }
    }).finally(()=>{if(active&&run===generation&&revision===saveRevision)void rail?.reload(railTasks);});
  }
  for (const input of inputs) input.addEventListener("change", saveTabs);
  toggle.addEventListener("click", () => {
    if (!menu.hidden) { closeMenu(); return; }
    closeConfig();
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
    rail?.destroy();rail=undefined;
    generation++;
    spaces = [];
    recentIds = [];
    selected = emojiSpace = undefined;
    closeEmojiPicker();
    if (emojiDialog.open) emojiDialog.close();
    savedTabs = [...defaultSidebarTabs];
    closeMenu(); closeConfig();
    directoryFilter.value = "";
    configStatus.textContent = "";
    setTabs(savedTabs);
    renderRecent(); renderDirectory();
  }
  return {
    clear,
    startAccount(admin: boolean, _enabled: boolean) {
      clear();
      active = true;
      createSurface.hidden = !admin;
      const run = generation;
      for (const input of inputs) input.disabled = true;
      ready = api<Preferences>("navigation").then(prefs => {
        if (!active || run !== generation) return;
        savedTabs = defaultSidebarTabs.filter(tab => prefs.visibleTabs.includes(tab));
        recentIds = prefs.recentSpaces;
        setTabs(savedTabs);
        renderRecent();
      }).catch(() => {
        if (active && run === generation) configStatus.textContent = "Не удалось загрузить сохранённые настройки.";
      }).finally(() => {
        if (active && run === generation) for (const input of inputs) input.disabled = false;
      });
    },
    async startRank(transport:RailTransport,accountId:number,tasks:boolean){const run=generation;await ready;await saveQueue.catch(()=>{});if(!active||run!==generation)return;railTasks=tasks;rail=setupWorkspaceRailOrder(document.querySelector<HTMLElement>(".app-nav")!,transport,()=>{},()=>inputs.filter(i=>i.checked).map(i=>i.value as SidebarTab));await rail.start(tasks,String(accountId));},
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
