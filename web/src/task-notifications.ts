import { taskDateLabel } from "./task-fields.js";

type TaskNotification = {
  id: number;
  spaceId: number;
  taskId: number;
  commentId?: number;
  number: string;
  title: string;
  kind: "assigned" | "status" | "comment" | "mention" | "deadline-soon" | "deadline-overdue";
  deadlineDate?: string;
  createdAt: string;
  readAt: string | null;
};

type NotificationPage = { unread: number; notifications?: TaskNotification[]; next: number | null };
type API = <T>(route: string, body?: Record<string, unknown>, method?: string) => Promise<T>;

const route = "/api/task-notifications";
const labels: Record<TaskNotification["kind"], string> = {
  assigned: "Вас назначили исполнителем",
  status: "Изменился статус",
  comment: "Новый комментарий",
  mention: "Вас упомянули в комментарии",
  "deadline-soon": "Напоминание о сроке",
  "deadline-overdue": "Срок просрочен",
};
const dateFormat = new Intl.DateTimeFormat("ru", { dateStyle: "medium", timeStyle: "short" });

export function setupTaskNotifications(api: API, openTask: (space: number, task: number, comment?: number) => Promise<void>) {
  const badge = document.querySelector<HTMLElement>("#task-notification-count")!;
  const shortcut = badge.closest("button")!;
  const empty = document.querySelector<HTMLElement>("#task-notification-empty")!;
  const feedback = document.querySelector<HTMLElement>("#task-notification-feedback")!;
  const list = document.querySelector<HTMLUListElement>("#task-notification-list")!;
  const more = document.querySelector<HTMLButtonElement>("#task-notification-more")!;
  const refresh = document.querySelector<HTMLButtonElement>("#task-notification-refresh")!;
  let signedIn = false;
  let visible = false;
  let session = 0;
  let view = 0;
  let countRequest = 0;
  let listRequest = 0;
  let next: number | null = null;

  function showCount(unread: number) {
    badge.hidden = unread === 0;
    badge.textContent = unread > 99 ? "99+" : String(unread);
    shortcut.setAttribute("aria-label", unread ? `Уведомления, непрочитанных ${unread}` : "Уведомления");
  }

  async function refreshCount() {
    if (!signedIn || document.hidden) return;
    const request = ++countRequest;
    try {
      const { unread } = await api<NotificationPage>(route + "?summary=1");
      if (countRequest === request) showCount(unread);
    } catch { /* The full list has its own error message and retry. */ }
  }

  async function load(before?: number) {
    const request = ++listRequest;
    const counter = ++countRequest;
    more.disabled = true;
    refresh.disabled = true;
    feedback.textContent = "";
    try {
      const page = await api<NotificationPage>(route + (before ? `?before=${before}` : ""));
      if (listRequest !== request) return;
      if (countRequest === counter) showCount(page.unread);
      const rows = (page.notifications ?? []).map(render);
      if (before) list.append(...rows);
      else list.replaceChildren(...rows);
      next = page.next;
      more.hidden = next === null;
      empty.hidden = list.childElementCount > 0;
      if (before) rows[0]?.querySelector("button")?.focus();
    } catch {
      if (listRequest === request) feedback.textContent = "Не удалось загрузить уведомления.";
    } finally {
      if (listRequest === request) {
        more.disabled = false;
        refresh.disabled = false;
      }
    }
  }

  function render(note: TaskNotification) {
    const row = document.createElement("li");
    const button = document.createElement("button");
    const task = document.createElement("strong");
    const event = document.createElement("span");
    const time = document.createElement("time");
    row.classList.toggle("unread", note.readAt === null);
    button.type = "button";
    task.textContent = `${note.number} ${note.title}`;
    const label = note.deadlineDate ? labels[note.kind] + " · " + taskDateLabel(note.deadlineDate) : labels[note.kind];
    event.textContent = note.readAt ? label : "Непрочитано · " + label;
    time.dateTime = note.createdAt;
    time.textContent = dateFormat.format(new Date(note.createdAt));
    button.append(task, event, time);
    button.addEventListener("click", async () => {
      const account = session;
      const openedView = view;
      button.disabled = true;
      feedback.textContent = "";
      try {
        await api(`${route}/${note.id}/read`, undefined, "PUT");
        if (session !== account) return;
        row.classList.remove("unread");
        event.textContent = label;
        void refreshCount();
        if (view === openedView) await openTask(note.spaceId, note.taskId, note.commentId);
      } catch (error) {
        if (session !== account || view !== openedView) return;
        if (error instanceof Error && error.message === "task-notification-missing") {
          await load();
          if (session === account && view === openedView) feedback.textContent = "Уведомление больше недоступно.";
        } else feedback.textContent = "Не удалось открыть задачу из уведомления.";
      } finally {
        button.disabled = false;
      }
    });
    row.append(button);
    return row;
  }

  refresh.addEventListener("click", () => { void load(); });
  more.addEventListener("click", () => { if (next !== null) void load(next); });
  window.setInterval(() => { void refreshCount(); }, 30_000);
  document.addEventListener("visibilitychange", () => { void refreshCount(); });

  return {
    setActive(active: boolean) {
      if (visible === active) return;
      view++;
      visible = active;
      if (visible && signedIn) void load();
      else listRequest++;
    },
    setSignedIn(active: boolean) {
      if (signedIn === active) return;
      session++;
      signedIn = active;
      if (signedIn) {
        if (visible) void load();
        else void refreshCount();
      } else {
        listRequest++;
        countRequest++;
        next = null;
        list.replaceChildren();
        feedback.textContent = "";
        empty.hidden = true;
        more.hidden = true;
        showCount(0);
      }
    },
  };
}
