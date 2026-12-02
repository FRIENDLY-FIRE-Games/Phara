import { documentHref, documentLocation } from "./document-media.js";
import type { Request } from "./library.js";

type Job = {
  id: number;
  instruction?: string;
  completedAt?: string;
  canceledAt?: string;
  canControl: boolean;
  provider: string;
  pages?: Page[];
};
type Page = {
  documentId: number;
  spaceId: number;
  status: string;
  attempt: number;
  version?: number;
  reason?: string;
  skipped?: { sourceId?: number; imageNumber?: number; reason: string }[];
};

const route = "/api/agent/jobs";
const statuses: Record<string, string> = {
  queued: "В очереди", preparing: "Подготовка", sent: "Ожидает ответа",
  saved: "Сохранено", unchanged: "Текст без изменений", conflict: "Конфликт версии",
  failed: "Ошибка", interrupted: "Прервано", canceled: "Отменено",
};
const reasons: Record<string, string> = {
  "write-access": "Право записи недоступно",
  "document-version": "Документ изменился. Повтор прочитает текущую версию",
  "provider-rejected": "Провайдер отклонил запрос",
  "provider-unknown": "Не удалось получить подтверждённый результат от провайдера",
  "provider-interrupted": "Сервер перезапустился после начала запроса",
  "invalid-edit": "Правка не соответствует формату документа",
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
  "agent-input": "Укажите до 20 разных документов, до 20 источников и текст до 4000 байт.",
  "agent-target": "Все выбранные документы должны быть опубликованы и доступны вам для правки.",
  "agent-policy": "Для каждого выбранного документа нужно разрешение на передачу в OpenAI и разрешённая модель.",
  "agent-disabled": "На сервере не включён провайдер поручений.",
  "agent-key": "Этот ключ уже использован для другого поручения.",
  "agent-state": "Действие недоступно для текущего состояния. Обновите результаты.",
  "not-found": "Поручение недоступно или уже удалено.",
};
const active = new Set(["queued", "preparing", "sent"]);
const retryable = new Set(["conflict", "failed", "interrupted"]);

function documentIDs(value: FormDataEntryValue | null) {
  const text = String(value ?? "").trim();
  const ids = text ? text.split(/[\s,]+/).map(part => /^[1-9]\d*$/.test(part) ? Number(part) : NaN) : [];
  if (ids.length > 20 || ids.some(id => !Number.isSafeInteger(id)) || new Set(ids).size !== ids.length) {
    throw new Error("agent-input");
  }
  return ids;
}

