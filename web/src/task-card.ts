import type {PersonRef} from "./person.js";
import type {TaskKind} from "./task-hierarchy.js";
export type Card = {
  id: number; number: string; title: string; statusId: number; status: string;
  completed: boolean; version: number; assigneeId: number | null; assigneeEmail: string | null; assigneePerson?:PersonRef|null; archived: boolean;
  kind: TaskKind; parentId: number | null;
  assignedToMe: boolean; createdByMe: boolean; watching: boolean; watchingManually: boolean;
  dueDate: string | null; overdue: boolean;
};
