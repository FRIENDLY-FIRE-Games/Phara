import type { Request } from "./library.js";
import { nativeSessionHeaders } from "./native-session.js";
import { type AccountProfile, paintPersonAvatar, personLabel } from "./person.js";

const messages: Record<string,string> = {
  "profile-handle-taken": "Этот тег уже занят.",
  "profile-fields": "Проверьте имя и тег: в теге только латинские буквы, цифры, точка, дефис и подчёркивание.",
  "profile-conflict": "Профиль обновился в другой вкладке. Обновите данные и повторите изменение.",
  "avatar-size": "Выберите PNG или JPEG размером не более 5 МБ.",
  "avatar-image": "Не удалось прочитать изображение. Выберите обычный PNG или JPEG.",
  "avatar-rate": "Подождите немного и повторите загрузку.",
};

export function setupProfileIdentity(api: Request) {
  const section = document.querySelector<HTMLElement>("#profile-editing")!;
  const form = section.querySelector<HTMLFormElement>("form#profile-identity-form")!;
  const displayName = form.querySelector<HTMLInputElement>("[name=displayName]")!;
  const handle = form.querySelector<HTMLInputElement>("[name=handle]")!;
  const avatarForm = section.querySelector<HTMLFormElement>("#profile-avatar-form")!;
  const avatarInput = avatarForm.querySelector<HTMLInputElement>("input")!;
  const removeAvatar = section.querySelector<HTMLButtonElement>("#profile-avatar-delete")!;
  const preview = section.querySelector<HTMLImageElement>("#profile-avatar-preview")!;
  const status = section.querySelector<HTMLElement>("#profile-edit-status")!;
  const reload = section.querySelector<HTMLButtonElement>("#profile-reload")!;
  const headerAvatar = document.querySelector<HTMLElement>("#account-avatar")!;
  const profileAvatar = document.querySelector<HTMLElement>("#profile-avatar")!;
  const accountName = document.querySelector<HTMLElement>("#account-display-name")!;
  const accountHandle = document.querySelector<HTMLElement>("#account-handle")!;
  const profileName = document.querySelector<HTMLElement>("#profile-display-name")!;
  const profileHandle = document.querySelector<HTMLElement>("#profile-handle")!;
  const controls = Array.from(section.querySelectorAll<HTMLInputElement|HTMLButtonElement>("input,button"));
  let generation = 0, email = "", owner: number | undefined, current: AccountProfile | undefined;
  let formVersion = 0, dirty = false, busy = false, previewURL = "";
  let lastRefresh = 0;
  let channel: BroadcastChannel | undefined;
  try { channel = new BroadcastChannel("phara-account-profile-v1"); } catch { /* focus reload still works */ }

  function clearPreview() {
    if (previewURL) URL.revokeObjectURL(previewURL);
    previewURL = "";
    preview.hidden = true;
    preview.removeAttribute("src");
    avatarForm.reset();
  }
  function paint(next?: AccountProfile, resetForm = false) {
    current = next;
    section.hidden = !next;
    const label = next ? personLabel(next) : email;
    accountName.textContent = profileName.textContent = label;
    accountHandle.textContent = profileHandle.textContent = next ? "@" + next.handle : "";
    paintPersonAvatar(headerAvatar,next,email);
    paintPersonAvatar(profileAvatar,next,email);
    if (!dirty || resetForm) {
      displayName.value = next?.displayName ?? "";
      handle.value = next?.handle ?? "";
      formVersion = next?.version ?? 0;
      dirty = false;
    }
    removeAvatar.hidden = !next?.avatarUrl;
    for (const control of controls) control.disabled = busy || !next;
  }
  async function refresh(reset = false) {
    if (!owner || busy) return;
    const request = generation;
    lastRefresh = Date.now();
    try {
      const next = await api<AccountProfile>("/api/auth/profile");
      if (request !== generation || next.id !== owner || next.version < (current?.version ?? 0)) return;
      if (dirty && current && next.version !== current.version && !reset) status.textContent = messages["profile-conflict"];
      paint(next,reset);
    } catch { /* session and old server handled by app */ }
  }
  function setBusy(value: boolean) {
    busy = value;
    for (const control of controls) control.disabled = value || !current;
  }
  async function run(operation: () => Promise<AccountProfile>, resetForm: boolean) {
    if (!current || busy) return;
    const request = generation;
    setBusy(true);
    status.textContent = "";
    try {
      const next = await operation();
      if (request !== generation || next.id !== owner) return;
      if (!resetForm && dirty) formVersion = next.version;
      paint(next,resetForm);
      clearPreview();
      status.textContent = "Профиль сохранён.";
      channel?.postMessage({ id: next.id, version: next.version });
    } catch (error) {
      if (request === generation) status.textContent = messages[(error as Error).message] ?? "Не удалось сохранить профиль. Попробуйте ещё раз.";
    } finally { if (request === generation) setBusy(false); }
  }
  form.addEventListener("input", () => { dirty = true; });
  form.addEventListener("submit", event => {
    event.preventDefault();
    void run(() => api<AccountProfile>("/api/auth/profile", {
      handle: handle.value, displayName: displayName.value, version: formVersion,
    }, "PUT"), true);
  });
  reload.addEventListener("click", () => { status.textContent = ""; void refresh(true); });
  avatarInput.addEventListener("change", () => {
    if (previewURL) URL.revokeObjectURL(previewURL);
    previewURL = "";
    preview.hidden = true;
    const file = avatarInput.files?.[0];
    if (!file) return;
    if (file.size > 5<<20 || !["image/png","image/jpeg"].includes(file.type)) {
      status.textContent = messages["avatar-size"];
      avatarInput.value = "";
      return;
    }
    previewURL = URL.createObjectURL(file);
    preview.src = previewURL;
    preview.hidden = false;
  });
  avatarForm.addEventListener("submit", event => {
    event.preventDefault();
    const file = avatarInput.files?.[0], version = current?.version;
    if (!file || !version) return;
    void run(async () => {
      const response = await fetch("/api/auth/profile/avatar?version=" + version, {
        method:"POST", headers:nativeSessionHeaders(),body:file,cache:"no-store",redirect:"error",signal:AbortSignal.timeout(15000),
      });
      const result = await response.json();
      if (!response.ok) throw new Error(result.error);
      return result as AccountProfile;
    },false);
  });
  removeAvatar.addEventListener("click", () => {
    if (!current) return;
    void run(() => api<AccountProfile>("/api/auth/profile/avatar?version=" + current!.version, undefined, "DELETE"),false);
  });
  channel?.addEventListener("message", event => {
    if (owner && event.data?.id === owner && Number(event.data.version) > (current?.version ?? 0)) void refresh();
  });
  window.addEventListener("focus", () => { if (owner && Date.now()-lastRefresh>3000) void refresh(); });
  return {
    show(accountEmail: string, accountId?: number, profile?: AccountProfile) {
      generation++;
      owner = accountId;
      email = accountEmail;
      busy = dirty = false;
      clearPreview();
      status.textContent = "";
      paint(profile?.id===owner?profile:undefined,true);
      if (owner && !profile) void refresh();
    },
    open() { if (Date.now()-lastRefresh>3000) void refresh(); },
    clear() {
      generation++;
      owner = undefined;
      email = "";
      busy = dirty = false;
      clearPreview();
      paint(undefined,true);
      headerAvatar.textContent = profileAvatar.textContent = status.textContent = "";
    },
  };
}
