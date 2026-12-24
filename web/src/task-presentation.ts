import type { Card } from "./tasks.js";
import type { TaskKind } from "./task-hierarchy.js";

export function taskTypeIcon(kind: TaskKind, label: string) {
  const icon = document.createElement("span");
  icon.className = "task-type-icon";
  icon.dataset.kind = kind;
  icon.title = label;
  icon.setAttribute("aria-label", label);
  icon.setAttribute("role", "img");
  icon.textContent = kind === "epic" ? "◆" : kind === "subtask" ? "↳" : "✓";
  return icon;
}

export function taskStatusBadge(card: Pick<Card, "status" | "statusId" | "completed" | "archived">, initialId?: number) {
  const badge = document.createElement("span");
  badge.className = "task-status-badge";
  badge.dataset.state = card.archived ? "archived" : card.completed ? "completed" : card.statusId === initialId ? "initial" : "active";
  badge.textContent = card.status + (card.archived ? " · Архив" : "");
  badge.title = card.status + (card.completed ? " · Завершена" : "") + (card.archived ? " · В архиве" : "");
  return badge;
}

export function taskAssignee(email: string | null, compact = false) {
  const person = document.createElement("span");
  person.className = "task-person";
  person.title = email ?? "Без исполнителя";
  const avatar = document.createElement("span");
  avatar.className = "task-person-avatar";
  avatar.setAttribute("aria-hidden", "true");
  avatar.textContent = email?.slice(0, 1).toUpperCase() ?? "–";
  if (!email) avatar.dataset.empty = "";
  const name = document.createElement("span");
  name.className = compact ? "visually-hidden" : "task-person-name";
  name.textContent = email ?? "Без исполнителя";
  person.append(avatar, name);
  return person;
}
