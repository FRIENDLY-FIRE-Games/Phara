import { nativeSessionHeaders } from "./native-session.js";
export type TaskAttachment = { id: number; name: string; size: number; preview: boolean };

function sizeLabel(size: number) {
  if (size >= 1048576 && size % 1048576 === 0) return (size / 1048576) + " МБ";
  if (size >= 1024 && size % 1024 === 0) return (size / 1024) + " КБ";
  return new Intl.NumberFormat("ru").format(size) + " байт";
}

export function taskAttachmentUpload(limit: number, submit: (file: File, feedback: HTMLElement) => Promise<void>) {
  const form = document.createElement("form");
  form.className = "task-attachment-upload";
  const label = document.createElement("label");
  label.textContent = "Файл (до " + sizeLabel(limit) + ")";
  const input = document.createElement("input");
  input.type = "file";
  input.required = true;
  label.append(input);
  const button = document.createElement("button");
  button.type = "submit";
  button.textContent = "Прикрепить файл";
  const feedback = document.createElement("p");
  feedback.className = "feedback";
  feedback.setAttribute("role", "status");
  form.append(label, button, feedback);
  form.addEventListener("submit", async event => {
    event.preventDefault();
    const file = input.files?.[0];
    if (!file || button.disabled) return;
    if (file.size > limit) {
      feedback.textContent = "Файл превышает предел " + sizeLabel(limit) + ".";
      return;
    }
    input.disabled = button.disabled = true;
    feedback.textContent = "Загружаем файл…";
    try {
      await submit(file, feedback);
      form.reset();
    } finally {
      input.disabled = button.disabled = false;
    }
  });
  return form;
}

export async function uploadTaskAttachment(route: string, file: File) {
  const response = await fetch(route, {
    method: "POST",
    headers: nativeSessionHeaders({ "X-Phara-Filename": encodeURIComponent(file.name) }),
    body: file, redirect: "error",
  });
  if (!response.ok) {
    const data = await response.json().catch(() => undefined);
    const error = data?.error;
    throw new Error(error === "task-attachment-size" ? "Файл превышает предел " + sizeLabel(data.limit) + "."
      : error === "task-attachment-name" ? "Проверьте имя файла."
      : error === "task-archived" ? "Восстановите карточку из архива, чтобы прикрепить файл."
      : error === "library-read-only" || error === "library-access" ? "Нет доступа для загрузки файла."
      : "Не удалось прикрепить файл.");
  }
  return response.json() as Promise<TaskAttachment>;
}

export function taskAttachmentList(taskRoute: string, files: TaskAttachment[], remove?: (file: TaskAttachment) => void) {
  const list = document.createElement("ul");
  list.className = "task-attachments";
  for (const file of files) {
    const route = taskRoute + "/attachments/" + file.id;
    const row = document.createElement("li");
    const link = document.createElement("a");
    link.href = route;
    link.download = file.name;
    link.textContent = file.name;
    row.append(link, ` · ${sizeLabel(file.size)} · ID ${file.id}`);
    if (remove) {
      const button = document.createElement("button");
      button.type = "button";
      button.className = "button-quiet";
      button.textContent = "Снять вложение";
      button.setAttribute("aria-label", "Снять вложение " + file.name);
      button.addEventListener("click", () => {
        if (window.confirm("Снять вложение «" + file.name + "» с карточки?")) remove(file);
      });
      row.append(button);
    }
    if (file.preview) {
      const preview = document.createElement("details");
      const summary = document.createElement("summary");
      summary.textContent = "Предпросмотр изображения";
      preview.append(summary);
      preview.addEventListener("toggle", () => {
        if (!preview.open || preview.querySelector("img")) return;
        const img = document.createElement("img");
        img.alt = file.name;
        img.src = route + "?preview=1";
        img.addEventListener("error", () => {
          img.replaceWith("Предпросмотр недоступен. Файл можно скачать по ссылке.");
        }, { once: true });
        preview.append(img);
      }, { once: true });
      row.append(preview);
    }
    list.append(row);
  }
  return list;
}
