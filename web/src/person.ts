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

let pickerSequence = 0;
/** Query a scoped API on a deliberate @ trigger; selection never binds arbitrary text. */
export function setupMentionPicker(
  input: HTMLTextAreaElement | HTMLInputElement,
  lookup: (query: string) => Promise<PersonRef[]>,
  choose: (person: PersonRef, startUTF16: number, endUTF16: number) => void,
) {
  const popup = document.createElement("div");
  popup.className = "person-mention-picker";
  popup.id = "person-mention-picker-" + ++pickerSequence;
  popup.setAttribute("role", "listbox");
  popup.hidden = true;
  input.insertAdjacentElement("afterend", popup);
  input.setAttribute("aria-controls", popup.id);
  input.setAttribute("aria-autocomplete", "list");
  input.setAttribute("aria-expanded", "false");
  let ticket = 0, timer = 0, selected = 0;
  let token: { start: number; end: number } | undefined;
  let results: PersonRef[] = [];
  let selectionQuery = "";
  function clear() {
    window.clearTimeout(timer);
    ticket++;
    popup.hidden = true;
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-activedescendant");
    token = undefined;
    results = [];
  }
  function select(index: number) {
    selected = index;
    [...popup.children].forEach((item, i) => item.setAttribute("aria-selected", String(i === index)));
    input.setAttribute("aria-activedescendant", popup.id + "-" + index);
    popup.children[index]?.scrollIntoView({ block: "nearest" });
  }
  function accept(index: number) {
    const person = results[index], current = token;
    if (!person || !current || input.value.slice(current.start, current.end) !== selectionQuery) { clear(); return; }
    clear();
    choose(person, current.start, current.end);
    input.focus();
  }
  function show(people: PersonRef[]) {
    results = people;
    popup.replaceChildren(...people.map((person, i) => {
      const row = document.createElement("button");
      row.type = "button";
      row.id = popup.id + "-" + i;
      row.setAttribute("role", "option");
      row.tabIndex = -1;
      const label = document.createElement("span"), display = document.createElement("strong"), handle = document.createElement("small");
      display.textContent = personLabel(person);
      handle.textContent = "@" + person.handle;
      label.append(display, handle);
      row.append(personAvatar(person), label);
      row.addEventListener("pointerdown", event => event.preventDefault());
      row.addEventListener("click", () => accept(i));
      return row;
    }));
    popup.hidden = !people.length;
    input.setAttribute("aria-expanded", String(!popup.hidden));
    if (people.length) select(0);
  }
  function refresh() {
    clear();
    if (input.disabled || input.readOnly || input.selectionStart !== input.selectionEnd) return;
    const end = input.selectionStart ?? 0;
    const match = input.value.slice(0, end).match(/(?:^|[\s(\[{])(@[\p{L}\p{N}._-]{0,80})$/u);
    if (!match) return;
    selectionQuery = match[1];
    token = { start: end - selectionQuery.length, end };
    const request = ticket;
    timer = window.setTimeout(async () => {
      try {
        const people = await lookup(selectionQuery.slice(1));
        if (request === ticket && document.activeElement === input && input.isConnected) show(people);
      } catch { if (request === ticket) clear(); }
    }, 140);
  }
  input.addEventListener("input", refresh);
  input.addEventListener("click", clear);
  input.addEventListener("blur", clear);
  input.addEventListener("keydown", event => {
    if (!(event instanceof KeyboardEvent) || popup.hidden) return;
    if (event.key === "Escape") { clear(); event.preventDefault(); event.stopPropagation(); }
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      select((selected + (event.key === "ArrowDown" ? 1 : results.length - 1)) % results.length);
    }
    if (event.key === "Enter" && !event.shiftKey) { event.preventDefault(); accept(selected); }
  });
  return { clear };
}
