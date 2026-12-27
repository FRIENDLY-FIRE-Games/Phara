type Platform = "windows" | "android";
type NativeInfo = { platform: Platform; version: string; build: number };
type Release = NativeInfo & { downloadPath: string };
type InstallResult = { status: "started" | "cancelled" | "permission" };
const progressLabels = {
  checking: "Проверяем доступное обновление…",
  confirming: "Ожидаем подтверждения установки…",
  downloading: "Скачиваем обновление…",
  retrying: "Связь прервалась. Восстанавливаем загрузку…",
  verifying: "Проверяем целостность и подпись пакета…",
  caching: "Сохраняем проверенный пакет для следующего обновления…",
  ready: "Пакет проверен. Всё готово к установке.",
  installing: "Запускаем системный установщик…",
} as const;
type Stage = keyof typeof progressLabels;
type InstallProgress = { stage: Stage; received?: number; total?: number; mode?: "full" | "delta"; fallback?: string; cache?: "saved" | "unavailable" };
export function progressEvent(value: unknown): value is InstallProgress {
  if (!value || typeof value !== "object") return false;
  const stage = (value as InstallProgress).stage;
  return typeof stage === "string" && Object.prototype.hasOwnProperty.call(progressLabels,stage);
}
function byteLabel(value: number) {
  if (value >= 1_000_000) return `${(value / 1_000_000).toLocaleString("ru",{maximumFractionDigits:1})} МБ`;
  if (value >= 1_000) return `${(value / 1_000).toLocaleString("ru",{maximumFractionDigits:1})} КБ`;
  return `${value} Б`;
}
type NativeBridge = {
  getInfo(): Promise<NativeInfo>;
  install(version: string, onProgress?: (progress: unknown) => void): Promise<InstallResult>;
  restoreCache?(): Promise<{status:string}>;
};
type AndroidBridge = { postMessage(message: string): void; onmessage?: (event: MessageEvent<string>) => void };
type API = <T>(route: string) => Promise<T>;

function bridge(): NativeBridge | undefined {
  const native = window as Window & { pharaNative?: NativeBridge; pharaAndroid?: AndroidBridge };
  if (native.pharaNative) return native.pharaNative;
  const android = native.pharaAndroid;
  if (!android) return;
  const pending = new Map<string, { resolve(value: unknown): void; reject(error: Error): void; timer: number; onProgress?: (progress: unknown) => void; refreshTimeout(): void }>();
  android.onmessage = event => {
    try {
      const response = JSON.parse(event.data) as { id: string; result?: unknown; error?: string; progress?: unknown };
      const entry = pending.get(response.id);
      if (!entry) return;
      if (response.progress !== undefined) {
        if (progressEvent(response.progress)) {
          entry.refreshTimeout();
          entry.onProgress?.(response.progress);
        }
        return; // A progress update is not the final install response.
      }
      pending.delete(response.id);
      window.clearTimeout(entry.timer);
      if (response.error) entry.reject(new Error(response.error));
      else entry.resolve(response.result);
    } catch { /* An invalid response cannot launch an installation. */ }
  };
  function call<T>(action: string, version?: string, onProgress?: (progress: unknown) => void): Promise<T> {
    return new Promise((resolve, reject) => {
      const id = crypto.randomUUID();
      const timeout = () => window.setTimeout(() => { pending.delete(id); reject(new Error("timeout")); }, action === "install" ? 600_000 : 5_000);
      const entry = {
        resolve: (value: unknown) => resolve(value as T), reject, timer: timeout(), onProgress,
        refreshTimeout() { window.clearTimeout(entry.timer); entry.timer = timeout(); },
      };
      pending.set(id,entry);
      android!.postMessage(JSON.stringify({ id, action, version, progress: Boolean(onProgress) }));
    });
  }
  return { getInfo: () => call<NativeInfo>("info"), install: (version,onProgress) => call<InstallResult>("install", version,onProgress) };
}

export function validRelease(raw: unknown, platform: Platform): raw is Release {
  if(!raw||typeof raw!=="object")return false;const value=raw as Release;
  return value.platform === platform && Number.isSafeInteger(value.build) && value.build > 0 &&
    value.version === `1.0.${value.build}` &&
    value.downloadPath === `/api/client-releases/${platform}/${value.version}/download`;
}

