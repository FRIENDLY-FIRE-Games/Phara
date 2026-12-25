type Platform = "windows" | "android";
type NativeInfo = { platform: Platform; version: string; build: number };
type Release = NativeInfo & { downloadPath: string };
type InstallResult = { status: "started" | "cancelled" | "permission" };
type NativeBridge = {
  getInfo(): Promise<NativeInfo>;
  install(version: string): Promise<InstallResult>;
};
type AndroidBridge = { postMessage(message: string): void; onmessage?: (event: MessageEvent<string>) => void };
type API = <T>(route: string) => Promise<T>;

function bridge(): NativeBridge | undefined {
  const native = window as Window & { pharaNative?: NativeBridge; pharaAndroid?: AndroidBridge };
  if (native.pharaNative) return native.pharaNative;
  const android = native.pharaAndroid;
  if (!android) return;
  const pending = new Map<string, { resolve(value: unknown): void; reject(error: Error): void; timer: number }>();
  android.onmessage = event => {
    try {
      const response = JSON.parse(event.data) as { id: string; result?: unknown; error?: string };
      const entry = pending.get(response.id);
      if (!entry) return;
      pending.delete(response.id);
      window.clearTimeout(entry.timer);
      if (response.error) entry.reject(new Error(response.error));
      else entry.resolve(response.result);
    } catch { /* An invalid response cannot launch an installation. */ }
  };
  function call<T>(action: string, version?: string): Promise<T> {
    return new Promise((resolve, reject) => {
      const id = crypto.randomUUID();
      const timer = window.setTimeout(() => { pending.delete(id); reject(new Error("timeout")); }, action === "install" ? 600_000 : 5_000);
      pending.set(id, { resolve: value => resolve(value as T), reject, timer });
      android!.postMessage(JSON.stringify({ id, action, version }));
    });
  }
  return { getInfo: () => call<NativeInfo>("info"), install: version => call<InstallResult>("install", version) };
}

function validRelease(value: Release, platform: Platform) {
  return value.platform === platform && Number.isInteger(value.build) && value.build > 0 &&
    value.version === `1.0.${value.build}` &&
    value.downloadPath === `/api/client-releases/${platform}/${value.version}/download`;
}

