import { paintPersonAvatar, personLabel, type PersonRef } from "./person.js";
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

export function taskAssignee(email: string | null, compact = false, profile?:PersonRef|null) {
  const person = document.createElement("span");
  person.className = "task-person";
  const label=personLabel(profile,email?(profile===null?"Пользователь недоступен":email):"Без исполнителя");
  person.title = profile?.handle ? label+" (@"+profile.handle+")" : label;
  const avatar = document.createElement("span");
  avatar.className = "task-person-avatar";
  avatar.setAttribute("aria-hidden", "true");
  if(email)paintPersonAvatar(avatar,profile,label);else avatar.textContent="–";
  if (!email) avatar.dataset.empty = "";
  const name = document.createElement("span");
  name.className = compact ? "visually-hidden" : "task-person-name";
  name.textContent = label;
  person.append(avatar, name);
  return person;
}

export const assigneeOptionLabel = (person:{email:string;person?:PersonRef|null}) => person.person ? personLabel(person.person)+" (@"+person.person.handle+")" : person.email;
