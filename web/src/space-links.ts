import {attachEmojiInput,emojiText} from "./emoji-picker.js";
import type { Request } from "./library.js";
import {withIcon, type UIIcon} from "./ui-icon.js";

type SpaceLink = { id: number; name: string; url: string; version: number };
type Catalog = { links: SpaceLink[]; canEdit: boolean };
type Scope = { route: string; catalog?: Catalog; busy: boolean; saving?: boolean };
type Native = Window & {
  pharaShell?: { openExternal?: (url: string) => Promise<boolean> };
  pharaShellAndroid?: { postMessage(message: string): void };
};

function safeURL(raw: string): string | undefined {
  if (!/^https?:\/\//i.test(raw) || /[\s\u0000-\u001f\u007f\\]/u.test(raw)) return;
  try {
    const url = new URL(raw);
    if (["https:", "http:"].includes(url.protocol) && url.hostname && !url.username && !url.password) return url.href;
  } catch { /* Invalid addresses are displayed as text, never linked. */ }
}

export function setupSpaceLinks(api: Request) {
  const panel = document.querySelector<HTMLElement>("#task-links")!;
  const toggle = document.querySelector<HTMLButtonElement>("#task-links-toggle")!;
  const list = panel.querySelector<HTMLElement>("#space-links-list")!;
  const empty = panel.querySelector<HTMLElement>("#space-links-empty")!;
  const message = panel.querySelector<HTMLElement>("#space-links-message")!;
  const add = panel.querySelector<HTMLButtonElement>("#space-links-add")!;
  const refresh = panel.querySelector<HTMLButtonElement>("#space-links-refresh")!;
  const dialog = panel.querySelector<HTMLDialogElement>("#space-link-dialog")!;
  const form = dialog.querySelector<HTMLFormElement>("form")!;
  const title = dialog.querySelector<HTMLElement>("h2")!;
  const name = form.elements.namedItem("name") as HTMLInputElement;
  attachEmojiInput(name,api);
  const url = form.elements.namedItem("url") as HTMLInputElement;
  const fields = form.querySelector<HTMLElement>("#space-link-fields")!;
  const confirm = form.querySelector<HTMLElement>("#space-link-confirm")!;
  const feedback = form.querySelector<HTMLElement>("#space-link-feedback")!;
  const cancel = form.querySelector<HTMLButtonElement>("#space-link-cancel")!;
  const submit = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
  let scope: Scope | undefined;
  let mode: "add" | "edit" | "delete" = "add";
  let selected: SpaceLink | undefined;
  let opener: HTMLElement | undefined;

  function show(next: boolean, restoreFocus = false) {
    const visible = next && Boolean(scope);
    if (visible === !panel.hidden) return;
    panel.hidden = !visible;
    toggle.setAttribute("aria-expanded", String(visible));
    if (visible) void load();
    else if (restoreFocus) toggle.focus();
  }
  function action(label: string, icon: UIIcon, handler: (button: HTMLButtonElement) => void) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "icon-button";
    button.title = label;
    button.addEventListener("click", () => handler(button));
    return withIcon(button, icon);
  }
  function render() {
    const catalog = scope?.catalog;
    add.hidden = !catalog?.canEdit;
    refresh.disabled = !scope || scope.busy;
    add.disabled = Boolean(scope?.busy);
    empty.hidden = Boolean(catalog?.links.length);
    empty.textContent = catalog ? "В пространстве ещё нет сохранённых ссылок." : scope?.busy ? "Загрузка ссылок…" : "Ссылки пока недоступны.";
    list.replaceChildren(...(catalog?.links ?? []).map(link => {
      const row = document.createElement("li");
      row.className = "space-link-row";
      row.dataset.linkId = String(link.id);
      const text = document.createElement("div");
      text.className = "space-link-text";
      const href = safeURL(link.url);
      const label = href ? document.createElement("a") : document.createElement("span");
      emojiText(label,link.name);
      if (label instanceof HTMLAnchorElement && href) {
        label.href = href;
        label.target = "_blank";
        label.rel = "noopener noreferrer";
        label.addEventListener("click", event => {
          const native = window as Native;
          if (!native.pharaShell && !native.pharaShellAndroid) return;
          event.preventDefault();
          if (!event.isTrusted || !navigator.userActivation.isActive) return;
          if (native.pharaShell?.openExternal) {
            void native.pharaShell.openExternal(href).then(opened => {
              if (!opened && panel.contains(label)) message.textContent = "Ссылка не открыта.";
            }).catch(() => { message.textContent = "Не удалось открыть ссылку."; });
          } else if (native.pharaShellAndroid) {
            try { native.pharaShellAndroid.postMessage(JSON.stringify({ action: "openExternal", url: href })); }
            catch { message.textContent = "Не удалось открыть ссылку."; }
          } else {
            message.textContent = "Обновите приложение, чтобы открывать ссылки, или скопируйте адрес.";
          }
        });
        // Do not turn native middle-click into an uncontrolled guest navigation.
        label.addEventListener("auxclick", event => {
          const native = window as Native;
          if (native.pharaShell || native.pharaShellAndroid) event.preventDefault();
        });
      }
      const address = document.createElement("small");
      address.textContent = link.url;
      text.append(label, address);
      row.append(text);
      if (catalog?.canEdit) {
        const controls = document.createElement("div");
        controls.className = "space-link-actions";
        const edit = action("Изменить", "pencil", button => open("edit", link, button));
        const remove = action("Удалить", "trash", button => open("delete", link, button));
        edit.setAttribute("aria-label", "Изменить ссылку: " + link.name);
        remove.setAttribute("aria-label", "Удалить ссылку: " + link.name);
        edit.disabled = remove.disabled = Boolean(scope?.busy);
        controls.append(edit, remove);
        row.append(controls);
      }
      return row;
    }));
  }
  async function load() {
    const current = scope;
    if (!current || current.busy) return;
    current.busy = true;
    message.textContent = "";
    render();
    try { current.catalog = await api<Catalog>(current.route); }
    catch {
      current.catalog = undefined;
      if (scope === current) message.textContent = "Не удалось загрузить ссылки. Обновите список.";
    } finally {
      current.busy = false;
      if (scope === current) render();
    }
  }
  function open(next: typeof mode, link: SpaceLink | undefined, button: HTMLElement) {
    if (!scope?.catalog?.canEdit || scope.busy || dialog.open) return;
    mode = next;
    selected = link;
    opener = button;
    form.reset();
    feedback.textContent = "";
    title.textContent = next === "add" ? "Добавить ссылку" : next === "edit" ? "Изменить ссылку" : "Удалить ссылку?";
    fields.hidden = next === "delete";
    name.disabled = url.disabled = next === "delete";
    name.value = link?.name ?? "";
    url.value = link?.url ?? "";
    url.setCustomValidity("");
    confirm.hidden = next !== "delete";
    confirm.textContent = next === "delete" ? "Ссылка «" + link?.name + "» будет удалена из пространства." : "";
    submit.textContent = next === "delete" ? "Удалить" : "Сохранить";
    dialog.showModal();
    (next === "delete" ? cancel : name).focus();
  }
  function close() {
    if (dialog.open) dialog.close();
    if (opener?.isConnected && !panel.hidden) opener.focus();
    opener = undefined;
  }
  toggle.addEventListener("click", () => { if (!panel.hidden) { if (!dialog.open && !scope?.saving) show(false); } else show(true); });
  document.addEventListener("click", event => {
    if (panel.hidden || dialog.open || scope?.saving || !(event.target instanceof Element) || !event.target.isConnected) return;
    if (!panel.contains(event.target) && !toggle.contains(event.target)) show(false);
  });
  panel.addEventListener("keydown", event => {
    if (event.key === "Escape" && !dialog.open) { event.stopPropagation(); show(false, true); }
  });
  add.addEventListener("click", () => open("add", undefined, add));
  refresh.addEventListener("click", () => void load());
  url.addEventListener("input", () => url.setCustomValidity(""));
  cancel.addEventListener("click", () => { if (!scope?.busy) close(); });
  dialog.addEventListener("cancel", event => { event.preventDefault(); if (!scope?.busy) close(); });
  form.addEventListener("submit", async event => {
    event.preventDefault();
    const current = scope;
    if (!current?.catalog?.canEdit || current.busy) return;
    if (mode !== "delete" && !safeURL(url.value.trim())) {
      url.setCustomValidity("Введите полный адрес, начинающийся с https:// или http://, без логина и пароля.");
      url.reportValidity();
      return;
    }
    const route = mode === "add" ? current.route : current.route + "/" + selected!.id;
    const body = mode === "delete" ? {version: selected!.version} : {
      name: name.value.trim(), url: url.value.trim(), ...(selected ? {version: selected.version} : {}),
    };
    current.busy = current.saving = true;
    submit.disabled = cancel.disabled = true;
    render();
    feedback.textContent = "";
    try {
      current.catalog = await api<Catalog>(route, body, mode === "add" ? "POST" : mode === "edit" ? "PUT" : "DELETE");
      if (scope === current) {
        close();
        message.textContent = mode === "delete" ? "Ссылка удалена." : "Ссылка сохранена.";
      }
    } catch (error) {
      if (scope === current) {
        feedback.textContent = String(error).includes("space-link-conflict")
          ? "Ссылка уже изменена. Закройте окно, обновите список и повторите."
          : "Не удалось сохранить изменение. Проверьте адрес и права доступа.";
      }
    } finally {
      current.busy = current.saving = false;
      if (scope === current) {
        submit.disabled = cancel.disabled = false;
        render();
        if (!dialog.open) (add.hidden ? refresh : add).focus();
      }
    }
  });
  return {
    canLeave: () => !scope?.saving && !dialog.open,
    setSpace(id?: string) {
      const route = id ? "/api/spaces/" + encodeURIComponent(id) + "/links" : undefined;
      if (scope?.route === route) return;
      close();
      show(false);
      scope = route ? {route, busy: false} : undefined;
      toggle.hidden = !route;
      submit.disabled = cancel.disabled = false;
      message.textContent = "";
      render();
    },
    open: () => show(true),
  };
}