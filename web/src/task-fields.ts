import { personLabel,type PersonRef } from "./person.js";
import type { Request } from "./library.js";
import type { TaskKind } from "./task-hierarchy.js";

export type TaskChoice = { id: number; name: string; excluded?: boolean; person?:PersonRef|null };
export const taskChoiceLabel=(choice:TaskChoice,tag=false)=>choice.person?personLabel(choice.person)+(tag?" (@"+choice.person.handle+")":""):choice.name;
export type TaskFieldInput = { id: number; value: string | number[] | null };
export type TaskFieldType = "date" | "text" | "number" | "checkbox" | "list" | "employee";
export const isTaskChoice = (type?: string) => type === "list" || type === "employee";
export type TaskFieldValue = TaskFieldInput & { name: string; required: boolean; position: number; multiple?: boolean; options?: TaskChoice[] };
export type TypedFieldValue = TaskFieldValue & { type: TaskFieldType };
export type TaskField = Omit<TypedFieldValue, "value"> & {
  kind: TaskKind; hidden: boolean; archived: boolean; deadline: boolean; version: number; watch?: boolean;
};
export type TaskFieldChange = { id: number; name: string; from: string | null; to: string | null; reason?: string };

export function taskFieldValue(type: string | undefined, value: string) {
  const trimmed = value.trim();
  return (type === "number" ? trimmed.replace(",", ".") : trimmed) || null;
}

export function taskDateLabel(value: string) {
  const [year, month, day] = value.split("-");
  return [day, month, year].join(".");
}

export function taskCheckboxLabel(value: string) {
  return value === "true" ? "Да" : "Нет";
}

export function taskCheckboxSelect() {
  const input = document.createElement("select");
  input.append(new Option("Не заполнено", ""), new Option("Да", "true"), new Option("Нет", "false"));
  return input;
}

export function taskChoiceInput(options: TaskChoice[], multiple: boolean, selected: number[] = [], selectableExcluded = false) {
  const input = document.createElement("select");
  input.multiple = multiple || selected.length > 1;
  if (!input.multiple) input.append(new Option("Не заполнено", ""));
  else input.size = Math.min(6, Math.max(2, options.length));
  for (const choice of options) {
    if (choice.excluded && !selectableExcluded && !selected.includes(choice.id)) continue;
    const option = new Option(taskChoiceLabel(choice,true) + (choice.excluded ? " · Исключён" : ""), String(choice.id));
    option.dataset.excluded = String(Boolean(choice.excluded));
    input.append(option);
    option.selected = selected.includes(choice.id);
    if (choice.excluded && !selectableExcluded) input.addEventListener("change", () => {
      if (!option.selected) option.remove();
    });
  }
  if (!input.multiple) input.value = String(selected[0] ?? "");
  if (!multiple && selected.length > 1) {
    input.addEventListener("change", () => {
      const current = selectedTaskChoices(input);
      if (current.length > 1) return;
      input.multiple = false;
      input.removeAttribute("size");
      input.prepend(new Option("Не заполнено", ""));
      input.value = String(current[0] ?? "");
    });
  }
  return input;
}

export function selectedTaskChoices(input: HTMLSelectElement) {
  return Array.from(input.selectedOptions, option => Number(option.value)).filter(id => id > 0).sort((a, b) => a - b);
}

export function sameTaskFieldValue(left: TaskFieldInput["value"], right: TaskFieldInput["value"]) {
  return Array.isArray(left) && Array.isArray(right) ? left.length === right.length && left.every((id, i) => id === right[i]) : left === right;
}

export function taskDeadlineLabel(date: string, overdue: boolean) {
  return (overdue ? "Просрочено · " : "Срок · ") + taskDateLabel(date);
}

