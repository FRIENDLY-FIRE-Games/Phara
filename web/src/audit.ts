import { documentHref } from "./document-media.js";
import type { Request } from "./library.js";

export type AuditEvent = {
  id: number;
  at: string;
  actorId?: number;
  actor?: string;
  spaceId?: number;
  space?: string;
  action: string;
  origin: "web" | "cli" | "console" | "agent" | "unknown";
  outcome: "success" | "denied" | "unknown";
  objectKind?: string;
  objectId?: number;
  relatedId?: number;
  role?: string;
};

export const actions: Record<string, string> = {
  login: "Вход",
  "account.activate": "Активация учётной записи",
  "account.invite": "Выдача приглашения",
  "account.profile.update": "Изменение профиля",
  "account.avatar.update": "Изменение аватара",
  "emoji.create": "Создание эмодзи",
  "emoji.update": "Изменение эмодзи",
  "folder.rename": "Переименование папки",
  password_changed: "Смена пароля",
  totp_requested_console: "Запуск восстановления TOTP из консоли",
  totp_requested_admin: "Запуск восстановления TOTP администратором",
  totp_changed: "Смена TOTP",
  "cli.issue": "Подключение CLI",
  "cli.revoke": "Отзыв подключения CLI",
  "service.create": "Создание служебной записи",
  "service.credential.issue": "Выпуск служебного токена",
  "service.credential.revoke": "Отзыв служебного токена",
  "settings.password-minimum": "Настройка минимальной длины пароля",
  "settings.remember-me": "Настройка срока сохранения входа",
  "registration.domains": "Настройка доменов регистрации",
  "team.create": "Создание команды",
  "team.member.set": "Назначение участника команды",
  "team.member.remove": "Удаление участника команды",
  "space.create": "Создание пространства",
  "space.owner": "Смена владельца",
  "space.domains": "Настройка доменов пространства",
  "space.emoji": "Изменение эмодзи пространства",
  "space.time-zone": "Изменение часового пояса пространства",
  "space.team.grant": "Доступ команды",
  "space.team.revoke": "Отзыв доступа команды",
  "space.service.grant": "Доступ служебной записи",
  "space.service.revoke": "Отзыв доступа служебной записи",
  "document.create": "Создание документа",
  "document.read": "Открытие документа",
  "task.read": "Открытие карточки",
  "task.create": "Создание карточки",
  "task.update": "Изменение карточки",
  "task.transition": "Переход карточки",
  "task.link": "Добавление связи карточки",
  "task.unlink": "Снятие связи карточки",
  "document.retained.read": "Чтение сохранённого черновика",
  "document.version.read": "Чтение версии",
  "document.autosave": "Автосохранение",
  "document.save": "Сохранение",
  "document.publish": "Публикация",
  "document.mode": "Смена режима редактирования",
  "document.restore": "Восстановление версии",
  "document.image.upload": "Загрузка изображения",
  "document.agent.read": "Чтение агентом",
  "document.agent.save": "Сохранение агентом",
  "task.agent.read": "Чтение карточки агентом",
  "task.agent.save": "Сохранение карточки агентом",
  "task.agent.create": "Создание карточки агентом",
  "agent.creation.skip": "Подтверждение пропуска карточки",
  "task.comment.remove": "Удаление своего комментария",
  "task.comment.hide": "Скрытие комментария",
  "agent.create": "Запуск поручения",
  "agent.cancel": "Отмена поручения",
  "agent.retry": "Повтор правки",
  "agent.openai.policy": "Настройки OpenAI на сервере",
  "space.openai.policy": "Разрешение передачи в OpenAI",
};
const kinds: Record<string, string> = {
  document: "Документ", account: "Учётная запись", service: "Служебная запись", team: "Команда", space: "Пространство", job: "Поручение",
  task: "Карточка",
  "task-comment": "Комментарий задачи",
};
const roles: Record<string, string> = {
  reader: "Читатель", editor: "Редактор", leader: "Руководитель", member: "Участник",
};
const origins = { web: "Браузер", cli: "CLI", console: "Консоль сервера", agent: "Агент", unknown: "Неизвестный источник" };
const date = new Intl.DateTimeFormat("ru", { dateStyle: "short", timeStyle: "medium" });

