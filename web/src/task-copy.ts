import {attachEmojiInput} from "./emoji-picker.js";
import type {RichBody} from "./compact-editor.js";
import { setupDescriptionMentions, type DescriptionAnchor, type DescriptionPeople } from "./task-description-mentions.js";
import type { PersonRef } from "./person.js";
import type { Request } from "./library.js";
import type { TaskAttachment } from "./task-attachments.js";
import { taskFieldInputs, type TaskField, type TypedFieldValue } from "./task-fields.js";
import { setupTaskParentPicker, taskReferenceLabel, type TaskKind, type TaskReference } from "./task-hierarchy.js";

export type TaskCopyReference = TaskReference & { spaceId: number };
type Source = {
  id: number; version: number; kind: TaskKind; title: string; description: string; descriptionMentions?: DescriptionAnchor[]; descriptionBody?: RichBody|null; descriptionPeople?: DescriptionPeople;
  number: string; attachments: TaskAttachment[]; values: TypedFieldValue[];
};
type CopyOptions = {
  spaces: { id: number; name: string; code: string }[] | null;
  fields: TaskField[] | null;
  assignees: { id: number; email: string }[] | null;
  status: string;
};
type Draft = {
  route: string; card: Source; busy: boolean;
  request?: { body: string; key: string };
};

const errors: Record<string, string> = {
  "task-rich-text":"Проверьте форматирование описания задачи.",
  "task-rich-text-reference":"Упомянутая задача недоступна.",
  "library-access": "Карточка или пространство больше недоступны.",
  "library-read-only": "Для копирования нужно право редактирования в обоих пространствах.",
  "task-version-conflict": "Исходная карточка изменилась. Обновите её и откройте форму заново.",
  "task-copy-attachment": "Одно из вложений недоступно. Проверьте вложения исходной карточки.",
  "task-title": "Укажите название новой карточки.",
  "task-description": "Описание должно содержать до 10 000 символов.",
  "task-description-mentions-upgrade":"Обновите клиент, чтобы скопировать описание с упоминаниями.",
  "task-description-mention-recipient":"Обновите упоминание: сотрудник недоступен или тег изменился.",
  "task-description-mentions":"Проверьте положение упоминаний в описании.",
  "task-parent": "Выберите действующую родительскую задачу в целевом пространстве.",
  "task-assignee": "Выбранный сотрудник больше не может редактировать карточки в целевом пространстве.",
  "task-space-not-configured": "В целевом пространстве нужно настроить карточки.",
  "task-date-field": "Настройки полей изменились. Выберите пространство заново.",
  "task-text-field": "Настройки полей изменились. Выберите пространство заново.",
  "task-number-field": "Настройки полей изменились. Выберите пространство заново.",
  "task-number-value": "Проверьте значение числового поля.",
  "task-checkbox-field": "Настройки полей изменились. Выберите пространство заново.",
  "task-checkbox-value": "Выберите «Да» или «Нет».",
  "task-list-field": "Настройки полей изменились. Выберите пространство заново.",
  "task-list-value": "Выберите действующие варианты целевого списка.",
  "task-list-limit": "В целевом поле можно выбрать только один вариант.",
  "task-employee-field": "Настройки полей изменились. Выберите пространство заново.",
  "task-employee-value": "Выберите действующих редакторов целевого пространства.",
  "task-employee-limit": "В целевом поле можно выбрать только одного сотрудника.",
};

