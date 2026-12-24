type View = "overview" | "documents" | "tasks" | "notifications" | "search" | "agent" | "settings";

const viewNames: Record<View, string> = {
  overview: "Обзор", documents: "Документы", tasks: "Задачи",
  notifications: "Уведомления",
  search: "Поиск", agent: "Агент", settings: "Настройки",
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
    overview: document.querySelector("#overview-view")!,
    documents: document.querySelector("#spaces")!,
    tasks: document.querySelector("#tasks-view")!,
    notifications: document.querySelector("#task-notifications-view")!,
    search: document.querySelector("#search-view")!,
    agent: document.querySelector("#agent-view")!,
    settings: document.querySelector("#settings-view")!,
  };
  const buttons = Array.from(account.querySelectorAll<HTMLButtonElement>("[data-view]"));
  const activeView = document.querySelector<HTMLElement>("#active-view-name")!;
  let tasksEnabled = false;
  const open = (view: View, focus = false) => {
    if (!tasksEnabled && (view === "tasks" || view === "notifications")) return;
    for (const [name, panel] of Object.entries(views)) panel.hidden = name !== view;
    account.dataset.activeView = view;
    activeView.textContent = viewNames[view];
    for (const button of buttons) {
      if (button.dataset.view === view) button.setAttribute("aria-current", "page");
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
    if (account.hidden || event.key.toLowerCase() !== "k" || !(event.ctrlKey || event.metaKey) || event.altKey) return;
    event.preventDefault();
    open("search", true);
  });

  return {
    open,
    setTasksEnabled(enabled: boolean) {
      tasksEnabled = enabled;
      if (!enabled && (account.dataset.activeView === "tasks" || account.dataset.activeView === "notifications")) open("overview");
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