export function setupAudit(id: string, api: Request) {
  const details = document.querySelector<HTMLDetailsElement>(`#${id}`)!;
  const refresh = auditButton("Обновить журнал");
  const more = auditButton("Показать более ранние события");
  const status = document.createElement("p");
  status.setAttribute("role", "status");
  const scroll = document.createElement("div");
  scroll.className = "audit-table";
  const table = document.createElement("table");
  const header = table.createTHead().insertRow();
  for (const label of ["Время", "Операция", "Исполнитель", "Объект", "Результат"]) {
    const column = document.createElement("th");
    column.scope = "col";
    column.textContent = label;
    header.append(column);
  }
  const body = table.createTBody();
  scroll.append(table);
  details.append(refresh, status, scroll, more);
  let path: string | undefined;
  let before: number | undefined;
  let request = 0;
  let loading = false;

  function clear() {
    request++;
    path = undefined;
    before = undefined;
    loading = false;
    body.replaceChildren();
    status.textContent = "";
    scroll.hidden = true;
    more.hidden = true;
    refresh.disabled = false;
  }

  async function load(cursor?: number) {
    if (!path || loading) return;
    const now = ++request;
    loading = true;
    refresh.disabled = more.disabled = true;
    status.textContent = "Загружаем журнал…";
    try {
      const data = await api<{ events: AuditEvent[]; nextBefore?: number }>(path + (cursor ? `?before=${cursor}` : ""));
      if (now !== request) return;
      if (!cursor) body.replaceChildren();
      body.append(...data.events.map(eventRow));
      before = data.nextBefore;
      more.hidden = !before;
      scroll.hidden = body.rows.length === 0;
      status.textContent = scroll.hidden ? "Событий за последние 90 дней пока нет." : "";
    } catch (error) {
      if (now !== request) return;
      if (error instanceof Error && error.message === "audit-access") {
        body.replaceChildren();
        before = undefined;
        scroll.hidden = more.hidden = true;
        status.textContent = "Журнал недоступен для этой учётной записи.";
      } else {
        status.textContent = "Не удалось загрузить журнал. Попробуйте снова.";
      }
    } finally {
      if (now === request) {
        loading = false;
        refresh.disabled = more.disabled = false;
      }
    }
  }

  details.addEventListener("toggle", () => { if (details.open) void load(); });
  refresh.addEventListener("click", () => void load());
  more.addEventListener("click", () => { if (before) void load(before); });
  clear();
  return {
    clear,
    show(route: string) {
      clear();
      path = route;
      if (details.open) void load();
    },
  };
}

function auditButton(label: string) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = label;
  return button;
}

export function eventRow(event: AuditEvent) {
  const row = document.createElement("tr");
  const time = document.createElement("time");
  time.dateTime = event.at;
  time.textContent = date.format(new Date(event.at));
  row.insertCell().append(time);
  row.insertCell().textContent = `${actions[event.action] ?? event.action} · ${origins[event.origin]}`;
  row.insertCell().textContent = event.actor ?? (event.actorId ? `Учётная запись №${event.actorId}`
    : event.origin === "console" ? "Оператор сервера" : "Учётная запись неизвестна");
  const object = row.insertCell();
  if (event.space) object.append(event.space);
  if (event.objectKind && event.objectId) {
    if (event.space) object.append(" · ");
    const label = `${kinds[event.objectKind] ?? event.objectKind} №${event.objectId}`;
    if (event.objectKind === "document" && event.spaceId) {
      const link = document.createElement("a");
      link.href = documentHref({ spaceId: event.spaceId, documentId: event.objectId });
      link.textContent = label;
      object.append(link);
    } else object.append(label);
  }
  if (event.relatedId) {
    const label = event.action.startsWith("team.member.") ? "команда"
      : (event.action.startsWith("document.agent.") || event.action.startsWith("task.agent.")) ? "поручение"
      : event.action === "agent.retry" ? "документ"
      : event.objectKind === "task-comment" ? "задача"
      : event.objectKind === "task" ? "связь"
      : event.objectKind === "document" ? "версия" : "подключение";
    object.append(` · ${label} №${event.relatedId}`);
  }
  if (event.role) object.append(` · ${roles[event.role] ?? event.role}`);
  if (!object.textContent) object.textContent = "—";
  row.insertCell().textContent = event.outcome === "denied" ? "Отказано" : event.outcome === "success" ? "Выполнено" : "Неизвестно";
  return row;
}