export function setupClientUpdates(api: API, canInstall: () => Promise<boolean>, blockedMessage="Сначала сохраните изменения и завершите редактирование.") {
  const native = bridge();
  const panel = document.querySelector<HTMLElement>("#client-updates")!;
  const status = document.querySelector<HTMLElement>("#client-update-status")!;
  const checkButton = document.querySelector<HTMLButtonElement>("#client-check-updates")!;
  const restoreButton = document.querySelector<HTMLButtonElement>("#client-restore-cache");
  const restoreHelp = document.querySelector<HTMLElement>("#client-restore-help");
  const settingsInstall = document.querySelector<HTMLButtonElement>("#client-install-update")!;
  const installers = document.querySelector<HTMLElement>("#client-installers")!;
  const notice = document.querySelector<HTMLElement>("#client-update-notice")!;
  const noticeVersion = document.querySelector<HTMLElement>("#client-update-versions")!;
  const noticeStatus = document.querySelector<HTMLElement>("#client-update-notice-status")!;
  const noticeInstall = document.querySelector<HTMLButtonElement>("#client-update-now")!;
  const later = document.querySelector<HTMLButtonElement>("#client-update-later")!;
  const meters = ["#client-update-progress", "#client-update-notice-progress"].map(selector => {
    const container = document.querySelector<HTMLElement>(selector)!;
    return {container, meter: container.querySelector<HTMLProgressElement>("progress")!, label: container.querySelector<HTMLElement>("span")!};
  });
  let active = false;let accountId:number|undefined;
  let generation = 0;
  let checking = false;
  let installing = false;
  let restoring = false;
  let timer: number | undefined;
  let info: NativeInfo | undefined;
  let release: Release | undefined;
  let dismissed = "";
  let showFailure = false;
  let attempt = 0;
  let progressStage: Stage | undefined;

  function setStatus(message: string) {
    if (status.textContent !== message) status.textContent = message;
    if (noticeStatus.textContent !== message) noticeStatus.textContent = message;
  }
  function showProgress(progress: InstallProgress) {
    progressStage = progress.stage;
    const reasons: Record<string,string> = {"cache-missing":"нет сохранённого пакета","cache-invalid":"кэш не прошёл проверку","cache-unavailable":"кэш недоступен","map-missing":"нет карты обновления","map-invalid":"карта не прошла проверку","insufficient-reuse":"недостаточно совпадений","range-failed":"не удалось скачать части","delta-failed":"частичное обновление недоступно"};
    const mode = progress.mode === "delta" ? "Частичное обновление" : progress.mode === "full" ? "Полное обновление" : "";
    const reason = progress.mode === "full" && typeof progress.fallback === "string" && Object.hasOwn(reasons,progress.fallback) ? ` (${reasons[progress.fallback]})` : "";
    const cache = progress.cache === "saved" ? " Пакет сохранён для следующего обновления." : progress.cache === "unavailable" ? " Пакет не сохранён: следующее обновление может быть полным." : "";
    setStatus(`${mode ? mode + reason + ". " : ""}${progressLabels[progress.stage]}${cache}`);
    const {received,total} = progress;
    const determinate = (progress.stage === "downloading" || progress.stage === "retrying") && typeof received === "number" && typeof total === "number" &&
      Number.isSafeInteger(received) && Number.isSafeInteger(total) && total > 0 && received >= 0 && received <= total;
    for (const {container,meter,label} of meters) {
      container.hidden = false;
      if (determinate) {
        meter.max = total;
        meter.value = received;
        const percent = Math.floor(received / total * 100);
        label.textContent = `${percent}% · ${byteLabel(received)} / ${byteLabel(total)}${mode ? " по сети" : ""}`;
        meter.setAttribute("aria-valuetext",label.textContent);
      } else {
        meter.removeAttribute("value");
        meter.removeAttribute("aria-valuetext");
        label.textContent = "";
      }
    }
  }
  function clearProgress() {
    progressStage = undefined;
    for (const {container,meter,label} of meters) {
      container.hidden = true;
      meter.removeAttribute("value");
      meter.removeAttribute("aria-valuetext");
      label.textContent = "";
    }
  }

  function dismissalKey() { return `phara-update-later:${info?.platform ?? ""}:${info?.version ?? ""}`; }
  function isDismissed(version: string) {
    if (dismissed === version) return true;
    try { return localStorage.getItem(dismissalKey()) === version; } catch { return false; }
  }
  function render() {
    panel.hidden = !active;
    checkButton.hidden = !native;
    checkButton.disabled = checking || installing || restoring;
    if (restoreButton) { restoreButton.hidden = !native?.restoreCache || info?.platform !== "windows"; restoreButton.disabled = installing || restoring || checking; }
    if (restoreHelp) restoreHelp.hidden = !native?.restoreCache || info?.platform !== "windows";
    installers.hidden = Boolean(native);
    const available = active && info && release && release.build > info.build;
    settingsInstall.hidden = !native || !available;
    settingsInstall.disabled = checking || installing || restoring;
    noticeInstall.disabled = checking || installing || restoring;
    later.disabled = installing;
    notice.hidden = !available || (!installing && !showFailure && isDismissed(release!.version));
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
    if (!active || checking || installing || restoring) return;
    checking = true;
    render();
    const run = generation;
    try {
      if (native) {
        const current = await native.getInfo();
        if (!Number.isInteger(current.build) || !["windows", "android"].includes(current.platform)) throw new Error("invalid-client-version");
        if (!active || generation !== run) return;
        info = current;
        const latest = await getRelease(current.platform);
        if (!active || generation !== run) return;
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
    if (!active || !native || !info || !release || release.build <= info.build || checking || installing || restoring) return;
    installing = true;
    const run = generation;
    const version = release.version;
    const currentAttempt = ++attempt;
    showFailure = false;
    // Older clients cannot send progress yet. Keep the indicator indeterminate
    // until the native bridge reports actual received bytes and a signed size.
    showProgress({stage:"checking"});
    setStatus(`Подготавливаем обновление ${version}…`);
    render();
    try {
      const allowed = await canInstall();
      if (!active || generation !== run) return;
      if (!allowed) {
        setStatus(blockedMessage);
        return;
      }
      const result = await native.install(version, progress => {
        if (active && generation === run && installing && currentAttempt === attempt && progressEvent(progress)) showProgress(progress);
      });
      if (!active || generation !== run) return;
      if (!["started","permission","cancelled"].includes(result?.status)) throw new Error("invalid-install-result");
      setStatus(result.status === "started" ? "Установщик открыт. Следуйте его указаниям."
        : result.status === "permission" ? "Разрешите установку приложений из Phara и повторите обновление."
        : "Обновление отложено.");
      if (result.status === "started") dismissed = version;
    } catch (error) {
      if (active && generation === run) {
        showFailure = true;
        const code = error instanceof Error ? error.message : "";
        setStatus(code.includes("session-expired") ? "Войдите в аккаунт снова, чтобы обновить приложение."
          : code.includes("release-unavailable") ? "Версия обновления больше недоступна. Проверьте обновления ещё раз."
          : code.includes("download-retries-exhausted") ? "Соединение прерывалось, повторные попытки загрузки исчерпаны. Проверьте подключение и повторите."
          : code.includes("download-timeout") ? "Превышено время загрузки. Повторите при стабильном подключении."
          : progressStage === "verifying" || /invalid-(?:package|size|download-range|download-encoding|signature)/.test(code) ? "Не удалось проверить пакет обновления. Установка не запущена. Попробуйте ещё раз."
          : progressStage === "downloading" || progressStage === "retrying" ? "Не удалось загрузить обновление. Проверьте подключение и повторите."
          : progressStage === "ready" || progressStage === "installing" ? "Не удалось запустить установщик. Попробуйте ещё раз."
          : "Не удалось установить обновление. Проверьте подключение и повторите.");
      }
    } finally {
      if (generation === run) {
        installing = false;
        clearProgress();
        render();
      }
    }
  }
  async function restoreCache() {
    if (!active || !native?.restoreCache || info?.platform !== "windows" || checking || installing || restoring) return;
    restoring = true;
    const run = generation;
    render();
    try {
      const result = await native.restoreCache();
      if (!active || generation !== run) return;
      if (result.status === "saved") status.textContent = "\u041a\u0435\u0448 \u0432\u043e\u0441\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d. \u0422\u0435\u043f\u0435\u0440\u044c Phara \u0441\u043c\u043e\u0436\u0435\u0442 \u0438\u0441\u043f\u043e\u043b\u044c\u0437\u043e\u0432\u0430\u0442\u044c \u0435\u0433\u043e \u0434\u043b\u044f \u0447\u0430\u0441\u0442\u0438\u0447\u043d\u043e\u0433\u043e \u043e\u0431\u043d\u043e\u0432\u043b\u0435\u043d\u0438\u044f.";
      else if (result.status === "session-expired") status.textContent = "\u0412\u043e\u0439\u0434\u0438\u0442\u0435 \u0432 \u0430\u043a\u043a\u0430\u0443\u043d\u0442 \u0441\u043d\u043e\u0432\u0430.";
      else if (result.status !== "cancelled") throw new Error("restore-failed");
    } catch {
      if (active && generation === run) status.textContent = "\u041a\u0435\u0448 \u043d\u0435 \u0432\u043e\u0441\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d. \u0412\u044b\u0431\u0435\u0440\u0438\u0442\u0435 Phara-Setup.exe \u0438 latest.json \u043e\u0442 \u0443\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d\u043d\u043e\u0439 \u0432\u0435\u0440\u0441\u0438\u0438.";
    } finally { if (generation === run) { restoring = false; render(); } }
  }
  restoreButton?.addEventListener("click", () => void restoreCache());
  checkButton.addEventListener("click", () => void check());
  settingsInstall.addEventListener("click", () => void install());
  noticeInstall.addEventListener("click", () => void install());
  later.addEventListener("click", () => {
    if (!release || installing) return;
    dismissed = release.version;
    showFailure = false;
    try { localStorage.setItem(dismissalKey(), release.version); } catch { /* The current session still remembers. */ }
    render();
  });
  return {
    setAccount(value?: number) {
      const next=Number.isSafeInteger(value)&&value!>0?value:undefined;if(accountId===next)return;accountId=next;
      active = next!==undefined;
      generation++;
      checking = installing = restoring = false;
      checkButton.disabled = false;
      window.clearInterval(timer);
      release = info = undefined;
      dismissed = "";
      showFailure = false;
      clearProgress();
      installers.replaceChildren();
      noticeVersion.textContent = noticeStatus.textContent = status.textContent = "";
      render();
      if (active && native) {
        void check();
        timer = window.setInterval(() => void check(), 30 * 60 * 1000);
      }
    },
    openSettings() { if (active) void check(); },
  };
}
