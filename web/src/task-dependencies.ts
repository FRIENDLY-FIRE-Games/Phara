import type { Request } from "./library.js";
import { withIcon } from "./ui-icon.js";
import { setupTaskPicker, taskReferenceLabel, type RelatedTask, type TaskReference } from "./task-hierarchy.js";

export type DependencyDirection = "blocks" | "blockedBy";
export type TaskDependencyChange = TaskReference & { direction: DependencyDirection; linked: boolean };
export type TaskDependencies = { id: number; blockers: RelatedTask[]; dependents: RelatedTask[] };

export function setupTaskDependencies(
  api: Request,
  openCard: (id: number) => void,
  change: (taskId: number, direction: DependencyDirection, linked: boolean) => void,
) {
  const section = document.querySelector<HTMLElement>("#task-dependencies")!;
  const warning = document.querySelector<HTMLElement>("#task-blocker-warning")!;
  const blockers = document.querySelector<HTMLElement>("#task-blockers")!;
  const dependents = document.querySelector<HTMLElement>("#task-dependents")!;
  const feedback = document.querySelector<HTMLElement>("#task-dependency-message")!;
  const form = document.querySelector<HTMLFormElement>("#task-dependency-form")!;
  const direction = form.querySelector<HTMLSelectElement>('[name="direction"]')!;
  const submit = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  const picker = setupTaskPicker(form, api);
  let pickerRoute: string | undefined;

  function renderGroup(group: HTMLElement, items: RelatedTask[], direction: DependencyDirection, writable: boolean) {
    group.hidden = items.length === 0;
    group.querySelector("ul")!.replaceChildren(...items.map(item => {
      const row = document.createElement("li");
      const open = document.createElement("button");
      open.type = "button";
      open.className = "button-quiet";
      open.textContent = `${taskReferenceLabel(item)} · ${item.status}`;
      open.addEventListener("click", () => openCard(item.id));
      row.append(open);
      if (writable) {
        const remove = document.createElement("button");
        remove.type = "button";
        remove.className = "icon-button icon-button-danger";
        remove.title = "Убрать связь";
        withIcon(remove, "unlink");
        remove.setAttribute("aria-label", `Убрать зависимость с карточкой «${item.number} ${item.title}»`);
        remove.addEventListener("click", () => change(item.id, direction, false));
        row.append(remove);
      }
      return row;
    }));
  }

  form.addEventListener("submit", event => {
    event.preventDefault();
    const id = picker.value();
    if (id > 0) change(id, direction.value as DependencyDirection, true);
  });

  return {
    controls: [direction, submit, ...picker.controls],
    feedback,
    render(route: string | undefined, card: TaskDependencies | undefined, writable: boolean) {
      const incoming = card?.blockers ?? [];
      const outgoing = card?.dependents ?? [];
      const unfinished = incoming.filter(item => !item.completed);
      warning.hidden = unfinished.length === 0;
      warning.textContent = unfinished.length > 0
        ? `Незавершённые блокирующие карточки: ${unfinished.map(item => item.number).join(", ")}`
        : "";
      renderGroup(blockers, incoming, "blockedBy", writable);
      renderGroup(dependents, outgoing, "blocks", writable);
      form.hidden = !writable;
      section.hidden = !card || (blockers.hidden && dependents.hidden && form.hidden && !feedback.textContent);
      const nextRoute = writable && route && card ? `${route}/dependency-targets?exclude=${card.id}` : undefined;
      if (nextRoute !== pickerRoute) {
        pickerRoute = nextRoute;
        form.reset();
        picker.panel.open = false;
        picker.configure(pickerRoute, "Выберите карточку", true);
      }
    },
  };
}
