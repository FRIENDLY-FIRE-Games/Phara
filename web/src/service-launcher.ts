// A local, closed registry: service IDs are presentation/routing metadata,
// never authorization or arbitrary URL destinations.
export type ServiceId = "workspace" | "messenger";
export type ServiceSurface = "launcher" | "workspace";
type Descriptor = { id: ServiceId; title: string; icon: string; available: boolean };
const services: readonly Descriptor[] = [
  { id: "workspace", title: "Пространство команды", icon: "M3 5h18v14H3z M3 9h18 M9 9v10 M12 12h6 M12 15h4", available: true },
  { id: "messenger", title: "Корпоративный мессенджер", icon: "M3 4h18v13H9l-6 4z M7 9h10 M7 13h7", available: false },
];
export function launcherRequested(search = location.search): boolean {
  const query = new URLSearchParams(search);
  return query.get("service") === "launcher" && !query.has("space") && !query.has("document");
}
export function writeServiceRoute(url: URL, surface: ServiceSurface): void {
  if (surface === "launcher") {
    url.searchParams.set("service", "launcher");
    for (const key of ["space", "document", "mention", "version", "revision", "nativeTab"]) url.searchParams.delete(key);
  } else url.searchParams.delete("service");
}
// Ignore unknown, malformed or duplicate descriptors; never follow a registry-supplied URL.
export function messengerAvailability(value: unknown): "available" | "disabled" | "unavailable" {
  const registry = value as {services?: unknown} | null;
  if (!Array.isArray(registry?.services)) return "unavailable";
  const matches = registry.services.filter(service => service?.id === "messenger");
  if (matches.length !== 1) return "unavailable";
  const service = matches[0];
  if (service.enabled === false && service.availability === "disabled") return "disabled";
  return service.enabled === true && service.availability === "available" && service.route === "/messenger/" &&
    Array.isArray(service.capabilities) && service.capabilities.includes("platform-session-v1") && service.capabilities.includes("webhook-v1")
    ? "available" : "unavailable";
}
export function messengerRoute(search: string, native: boolean): string {
  const tab = native ? new URLSearchParams(search).get("nativeInstance") : null;
  return "/messenger/" + (tab && /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(tab) ? "?nativeInstance=" + tab : "");
}
export function setupServiceLauncher(openWorkspace: () => void, loadRegistry: () => Promise<unknown>, active: () => boolean, openMessenger: () => void) {
  let messenger!: HTMLButtonElement, status!: HTMLElement;
  let generation = 0, pending = false;
  function display(state: ReturnType<typeof messengerAvailability> | "checking") {
    messenger.disabled = state !== "available";
    status.hidden = state === "available";
    status.textContent = state === "checking" ? "Проверяем доступность…" : state === "disabled" ? "Скоро" : state === "unavailable" ? "Недоступен" : "";
  }
  function clear() { generation++; pending = false; display("unavailable"); }
  async function refresh(open = false) {
    if (!active() || pending) return;
    pending = true;
    const request = ++generation;
    display("checking");
    let state: ReturnType<typeof messengerAvailability> = "unavailable";
    try { state = messengerAvailability(await loadRegistry()); } catch { /* The workspace remains usable. */ }
    if (request !== generation) return;
    pending = false;
    if (!active()) { clear(); return; }
    display(state);
    if (open && state === "available") openMessenger();
  }
  const list = document.querySelector<HTMLElement>("#service-tiles")!;
  for (const service of services) {
    const tile = document.createElement("button");
    tile.type = "button"; tile.className = "service-tile"; tile.dataset.service = service.id;
    tile.disabled = !service.available;
    const picture = document.createElement("span"); picture.className = "service-tile-icon";
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24"); svg.setAttribute("aria-hidden", "true"); svg.setAttribute("fill", "none"); svg.setAttribute("stroke", "currentColor");
    svg.setAttribute("stroke-width", "1.5"); svg.setAttribute("stroke-linejoin", "round"); svg.setAttribute("stroke-linecap", "round");
    const path = document.createElementNS(svg.namespaceURI, "path"); path.setAttribute("d", service.icon); svg.append(path); picture.append(svg);
    const title = document.createElement("strong"); title.textContent = service.title; tile.append(picture, title);
    if (service.id === "messenger") {
      messenger = tile;
      status = document.createElement("small"); status.setAttribute("role", "status"); tile.append(status);
      tile.addEventListener("click", () => { if (!tile.disabled) void refresh(true); });
    }
    else if (service.id === "workspace") tile.addEventListener("click", openWorkspace);
    list.append(tile);
  }
  clear();
  return { refresh: () => void refresh(), clear };
}
