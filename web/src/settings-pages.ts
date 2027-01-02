import {setupAppearancePortability} from "./appearance-portability-settings.js";
import {setupAppearanceOptions} from "./appearance-option-settings.js";
import {setupListDensitySettings} from "./list-density-settings.js";
import {setupAccentColorSettings} from "./accent-settings.js";
import {setupConsoleNavigation} from "./console-navigation.js";
import {setupContentTextSettings} from "./content-text-settings.js";
import {setupReducedMotionSettings} from "./reduced-motion-settings.js";
import {setupAppearanceSettings} from "./appearance-settings.js";
import {paintAccountPanelDetails} from "./live-account-panels.js";

function element<T extends HTMLElement = HTMLElement>(id: string) {
  return document.querySelector<T>(`#${id}`)!;
}

export function setupSettingsPages(loadRegistry:()=>Promise<unknown>,loadAggregate:()=>Promise<unknown>,loadMessengerOverview:()=>Promise<unknown>,leaveAudit:()=>void) {
  const adminSurface = element("admin-settings");
  const consoleNav=setupConsoleNavigation(adminSurface,loadRegistry,loadAggregate,loadMessengerOverview,leaveAudit);
  const teams = element("teams");
  const teamsSlot = element("workspace-teams-slot");
  const consoleTeams = element("console-teams");
  const unavailable = element("space-settings-unavailable");
  const appearance=setupAppearanceSettings(element("appearance-view")),motion=setupReducedMotionSettings(element("appearance-view")),contentText=setupContentTextSettings(element("appearance-view")),accentSettings=setupAccentColorSettings(element("appearance-view")),densitySettings=setupListDensitySettings(element("appearance-view")),lookSettings=setupAppearanceOptions(element("appearance-view"));
  const portable=setupAppearancePortability(element("appearance-view"),{theme:appearance,reducedMotion:motion,contentTextSize:contentText,accentColor:accentSettings,listDensity:densitySettings,...lookSettings.controllers});
  let admin=false;
  return {
    showAccount(accountEmail: string, isAdmin: boolean,accountId?:number) {

      admin = isAdmin;
      adminSurface.hidden = !admin;
      (admin ? consoleTeams : teamsSlot).append(teams);
      teams.classList.toggle("surface", !admin);
      teamsSlot.hidden = admin;
      paintAccountPanelDetails(accountEmail,admin);
      appearance.show(accountId);motion.show(accountId);contentText.show(accountId);accentSettings.show(accountId);densitySettings.show(accountId);lookSettings.show(accountId);portable.show(accountId);
      consoleNav.showAccount(admin,accountId);
    },
    openConsole() { consoleNav.open(); },
    closeConsole() { consoleNav.close(); },
    consoleMetric:consoleNav.metric,
    openAppearance() { appearance.open();motion.open();contentText.open();accentSettings.open();densitySettings.open();lookSettings.open();portable.open(); },
    cancelAppearanceTransfer(){portable.cancelTransfer();},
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
      consoleNav.clear();
      appearance.clear();motion.clear();contentText.clear();accentSettings.clear();densitySettings.clear();lookSettings.clear();portable.clear();
      paintAccountPanelDetails("",false);
    },
  };
}
