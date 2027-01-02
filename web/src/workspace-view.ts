import {setupAccountMenu,paintAccountHeader} from "./account-chrome.js";
import {deviceShortcutMatches,setupShortcutHint} from "./device-shortcuts.js";
export type SidebarTab = "overview" | "documents" | "tasks";
export type View = SidebarTab | "board" | "launcher" | "notifications" | "search" | "settings" | "spaces-directory" | "profile" | "account-settings" | "appearance" | "system-console" | "calendar";
export const defaultSidebarTabs: SidebarTab[] = ["overview", "documents", "tasks"];

const viewNames: Record<View, string> = {
  launcher: "Приложения",
  board: "Доска",
  overview: "Обзор", documents: "Документы", tasks: "Задачи",
  notifications: "Уведомления",
  search: "Поиск", settings: "Настройки пространства", "spaces-directory": "Все разделы",
  profile: "Профиль", "account-settings": "Настройки аккаунта", appearance: "Внешний вид",
  "system-console": "Системная консоль",
  calendar: "Календарь",
};

export function setupWorkspaceView(onViewChanged: (view: View) => void,onPersonalSettings?: (panel:"profile"|"appearance"|"security",from:HTMLElement)=>boolean) {
  const account = document.querySelector<HTMLElement>("#account")!;
  const auth = document.querySelector<HTMLElement>("#auth-layout")!;
  const authFeedback = document.querySelector<HTMLElement>(".auth-card")!;
  const appFeedback = document.querySelector<HTMLElement>("#app-feedback")!;
  const status = document.querySelector<HTMLElement>("#status")!;
  const message = document.querySelector<HTMLElement>("#auth-message")!;
  const skipLink = document.querySelector<HTMLAnchorElement>(".skip-link")!;
  const search = document.querySelector<HTMLInputElement>("#document-search input[type=search]")!;
  const views: Record<View, HTMLElement> = {
    launcher: document.querySelector("#service-launcher")!,
    overview: document.querySelector("#overview-view")!,
    board: document.querySelector("#board-view")!,
    documents: document.querySelector("#spaces")!,
    tasks: document.querySelector("#tasks-view")!,
    notifications: document.querySelector("#task-notifications-view")!,
    search: document.querySelector("#search-view")!,
    settings: document.querySelector("#settings-view")!,
    "spaces-directory": document.querySelector("#spaces-directory")!,
    profile: document.querySelector("#profile-view")!,
    "account-settings": document.querySelector("#account-settings-view")!,
    appearance: document.querySelector("#appearance-view")!,
    "system-console": document.querySelector("#system-console-view")!,
    calendar: document.querySelector("#calendar-view")!,
  };
  const buttons = Array.from(account.querySelectorAll<HTMLButtonElement>("[data-view], [data-sidebar-tab]"));
  const activeView = document.querySelector<HTMLElement>("#active-view-name")!;
  const profileMenu = setupAccountMenu();
  setupShortcutHint(account.querySelector<HTMLElement>(".search-shortcut")!,"shortcuts.workspace.search","Поиск");
  let tasksEnabled = false;
  let boardAvailable = false;
  let admin = false;
  let sidebarTabs = new Set<SidebarTab>(defaultSidebarTabs);
  function applySidebarTabs() {
    for (const button of buttons) {
      const tab = button.dataset.sidebarTab as SidebarTab | undefined;
      if (tab) button.hidden = !sidebarTabs.has(tab) || (!tasksEnabled && tab === "tasks");
    }
  }
  const open = (view: View, focus = false) => {
    if (!tasksEnabled && view === "tasks") return;
    if (!boardAvailable && view === "board") return;
    if (view === "system-console" && !admin) return;
    profileMenu.close();
    for (const [name, panel] of Object.entries(views)) if(!panel.closest("#live-personal-settings[open]"))panel.hidden = name !== view;
    account.dataset.activeView = view;
    activeView.textContent = viewNames[view];
    for (const button of buttons) {
      if ((button.dataset.sidebarTab ?? button.dataset.view) === view) button.setAttribute("aria-current", "page");
      else button.removeAttribute("aria-current");
    }
    onViewChanged(view);
    if (focus) {
      if (view === "search") search.focus();
      else document.querySelector<HTMLElement>("#account-main")!.focus({ preventScroll: true });
      window.scrollTo(0, 0);
    }
  };

  account.addEventListener("click", event => {
    if (!(event.target instanceof Element)) return;
    const button = event.target.closest<HTMLButtonElement>("button[data-view], button[data-open-view]");
    if(button){const view=(button.dataset.view??button.dataset.openView) as View;if((view==="profile"||view==="appearance"||view==="account-settings")&&onPersonalSettings){profileMenu.close();onPersonalSettings(view==="account-settings"?"security":view,button.closest("#profile-menu")?document.querySelector<HTMLElement>("#profile-toggle")!:button);return;}open(view,true);}
  });
  document.addEventListener("keydown", event => {
    // Rich editor owns formatting shortcuts while focused; global search still
    // opens with Ctrl+F outside the editor.
    if (event.defaultPrevented||document.querySelector("dialog[open]")||event.target instanceof Element&&event.target.closest(".tiptap,[contenteditable=true]")) return;
    if (account.hidden || account.dataset.activeView==="system-console" || account.dataset.activeView==="launcher" || account.dataset.activeView==="calendar" || !deviceShortcutMatches("shortcuts.workspace.search",event)) return;
    event.preventDefault();
    open("search", true);
  });

  return {
    open,
    setAdmin(value: boolean) {
      admin = value;
      if (!value && account.dataset.activeView === "system-console") open("launcher");
    },
    setSidebarTabs(tabs: SidebarTab[]) {
      sidebarTabs = new Set(tabs);
      applySidebarTabs();
    },
    setBoardAvailable(available: boolean) {
      boardAvailable = available === true;
      for(const button of buttons) if(button.dataset.view==="board") button.hidden=!boardAvailable;
      if(!boardAvailable&&account.dataset.activeView==="board")open("overview");
    },
    setTasksEnabled(enabled: boolean) {
      tasksEnabled = enabled;
      applySidebarTabs();
      if (!enabled && account.dataset.activeView === "tasks") open("overview");
    },
    showAccount(signedIn: boolean) {
      auth.hidden = signedIn;
      skipLink.href = signedIn ? "#account-main" : "#workspace-main";
      if (signedIn) appFeedback.append(status, message);
      else {
        authFeedback.querySelector(".auth-mobile-brand")!.after(status, message);
        open("overview");
      }
    },
    identity(email: string) {
      paintAccountHeader(email);
    },
    space(name?: string) {
      document.querySelector<HTMLElement>("#workspace-name")!.textContent = name ?? "Обзор";
      const label = document.querySelector<HTMLElement>("#active-space-name")!;
      label.textContent = name ?? "";
      label.hidden = !name;
      document.querySelector<HTMLElement>("#breadcrumb-divider")!.hidden = !name;
    },
  };
}
