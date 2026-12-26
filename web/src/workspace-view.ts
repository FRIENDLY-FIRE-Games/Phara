export type SidebarTab = "overview" | "documents" | "tasks";
export type View = SidebarTab | "launcher" | "notifications" | "search" | "settings" | "spaces-directory" | "profile" | "account-settings" | "appearance" | "system-console";
export const defaultSidebarTabs: SidebarTab[] = ["overview", "documents", "tasks"];

const viewNames: Record<View, string> = {
  launcher: "Приложения",
  overview: "Обзор", documents: "Документы", tasks: "Задачи",
  notifications: "Уведомления",
  search: "Поиск", settings: "Настройки пространства", "spaces-directory": "Все разделы",
  profile: "Профиль", "account-settings": "Настройки аккаунта", appearance: "Внешний вид",
  "system-console": "Системная консоль",
};

export function setupWorkspaceView(onViewChanged: (view: View) => void) {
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
  };
  const buttons = Array.from(account.querySelectorAll<HTMLButtonElement>("[data-view], [data-sidebar-tab]"));
  const activeView = document.querySelector<HTMLElement>("#active-view-name")!;
  const profile = document.querySelector<HTMLElement>("#header-profile")!;
  const profileToggle = document.querySelector<HTMLButtonElement>("#profile-toggle")!;
  const profileMenu = document.querySelector<HTMLElement>("#profile-menu")!;
  function closeProfile(restoreFocus = false) {
    if (profileMenu.hidden) return;
    profileMenu.hidden = true;
    profileToggle.setAttribute("aria-expanded", "false");
    if (restoreFocus) profileToggle.focus();
  }
  profileToggle.addEventListener("click", () => {
    if (!profileMenu.hidden) {
      closeProfile();
      return;
    }
    profileMenu.hidden = false;
    profileToggle.setAttribute("aria-expanded", "true");
    profileMenu.querySelector<HTMLButtonElement>("button")?.focus();
  });
  document.addEventListener("click", event => {
    if (event.target instanceof Node && !profile.contains(event.target)) closeProfile();
  });
  profile.addEventListener("focusout", event => {
    if (event.relatedTarget instanceof Node && !profile.contains(event.relatedTarget)) closeProfile();
  });
  let tasksEnabled = false;
  let admin = false;
  const consoleButton = document.querySelector<HTMLButtonElement>("#system-console-button")!;
  let sidebarTabs = new Set<SidebarTab>(defaultSidebarTabs);
  function applySidebarTabs() {
    for (const button of buttons) {
      const tab = button.dataset.sidebarTab as SidebarTab | undefined;
      if (tab) button.hidden = !sidebarTabs.has(tab) || (!tasksEnabled && tab === "tasks");
    }
  }
  const open = (view: View, focus = false) => {
    if (!tasksEnabled && view === "tasks") return;
    if (view === "system-console" && !admin) return;
    closeProfile();
    for (const [name, panel] of Object.entries(views)) panel.hidden = name !== view;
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
    if (button) open((button.dataset.view ?? button.dataset.openView) as View, true);
  });
  document.addEventListener("keydown", event => {
    // Rich editor owns formatting shortcuts while focused; global search still
    // opens with Ctrl+K outside the editor.
    if (event.defaultPrevented) return;
    if (event.key === "Escape" && !profileMenu.hidden) {
      event.preventDefault();
      closeProfile(true);
      return;
    }
    if (account.hidden || event.key.toLowerCase() !== "k" || !(event.ctrlKey || event.metaKey) || event.altKey) return;
    event.preventDefault();
    open("search", true);
  });

  return {
    open,
    setAdmin(value: boolean) {
      admin = value;
      consoleButton.hidden = !value;
      if (!value && account.dataset.activeView === "system-console") open("overview");
    },
    setSidebarTabs(tabs: SidebarTab[]) {
      sidebarTabs = new Set(tabs);
      applySidebarTabs();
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
      document.querySelector<HTMLElement>("#account-email")!.textContent = email;
      document.querySelector<HTMLElement>("#account-avatar")!.textContent = email.slice(0, 1).toUpperCase();
    },
    space(name?: string) {
      document.querySelector<HTMLElement>("#workspace-name")!.textContent = name ?? "Обзор";
      document.querySelector<HTMLElement>("#task-space-context")!.textContent = name ?? "Рабочее пространство";
      const label = document.querySelector<HTMLElement>("#active-space-name")!;
      label.textContent = name ?? "";
      label.hidden = !name;
      document.querySelector<HTMLElement>("#breadcrumb-divider")!.hidden = !name;
    },
  };
}
