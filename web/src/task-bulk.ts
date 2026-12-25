import { assigneeOptionLabel } from "./task-presentation.js";
import type { PersonRef } from "./person.js";
import type { Request } from "./library.js";
import type { TaskField } from "./task-fields.js";
import { isTaskChoice, selectedTaskChoices, taskChoiceInput, taskCheckboxLabel, taskDateLabel, taskFieldValue } from "./task-fields.js";
import type { Card } from "./tasks.js";

type Choice = { id: number; name: string };
type Scope = {
  route: string; search: string; editor: boolean; hasCards: boolean;
  statuses: Choice[]; fields: TaskField[];
};
type Action = { kind: string; id?: number; value?: string | null; ids?: number[]; mode?: string };
const choiceModes: Record<string, string> = { replace: "Заменить", add: "Добавить", remove: "Снять" };
type Item = { id: number; number: string; outcome: string | null };
type Run = { id: number; revision?: string; action: Action; items: Item[] };
type Catalog = { run: Run | null; assignees: { id: number; email: string;person?:PersonRef|null }[] };
type Progress = { next: number | null };
type State = { scope: Scope; catalog?: Catalog; preview?: Run; busy: boolean; failed?: boolean };

const actionNames: Record<string, string> = {
  status: "Сменить статус",
  "assignee-add": "Добавить исполнителя",
  "assignee-remove": "Снять исполнителя",
  "assignee-replace": "Заменить исполнителя",
  date: "Изменить собственное поле",
  text: "Изменить собственное поле",
  number: "Изменить собственное поле",
  checkbox: "Изменить собственное поле",
  list: "Изменить список",
  employee: "Изменить поле «Сотрудник»",
  archive: "Архивировать карточки",
};
const outcomes: Record<string, string> = {
  changed: "Изменена",
  unchanged: "Уже соответствует действию",
  "task-archived": "Карточка в архиве",
  "task-version-conflict": "Карточка изменена после предпросмотра",
  "task-transition-forbidden": "Переход запрещён",
  "task-status": "Статус недоступен",
  "task-assignee": "Исполнитель недоступен",
  "task-assignee-limit": "У карточки уже есть исполнитель",
  "task-date-field": "Поле даты недоступно для карточки",
  "task-text-field": "Текстовое поле недоступно для карточки",
  "task-number-field": "Числовое поле недоступно для карточки",
  "task-date-required": "В карточке отсутствует обязательная дата",
  "task-text-required": "В карточке отсутствует обязательный текст",
  "task-number-required": "В карточке отсутствует обязательное число",
  "task-date-value": "Недопустимая дата",
  "task-text-value": "Недопустимое текстовое значение",
  "task-number-value": "Недопустимое число",
  "task-checkbox-field": "Поле-флажок недоступно для карточки",
  "task-checkbox-required": "В карточке не заполнен обязательный флажок",
  "task-checkbox-value": "Выберите «Да» или «Нет»",
  "task-list-field": "Список недоступен для карточки",
  "task-list-required": "В карточке не заполнен обязательный список",
  "task-list-value": "Нужно заменить исключённые или недоступные варианты",
  "task-list-limit": "В списке допускается только один вариант",
  "task-employee-field": "Поле сотрудника недоступно для карточки",
  "task-employee-required": "Не заполнено обязательное поле сотрудника",
  "task-employee-value": "Выберите действующих редакторов пространства",
  "task-employee-limit": "Допускается только один сотрудник",
  "library-access": "Карточка недоступна",
};
const errors: Record<string, string> = {
  "task-bulk-selection": "Проверьте выбранное действие и набор карточек.",
  "task-bulk-empty": "В выбранном наборе больше нет карточек.",
  "task-bulk-pending": "Сначала продолжите предыдущую операцию.",
  "task-bulk-preview": "Операция изменилась. Обновите результат и откройте новый предпросмотр.",
  "library-read-only": "Право редактирования карточек отозвано.",
  "library-access": "Доступ к карточкам отозван.",
};

