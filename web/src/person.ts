export type PersonRef = { id: number; handle: string; displayName: string; avatarUrl?: string; avatarRevision: number };
export type AccountProfile = PersonRef & { email: string; version: number };

export function personLabel(person?: PersonRef | null, fallback = "Пользователь недоступен") {
  return person?.displayName || (person?.handle ? "@" + person.handle : fallback);
}

export function paintPersonAvatar(element: HTMLElement, person?: PersonRef | null, fallback?: string) {
  const name = personLabel(person, fallback);
  const initials = [...name.trim()].filter(char => /[\p{L}\p{N}]/u.test(char)).slice(0, 1).join("").toUpperCase() || "?";
  element.textContent = initials;
  // Only authenticated paths produced by the server, no user-controlled remote URL.
  if (person?.avatarUrl && /^\/api\/(?:auth\/profile|spaces\/\d+\/people\/\d+)\/avatar\?rev=\d+$/.test(person.avatarUrl)) {
    const image = document.createElement("img");
    image.alt = "";
    image.loading = "lazy";
    image.decoding = "async";
    image.addEventListener("error", () => { if (element.contains(image)) element.textContent = initials; });
    element.replaceChildren(image);
    image.src = person.avatarUrl;
  }
}
export function personAvatar(person?: PersonRef | null, fallback?: string) {
  const element = document.createElement("span");
  element.className = "person-avatar";
  element.setAttribute("aria-hidden", "true");
  paintPersonAvatar(element, person, fallback);
  return element;
}
