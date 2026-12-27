import {setupAppearanceSettings} from "./appearance-settings.js";
import {paintAccountPanelDetails} from "./live-account-panels.js";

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
  const appearance=setupAppearanceSettings(element("appearance-view"));
  let admin=false;
  let consoleSection="sessions";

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

      admin = isAdmin;
      adminSurface.hidden = !admin;
      (admin ? consoleTeams : teamsSlot).append(teams);
      teams.classList.toggle("surface", !admin);
      teamsSlot.hidden = admin;
      paintAccountPanelDetails(accountEmail,admin);
      appearance.show(accountEmail);
      if (admin) selectConsoleSection("sessions");
    },
    openConsole() { selectConsoleSection(consoleSection); },
    openAppearance() { appearance.open(); },
    setSpace(canManage: boolean, loading = false) {
      unavailable.hidden = canManage;
      unavailable.textContent = loading ? "Загружаем настройки пространства…" : "Нет доступных настроек выбранного пространства.";
    },
    clear() {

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
      appearance.clear();
      paintAccountPanelDetails("",false);
    },
  };
}