export function setupTaskBulk(api: Request, openCard: (id: number) => void, refreshCards: () => void) {
  const panel = document.querySelector<HTMLDetailsElement>("#task-bulk")!;
  const form = panel.querySelector<HTMLFormElement>("form")!;
  const actionInput = form.querySelector<HTMLSelectElement>("[name=action]")!;
  const choiceInput = form.querySelector<HTMLSelectElement>("[name=target]")!;
  const choiceLabel = form.querySelector<HTMLElement>("#task-bulk-target-label")!;
  const choiceField = choiceLabel.parentElement!;
  const dateInput = form.querySelector<HTMLInputElement>("[name=date]")!;
  const textInput = form.querySelector<HTMLTextAreaElement>("[name=text]")!;
  const numberInput = form.querySelector<HTMLInputElement>("[name=number]")!;
  const checkboxInput = form.querySelector<HTMLSelectElement>("[name=checkbox]")!;
  const choiceMode = form.querySelector<HTMLSelectElement>("[name=choice-mode]")!;
  const choiceValues = form.querySelector<HTMLElement>("#task-bulk-choice-values")!;
  const allInput = form.querySelector<HTMLInputElement>("[name=all]")!;
  const selectionLabel = form.querySelector<HTMLElement>("#task-bulk-selection")!;
  const prepare = form.querySelector<HTMLButtonElement>("[type=submit]")!;
  const previewPanel = panel.querySelector<HTMLElement>("#task-bulk-preview")!;
  const previewStats = previewPanel.querySelector<HTMLElement>("p")!;
  const previewItems = previewPanel.querySelector<HTMLUListElement>("ul")!;
  const confirm = panel.querySelector<HTMLButtonElement>("#task-bulk-confirm")!;
  const cancel = panel.querySelector<HTMLButtonElement>("#task-bulk-cancel")!;
  const resultPanel = panel.querySelector<HTMLDetailsElement>("#task-bulk-result")!;
  const resultStats = resultPanel.querySelector<HTMLElement>("summary")!;
  const resultItems = resultPanel.querySelector<HTMLUListElement>("ul")!;
  const resume = panel.querySelector<HTMLButtonElement>("#task-bulk-resume")!;
  const reload = panel.querySelector<HTMLButtonElement>("#task-bulk-reload")!;
  const readOnly = panel.querySelector<HTMLElement>("#task-bulk-read-only")!;
  const feedback = panel.querySelector<HTMLElement>("#task-bulk-feedback")!;
  const header = document.querySelector<HTMLElement>("#task-bulk-column")!;
  const table = header.closest("table")!;
  const selectAll = document.querySelector<HTMLInputElement>("#task-bulk-select-all")!;
  const selected = new Set<number>();
  let current: State | undefined;
  let pageVisible = true;
  let showResult = false;
  let workspaceBusy = false;

  const isCurrent = (state: State) => pageVisible && current === state;

  function pending(run?: Run | null) {
    return run?.items.filter(item => item.outcome === null).length ?? 0;
  }

  function displayAction(action: Action, state: State) {
    const { statuses, fields } = state.scope;
    const person = state.catalog?.assignees.find(entry => entry.id === action.id);
    const field = fields.find(entry => entry.id === action.id);
    const label = actionNames[action.kind];
    if (action.kind === "status") {
      const status = statuses.find(entry => entry.id === action.id);
      return status ? label + " → " + status.name : label;
    }
    if (person && action.kind.startsWith("assignee-")) return label + " · " + assigneeOptionLabel(person);
    if (field?.type === action.kind) {
      if (isTaskChoice(field.type)) {
        const values = action.ids?.map(id => field.options?.find(option => option.id === id)?.name ?? String(id)).join(", ");
        return (choiceModes[action.mode ?? "replace"] ?? label) + " · " + field.name + " → " + (values || "Пусто");
      }
      const value = !action.value ? null : action.kind === "date" ? taskDateLabel(action.value)
        : action.kind === "checkbox" ? taskCheckboxLabel(action.value) : action.value;
      return value ? field.name + " → " + value : "Очистить поле «" + field.name + "»";
    }
    return label;
  }

  function renderItems(list: HTMLUListElement, items: Item[]) {
    const entries = document.createDocumentFragment();
    for (const item of items) {
      const row = document.createElement("li");
      const link = document.createElement("button");
      link.type = "button";
      link.className = "button-quiet";
      link.textContent = item.number;
      link.addEventListener("click", () => openCard(item.id));
      row.append(link, " · " + (item.outcome ? outcomes[item.outcome] ?? "Пропущена" : "Ожидает обработки"));
      entries.append(row);
    }
    list.replaceChildren(entries);
  }

  function renderResult(state: State) {
    const run = state.catalog?.run;
    if (!run) {
      resultItems.replaceChildren();
      resultStats.textContent = "";
      return;
    }
    const waiting = pending(run);
    const changed = run.items.filter(item => item.outcome === "changed").length;
    const skipped = run.items.length - waiting - changed;
    resultStats.textContent = displayAction(run.action, state) + " · Изменено " + changed +
      " · Пропущено " + skipped + (waiting ? " · Осталось " + waiting : "");
    renderItems(resultItems, run.items);
  }

  function renderPreview(state: State) {
    const draft = state.preview;
    if (!draft) return;
    const ready = pending(draft);
    previewStats.textContent = displayAction(draft.action, state) + " · Выбрано " + draft.items.length +
      " · Можно изменить " + ready + " · Будет пропущено " + (draft.items.length - ready);
    renderItems(previewItems, draft.items.filter(item => item.outcome !== null));
    previewPanel.hidden = false;
    previewStats.focus();
  }

  function renderChoices(state: State) {
    const kind = actionInput.value;
    const fieldAction = kind === "field";
    const assignment = kind.startsWith("assignee-");
    const fields = state.scope.fields;
    const labels: Record<string, string> = { task: "Задача", epic: "Эпик", subtask: "Подзадача" };
    const choices: Choice[] = fieldAction ? fields.map(field => ({ id: field.id, name: field.name + " · " + labels[field.kind] }))
      : assignment ? (state.catalog?.assignees ?? []).map(person => ({ id: person.id, name: assigneeOptionLabel(person) }))
      : state.scope.statuses;
    const previous = choiceInput.value;
    choiceInput.replaceChildren(new Option("Выберите значение", ""), ...choices.map(choice => new Option(choice.name, String(choice.id))));
    if (choices.some(choice => String(choice.id) === previous)) choiceInput.value = previous;
    choiceField.hidden = kind === "archive";
    choiceLabel.textContent = fieldAction ? "Поле" : assignment ? "Исполнитель" : "Статус";
    choiceInput.required = !choiceField.hidden;
    const field = fieldAction ? fields.find(entry => String(entry.id) === choiceInput.value) : undefined;
    dateInput.parentElement!.hidden = field?.type !== "date";
    textInput.parentElement!.hidden = field?.type !== "text";
    numberInput.parentElement!.hidden = field?.type !== "number";
    checkboxInput.parentElement!.hidden = field?.type !== "checkbox";
    renderChoiceValues(field);
  }

  function renderChoiceValues(field?: TaskField) {
    const show = !!field && isTaskChoice(field.type);
    choiceMode.parentElement!.hidden = choiceValues.hidden = !show;
    choiceValues.querySelector("select")?.remove();
    if (!show) return;
    const remove = choiceMode.value === "remove";
    const input = taskChoiceInput(field.options ?? [], Boolean(field.multiple || remove), [], remove);
    input.required = choiceMode.value !== "replace";
    choiceValues.append(input);
  }

  function renderControls() {
    const state = current;
    const canChoose = Boolean(state?.scope.editor && state.scope.hasCards);
    const run = state?.catalog?.run;
    const waiting = pending(run);
    const selectedAny = allInput.checked || selected.size > 0;
    const wasHidden = panel.hidden;
    panel.hidden = !state || (!selectedAny && !waiting && !state.preview && !showResult && !state.failed);
    if (!panel.hidden && wasHidden) panel.open = true;
    if (panel.hidden) panel.open = false;
    header.hidden = !canChoose;
    form.hidden = !canChoose || !selectedAny || !state?.catalog || Boolean(waiting || state.preview);
    previewPanel.hidden = !state?.preview;
    resultPanel.hidden = !run;
    resume.hidden = !waiting || !state?.scope.editor || Boolean(state.preview);
    resume.disabled = workspaceBusy || Boolean(state?.busy);
    reload.hidden = !state?.failed || Boolean(state.preview);
    readOnly.hidden = !waiting || Boolean(state?.scope.editor);
    reload.disabled = workspaceBusy || Boolean(state?.busy);
    confirm.disabled = cancel.disabled = workspaceBusy || Boolean(state?.busy);
    const holdSelection = workspaceBusy || !state?.catalog || Boolean(state.busy || state.preview || waiting);
    allInput.disabled = Boolean(holdSelection);
    selectAll.disabled = !canChoose || Boolean(holdSelection);
    selectAll.checked = allInput.checked;
    selectAll.indeterminate = !allInput.checked && selected.size > 0;
    actionInput.disabled = choiceInput.disabled = dateInput.disabled = textInput.disabled = numberInput.disabled = checkboxInput.disabled = Boolean(holdSelection);
    selectionLabel.textContent = allInput.checked ? "Выбран весь результат фильтра" : "Отмечено: " + selected.size;
    prepare.disabled = Boolean(holdSelection || (!allInput.checked && !selected.size));
    for (const input of table.querySelectorAll<HTMLInputElement>("[data-task-bulk-choice]")) {
      input.checked = allInput.checked || selected.has(Number(input.value));
      input.disabled = Boolean(holdSelection || allInput.checked);
    }
  }

  async function load(state: State) {
    const catalog = await api<Catalog>(state.scope.route);
    if (!isCurrent(state)) return;
    state.catalog = catalog;
    renderChoices(state);
    renderResult(state);
  }

  async function run(state: State, operation: () => Promise<void>, fallback: string) {
    if (state.busy) return;
    state.busy = true;
    state.failed = false;
    feedback.textContent = "";
    renderControls();
    try {
      await operation();
    } catch (error) {
      if (isCurrent(state)) {
        const code = error instanceof Error ? error.message : "";
        state.failed = true;
        feedback.textContent = errors[code] ?? fallback;
      }
    } finally {
      if (isCurrent(state)) {
        state.busy = false;
        renderControls();
      }
    }
  }

  function render(scope?: Scope) {
    if (!scope || scope.route !== current?.scope.route || scope.editor !== current.scope.editor) {
      current = scope && { scope, busy: false };
      showResult = false;
      selected.clear();
      form.reset();
      resultPanel.open = false;
      feedback.textContent = "";
      renderControls();
      const state = current;
      if (state) void run(state, () => load(state), "Не удалось загрузить массовые действия.");
      return;
    }
    if (current.scope.search !== scope.search) {
      selected.clear();
      allInput.checked = false;
      if (!current.busy) current.preview = undefined;
    }
    current.scope = scope;
    renderChoices(current);
    renderControls();
  }

  function selectionCell(card: Card) {
    const cell = document.createElement("td");
    const input = document.createElement("input");
    input.type = "checkbox";
    input.value = String(card.id);
    input.dataset.taskBulkChoice = "";
    input.setAttribute("aria-label", "Выбрать " + card.number + " " + card.title);
    input.addEventListener("change", () => {
      if (input.checked) selected.add(card.id);
      else selected.delete(card.id);
      renderControls();
    });
    cell.append(input);
    return cell;
  }

  function preview(state: State, body: Record<string, unknown>, search?: string) {
    return run(state, async () => {
      const draft = await api<Run>(state.scope.route + "/preview" + (search ?? ""), body);
      if (!isCurrent(state) || (search !== undefined && search !== state.scope.search)) return;
      state.preview = draft;
      renderPreview(state);
    }, "Не удалось подготовить предпросмотр.");
  }

  allInput.addEventListener("change", renderControls);
  selectAll.addEventListener("change", () => {
    allInput.checked = selectAll.checked;
    selected.clear();
    showResult = false;
    renderControls();
  });
  actionInput.addEventListener("change", () => {
    choiceInput.value = "";
    if (current) renderChoices(current);
  });
  choiceInput.addEventListener("change", () => {
    dateInput.value = textInput.value = numberInput.value = checkboxInput.value = "";
    if (current) renderChoices(current);
  });
  choiceMode.addEventListener("change", () => renderChoiceValues(current?.scope.fields.find(field => field.id === Number(choiceInput.value))));
  form.addEventListener("submit", event => {
    event.preventDefault();
    const state = current;
    if (!state?.scope.editor || prepare.disabled) return;
    const choice = Number(choiceInput.value);
    const kind = actionInput.value;
    let action: Action = { kind, id: choice };
    if (kind === "archive") action = { kind };
    if (kind === "field") {
      const field = state.scope.fields.find(entry => entry.id === choice);
      if (!field) return;
      const value = field.type === "date" ? dateInput.value : field.type === "number"
        ? taskFieldValue("number", numberInput.value) : field.type === "checkbox" ? checkboxInput.value : textInput.value;
      action = { kind: field.type, id: field.id, value: value || null };
      if (isTaskChoice(field.type)) {
        action = { kind: field.type, id: field.id, mode: choiceMode.value, ids: selectedTaskChoices(choiceValues.querySelector("select")!) };
      }
    }
    void preview(state, allInput.checked ? { all: true, action } : { ids: [...selected], action }, state.scope.search);
  });
  resume.addEventListener("click", () => {
    const state = current;
    if (state?.catalog?.run && state.scope.editor) void preview(state, { resume: state.catalog.run.id });
  });
  reload.addEventListener("click", () => {
    const state = current;
    if (state) void run(state, () => load(state), "Не удалось обновить результат.");
  });
  cancel.addEventListener("click", () => {
    if (!current) return;
    current.preview = undefined;
    renderControls();
    (resume.hidden ? prepare : resume).focus();
  });
  confirm.addEventListener("click", () => {
    const state = current;
    const draft = state?.preview;
    if (!state?.scope.editor || !draft?.revision || state.busy) return;
    state.preview = undefined;
    showResult = true;
    selected.clear();
    allInput.checked = false;
    const route = state.scope.route + "/" + draft.id;
    const revision = draft.revision;
    void run(state, async () => {
      feedback.textContent = "Сохраняем изменения…";
      try {
        let { next } = await api<Progress>(route + "/confirm", { revision });
        while (next !== null && isCurrent(state)) {
          ({ next } = await api<Progress>(route + "/next", { revision, taskId: next }));
        }
      } finally {
        if (isCurrent(state)) {
          try {
            await load(state);
            if (isCurrent(state)) resultPanel.open = true;
          } finally {
            if (isCurrent(state)) refreshCards();
          }
        }
      }
      if (isCurrent(state)) feedback.textContent = "Результат сохранён.";
    }, "Выполнение прервано. Обновите результат и продолжите с нового предпросмотра.");
  });

  panel.addEventListener("toggle", () => {
    if (!panel.open && showResult && !selected.size && !allInput.checked && !pending(current?.catalog?.run)) {
      showResult = false;
      renderControls();
    }
  });
  window.addEventListener("pagehide", () => { pageVisible = false; });
  window.addEventListener("pageshow", event => {
    pageVisible = true;
    if (current && event.persisted) {
      const scope = current.scope;
      current = undefined;
      render(scope);
      refreshCards();
    }
  });

  return { render, selectionCell, renderControls, setBusy(value: boolean) { workspaceBusy = value; renderControls(); } };
}
