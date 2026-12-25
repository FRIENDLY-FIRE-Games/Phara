type Theme = "dark" | "light" | "system";

function element<T extends HTMLElement = HTMLElement>(id: string) {
  return document.querySelector<T>(`#${id}`)!;
}

export function setupSettingsPages() {
  const adminSurface = element("admin-settings");
  const consoleNavigation = adminSurface.querySelector<HTMLElement>(".console-navigation")!;
  const tabs = Array.from(consoleNavigation.querySelectorAll<HTMLButtonElement>("[data-console-section]"));
  const panels = Array.from(adminSurface.querySelectorAll<HTMLElement>("[data-console-panel]"));
  const teams = element("teams");
  const teamsSlot = element("workspace-teams-slot");
  const consoleTeams = element("console-teams");
  const unavailable = element("space-settings-unavailable");
  const themes = Array.from(element("appearance-view").querySelectorAll<HTMLInputElement>("input[name=theme]"));
  const appearanceStatus = element("appearance-status");
  const media = window.matchMedia("(prefers-color-scheme: light)");
  let email = "";
  let admin = false;
  let theme: Theme = "dark";
  let consoleSection = "sessions";

  function themeKey() { return `phara:appearance:${email.toLowerCase()}`; }
  function isTheme(value: string | null): value is Theme { return value === "dark" || value === "light" || value === "system"; }
  function applyTheme() {
    document.documentElement.dataset.theme = theme === "system" ? (media.matches ? "light" : "dark") : theme;
    for (const control of themes) control.checked = control.value === theme;
  }
  media.addEventListener("change", () => { if (email && theme === "system") applyTheme(); });
  for (const control of themes) control.addEventListener("change", () => {
    if (!email || !control.checked || !isTheme(control.value)) return;
    theme = control.value;
    applyTheme();
    try {
      localStorage.setItem(themeKey(), theme);
      appearanceStatus.textContent = "Оформление сохранено.";
    } catch { appearanceStatus.textContent = "Оформление изменено до закрытия страницы."; }
  });

  function selectConsoleSection(section: string) {
    if (!admin || !tabs.some(tab => tab.dataset.consoleSection === section)) return;
    consoleSection = section;
    for (const tab of tabs) {
      if (tab.dataset.consoleSection === section) tab.setAttribute("aria-current", "page");
      else tab.removeAttribute("aria-current");
    }
    for (const panel of panels) {
      const active = panel.dataset.consolePanel === section;
      panel.hidden = !active;
      // Audit and service account lists load through their existing details toggle.
      for (const details of panel.querySelectorAll<HTMLDetailsElement>(".console-data-details")) details.open = active;
    }
  }
  for (const tab of tabs) tab.addEventListener("click", () => selectConsoleSection(tab.dataset.consoleSection!));

  return {
    showAccount(accountEmail: string, isAdmin: boolean) {
      email = accountEmail;
      admin = isAdmin;
      adminSurface.hidden = !admin;
      (admin ? consoleTeams : teamsSlot).append(teams);
      teams.classList.toggle("surface", !admin);
      teamsSlot.hidden = admin;
      element("profile-email").textContent = element("profile-email-detail").textContent = email;
      element("profile-role").textContent = element("profile-role-detail").textContent = admin ? "Администратор сервера" : "Пользователь";
      element("profile-avatar").textContent = email.slice(0, 1).toUpperCase();
      theme = "dark";
      try {
        const saved = localStorage.getItem(themeKey());
        if (isTheme(saved)) theme = saved;
      } catch { /* Use the default theme if storage is unavailable. */ }
      appearanceStatus.textContent = "";
      applyTheme();
      if (admin) selectConsoleSection("sessions");
    },
    openConsole() { selectConsoleSection(consoleSection); },
    setSpace(canManage: boolean, loading = false) {
      unavailable.hidden = canManage;
      unavailable.textContent = loading ? "Загружаем настройки пространства…" : "Нет доступных настроек выбранного пространства.";
    },
    clear() {
      email = "";
      admin = false;
      adminSurface.hidden = true;
      teamsSlot.append(teams);
      teamsSlot.hidden = false;
      teams.classList.add("surface");
      for (const panel of panels) {
        panel.hidden = true;
        for (const details of panel.querySelectorAll<HTMLDetailsElement>(".console-data-details")) details.open = false;
      }
      consoleSection = "sessions";
      appearanceStatus.textContent = "";
      document.documentElement.removeAttribute("data-theme");
      for (const id of ["profile-email", "profile-email-detail", "profile-role", "profile-role-detail", "profile-avatar"]) element(id).textContent = "";
    },
  };
}
