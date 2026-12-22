import { documentHref } from "./document-media.js";
import type { Request } from "./library.js";
import { renderAgentCreation, type CreationItem } from "./agent-creation.js";

type Job = {
  id: number;
  instruction?: string;
  completedAt?: string;
  canceledAt?: string;
  canControl: boolean;
  canCancel: boolean;
  provider: string;
  pages?: Page[];
};
type Page = {
  documentId?: number;
  taskId?: number;
  spaceId: number;
  status: string;
  attempt: number;
  version?: number;
  reason?: string;
  skipped?: { sourceId?: number; imageNumber?: number; attachmentId?: number; reason: string }[];
  canRetry?: boolean;
  waitingFor?: { documentId?: number; taskId?: number; status?: string; creation?: boolean }[];
  creation?: boolean;
  items?: CreationItem[];
};

const route = "/api/agent/jobs";
const statuses: Record<string, string> = {
  waiting: "Ждёт сохранения другой правки", queued: "В очереди", preparing: "Подготовка", sent: "Ожидает ответа",
  saved: "Сохранено", unchanged: "Без изменений", conflict: "Конфликт версии",
  failed: "Ошибка", interrupted: "Прервано", canceled: "Отменено",
};
const reasons: Record<string, string> = {
  "write-access": "Право записи недоступно",
  "document-version": "Документ изменился. Повтор прочитает текущую версию",
  "provider-rejected": "Провайдер отклонил запрос",
  "provider-unknown": "Не удалось получить подтверждённый результат от провайдера",
  "provider-interrupted": "Сервер перезапустился после начала запроса",
  "invalid-edit": "Правка не соответствует формату документа",
  "invalid-creation-plan": "Агент вернул недопустимый список карточек",
  "creation-attention": "Уточните позиции, которые ждут решения",
  "source-version": "Документ-источник изменился. Повтор прочитает новую версию",
  "source-unavailable": "Документ-источник недоступен",
  "source-transfer": "Передача документа-источника отключена",
  "task-version": "Карточка изменилась. Повтор прочитает текущую версию",
  "task-archived": "Карточка в архиве",
  "invalid-task-edit": "Правка карточки недопустима",
  "invalid-task-attachment-edit": "Агент предложил операцию с вложением вне разрешённого списка",
  "task-attachment-unavailable": "Вложение недоступно для копирования или снятия",
  "attachment-provider": "Для работы с вложениями нужен OpenAI",
  "attachment-source-unavailable": "Вложение недоступно для копирования",
  "attachment-source-transfer": "Передача сведений о вложении в OpenAI отключена",
  "attachment-input-unavailable": "Содержимое вложения недоступно",
  "attachment-input-transfer": "Передача содержимого вложения в OpenAI отключена",
  "attachment-input-model": "Для PDF и изображений нужна модель с разрешённым анализом изображений",
  "attachment-input-format": "Формат содержимого вложения не поддерживается",
  "attachment-input-limit": "Превышен лимит размера содержимого вложений",
  "task-transition-forbidden": "Переход статуса запрещён",
  "task-assignee": "Исполнитель недоступен",
  "task-date-field": "Поле даты недоступно",
  "task-text-field": "Текстовое поле недоступно",
  "task-number-field": "Числовое поле недоступно",
  "task-date-required": "Не указана обязательная дата",
  "task-text-required": "Не заполнено обязательное поле",
  "task-number-required": "Не заполнено обязательное числовое поле",
  "task-date-value": "Недопустимая дата",
  "task-text-value": "Недопустимое текстовое значение",
  "task-number-value": "Недопустимое число",
  "task-checkbox-field": "Поле-флажок недоступно",
  "task-checkbox-required": "Не заполнен обязательный флажок",
  "task-checkbox-value": "Выберите «Да» или «Нет»",
  "task-list-field": "Список недоступен",
  "task-list-required": "Не заполнен обязательный список",
  "task-list-value": "Выберите действующие варианты списка",
  "task-list-limit": "Оставьте одно значение списка",
  "task-employee-field": "Поле сотрудника недоступно",
  "task-employee-required": "Не заполнено обязательное поле сотрудника",
  "task-employee-value": "Выберите действующих редакторов пространства",
  "task-employee-limit": "Оставьте одного сотрудника",
  "provider-disabled": "Администратор отключил OpenAI",
  "target-transfer": "Владелец отключил передачу в OpenAI",
  "model-unavailable": "Модель пространства удалена из разрешённого списка",
  "provider-incomplete": "OpenAI вернул незавершённый результат",
  "provider-refusal": "Модель отклонила поручение",
  "provider-quota": "Исчерпан лимит OpenAI",
  "provider-config": "OpenAI отклонил учётные данные сервера",
  "provider-input": "OpenAI отклонил параметры запроса или входные материалы",
  "image-format": "Формат изображения недоступен выбранной модели",
  "image-unavailable": "Изображение недоступно",
  "image-limit": "Превышен лимит изображений OpenAI",
};
const errors: Record<string, string> = {
  "agent-input": "Укажите цели или пространство для создания карточек и текст поручения до 4000 байт.",
  "agent-condition": "Для каждого условия выберите две разные цели поручения. Условия должны быть уникальными.",
  "agent-condition-cycle": "Правки зависят друг от друга по кругу. Измените условия запуска.",
  "agent-target": "Проверьте доступ на редактирование целей, публикацию документов и состояние карточек.",
  "agent-policy": "Для каждой цели нужно разрешение на передачу в OpenAI и разрешённая модель.",
  "agent-disabled": "На сервере не включён провайдер поручений.",
  "tasks-disabled": "Модуль задач закрыт. Можно запускать поручения по документам.",
  "agent-key": "Этот ключ уже использован для другого поручения.",
  "agent-state": "Действие недоступно для текущего состояния. Обновите результаты.",
  "not-found": "Поручение недоступно или уже удалено.",
};
const active = new Set(["queued", "preparing", "sent"]);
type Target = { kind: "document" | "task"; id: number; label: string; space?: string };
type AgentSpace = { id: number; name: string; role: string };

