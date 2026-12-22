import type { Request } from "./library.js";
import type { TaskKind } from "./task-hierarchy.js";

export type TaskFieldInput = { id: number; value: string | null };
export type TaskFieldType = "date" | "text" | "number";
export type TaskFieldValue = TaskFieldInput & { name: string; required: boolean; position: number };
export type TypedFieldValue = TaskFieldValue & { type: TaskFieldType };
export type TaskField = Omit<TypedFieldValue, "value"> & {
  kind: TaskKind; hidden: boolean; archived: boolean; deadline: boolean; version: number;
};
export type TaskFieldChange = { id: number; name: string; from: string | null; to: string | null };

export function taskFieldValue(type: string | undefined, value: string) {
  const trimmed = value.trim();
  return (type === "number" ? trimmed.replace(",", ".") : trimmed) || null;
}

export function taskDateLabel(value: string) {
  const [year, month, day] = value.split("-");
  return [day, month, year].join(".");
}

export function taskDeadlineLabel(date: string, overdue: boolean) {
  return (overdue ? "Просрочено · " : "Срок · ") + taskDateLabel(date);
}

export function taskFieldInputs(box: HTMLElement) {
  const inputs = () => box.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>("[data-field-id]");
  const values = (type?: TaskFieldType) => Array.from(inputs()).filter(input => !type || input.dataset.fieldType === type)
    .map(input => ({ id: Number(input.dataset.fieldId), value: taskFieldValue(input.dataset.fieldType, input.value) }));
  function apply(entries: TaskFieldInput[]) {
    for (const { id, value } of entries) {
      const input = box.querySelector<HTMLInputElement | HTMLTextAreaElement>("[data-field-id='" + id + "']");
      if (input) input.value = value ?? "";
    }
  }
  return {
    values, apply,
    render(fields: TypedFieldValue[], previous: TaskFieldInput[] = []) {
      const ordered = [...fields].sort((a, b) => a.position - b.position || a.id - b.id);
      box.replaceChildren(...ordered.map(field => {
        const label = document.createElement("label");
        let input: HTMLInputElement | HTMLTextAreaElement;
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
        } else {
          input = document.createElement("textarea");
          input.rows = 3;
          input.maxLength = 10000;
        }
        input.dataset.fieldId = String(field.id);
        input.dataset.fieldType = field.type;
        input.required = field.required;
        input.value = field.value ?? "";
        label.append(field.name, input);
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
const fieldTypeNames: Record<TaskFieldType, string> = { date: "Дата", text: "Текст", number: "Число" };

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
  const submit = form.querySelector<HTMLButtonElement>("button")!;
  let route: string | undefined;
  let fields: TaskField[] = [];
  let selected: TaskField | undefined;
  let epoch = 0;
  let busy = false;

  function load(field: TaskField | undefined) {
    selected = field;
    kind.value = field?.kind ?? "task";
    type.value = field?.type ?? "date";
    kind.disabled = type.disabled = Boolean(field) || busy;
    deadlineLabel.hidden = type.value !== "date";
    name.value = field?.name ?? "";
    position.value = String(field?.position ?? 1);
    required.checked = field?.required ?? false;
    hidden.checked = field?.hidden ?? false;
    archived.checked = field?.archived ?? false;
    deadline.checked = field?.deadline ?? false;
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
  type.addEventListener("change", () => { deadlineLabel.hidden = type.value !== "date"; });

  function setBusy(value: boolean) {
    busy = value;
    for (const item of [select, name, position, required, hidden, archived, deadline, submit]) item.disabled = value;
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
    const body = { type: type.value, kind: kind.value, name: name.value.trim(), position: Number(position.value), required: required.checked,
      hidden: hidden.checked, archived: archived.checked, deadline: isDeadline, version: selected?.version ?? 0 };
    setBusy(true);
    message.textContent = "";
    try {
      const saved = await api<TaskField>(route + (id ? "/" + id : ""), body, id ? "PUT" : "POST");
      if (request !== epoch) return;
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
      setBusy(false);
      load(undefined);
      panel.open = false;
      message.textContent = "";
    }
    panel.hidden = !route;
    if (fields !== definitions) {
      fields = definitions;
      showOptions(selected?.id);
    }
  };
}
