import type { Request } from "./library-request.js";

export type TaskKind = "task" | "epic" | "subtask";
export type TaskReference = { id: number; number: string; title: string; archived?: boolean };
export type RelatedTask = TaskReference & { status: string; completed: boolean };
export type TaskParentChange = { from: TaskReference | null; to: TaskReference | null };

export function taskReferenceLabel(card: TaskReference) {
  return `${card.number} ${card.title}${card.archived ? " · В архиве" : ""}`;
}

export function setupTaskPicker(form: HTMLFormElement, api: Request) {
  const panel = form.querySelector<HTMLDetailsElement>(".task-picker")!;
  const query = panel.querySelector<HTMLInputElement>("input")!;
  const search = panel.querySelector<HTMLButtonElement>('button[type="button"]')!;
  const select = panel.querySelector<HTMLSelectElement>("[data-task-target]")!;
  const status = panel.querySelector<HTMLElement>('[role="status"]')!;
  let route: string | undefined;
  let placeholder = "";
  let request = 0;

  function setOptions(cards: TaskReference[], selected?: HTMLOptionElement) {
    const options = cards.map(card => new Option(taskReferenceLabel(card), String(card.id)));
    if (selected?.value && !options.some(parent => parent.value === selected.value)) options.unshift(selected);
    select.replaceChildren(new Option(placeholder, ""), ...options);
    select.value = selected?.value ?? "";
  }

  async function load() {
    if (!route || search.disabled) return;
    const current = ++request;
    status.textContent = "Ищем карточки…";
    try {
      const target = new URL(route, location.origin);
      target.searchParams.set("q", query.value.trim());
      const cards = await api<TaskReference[]>(target.pathname + target.search);
      if (current !== request) return;
      setOptions(cards, select.selectedOptions[0]);
      status.textContent = cards.length > 0 ? "" : "Подходящих карточек нет.";
    } catch {
      if (current === request) status.textContent = "Не удалось загрузить список карточек.";
    }
  }

  search.addEventListener("click", () => void load());
  select.addEventListener("invalid", () => { panel.open = true; });
  query.addEventListener("keydown", event => {
    if (event.key !== "Enter") return;
    event.preventDefault();
    void load();
  });

  return {
    panel,
    controls: [query, search, select],
    value: () => Number(select.value),
    configure(nextRoute: string | undefined, emptyLabel: string, required: boolean, selection?: TaskReference | null) {
      request++;
      route = nextRoute;
      placeholder = emptyLabel;
      panel.hidden = !route;
      select.required = Boolean(route && required);
      query.value = "";
      status.textContent = "";
      setOptions([], selection ? new Option(taskReferenceLabel(selection), String(selection.id)) : undefined);
    },
  };
}

export function setupTaskParentPicker(form: HTMLFormElement, api: Request) {
  const picker = setupTaskPicker(form, api);
  return {
    ...picker,
    configure(route: string | undefined, kind: TaskKind, parent?: TaskReference | null) {
      picker.configure(route && kind !== "epic" ? `${route}/parents?kind=${kind}` : undefined,
        kind === "subtask" ? "Выберите задачу" : "Без эпика", kind === "subtask", parent);
    },
  };
}