function targetIDs(value: FormDataEntryValue | null) {
  const text = String(value ?? "").trim();
  const ids = text ? text.split(/[\s,]+/).map(part => /^[1-9]\d*$/.test(part) ? Number(part) : NaN) : [];
  if (ids.length > 20 || ids.some(id => !Number.isSafeInteger(id)) || new Set(ids).size !== ids.length) {
    throw new Error("agent-input");
  }
  return ids;
}

export function setupAgentJobs(api: Request, openTask: (space: number, task: number) => Promise<void>) {
  const panel = document.querySelector<HTMLElement>("#agent-jobs")!;
  const form = panel.querySelector<HTMLFormElement>("form")!;
  const submit = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  const documentsField = form.querySelector<HTMLInputElement>('[name="documents"]')!;
  const tasksField = form.querySelector<HTMLInputElement>('[name="tasks"]')!;
  const attachmentOptions = form.querySelectorAll<HTMLLabelElement>("#agent-attachment-sources, #agent-attachment-inputs");
  const createIn = form.querySelector<HTMLSelectElement>("[name=createTasksIn]")!;
  const creationSource = form.querySelector<HTMLElement>("#agent-creation-source")!;
  const conditions = form.querySelector<HTMLFieldSetElement>("#agent-conditions")!;
  const conditionRows = conditions.querySelector<HTMLElement>("#agent-condition-rows")!;
  const addCondition = conditions.querySelector<HTMLButtonElement>("#agent-add-condition")!;
  const picker = panel.querySelector<HTMLLabelElement>("#agent-job-picker")!;
  const select = picker.querySelector<HTMLSelectElement>("select")!;
  const status = panel.querySelector<HTMLElement>("#agent-status")!;
  const result = panel.querySelector<HTMLElement>("#agent-result")!;
  const providerNote = panel.querySelector<HTMLElement>("#agent-provider")!;
  const availability = panel.querySelector<HTMLElement>("#agent-availability")!;
  const feedback = panel.querySelector<HTMLElement>("#agent-create-status")!;
  const instructionField = form.querySelector<HTMLTextAreaElement>("[name=instruction]")!;
  const targetQuery = form.querySelector<HTMLInputElement>("#agent-target-query")!;
  const targetSearch = form.querySelector<HTMLButtonElement>("#agent-target-search")!;
  const targetStatus = form.querySelector<HTMLElement>("#agent-target-status")!;
  const targetResults = form.querySelector<HTMLUListElement>("#agent-target-results")!;
  const targetSelected = form.querySelector<HTMLUListElement>("#agent-target-selected")!;
  const labels = new Map<string, Target>();
  let activeView = false;
  let searchRequest = 0;
  let focusInstruction = false;
  let visible = false, available = false, busy = false;
  let tasksEnabled = false;
  let provider = "";
  let request = 0, session = 0, timer: number | undefined;
  let pending: { payload: string; key: string } | undefined;

  function targetKey(kind: Target["kind"], id: number) { return `${kind}:${id}`; }

  function addTarget(target: Target) {
    const field = target.kind === "document" ? documentsField : tasksField;
    try {
      const ids = targetIDs(field.value);
      if (!ids.includes(target.id)) {
        if (targetIDs(documentsField.value).length + targetIDs(tasksField.value).length >= 20) {
          targetStatus.textContent = "В одном поручении можно выбрать до 20 материалов.";
          return;
        }
        field.value = [...ids, target.id].join(", ");
      }
      labels.set(targetKey(target.kind, target.id), target);
      updateConditions();
      targetStatus.textContent = `Добавлено: ${target.label}`;
    } catch {
      targetStatus.textContent = "Проверьте номера материалов в расширенных параметрах.";
    }
  }

  function updateConditions() {
    let targets: (Target & { key: string })[] = [];
    try {
      targets = [
        ...targetIDs(documentsField.value).map(id => ({ key: `doc:${id}`, kind: "document" as const, id,
          label: labels.get(targetKey("document", id))?.label ?? `Документ №${id}` })),
        ...(tasksEnabled ? targetIDs(tasksField.value) : []).map(id => ({ key: `task:${id}`, kind: "task" as const, id,
          label: labels.get(targetKey("task", id))?.label ?? `Карточка №${id}` })),
      ];
    } catch {
      // The form shows the input error on submit.
    }
    targetSelected.replaceChildren(...targets.map(target => {
      const row = document.createElement("li");
      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "button-quiet";
      remove.textContent = "Убрать";
      remove.setAttribute("aria-label", `Убрать: ${target.label}`);
      remove.addEventListener("click", () => {
        const field = target.kind === "document" ? documentsField : tasksField;
        field.value = targetIDs(field.value).filter(id => id !== target.id).join(", ");
        updateConditions();
        targetStatus.textContent = `Убрано: ${target.label}`;
        (targetSelected.querySelector("button") ?? targetQuery).focus();
      });
      row.append(target.label, remove);
      return row;
    }));
    creationSource.hidden = !tasksEnabled || !createIn.value;
    const showAttachments = provider === "openai" && targets.some(target => target.key.startsWith("task:"));
    for (const option of attachmentOptions) {
      option.hidden = option.querySelector("input")!.disabled = !showAttachments;
    }
    const canAdd = targets.length >= (createIn.value ? 1 : 2) && targets.length <= 20;
    conditions.hidden = !canAdd && !conditionRows.childElementCount;
    addCondition.disabled = !canAdd;
    for (const select of conditionRows.querySelectorAll<HTMLSelectElement>("select")) {
      const current = select.value;
      select.replaceChildren(new Option("Выберите цель", ""),
        ...targets.map(target => new Option(target.label, target.key)));
      if (createIn.value && select.name === "prerequisite") select.append(new Option("Создание карточек", "create:all"));
      select.value = Array.from(select.options).some(option => option.value === current) ? current : "";
    }
  }

  async function searchTargets() {
    const query = targetQuery.value.trim();
    if (!query) { targetStatus.textContent = "Введите название или номер."; return; }
    const current = ++searchRequest;
    targetResults.replaceChildren();
    targetStatus.textContent = "Ищем…";
    const params = `?${new URLSearchParams({ q: query, editable: "1" })}`;
    try {
      const [documents, tasks] = await Promise.all([
        api<{ documentId: number; title: string; space: string }[]>("/api/document-link-targets" + params),
        tasksEnabled ? api<{ results: { taskId: number; number: string; title: string; space: string }[] }>("/api/tasks/search" + params) : undefined,
      ]);
      if (current !== searchRequest) return;
      const hits: Target[] = [
        ...documents.map(hit => ({ kind: "document" as const, id: hit.documentId, label: hit.title, space: hit.space })),
        ...(tasks?.results ?? []).map(hit => ({ kind: "task" as const, id: hit.taskId, label: `${hit.number} ${hit.title}`, space: hit.space })),
      ];
      targetStatus.textContent = hits.length ? "Выберите материалы из результатов." : "Нет совпадений среди материалов с доступом на правку. Уточните запрос.";
      targetResults.replaceChildren(...hits.map(hit => {
        const row = document.createElement("li");
        const button = document.createElement("button");
        button.type = "button";
        button.textContent = hit.label;
        button.addEventListener("click", () => addTarget(hit));
        const meta = document.createElement("small");
        meta.textContent = `${hit.kind === "document" ? `Документ №${hit.id}` : "Задача"} · ${hit.space}`;
        row.append(button, meta);
        return row;
      }));
    } catch {
      if (current === searchRequest) targetStatus.textContent = "Не удалось найти материалы. Попробуйте ещё раз.";
    }
  }

  targetSearch.addEventListener("click", () => void searchTargets());
  targetQuery.addEventListener("keydown", event => {
    if (event.key !== "Enter" || event.isComposing) return;
    event.preventDefault();
    void searchTargets();
  });
  targetQuery.addEventListener("input", () => {
    ++searchRequest;
    targetResults.replaceChildren();
    targetStatus.textContent = "";
  });
  createIn.addEventListener("change", updateConditions);
  for (const input of [documentsField, tasksField]) input.addEventListener("input", updateConditions);
  addCondition.addEventListener("click", () => {
    const row = document.createElement("div");
    row.className = "agent-condition";
    const dependent = document.createElement("select");
    dependent.required = true;
    dependent.name = "dependent";
    const prerequisite = document.createElement("select");
    prerequisite.required = true;
    prerequisite.name = "prerequisite";
    const later = document.createElement("label");
    later.append("Выполнить правку", dependent);
    const earlier = document.createElement("label");
    earlier.append("После сохранения правки", prerequisite);
    const remove = document.createElement("button");
    remove.type = "button";
    remove.className = "button-quiet";
    remove.textContent = "Убрать условие";
    remove.addEventListener("click", () => {
      row.remove();
      updateConditions();
      (addCondition.disabled ? documentsField : addCondition).focus();
    });
    row.append(later, earlier, remove);
    conditionRows.append(row);
    updateConditions();
    dependent.focus();
  });

  function showError(error: unknown) {
    status.textContent = (error instanceof Error && errors[error.message]) || "Не удалось получить ответ Phara. Попробуйте снова.";
  }

  async function act(button: HTMLButtonElement, path: string, body: Record<string, unknown>) {
    if (busy) return;
    busy = button.disabled = true;
    ++request;
    window.clearTimeout(timer);
    const current = session;
    try {
      await api(path, body);
      if (current === session) await load();
    } catch (error) {
      if (current === session) showError(error);
    } finally {
      if (current === session) busy = button.disabled = false;
    }
  }

  function action(label: string, path: string, body: Record<string, unknown> = {}) {
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = label;
    button.addEventListener("click", () => void act(button, path, body));
    return button;
  }

  function render(job: Job) {
    const heading = document.createElement("h3");
    heading.textContent = `Поручение №${job.id}`;
    result.replaceChildren(heading);
    if (job.instruction !== undefined) {
      const instruction = document.createElement("p");
      instruction.textContent = job.instruction;
      result.append(instruction);
    }
    const list = document.createElement("ul");
    for (const page of job.pages ?? []) {
      const item = document.createElement("li");
      if (page.creation) {
        item.append("Создание карточек");
      } else if (page.taskId) {
        const button = document.createElement("button");
        button.type = "button";
        button.className = "button-quiet";
        button.textContent = `Карточка · ID ${page.taskId}`;
        button.addEventListener("click", () => {
          void openTask(page.spaceId, page.taskId!).catch(showError);
        });
        item.append(button);
      } else if (page.documentId) {
        const link = document.createElement("a");
        link.href = documentHref({ spaceId: page.spaceId, documentId: page.documentId });
        link.textContent = `Документ №${page.documentId}`;
        item.append(link);
      }
      const label = page.creation && page.status === "waiting" ? "Ждёт решения по карточкам" : statuses[page.status] ?? page.status;
      item.append(" · " + label);
      if (page.version) item.append(` · версия ${page.version}`);
      if (page.attempt > 1) item.append(` · попытка ${page.attempt}`);
      if (page.reason && reasons[page.reason]) item.append(` · ${reasons[page.reason]}`);
      if (job.canControl && !job.canceledAt && available && job.provider === provider && page.canRetry) {
        const target = page.creation ? "creation" : page.taskId ? `tasks/${page.taskId}` : `pages/${page.documentId}`;
        item.append(action("Повторить", `${route}/${job.id}/${target}/retry`));
      }
      if (page.waitingFor?.length) {
        const note = document.createElement("div");
        note.textContent = page.waitingFor.map(target => {
          if (!target.status) return "Результат другой цели недоступен";
          const label = target.creation ? "Создание карточек" : target.taskId ? `Карточка · ID ${target.taskId}` : `Документ №${target.documentId}`;
          return label + " · " + (statuses[target.status] ?? target.status);
        }).join(" / ");
        item.append(note);
      }
      if (page.skipped?.length) {
        const note = document.createElement("div");
        note.textContent = page.skipped.map(material => {
          if (material.attachmentId !== undefined) return `Вложение · ID ${material.attachmentId}. ${reasons[material.reason] ?? "Пропущено"}.`;
          if (material.reason === "creation-context-unavailable") return "Карточки из этапа создания недоступны.";
          if (material.reason === "creation-context-transfer") return "Передача сведений о карточках из этапа создания в OpenAI отключена.";
          if (material.imageNumber !== undefined) return `Вложение №${material.imageNumber} пропущено. ${reasons[material.reason] ?? "Файл недоступен"}.`;
          if (material.reason === "source-transfer") return `Источник №${material.sourceId} пропущен. Передача в OpenAI выключена.`;
          return `Источник №${material.sourceId} недоступен.`;
        }).join(" ");
        item.append(note);
      }
      if (page.items?.length) {
        const itemPath = (id: string) => route + "/" + job.id + "/creation/items/" + encodeURIComponent(id);
        item.append(renderAgentCreation(page.items, { api, spaceId: page.spaceId, attempt: page.attempt }, id => void openTask(page.spaceId, id).catch(showError),
          (label, id, body) => action(label, itemPath(id), body),
          (button, id, body) => void act(button, itemPath(id), body), reasons));
      }
      list.append(item);
    }
    result.append(list);
    if (!list.childElementCount) result.append("Доступных результатов по целям пока нет.");
    const running = job.pages?.some(page => active.has(page.status)) || (job.canControl && !job.completedAt);
    if (job.canCancel) result.append(action("Отменить поручение", `${route}/${job.id}/cancel`));
    if (running) timer = window.setTimeout(pollResults, 1500);
  }

  function pollResults() {
    if (result.contains(document.activeElement) && document.activeElement?.closest("form")) {
      timer = window.setTimeout(pollResults, 1500);
      return;
    }
    void load();
  }

  async function load(selected?: number) {
    if (!visible || !activeView) return;
    window.clearTimeout(timer);
    const current = ++request;
    try {
      const data = await api<{ available: boolean; provider?: string; jobs: Job[] }>(route);
      if (current !== request) return;
      available = data.available;
      provider = data.provider ?? "";
      updateConditions();
      providerNote.textContent = provider === "openai"
        ? "Разрешённые материалы будут переданы OpenAI для выполнения поручения."
        : "Локальный тестовый агент добавляет текст поручения в документ или описание либо создаёт одну карточку.";
      availability.textContent = available ? "" : provider === "openai" ? "OpenAI отключён в настройках сервера."
        : "Агент не настроен. Обратитесь к администратору.";
      if (available && tasksEnabled && form.hidden) {
        const spaces = await api<AgentSpace[]>("/api/spaces");
        if (current !== request) return;
        createIn.options.length = 1;
        createIn.append(...spaces.filter(space => space.role === "editor").map(space => new Option(space.name, String(space.id))));
      }
      form.hidden = !available;
      if (available && focusInstruction) instructionField.focus();
      focusInstruction = false;
      const wanted = selected ?? Number(select.value);
      select.replaceChildren(...data.jobs.map(job => new Option(`№${job.id}`, String(job.id))));
      picker.hidden = !data.jobs.length;
      if (data.jobs.some(job => job.id === wanted)) select.value = String(wanted);
      if (picker.hidden) {
        result.replaceChildren();
        status.textContent = "Поручений пока нет.";
        return;
      }
      const job = await api<Job>(`${route}/${select.value}`);
      if (current !== request) return;
      status.textContent = "";
      render(job);
    } catch (error) {
      if (current === request) {
        result.replaceChildren();
        showError(error);
      }
    }
  }

  select.addEventListener("change", () => { result.replaceChildren(); void load(); });
  panel.querySelector("#agent-refresh")!.addEventListener("click", () => void load());

  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (!visible || busy) return;
    busy = submit.disabled = true;
    feedback.textContent = "";
    ++request;
    window.clearTimeout(timer);
    const current = session;
    try {
      const data = new FormData(form);
      const documents = targetIDs(data.get("documents"));
      const tasks = targetIDs(data.get("tasks"));
      const sources = targetIDs(data.get("sources"));
      const attachmentSources = targetIDs(data.get("attachmentSources"));
      const attachmentInputs = targetIDs(data.get("attachmentInputs"));
      const instruction = String(data.get("instruction")).trim();
      const createTasksIn = tasksEnabled ? Number(createIn.value) : 0;
      const source = createTasksIn ? targetIDs(data.get("sourceDoc")) : [];
      if (source.length > 1 || (!documents.length && !tasks.length && !createTasksIn) || documents.length + tasks.length > 20 || !instruction || new TextEncoder().encode(instruction).length > 4000) {
        throw new Error("agent-input");
      }
      const prerequisites = data.getAll("prerequisite");
      const after = data.getAll("dependent").map((target, index) => String(target) + "=" + prerequisites[index]);
      const input = { documents, tasks, sources, attachmentSources, attachmentInputs, instruction, after, createTasksIn, sourceDoc: source[0] ?? 0 };
      const payload = JSON.stringify(input);
      if (pending?.payload !== payload) pending = { payload, key: crypto.randomUUID() };
      const job = await api<{ id: number }>(route, { ...input, requestKey: pending.key });
      if (current !== session) return;
      pending = undefined;
      form.reset();
      labels.clear();
      ++searchRequest;
      targetResults.replaceChildren();
      targetStatus.textContent = "";
      conditionRows.replaceChildren();
      updateConditions();
      await load(job.id);
    } catch (error) {
      if (current === session) {
        feedback.textContent = errors[error instanceof Error ? error.message : ""] ?? "Не удалось запустить поручение. Попробуйте снова.";
      }
    } finally {
      if (current === session) busy = submit.disabled = false;
    }
  });

  return {
    addTarget(target: Target) {
      addTarget(target);
      if (!form.hidden) instructionField.focus();
      else focusInstruction = true;
    },
    setActive(value: boolean) {
      if (value === activeView) return;
      activeView = value;
      if (value) void load();
      else {
        window.clearTimeout(timer);
        ++request;
        ++searchRequest;
        focusInstruction = false;
        targetStatus.textContent = "";
      }
    },
    show(enabled: boolean) {
      tasksEnabled = enabled;
      for (const control of [tasksField, createIn]) control.closest("label")!.hidden = control.disabled = !enabled;
      visible = true;
      updateConditions();
      if (activeView) void load();
    },
    clear() {
      visible = busy = available = submit.disabled = false;
      provider = "";
      ++session;
      ++request;
      window.clearTimeout(timer);
      ++searchRequest;
      labels.clear();
      targetResults.replaceChildren();
      targetStatus.textContent = feedback.textContent = "";
      availability.textContent = "Проверяем доступность агента…";
      form.hidden = picker.hidden = true;
      form.reset();
      createIn.replaceChildren(new Option("Не создавать карточки", ""));
      conditionRows.replaceChildren();
      updateConditions();
      select.replaceChildren();
      result.replaceChildren();
      status.textContent = "";
      pending = undefined;
    },
  };
}
