import type { Request } from "./library.js";
import { localCLIApproval, validCLICallback, type CLIApproval } from "./cli-link.js";

type Connection = { id: number; createdAt: string; expiresAt?: string };
type ServiceAccount = { id: number; name: string; credentials?: number[] };
type SpaceGrant = { id: number; name: string; role: "" | "reader" | "editor" };

export function setupCLIAccess(api: Request) {
  const approval = element<HTMLElement>("cli-approval");
  const approve = element<HTMLButtonElement>("cli-approve");
  const approvalStatus = element<HTMLElement>("cli-approval-status");
  const nativeForm = element<HTMLFormElement>("cli-native-link");
  const nativeCallback = element<HTMLButtonElement>("cli-native-callback");
  const desktop = (window as Window & {pharaShell?:{openExternal?: (url:string)=>Promise<boolean>}}).pharaShell;
  let nativeRequest: CLIApproval | undefined, callbackURL = "";
  nativeForm.hidden = !desktop?.openExternal;
  function clearNativeCLI() {
    nativeForm.reset(); nativeRequest = undefined; callbackURL = ""; nativeCallback.hidden = true;
  }
  const connections = element<HTMLDetailsElement>("cli-connections");
  const connectionList = element<HTMLUListElement>("cli-connection-list");
  const connectionStatus = element<HTMLElement>("cli-connections-status");
  const accounts = element<HTMLDetailsElement>("service-accounts");
  const accountList = element<HTMLUListElement>("service-account-list");
  const accountStatus = element<HTMLElement>("service-accounts-status");
  const create = element<HTMLFormElement>("create-service-account");
  const token = element<HTMLElement>("service-token");
  const access = element<HTMLDetailsElement>("space-service-access");
  const grantList = element<HTMLUListElement>("space-service-list");
  const grantStatus = element<HTMLElement>("space-service-status");
  let currentAccount: { admin: boolean } | undefined;
  let currentSpace: { id: string } | undefined;

  nativeForm.addEventListener("submit", event => {
    event.preventDefault();
    if (!currentAccount || !desktop?.openExternal) return;
    const request = localCLIApproval(String(new FormData(nativeForm).get("link") ?? ""), location.origin);
    clearNativeCLI();
    approval.hidden = false;
    approvalStatus.textContent = request ? "" : "Введите ссылку CLI для выбранного сервера.";
    approve.hidden = !request;
    nativeRequest = request;
  });
  nativeCallback.addEventListener("click", async () => {
    const active = currentAccount, url = callbackURL;
    if (!active || !url || !nativeRequest || !desktop?.openExternal) return;
    nativeCallback.disabled = true;
    try {
      const opened = await desktop.openExternal(url);
      if (currentAccount !== active || callbackURL !== url) return;
      if (opened) { clearNativeCLI(); approval.hidden = true; }
      else approvalStatus.textContent = "Не удалось открыть локальное подтверждение. Попробуйте ещё раз.";
    } catch { if (currentAccount === active && callbackURL === url) approvalStatus.textContent = "Не удалось открыть локальное подтверждение."; }
    finally { nativeCallback.disabled = false; }
  });
  approve.addEventListener("click", async () => {
    const active = currentAccount;
    if (!active) return;
    const query = new URLSearchParams(location.search);
    const requested = nativeRequest;
    if (desktop?.openExternal && !requested) return;
    approve.disabled = true;
    approvalStatus.textContent = "";
    try {
      const result = await api<{ redirect: string }>("/api/auth/cli/authorize", {
        redirectURI: requested?.redirectURI ?? query.get("redirect_uri") ?? "",
        challenge: requested?.challenge ?? query.get("challenge") ?? "",
        state: requested?.state ?? query.get("state") ?? "",
      });
      if (currentAccount !== active) return;
      if (!requested) location.assign(result.redirect);
      else if (nativeRequest === requested) {
        if (!validCLICallback(result.redirect, requested)) throw Error("invalid CLI callback");
        callbackURL = result.redirect;
        nativeCallback.hidden = false;
        approve.hidden = true;
        approvalStatus.textContent = "Подтвердите локальное подключение CLI на этом компьютере.";
      }
    } catch {
      if (currentAccount === active) approvalStatus.textContent = "Не удалось подтвердить подключение. Запустите вход из CLI ещё раз.";
    } finally {
      approve.disabled = false;
    }
  });
  element("cli-decline").addEventListener("click", () => {
    clearNativeCLI();
    const url = new URL(location.href);
    for (const key of ["cli", "redirect_uri", "challenge", "state"]) url.searchParams.delete(key);
    history.replaceState(null, "", url);
    approval.hidden = true;
  });
  connections.addEventListener("toggle", () => {
    if (connections.open) void loadConnections();
  });
  accounts.addEventListener("toggle", () => {
    if (accounts.open) void loadAccounts();
  });
  access.addEventListener("toggle", () => {
    if (access.open) void loadGrants();
  });
  create.addEventListener("submit", async event => {
    event.preventDefault();
    if (!currentAccount?.admin) return;
    const active = currentAccount;
    const name = String(new FormData(create).get("name") ?? "").trim();
    await action(create.querySelector("button")!, accountStatus, async () => {
      await api("/api/auth/service-accounts", { name });
      if (currentAccount !== active) return;
      create.reset();
      await loadAccounts();
      if (access.open) void loadGrants();
    });
  });

  async function loadConnections() {
    const active = currentAccount;
    if (!active) return;
    try {
      const list = await api<Connection[]>("/api/auth/cli/connections");
      if (currentAccount !== active) return;
      connectionStatus.textContent = list.length ? "" : "Активных подключений нет.";
      connectionList.replaceChildren(...list.map(entry => {
        const row = document.createElement("li");
        const created = new Date(entry.createdAt).toLocaleString("ru");
        row.textContent = `Подключение №${entry.id} · ${created} `;
        row.append(button("Отозвать подключение", control => action(control, connectionStatus, async () => {
          await api(`/api/auth/cli/connections/${entry.id}`, undefined, "DELETE");
          if (currentAccount === active) await loadConnections();
        })));
        return row;
      }));
    } catch {
      if (currentAccount === active) connectionStatus.textContent = "Не удалось загрузить подключения.";
    }
  }

  async function loadAccounts() {
    const active = currentAccount;
    if (!active?.admin) return;
    try {
      const list = await api<ServiceAccount[]>("/api/auth/service-accounts");
      if (currentAccount !== active) return;
      accountStatus.textContent = list.length ? "" : "Служебных записей пока нет.";
      accountList.replaceChildren(...list.map(entry => {
        const row = document.createElement("li");
        const path = `/api/auth/service-accounts/${entry.id}/credentials`;
        row.textContent = `${entry.name} `;
        row.append(button("Выпустить токен", control => action(control, accountStatus, async () => {
          const result = await api<{ token: string }>(path, {});
          if (currentAccount !== active) return;
          token.querySelector("code")!.textContent = result.token;
          token.hidden = false;
          await loadAccounts();
        })));
        for (const id of entry.credentials ?? []) {
          row.append(" ", button(`Отозвать токен №${id}`, control => action(control, accountStatus, async () => {
            await api(`${path}/${id}`, undefined, "DELETE");
            if (currentAccount === active) {
              token.hidden = true;
              token.querySelector("code")!.textContent = "";
              await loadAccounts();
            }
          })));
        }
        return row;
      }));
    } catch {
      if (currentAccount === active) accountStatus.textContent = "Не удалось загрузить служебные записи.";
    }
  }

  async function loadGrants() {
    const active = currentSpace;
    if (!active) return;
    try {
      const path = `/api/spaces/${active.id}/service-access`;
      const list = await api<SpaceGrant[]>(path);
      if (currentSpace !== active) return;
      grantStatus.textContent = list.length ? "" : "Служебных записей пока нет.";
      grantList.replaceChildren(...list.map(grant => {
        const row = document.createElement("li");
        const label = document.createElement("label");
        const role = document.createElement("select");
        role.append(new Option("Без доступа", ""), new Option("Читатель", "reader"), new Option("Редактор", "editor"));
        role.value = grant.role;
        label.append(`${grant.name} `, role);
        row.append(label, " ", button("Сохранить доступ", control => action(control, grantStatus, async () => {
          const target = `${path}/${grant.id}`;
          if (role.value) await api(target, { role: role.value }, "PUT");
          else await api(target, undefined, "DELETE");
          if (currentSpace === active) grantStatus.textContent = "Доступ сохранён.";
        })));
        return row;
      }));
    } catch {
      if (currentSpace === active) grantStatus.textContent = "Не удалось загрузить доступ служебных записей.";
    }
  }

  function clearSpace() {
    currentSpace = undefined;
    grantList.replaceChildren();
    grantStatus.textContent = "";
  }

  return {
    showAccount(admin: boolean) {
      currentAccount = { admin };
      clearNativeCLI();
      if (desktop?.openExternal) {
        nativeRequest = localCLIApproval(location.href, location.origin);
        approval.hidden = !nativeRequest;
        approve.hidden = !nativeRequest;
      } else {
        approval.hidden = new URLSearchParams(location.search).get("cli") !== "1";
        approve.hidden = false;
      }
      if (!approval.hidden) approve.focus();
      if (connections.open) void loadConnections();
      if (admin && accounts.open) void loadAccounts();
    },
    clearAccount() {
      currentAccount = undefined;
      clearNativeCLI();
      connectionList.replaceChildren();
      accountList.replaceChildren();
      token.hidden = true;
      token.querySelector("code")!.textContent = "";
      approvalStatus.textContent = "";
      accountStatus.textContent = "";
      connectionStatus.textContent = "";
      clearSpace();
    },
    showSpace(id: string) {
      currentSpace = { id };
      if (access.open) void loadGrants();
    },
    clearSpace,
  };
}

function element<T extends HTMLElement = HTMLElement>(id: string) {
  return document.querySelector<T>(`#${id}`)!;
}

function button(label: string, activate: (button: HTMLButtonElement) => Promise<void>) {
  const control = document.createElement("button");
  control.type = "button";
  control.textContent = label;
  control.addEventListener("click", () => void activate(control));
  return control;
}

async function action(control: HTMLButtonElement, status: HTMLElement, save: () => Promise<void>) {
  control.disabled = true;
  status.textContent = "";
  try {
    await save();
  } catch (error) {
    status.textContent = error instanceof Error && error.message === "service-exists"
      ? "Служебная запись с таким названием уже существует."
      : "Операция не выполнена. Проверьте доступ и повторите.";
  } finally {
    control.disabled = false;
  }
}
