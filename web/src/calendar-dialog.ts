// What the task dialog and the category dialog share.
import { element } from "./calendar-grid.js";
import type { CalendarRequest, CalendarScope } from "./calendar-requests.js";

export type CalendarSend = (request: CalendarRequest, key: string) => Promise<unknown>;
export type CalendarRemoval = { label: string; confirm: string; request(): CalendarRequest };

const MESSAGES: Record<string, string> = {
  "calendar-conflict": "Запись уже изменили. Закройте окно и откройте его снова.",
  "calendar-forbidden": "Нет прав на это изменение.",
  "calendar-not-found": "Задача или категория больше не доступна.",
  "calendar-schedule": "Проверьте даты, время и окончание повтора.",
  "calendar-editor": "Не найден активный пользователь с таким адресом.",
  "calendar-queued": "Изменения сохранены на устройстве, ожидают отправки.",
  "calendar-unsent": "Эта запись ещё не отправлена на сервер. Повторите после отправки.",
};
export const calendarMessage = (error: unknown) => error instanceof Error && MESSAGES[error.message] || "Не удалось сохранить. Проверьте связь и повторите.";

export function field<T extends HTMLElement>(parent: HTMLElement, label: string, control: T) {
  const node = element("label", "calendar-field");
  node.append(element("span", "", label), control);
  parent.append(node);
  return control;
}
export function input(type: string, value: string) {
  const node = document.createElement("input");
  node.type = type;
  node.value = value;
  return node;
}
function button(text: string, type: "button" | "submit" = "button") {
  const node = element("button", "", text);
  node.type = type;
  return node;
}

export function calendarDialog(label: string, send: CalendarSend, changed: () => void) {
  const dialog = element("dialog", "form-dialog calendar-editor");
  dialog.setAttribute("aria-label", label);
  const form = element("form", "calendar-form");
  const status = element("p", "calendar-status");
  status.setAttribute("role", "status");
  const remove = button(""), cancel = button("Отмена"), save = button("Сохранить", "submit");

  // A repeated attempt of the same change keeps its key.
  const keys = new Map<string, string>();
  let busy = false, closed = false;
  async function run(requests: CalendarRequest[]) {
    if (busy || closed || !dialog.open) return;
    busy = true;
    status.textContent = "";
    save.disabled = remove.disabled = true;
    try {
      for (const request of requests) {
        if (closed || !dialog.open) break;
        const text = JSON.stringify(request);
        const key = keys.get(text) ?? crypto.randomUUID();
        keys.set(text, key);
        await send(request, key);
      }
      if (dialog.open) dialog.close();
    } catch (error) {
      status.textContent = calendarMessage(error);
    } finally {
      busy = false;
      save.disabled = remove.disabled = false;
      if (requests.length) changed();
    }
  }

  // Call after the fields are in the form.
  function show(removal?: CalendarRemoval) {
    const actions = element("div", "calendar-actions");
    if (removal) {
      let armed = false;
      remove.textContent = removal.label;
      remove.addEventListener("click", () => {
        if (armed) return void run([removal.request()]);
        armed = true;
        remove.textContent = removal.confirm;
      });
      actions.append(remove);
    }
    actions.append(cancel, save);
    form.append(status, actions);
    dialog.append(form);
    cancel.addEventListener("click", () => { closed = true; if (dialog.open) dialog.close(); });
    dialog.addEventListener("close", () => { closed = true; dialog.remove(); });
    document.body.append(dialog);
    dialog.showModal();
    return dialog;
  }
  return { form, status, save, run, show };
}

export const askCalendarScope = () => askCalendar("Повторяющаяся задача", "Что изменить?",
  [["this", "Только это"], ["following", "Это и следующие"], ["all", "Все"], ["", "Отмена"]]) as Promise<CalendarScope | undefined>;

// Resolves to nothing when the dialog is dismissed or the chosen value is empty.
export function askCalendar(label: string, text: string, choices: [string, string][]) {
  const dialog = element("dialog", "form-dialog calendar-editor");
  dialog.setAttribute("aria-label", label);
  const form = element("form", "calendar-form");
  form.method = "dialog";
  form.append(element("p", "", text));
  for (const [value, name] of choices) {
    const choice = button(name, "submit");
    choice.value = value;
    form.append(choice);
  }
  dialog.append(form);
  document.body.append(dialog);
  dialog.showModal();
  return new Promise<string | undefined>(resolve => dialog.addEventListener("close", () => {
    dialog.remove();
    resolve(dialog.returnValue || undefined);
  }));
}
