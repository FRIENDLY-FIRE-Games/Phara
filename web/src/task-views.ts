import type { TaskFieldFilter } from "./task-field-filters.js";

export type TaskColumn = "status" | "assignee";
export type TaskViewSettings = {
  layout: "table" | "board";
  completion: "" | "open" | "completed";
  mine: "" | "assigned" | "created" | "watching";
  unassigned: boolean;
  archived: boolean;
  hiddenColumns: TaskColumn[];
  fieldFilters: TaskFieldFilter[];
};
export type TaskView = { id: number; version: number; name: string; shared: boolean; settings: TaskViewSettings };
export type TaskViewCatalog = { views: TaskView[]; selectedId: number; defaultId: number; canManage: boolean; canRead: boolean };
export const standardTaskView: TaskViewSettings = {
  layout: "table", completion: "", mine: "", unassigned: false, archived: false, hiddenColumns: [], fieldFilters: [],
};
export type TaskViewAction =
  | { kind: "select" | "default"; id: number }
  | { kind: "create"; name: string; shared: boolean }
  | { kind: "update"; view: TaskView; name: string }
  | { kind: "delete"; view: TaskView };

export function setupTaskViews(action: (change: TaskViewAction) => void, changeColumns: (columns: TaskColumn[]) => void) {
  const section = document.querySelector<HTMLElement>("#task-views")!;
  const details = document.querySelector<HTMLDetailsElement>("#task-view-settings")!;
  const select = document.querySelector<HTMLSelectElement>("#task-view-select")!;
  const message = document.querySelector<HTMLElement>("#task-view-message")!;
  const create = document.querySelector<HTMLFormElement>("#task-view-create")!;
  const edit = document.querySelector<HTMLFormElement>("#task-view-edit")!;
  const createName = create.querySelector<HTMLInputElement>('[name="name"]')!;
  const editName = edit.querySelector<HTMLInputElement>('[name="name"]')!;
  const scope = create.querySelector<HTMLSelectElement>('[name="scope"]')!;
  const scopeField = document.querySelector<HTMLElement>("#task-view-scope-field")!;
  const remove = document.querySelector<HTMLButtonElement>("#task-view-delete")!;
  const makeDefault = document.querySelector<HTMLButtonElement>("#task-view-default")!;
  const columns = Array.from(document.querySelectorAll<HTMLInputElement>("#task-view-columns input"));
  const controls = [select, createName, scope, editName, remove, makeDefault, ...columns,
    ...[create, edit].map(form => form.querySelector<HTMLButtonElement>("button")!)];
  let selected: TaskView | undefined;
  let rendered: TaskViewCatalog | undefined;

  select.addEventListener("change", () => action({ kind: "select", id: Number(select.value) }));
  makeDefault.addEventListener("click", () => action({ kind: "default", id: Number(select.value) }));
  remove.addEventListener("click", () => {
    if (selected && window.confirm(`Удалить вид «${selected.name}»?`)) action({ kind: "delete", view: selected });
  });
  create.addEventListener("submit", event => {
    event.preventDefault();
    action({ kind: "create", name: createName.value.trim(), shared: scope.value === "shared" });
  });
  edit.addEventListener("submit", event => {
    event.preventDefault();
    if (selected) action({ kind: "update", view: selected, name: editName.value.trim() });
  });
  for (const column of columns) {
    column.addEventListener("change", () => changeColumns(columns.filter(input => !input.checked).map(input => input.value as TaskColumn)));
  }

  return {
    controls,
    message,
    clearNewName() { createName.value = ""; },
    render(catalog: TaskViewCatalog | undefined, hiddenColumns: TaskColumn[]) {
      section.hidden = !catalog;
      if (!catalog) {
        details.open = false;
        if (rendered) create.reset();
      }
      const current = catalog?.views.find(view => view.id === catalog.selectedId);
      if (catalog !== rendered) {
        const standard = catalog?.defaultId === 0 ? "Стандартный вид · по умолчанию" : "Стандартный вид";
        const group = (shared: boolean, label: string) => {
          const options = (catalog?.views ?? []).filter(view => view.shared === shared);
          const group = document.createElement("optgroup");
          group.label = label;
          group.append(...options.map(view => new Option(
            view.id === catalog?.defaultId ? `${view.name} · по умолчанию` : view.name, String(view.id),
          )));
          return options.length > 0 ? [group] : [];
        };
        select.replaceChildren(new Option(standard, "0"), ...group(true, "Общие"), ...group(false, "Личные"));
        rendered = catalog;
      }
      select.value = String(catalog?.selectedId ?? 0);
      if (selected?.id !== current?.id || selected?.version !== current?.version) editName.value = current?.name ?? "";
      selected = current;
      const editable = Boolean(current && (!current.shared || catalog?.canManage));
      edit.hidden = !editable;
      remove.hidden = !editable;
      scopeField.hidden = !catalog?.canRead || !catalog.canManage;
      if (scopeField.hidden) scope.value = catalog?.canRead ? "personal" : "shared";
      makeDefault.hidden = !catalog?.canManage || Boolean(current && !current.shared) || catalog.selectedId === catalog.defaultId;
      for (const column of columns) column.checked = !hiddenColumns.includes(column.value as TaskColumn);
    },
  };
}
