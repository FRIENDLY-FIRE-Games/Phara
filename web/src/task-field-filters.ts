import { fieldTypeNames, isTaskChoice, taskCheckboxLabel, taskCheckboxSelect, taskChoiceInput, taskChoiceLabel, taskFieldValue, type TaskField, type TaskFieldType } from "./task-fields.js";
import type { TaskKind } from "./task-hierarchy.js";

const operatorNames = {
  empty: "Не заполнено", set: "Заполнено", eq: "Равно", contains: "Содержит текст", gte: "Не меньше", lte: "Не больше", has: "Содержит значение",
};
type Operator = keyof typeof operatorNames;
const operators: Record<TaskFieldType, Operator[]> = {
  date: ["eq", "gte", "lte"], text: ["contains", "eq"], number: ["eq", "gte", "lte"], checkbox: ["eq"], list: ["has"], employee: ["has"],
};
const kinds: Record<TaskKind, string> = { epic: "Эпик", task: "Задача", subtask: "Подзадача" };

export type TaskFieldFilter = { fieldId: number; type: TaskFieldType; operator: Operator; value?: string; choiceId?: number };
export type TaskFieldFilterProblem = { index: number; fieldName?: string; choiceName?: string; reason: "archived" | "hidden" | "unavailable" };

export function setupTaskFieldFilters(change: (conditions: TaskFieldFilter[]) => void) {
  const panel = document.querySelector<HTMLDetailsElement>("#task-field-filters")!;
  const form = panel.querySelector("form")!;
  const list = panel.querySelector("ul")!;
  const warning = panel.querySelector<HTMLElement>("[data-filter-warning]")!;
  const message = panel.querySelector<HTMLElement>("[data-filter-message]")!;
  const fieldInput = form.querySelector<HTMLSelectElement>("[name=field]")!;
  const operatorInput = form.querySelector<HTMLSelectElement>("[name=operator]")!;
  const valueLabel = form.querySelector<HTMLLabelElement>("[data-filter-value]")!;
  const submit = form.querySelector<HTMLButtonElement>("[type=submit]")!;
  const cancel = form.querySelector<HTMLButtonElement>("[data-filter-cancel]")!;
  const fieldsetControls = [fieldInput, operatorInput, submit, cancel];
  let fields: TaskField[] = [];
  let conditions: TaskFieldFilter[] = [];
  let valueInput: HTMLInputElement | HTMLSelectElement | undefined;
  let replacing: number | undefined;
  let busy = false;

  const selectedField = () => fields.find(field => field.id === Number(fieldInput.value));

  function setBusy(value: boolean) {
    busy = value;
    for (const control of [...fieldsetControls, ...list.querySelectorAll("button")]) control.disabled = value;
    if (valueInput) valueInput.disabled = value;
  }

  function renderValue(previous?: TaskFieldFilter) {
    valueInput?.remove();
    valueInput = undefined;
    const field = selectedField();
    const operator = operatorInput.value;
    valueLabel.hidden = !field || !operator || operator === "empty" || operator === "set";
    if (!field || valueLabel.hidden) return;
    if (isTaskChoice(field.type)) valueInput = taskChoiceInput(field.options ?? [], false, previous?.choiceId ? [previous.choiceId] : [], field.type === "list");
    else if (field.type === "checkbox") valueInput = taskCheckboxSelect();
    else {
      valueInput = document.createElement("input");
      valueInput.type = field.type === "date" ? "date" : "text";
      if (field.type === "number") valueInput.inputMode = "decimal";
      valueInput.maxLength = field.type === "text" ? 120 : 32;
    }
    if (previous?.value) valueInput.value = previous.value;
    valueInput.required = true;
    valueInput.disabled = busy;
    valueLabel.append(valueInput);
  }

  function selectField(previous?: TaskFieldFilter) {
    const field = selectedField();
    const applicable: Operator[] = field ? [...operators[field.type], "set", "empty"] : [];
    operatorInput.replaceChildren(...applicable.map(operator => new Option(operatorNames[operator], operator)));
    if (previous && applicable.includes(previous.operator)) operatorInput.value = previous.operator;
    renderValue(previous);
  }

  function edit(index?: number) {
    replacing = index;
    const previous = index === undefined ? undefined : conditions[index];
    form.hidden = fields.length === 0 || (index === undefined && conditions.length >= 12);
    cancel.hidden = index === undefined;
    submit.textContent = index === undefined ? "Добавить условие" : "Заменить условие";
    fieldInput.value = String(previous?.fieldId ?? "");
    selectField(previous);
  }

  fieldInput.addEventListener("change", () => selectField());
  operatorInput.addEventListener("change", () => renderValue());
  cancel.addEventListener("click", () => edit());
  form.addEventListener("submit", event => {
    event.preventDefault();
    const field = selectedField();
    if (!field || busy) return;
    const condition: TaskFieldFilter = { fieldId: field.id, type: field.type, operator: operatorInput.value as Operator };
    if (valueInput) {
      if (isTaskChoice(field.type)) condition.choiceId = Number(valueInput.value);
      else {
        const value = taskFieldValue(field.type, valueInput.value);
        if (!value || (field.type === "text" && new TextEncoder().encode(value).length > 120)) {
          message.textContent = "Проверьте значение. Для текста допустимо до 120 байт в кодировке UTF-8.";
          return;
        }
        condition.value = value;
      }
    }
    const next = conditions.slice();
    if (replacing === undefined) next.push(condition);
    else next[replacing] = condition;
    change(next);
  });

  return {
    message,
    setBusy,
    render(available: TaskField[] | undefined, current: TaskFieldFilter[], problems: TaskFieldFilterProblem[]) {
      panel.hidden = !available;
      if (!available) panel.open = false;
      if (problems.length || current.length) panel.open = true;
      warning.hidden = problems.length === 0;
      warning.textContent = problems.length ? "Выборка приостановлена. Удалите или замените недоступные условия." : "";
      fields = (available ?? []).filter(field => !field.hidden && !field.archived);
      conditions = current;
      fieldInput.replaceChildren(new Option("Выберите поле", ""), ...fields.map(field => new Option(`${field.name} · ${kinds[field.kind]}`, String(field.id))));
      list.replaceChildren(...current.map((condition, index) => {
        const row = document.createElement("li");
        const problem = problems.find(item => item.index === index);
        const field = fields.find(item => item.id === condition.fieldId);
        const name = problem?.fieldName || field?.name || `${fieldTypeNames[condition.type]} #${condition.fieldId}`;
        const choice=field?.options?.find(option=>option.id===condition.choiceId);
    const value = condition.choiceId ? problem?.choiceName || (choice?taskChoiceLabel(choice):undefined) || `#${condition.choiceId}`
          : condition.type === "checkbox" && condition.value ? taskCheckboxLabel(condition.value) : condition.value;
        const reason = problem?.reason === "archived" ? " · Поле архивировано" : problem ? " · Поле или значение недоступно" : "";
        const description = document.createElement("span");
        description.textContent = `«${name}»${field ? " · " + kinds[field.kind] : ""} · ${operatorNames[condition.operator]}${value ? ": " + value : ""}${reason}`;
        const replace = document.createElement("button");
        replace.type = "button";
        replace.className = "button-quiet";
        replace.textContent = "Заменить";
        replace.hidden = fields.length === 0;
        replace.addEventListener("click", () => {
          edit(index);
          fieldInput.focus();
        });
        const remove = document.createElement("button");
        remove.type = "button";
        remove.className = "button-quiet";
        remove.textContent = "Удалить";
        remove.addEventListener("click", () => change(current.filter((_, position) => position !== index)));
        row.append(description, replace, remove);
        return row;
      }));
      edit();
      setBusy(busy);
    },
  };
}
