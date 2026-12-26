// A local, closed registry: service IDs are presentation/routing metadata,
// never authorization or arbitrary URL destinations. Stage B can provide
// authenticated capabilities; until then only the existing workspace works.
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
export function setupServiceLauncher(openWorkspace: () => void) {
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
    if (!service.available) { const status = document.createElement("small"); status.textContent = "Скоро"; tile.append(status); }
    else if (service.id === "workspace") tile.addEventListener("click", openWorkspace);
    list.append(tile);
  }
}