export function setupAgentJobs(api: Request) {
  const panel = document.querySelector<HTMLDetailsElement>("#agent-jobs")!;
  const form = panel.querySelector<HTMLFormElement>("form")!;
  const submit = form.querySelector<HTMLButtonElement>("button")!;
  const documentsField = form.querySelector<HTMLInputElement>('[name="documents"]')!;
  const picker = panel.querySelector<HTMLLabelElement>("#agent-job-picker")!;
  const select = picker.querySelector<HTMLSelectElement>("select")!;
  const status = panel.querySelector<HTMLElement>("#agent-status")!;
  const result = panel.querySelector<HTMLElement>("#agent-result")!;
  const providerNote = panel.querySelector<HTMLElement>("#agent-provider")!;
  let visible = false, available = false, busy = false;
  let provider = "";
  let request = 0, session = 0, timer: number | undefined;
  let pending: { payload: string; key: string } | undefined;

  function showError(error: unknown) {
    status.textContent = (error instanceof Error && errors[error.message]) || "Не удалось получить ответ Phara. Попробуйте снова.";
  }

  function action(label: string, path: string) {
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = label;
    button.addEventListener("click", async () => {
      if (busy) return;
      busy = button.disabled = true;
      ++request;
      window.clearTimeout(timer);
      const current = session;
      try {
        await api(path, {});
        if (current === session) await load();
      } catch (error) {
        if (current === session) showError(error);
      } finally {
        if (current === session) busy = button.disabled = false;
      }
    });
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
      const link = document.createElement("a");
      link.href = documentHref(page);
      link.textContent = `Документ №${page.documentId}`;
      item.append(link, ` · ${statuses[page.status] ?? page.status}`);
      if (page.version) item.append(` · версия ${page.version}`);
      if (page.attempt > 1) item.append(` · попытка ${page.attempt}`);
      if (page.reason && reasons[page.reason]) item.append(` · ${reasons[page.reason]}`);
      if (job.canControl && !job.canceledAt && available && job.provider === provider && retryable.has(page.status)) {
        item.append(action("Повторить", `${route}/${job.id}/pages/${page.documentId}/retry`));
      }
      if (page.skipped?.length) {
        const note = document.createElement("div");
        note.textContent = page.skipped.map(material => {
          if (material.imageNumber !== undefined) return `Вложение №${material.imageNumber} пропущено. ${reasons[material.reason] ?? "Файл недоступен"}.`;
          if (material.reason === "source-transfer") return `Источник №${material.sourceId} пропущен. Передача в OpenAI выключена.`;
          return `Источник №${material.sourceId} недоступен.`;
        }).join(" ");
        item.append(note);
      }
      list.append(item);
    }
    result.append(list);
    if (!list.childElementCount) result.append("Доступных результатов по страницам пока нет.");
    const running = job.pages?.some(page => active.has(page.status)) || (job.canControl && !job.completedAt);
    if (job.canControl && !job.canceledAt && running) result.append(action("Отменить поручение", `${route}/${job.id}/cancel`));
    if (running) timer = window.setTimeout(() => void load(), 1500);
  }

  async function load(selected?: number) {
    if (!visible || !panel.open) return;
    window.clearTimeout(timer);
    const current = ++request;
    try {
      const data = await api<{ available: boolean; provider?: string; jobs: Job[] }>(route);
      if (current !== request) return;
      available = data.available;
      provider = data.provider ?? "";
      providerNote.textContent = provider === "openai"
        ? "Разрешённые материалы будут переданы OpenAI для выполнения поручения."
        : "Локальный тестовый агент добавляет текст поручения отдельным абзацем.";
      form.hidden = !available;
      const wanted = selected ?? Number(select.value);
      select.replaceChildren(...data.jobs.map(job => new Option(`№${job.id}`, String(job.id))));
      picker.hidden = !data.jobs.length;
      if (data.jobs.some(job => job.id === wanted)) select.value = String(wanted);
      if (picker.hidden) {
        result.replaceChildren();
        status.textContent = available ? "Поручений пока нет."
          : provider === "openai" ? "OpenAI отключён в настройках сервера." : "На сервере не включён провайдер поручений.";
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

  panel.addEventListener("toggle", () => {
    if (panel.open) {
      const id = documentLocation()?.documentId;
      if (id && !documentsField.value) documentsField.value = String(id);
      void load();
    } else {
      window.clearTimeout(timer);
      ++request;
    }
  });
  select.addEventListener("change", () => { result.replaceChildren(); void load(); });
  panel.querySelector("#agent-refresh")!.addEventListener("click", () => void load());

  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (!visible || busy) return;
    busy = submit.disabled = true;
    ++request;
    window.clearTimeout(timer);
    const current = session;
    try {
      const data = new FormData(form);
      const documents = documentIDs(data.get("documents"));
      const sources = documentIDs(data.get("sources"));
      const instruction = String(data.get("instruction")).trim();
      if (!documents.length || !instruction || new TextEncoder().encode(instruction).length > 4000) {
        throw new Error("agent-input");
      }
      const input = { documents, sources, instruction };
      const payload = JSON.stringify(input);
      if (pending?.payload !== payload) pending = { payload, key: crypto.randomUUID() };
      const job = await api<{ id: number }>(route, { ...input, requestKey: pending.key });
      if (current !== session) return;
      pending = undefined;
      form.reset();
      await load(job.id);
    } catch (error) {
      if (current === session) showError(error);
    } finally {
      if (current === session) busy = submit.disabled = false;
    }
  });

  return {
    show() { visible = true; if (panel.open) void load(); },
    clear() {
      visible = busy = available = submit.disabled = false;
      provider = "";
      ++session;
      ++request;
      window.clearTimeout(timer);
      panel.open = false;
      form.hidden = picker.hidden = true;
      form.reset();
      select.replaceChildren();
      result.replaceChildren();
      status.textContent = "";
      pending = undefined;
    },
  };
}