export function setupTaskCopy(api: Request, openTask: (task: TaskCopyReference) => void, refresh: (id: number) => void) {
  const panel = document.querySelector<HTMLDialogElement>("#task-copy-dialog")!;
  const trigger = document.querySelector<HTMLButtonElement>("#task-copy-button")!;
  const form = panel.querySelector<HTMLFormElement>("form")!;
  const fields = panel.querySelector<HTMLElement>("#task-copy-fields")!;
  const attachments = panel.querySelector<HTMLFieldSetElement>("#task-copy-attachments")!;
  const attachmentList = attachments.querySelector<HTMLElement>("div")!;
  const status = panel.querySelector<HTMLElement>("#task-copy-status")!;
  const feedback = panel.querySelector<HTMLElement>("#task-copy-feedback")!;
  const close = panel.querySelector<HTMLButtonElement>("#task-copy-close")!;
  const open = panel.querySelector<HTMLButtonElement>("#task-copy-open")!;
  const submit = form.querySelector<HTMLButtonElement>("[type=submit]")!;
  const settings = form.querySelector<HTMLFieldSetElement>("#task-copy-target-settings")!;
  const target = form.elements.namedItem("space") as HTMLSelectElement;
  const title = form.elements.namedItem("title") as HTMLInputElement;
  attachEmojiInput(title,api);
  const description = form.elements.namedItem("description") as HTMLTextAreaElement;
  const mentionEditor=setupDescriptionMentions(description,async query=>{
    const chosen=target.value;if(!chosen)return [];
    const people=await api<PersonRef[]>(`/api/spaces/${chosen}/people/mention-targets?q=${encodeURIComponent(query)}`);
    return target.value===chosen&&panel.open?people:[];
  },()=>target.value||current?.route.match(/\/spaces\/(\d+)/)?.[1],api);
  const assignee = form.elements.namedItem("assignee") as HTMLSelectElement;
  const parent = setupTaskParentPicker(form, api);
  const values = taskFieldInputs(fields);
  let current: { route: string; card: Source } | undefined;
  let draft: Draft | undefined;
  let created: TaskCopyReference | undefined;

  function setBusy(busy: boolean) {
    if (draft) draft.busy = busy;
    for (const control of [target, title, description, attachments, settings, close]) control.disabled = busy;
    submit.disabled = busy || settings.hidden === true;
  }

  function showError(error: unknown, fallback: string) {
    const code = error instanceof Error ? error.message : "";
    const name = (error as { payload?: { fieldName?: string } } | undefined)?.payload?.fieldName;
    feedback.textContent = name && code.endsWith("-required")
      ? "Заполните обязательное поле" + (name ? " «" + name + "»." : ".")
      : errors[code] ?? fallback;
  }

  function showFields(targetFields: TaskField[], sourceValues: TypedFieldValue[]) {
    values.render(targetFields.map(field => ({ ...field, value: null })));
    for (const field of targetFields) {
      const earlier = sourceValues.filter(value => value.type === field.type && (Array.isArray(value.value) ? value.value.length : value.value !== null));
      if (!earlier.length) continue;
      const input = fields.querySelector<HTMLElement>("[data-field-id='" + field.id + "']")!;
      const label = document.createElement("label");
      label.textContent = "Источник для поля «" + field.name + "»";
      const choice = document.createElement("select");
      choice.replaceChildren(new Option("Ввести значение вручную", ""),
        ...earlier.map(value => new Option(value.name, String(value.id))));
      choice.addEventListener("change", () => {
        const source = earlier.find(value => value.id === Number(choice.value));
        if (field.type === "list") {
          const sourceLabels = Array.isArray(source?.value) ? source.value.map(id => source.options?.find(option => option.id === id)?.name) : [];
          const hint = sourceLabels.filter(Boolean).join(", ");
          choice.title = hint;
          mapping.textContent = hint ? "В источнике: " + hint + ". Выберите варианты в целевом списке." : "";
          return;
        }
        values.apply([{ id: field.id, value: source?.value ?? null }]);
      });
      const mapping = document.createElement("span");
      mapping.className = "task-note";
      label.append(choice, mapping);
      input.parentElement!.before(label);
    }
  }

  trigger.addEventListener("click", async () => {
    if (!current || draft) return;
    const run = draft = { ...current, busy: false };
    const card = run.card;
    created = undefined;
    panel.showModal();
    form.hidden = false;
    form.reset();
    open.hidden = true;
    close.textContent = "Закрыть";
    target.replaceChildren(new Option("Выберите пространство", ""));
    title.value = card.title;
    mentionEditor.set(card.description,card.descriptionMentions,card.descriptionPeople,card.descriptionBody);
    settings.hidden = true;
    attachments.hidden = !card.attachments.length;
    attachmentList.replaceChildren(...card.attachments.map(file => {
      const label = document.createElement("label");
      label.className = "checkbox";
      const check = document.createElement("input");
      check.type = "checkbox";
      check.name = "attachment";
      check.value = String(file.id);
      label.append(check, " " + file.name);
      return label;
    }));
    feedback.textContent = "Загружаем пространства…";
    setBusy(true);
    try {
      const options = await api<CopyOptions>(run.route);
      if (draft !== run) return;
      target.append(...(options.spaces ?? []).map(space => new Option(space.name + " · " + space.code, String(space.id))));
      feedback.textContent = options.spaces?.length ? "" : "Нет другого пространства с настроенными задачами и правом редактирования.";
    } catch (error) {
      if (draft === run) showError(error, "Не удалось загрузить список пространств.");
    } finally {
      if (draft === run) {
        setBusy(false);
        target.focus();
      }
    }
  });

  target.addEventListener("change", async () => {
    const run = draft;
    if (!run || run.busy) return;
    settings.hidden = true;
    submit.disabled = true;
    feedback.textContent = "";
    if (!target.value) return;
    const space = Number(target.value);
    setBusy(true);
    feedback.textContent = "Загружаем поля и исполнителей…";
    try {
      const options = await api<CopyOptions>(run.route + "?target=" + space);
      if (draft !== run) return;
      showFields((options.fields ?? []).map(field => field.type === "employee"
        ? { ...field, options: (options.assignees ?? []).map(person => ({ id: person.id, name: person.email })) } : field), run.card.values);
      assignee.replaceChildren(new Option("Без исполнителя", ""),
        ...(options.assignees ?? []).map(person => new Option(person.email, String(person.id))));
      const needsParent = run.card.kind === "subtask";
      parent.configure(needsParent ? "/api/spaces/" + space + "/tasks" : undefined, run.card.kind);
      parent.panel.open = needsParent;
      status.textContent = "Стартовый статус · " + options.status;
      settings.hidden = false;
      feedback.textContent = "";
    } catch (error) {
      if (draft === run) {
        target.value = "";
        showError(error, "Не удалось загрузить настройки пространства.");
      }
    } finally {
      if (draft === run) setBusy(false);
    }
  });

  form.addEventListener("submit", async event => {
    event.preventDefault();
    const run = draft;
    if (!run || run.busy || settings.hidden) return;
    const payload = {
      targetSpaceId: Number(target.value), sourceVersion: run.card.version, title: title.value,
      ...mentionEditor.value(), assigneeId: Number(assignee.value), parentId: parent.value(),
      dateValues: values.values("date"), textValues: values.values("text"), numberValues: values.values("number"),
      checkboxValues: values.values("checkbox"),
      listValues: values.values("list"),
      employeeValues: values.values("employee"),
      attachmentIds: new FormData(form).getAll("attachment").map(Number),
    };
    const body = JSON.stringify(payload);
    if (run.request?.body !== body) run.request = { body, key: crypto.randomUUID() };
    setBusy(true);
    feedback.textContent = "Создаём копию…";
    try {
      const result = await api<TaskCopyReference>(run.route, { ...payload, requestKey: run.request.key });
      if (draft !== run) return;
      created = result;
      form.hidden = true;
      open.textContent = "Открыть " + taskReferenceLabel(result);
      open.hidden = false;
      feedback.textContent = "Копия создана.";
      open.focus();
      refresh(run.card.id);
    } catch (error) {
      if (draft === run) showError(error, "Не удалось подтвердить создание копии. Повторите отправку формы.");
    } finally {
      if (draft === run) setBusy(false);
    }
  });

  function dismiss() {
    draft = undefined;
    created = undefined;
    mentionEditor.clear();
    if (panel.open) panel.close();
  }

  close.addEventListener("click", dismiss);
  open.addEventListener("click", () => {
    if (!created) return;
    const result = created;
    dismiss();
    openTask(result);
  });
  panel.addEventListener("cancel", event => {
    event.preventDefault();
    if (!draft?.busy) dismiss();
  });

  return {
    render(route?: string, card?: Source) {
      if ((!route || route !== current?.route) && panel.open) dismiss();
      current = route && card ? { route, card } : undefined;
      trigger.hidden = !current;
    },
  };
}