export function setupClientUpdates(api: API, canInstall: () => Promise<boolean>) {
  const native = bridge();
  const panel = document.querySelector<HTMLElement>("#client-updates")!;
  const status = document.querySelector<HTMLElement>("#client-update-status")!;
  const checkButton = document.querySelector<HTMLButtonElement>("#client-check-updates")!;
  const settingsInstall = document.querySelector<HTMLButtonElement>("#client-install-update")!;
  const installers = document.querySelector<HTMLElement>("#client-installers")!;
  const notice = document.querySelector<HTMLElement>("#client-update-notice")!;
  const noticeVersion = document.querySelector<HTMLElement>("#client-update-versions")!;
  const noticeStatus = document.querySelector<HTMLElement>("#client-update-notice-status")!;
  const noticeInstall = document.querySelector<HTMLButtonElement>("#client-update-now")!;
  const later = document.querySelector<HTMLButtonElement>("#client-update-later")!;
  let active = false;
  let generation = 0;
  let checking = false;
  let installing = false;
  let timer: number | undefined;
  let info: NativeInfo | undefined;
  let release: Release | undefined;
  let dismissed = "";

  function dismissalKey() { return `phara-update-later:${info?.platform ?? ""}:${info?.version ?? ""}`; }
  function isDismissed(version: string) {
    if (dismissed === version) return true;
    try { return localStorage.getItem(dismissalKey()) === version; } catch { return false; }
  }
  function render() {
    panel.hidden = !active;
    checkButton.hidden = !native;
    installers.hidden = Boolean(native);
    const available = active && info && release && release.build > info.build;
    settingsInstall.hidden = !native || !available;
    settingsInstall.disabled = installing;
    noticeInstall.disabled = installing;
    later.disabled = installing;
    notice.hidden = !available || isDismissed(release!.version);
    if (available) noticeVersion.textContent = `${info!.version} → ${release!.version}`;
  }
  async function getRelease(platform: Platform) {
    try {
      const result = await api<Release>(`/api/client-releases/${platform}`);
      return validRelease(result, platform) ? result : undefined;
    } catch (error) {
      if ((error as {status?: number})?.status === 404) return undefined;
      throw error;
    }
  }
  async function check() {
    if (!active || checking || installing) return;
    checking = true;
    checkButton.disabled = true;
    const run = generation;
    try {
      if (native) {
        const current = await native.getInfo();
        if (!Number.isInteger(current.build) || !["windows", "android"].includes(current.platform)) throw new Error("invalid-client-version");
        const latest = await getRelease(current.platform);
        if (!active || generation !== run) return;
        info = current;
        release = latest;
        status.textContent = latest && latest.build > current.build
          ? `Версия ${current.version}. Доступно обновление до ${latest.version}.`
          : latest ? `Версия ${current.version}. Обновлений нет.` : `Версия ${current.version}. Релизы пока недоступны.`;
      } else {
        const releases = await Promise.all([getRelease("windows"), getRelease("android")]);
        if (!active || generation !== run) return;
        installers.replaceChildren(...releases.filter((item): item is Release => Boolean(item)).map(item => {
          const link = document.createElement("a");
          link.href = item.downloadPath;
          link.textContent = `${item.platform === "windows" ? "Windows" : "Android"} · ${item.version}`;
          link.download = "";
          return link;
        }));
        status.textContent = releases.some(Boolean) ? "Скачайте приложение для своего устройства." : "Установщики пока не опубликованы.";
      }
    } catch {
      if (active && generation === run) status.textContent = "Не удалось проверить обновления. Попробуйте позже.";
    } finally {
      if (generation === run) {
        checking = false;
        checkButton.disabled = false;
        render();
      }
    }
  }
  async function install() {
    if (!active || !native || !info || !release || release.build <= info.build || installing) return;
    installing = true;
    const run = generation;
    const version = release.version;
    noticeStatus.textContent = status.textContent = `Проверяем и загружаем версию ${version}…`;
    render();
    try {
      if (!await canInstall()) {
        noticeStatus.textContent = status.textContent = "Сначала сохраните изменения в документе.";
        return;
      }
      if (!active || generation !== run) return;
      const result = await native.install(version);
      if (!active || generation !== run) return;
      noticeStatus.textContent = status.textContent = result.status === "started" ? "Следуйте указаниям установщика."
        : result.status === "permission" ? "Разрешите установку приложений из Phara и повторите обновление."
        : "Обновление отложено.";
      if (result.status === "started") dismissed = version;
    } catch {
      if (active && generation === run) noticeStatus.textContent = status.textContent = "Не удалось установить обновление. Проверьте подключение и повторите.";
    } finally {
      if (generation === run) {
        installing = false;
        render();
      }
    }
  }
  checkButton.addEventListener("click", () => void check());
  settingsInstall.addEventListener("click", () => void install());
  noticeInstall.addEventListener("click", () => void install());
  later.addEventListener("click", () => {
    if (!release || installing) return;
    dismissed = release.version;
    try { localStorage.setItem(dismissalKey(), release.version); } catch { /* The current session still remembers. */ }
    render();
  });
  return {
    setSignedIn(value: boolean) {
      if (active === value) return;
      active = value;
      generation++;
      checking = installing = false;
      checkButton.disabled = false;
      window.clearInterval(timer);
      release = info = undefined;
      dismissed = "";
      installers.replaceChildren();
      noticeStatus.textContent = status.textContent = "";
      render();
      if (active && native) {
        void check();
        timer = window.setInterval(() => void check(), 30 * 60 * 1000);
      }
    },
    openSettings() { if (active) void check(); },
  };
}
