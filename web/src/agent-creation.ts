import type { Request } from "./library.js";
import { setupTaskPicker } from "./task-hierarchy.js";
import { selectedTaskChoices, taskCheckboxSelect, taskChoiceInput, taskFieldValue, type TaskChoice, type TaskField } from "./task-fields.js";

export type CreationItem = {
  id: string;
  title: string;
  kind: "epic" | "task" | "subtask";
  status: string;
  task?: { id: number; number: string; title: string };
  candidate?: { id: number; number: string; title: string };
  problem?: { code: string; fieldId?: number; fieldName?: string };
  skipReason?: string;
  canResolve?: boolean;
};

const kinds = { epic: "Эпик", task: "Задача", subtask: "Подзадача" };
const states: Record<string, string> = {
  waiting: "Ожидает", attention: "Нужно уточнение", similar: "Найдена похожая карточка",
  "skip-proposed": "Предложен пропуск", skipped: "Пропущена по подтверждению",
  "parent-required": "Нужна родительская карточка",
  created: "Создана", used: "Выбрана существующая", canceled: "Отменена",
};

export function renderAgentCreation(
  items: CreationItem[],
  scope: { api: Request; spaceId: number; attempt: number },
  openTask: (id: number) => void,
  resolveButton: (label: string, item: string, body: Record<string, unknown>) => HTMLButtonElement,
  resolve: (button: HTMLButtonElement, item: string, body: Record<string, unknown>) => void,
  reasons: Record<string, string>,
) {
  const list = document.createElement("ul");
  for (const item of items) {
    const row = document.createElement("li");
    row.append(kinds[item.kind] + " · " + item.title + " · " + (states[item.status] ?? item.status));
    if (item.task) {
      const task = item.task;
      const link = document.createElement("button");
      link.type = "button";
      link.className = "button-quiet";
      link.textContent = "Открыть " + task.number;
      link.addEventListener("click", () => openTask(task.id));
      row.append(link);
    }
    if (item.canResolve && item.status === "similar") {
      if (item.candidate) {
        row.append(resolveButton("Использовать " + item.candidate.number, item.id, { useTaskId: item.candidate.id }));
      }
      row.append(resolveButton("Создать отдельную карточку", item.id, { createAnyway: true }));
    }
    if (item.skipReason && (item.status === "skip-proposed" || item.status === "skipped")) {
      const reason = document.createElement("div");
      reason.textContent = item.skipReason;
      row.append(reason);
    }
    if (item.canResolve && item.status === "skip-proposed") {
      row.append(
        resolveButton("Подтвердить пропуск", item.id, { skipDecision: "confirm", attempt: scope.attempt }),
        resolveButton("Оставить в плане", item.id, { skipDecision: "keep", attempt: scope.attempt }),
      );
    }
    if (item.canResolve && item.status === "parent-required") {
      const template = document.querySelector<HTMLTemplateElement>("#agent-creation-parent")!;
      const pickerForm = template.content.firstElementChild!.cloneNode(true) as HTMLFormElement;
      const picker = setupTaskPicker(pickerForm, scope.api);
      picker.configure("/api/spaces/" + scope.spaceId + "/tasks/parents?kind=" + item.kind, "Выберите родителя", true);
      const save = pickerForm.querySelector<HTMLButtonElement>("[type=submit]")!;
      pickerForm.addEventListener("submit", event => {
        event.preventDefault();
        resolve(save, item.id, { parentTaskId: picker.value() });
      });
      row.append(pickerForm);
    }
    const problem = item.problem;
    if (problem) {
      const note = document.createElement("div");
      note.textContent = (reasons[problem.code] ?? "Проверьте параметры карточки") +
        (problem.fieldName ? " · " + problem.fieldName : "");
      row.append(note);
      if (item.canResolve && problem.code === "task-assignee") {
        row.append(resolveButton("Создать без исполнителя", item.id, { assigneeId: 0 }));
      }
      if (item.canResolve && problem.fieldId && /^task-(list|employee)-(required|value|limit)$/.test(problem.code)) {
        const employee = problem.code.startsWith("task-employee-");
        const label = document.createElement("label");
        label.textContent = problem.fieldName ?? "Список";
        const load = document.createElement("button");
        load.type = "button";
        load.textContent = "Выбрать значение";
        row.append(load);
        load.addEventListener("click", async () => {
          load.disabled = true;
          try {
            const page = await scope.api<{ listFields: TaskField[]; employeeFields: TaskField[]; employeeOptions: TaskChoice[] }>(`/api/spaces/${scope.spaceId}/tasks`);
            const field = (employee ? page.employeeFields : page.listFields).find(field => field.id === problem.fieldId && !field.hidden && !field.archived);
            if (!field) {
              load.textContent = "Поле больше недоступно";
              return;
            }
            const select = taskChoiceInput(employee ? page.employeeOptions : field.options ?? [], Boolean(field.multiple));
            select.required = field.required;
            label.append(select);
            const form = document.createElement("form");
            const save = document.createElement("button");
            save.type = "submit";
            save.textContent = "Сохранить значение";
            form.append(label, save);
            form.addEventListener("submit", event => {
              event.preventDefault();
              resolve(save, item.id, { [employee ? "employeeValues" : "listValues"]: [{ id: field.id, value: selectedTaskChoices(select) }] });
            });
            load.replaceWith(form);
            select.focus();
          } catch {
            load.textContent = "Повторить загрузку вариантов";
            load.disabled = false;
          }
        });
      }
      const fieldType = /^task-(date|text|number|checkbox)-/.exec(problem.code)?.[1];
      if (item.canResolve && problem.fieldId && fieldType) {
        const label = document.createElement("label");
        label.textContent = problem.fieldName ?? "Значение поля";
        const value = fieldType === "checkbox" ? taskCheckboxSelect() : document.createElement("input");
        if (value instanceof HTMLInputElement) {
          value.type = fieldType === "date" ? "date" : "text";
          value.maxLength = fieldType === "number" ? 32 : 10000;
          if (fieldType === "number") value.inputMode = "decimal";
        }
        value.required = problem.code.endsWith("-required");
        label.append(value);
        const form = document.createElement("form");
        const save = document.createElement("button");
        save.type = "submit";
        save.textContent = "Сохранить значение";
        form.append(label, save);
        form.addEventListener("submit", event => {
          event.preventDefault();
          resolve(save, item.id, { [fieldType + "Values"]: [{ id: problem.fieldId, value: taskFieldValue(fieldType, value.value) }] });
        });
        row.append(form);
      }
    }
    list.append(row);
  }
  return list;
}