export function taskFieldInputs(box: HTMLElement) {
  type Input = HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
  const inputs = () => box.querySelectorAll<Input>("[data-field-id]");
  const values = (type?: TaskFieldType) => Array.from(inputs()).filter(input => !type || input.dataset.fieldType === type)
    .map(input => ({ id: Number(input.dataset.fieldId), value: isTaskChoice(input.dataset.fieldType) && input instanceof HTMLSelectElement
      ? selectedTaskChoices(input) : taskFieldValue(input.dataset.fieldType, input.value) }));
  function apply(entries: TaskFieldInput[]) {
    for (const { id, value } of entries) {
      const input = box.querySelector<Input>("[data-field-id='" + id + "']");
      if (Array.isArray(value) && input instanceof HTMLSelectElement) {
        const available = value.every(id => Array.from(input.options).some(option => option.value === String(id) && option.dataset.excluded !== "true"));
        if (available && (input.multiple || value.length <= 1)) {
          if (input.multiple) for (const option of input.options) option.selected = value.includes(Number(option.value));
          else input.value = String(value[0] ?? "");
        }
      } else if (input && !Array.isArray(value)) input.value = value ?? "";
    }
  }
  return {
    values, apply,
    render(fields: TypedFieldValue[], previous: TaskFieldInput[] = []) {
      const ordered = [...fields].sort((a, b) => a.position - b.position || a.id - b.id);
      box.replaceChildren(...ordered.map(field => {
        const label = document.createElement("label");
        let input: Input;
        if (field.type === "date") {
          input = document.createElement("input");
          input.type = "date";
          input.min = "0001-01-01";
          input.max = "9999-12-31";
        } else if (field.type === "number") {
          input = document.createElement("input");
          input.type = "text";
          input.inputMode = "decimal";
          input.maxLength = 32;
        } else if (isTaskChoice(field.type)) {
          input = taskChoiceInput(field.options ?? [], Boolean(field.multiple), Array.isArray(field.value) ? field.value : []);
        } else if (field.type === "checkbox") {
          input = taskCheckboxSelect();
        } else {
          input = document.createElement("textarea");
          input.rows = 3;
          input.maxLength = 10000;
        }
        input.dataset.fieldId = String(field.id);
        input.dataset.fieldType = field.type;
        input.required = field.required;
        if (!isTaskChoice(field.type) && !Array.isArray(field.value)) input.value = field.value ?? "";
        label.append(field.name, input);
        if (isTaskChoice(field.type) && Array.isArray(field.value) && (field.value.some(id => field.options?.some(option => option.id === id && option.excluded)) || (!field.multiple && field.value.length > 1))) {
          const hint = document.createElement("span");
          hint.className = "task-note";
          hint.textContent = "Замените исключённые варианты и оставьте допустимое число значений.";
          label.append(hint);
        }
        return label;
      }));
      apply(previous);
    },
    setBusy(busy: boolean) {
      for (const input of inputs()) input.disabled = busy;
    },
  };
}

const kindNames: Record<TaskKind, string> = { epic: "Эпик", task: "Задача", subtask: "Подзадача" };
export const fieldTypeNames: Record<TaskFieldType, string> = { date: "Дата", text: "Текст", number: "Число", checkbox: "Флажок", list: "Список", employee: "Сотрудник" };

export function setupTaskFieldSettings(api: Request, refresh: () => void) {
  const panel = document.querySelector<HTMLDetailsElement>("#task-field-settings")!;
  const select = document.querySelector<HTMLSelectElement>("#task-field-select")!;
  const form = document.querySelector<HTMLFormElement>("#task-field-form")!;
  const message = document.querySelector<HTMLElement>("#task-field-settings-message")!;
  const control = <T extends HTMLElement>(name: string) => form.elements.namedItem(name) as T;
  const kind = control<HTMLSelectElement>("kind");
  const type = control<HTMLSelectElement>("type");
  const name = control<HTMLInputElement>("name");
  const position = control<HTMLInputElement>("position");
  const required = control<HTMLInputElement>("required");
  const hidden = control<HTMLInputElement>("hidden");
  const archived = control<HTMLInputElement>("archived");
  const deadline = control<HTMLInputElement>("deadline");
  const deadlineLabel = deadline.closest("label")!;
  const multiple = control<HTMLInputElement>("multiple");
  const watch = control<HTMLInputElement>("watch");
  const optionPanel = form.querySelector<HTMLFieldSetElement>("#task-list-option-settings")!;
  const optionRows = optionPanel.querySelector("div")!;
  const addOption = optionPanel.querySelector<HTMLButtonElement>("button")!;
  const submit = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
  let route: string | undefined;
  let fields: TaskField[] = [];
  // A task-page refresh can have started before a field mutation committed.
  // Keep the confirmed mutation until the catalog contains its version or newer.
  const pendingSaved = new Map<number, TaskField>();
  let selected: TaskField | undefined;
  let epoch = 0;
  let busy = false;

  function optionRow(option?: TaskChoice) {
    const row = document.createElement("div");
    row.dataset.optionId = String(option?.id ?? 0);
    const nameLabel = document.createElement("label");
    const title = document.createElement("input");
    title.value = option?.name ?? "";
    nameLabel.append("Вариант", title);
    const excludedLabel = document.createElement("label");
    excludedLabel.className = "checkbox";
    const excluded = document.createElement("input");
    excluded.type = "checkbox";
    excluded.checked = Boolean(option?.excluded);
    excludedLabel.append(excluded, " Исключён");
    row.append(nameLabel);
    if (option) row.append(excludedLabel);
    else {
      const remove = document.createElement("button");
      remove.type = "button";
      remove.textContent = "Убрать вариант";
      remove.addEventListener("click", () => row.remove());
      row.append(remove);
    }
    return row;
  }

  function renderType() {
    deadlineLabel.hidden = type.value !== "date";
    multiple.closest("label")!.hidden = !isTaskChoice(type.value);
    watch.closest("label")!.hidden = type.value !== "employee";
    optionPanel.hidden = type.value !== "list";
  }

  function load(field: TaskField | undefined) {
    selected = field;
    kind.value = field?.kind ?? "task";
    type.value = field?.type ?? "date";
    kind.disabled = type.disabled = Boolean(field) || busy;
    renderType();
    name.value = field?.name ?? "";
    position.value = String(field?.position ?? 1);
    required.checked = field?.required ?? false;
    hidden.checked = field?.hidden ?? false;
    archived.checked = field?.archived ?? false;
    deadline.checked = field?.deadline ?? false;
    multiple.checked = field?.multiple ?? false;
    watch.checked = field?.watch ?? false;
    optionRows.replaceChildren(...(field?.options ?? []).map(optionRow));
  }

  function showOptions(id?: number) {
    select.replaceChildren(new Option("Новое поле", ""), ...fields.map(field => {
      const state = field.archived ? " · В архиве" : field.hidden ? " · Скрыто" : "";
      return new Option(kindNames[field.kind] + " · " + field.name + " · " + fieldTypeNames[field.type] + state, String(field.id));
    }));
    const field = fields.find(item => item.id === id);
    select.value = String(field?.id ?? "");
    if (selected?.id !== field?.id || selected?.version !== field?.version) load(field);
  }

  select.addEventListener("change", () => {
    message.textContent = "";
    load(fields.find(field => field.id === Number(select.value)));
  });
  type.addEventListener("change", renderType);
  addOption.addEventListener("click", () => {
    const row = optionRow();
    optionRows.append(row);
    row.querySelector("input")!.focus();
  });

  function setBusy(value: boolean) {
    busy = value;
    for (const item of [select, name, position, required, hidden, archived, deadline, multiple, watch, optionPanel, submit]) item.disabled = value;
    kind.disabled = type.disabled = value || Boolean(selected);
  }

  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (!route || busy) return;
    const isDeadline = type.value === "date" && deadline.checked;
    if (hidden.checked && (required.checked || isDeadline)) {
      message.textContent = "Чтобы скрыть поле, снимите обязательность и использование как срока.";
      return;
    }
    const request = epoch;
    const id = selected?.id;
    const options = type.value === "list" ? Array.from(optionRows.querySelectorAll<HTMLElement>("[data-option-id]"), row => ({
      id: Number(row.dataset.optionId), name: row.querySelector<HTMLInputElement>("input:not([type=checkbox])")!.value.trim(),
      excluded: row.querySelector<HTMLInputElement>("[type=checkbox]")?.checked ?? false,
    })) : undefined;
    const body = { type: type.value, kind: kind.value, name: name.value.trim(), position: Number(position.value), required: required.checked,
      hidden: hidden.checked, archived: archived.checked, deadline: isDeadline, version: selected?.version ?? 0,
      multiple: isTaskChoice(type.value) && multiple.checked, watch: type.value === "employee" && watch.checked, options };
    setBusy(true);
    message.textContent = "";
    try {
      const saved = await api<TaskField>(route + (id ? "/" + id : ""), body, id ? "PUT" : "POST");
      if (request !== epoch) return;
      pendingSaved.set(saved.id, saved);
      fields = [...fields.filter(field => field.id !== saved.id), saved];
      showOptions(saved.id);
      refresh();
      message.textContent = "Поле сохранено.";
    } catch (error) {
      if (request !== epoch) return;
      const code = error instanceof Error ? error.message : "";
      message.textContent = code === "task-field-settings-conflict" ? "Поле изменилось. Обновите список задач и проверьте настройки."
        : code === "task-field-settings" ? "Проверьте название, позицию и настройки поля."
        : "Не удалось сохранить поле.";
    } finally {
      if (request === epoch) setBusy(false);
    }
  });

  return (next: string | undefined, definitions: TaskField[]) => {
    if (route !== next) {
      route = next;
      epoch++;
      pendingSaved.clear();
      setBusy(false);
      load(undefined);
      panel.open = false;
      message.textContent = "";
    }
    panel.hidden = !route;
    if (fields !== definitions) {
      for (const field of definitions) {
        const saved = pendingSaved.get(field.id);
        if (saved && field.version >= saved.version) pendingSaved.delete(field.id);
      }
      fields = pendingSaved.size ? [...definitions.filter(field => !pendingSaved.has(field.id)), ...pendingSaved.values()] : definitions;
      showOptions(selected?.id);
    }
  };
}
