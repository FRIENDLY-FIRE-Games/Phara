import { personAvatar, personLabel, type PersonRef } from "./person.js";
import type { Request } from "./library.js";

export type MentionRecipient = { id: number; email?: string } & Partial<PersonRef>;
export const mentionPerson = (person: MentionRecipient): PersonRef | null => person.handle && person.displayName ? person as PersonRef : null;
export const mentionLabel = (person: MentionRecipient) => personLabel(mentionPerson(person),person.email || "Пользователь недоступен");

export function taskCommentMentionPicker(api: Request, route: string, selected: MentionRecipient[]) {
  const root = document.createElement("div");
  const chosen = document.createElement("div");
  const panel = document.createElement("details");
  const summary = document.createElement("summary");
  const label = document.createElement("label");
  const query = document.createElement("input");
  const feedback = document.createElement("p");
  const results = document.createElement("div");
  let request = 0;

  function button(text: string, run: () => void) {
    const control = document.createElement("button");
    control.type = "button";
    control.disabled = query.disabled;
    control.className = "button-quiet";
    control.textContent = text;
    control.addEventListener("click", run);
    return control;
  }

  function renderSelected() {
    chosen.replaceChildren(...selected.map(person => {
      const remove = button(`@${mentionLabel(person)} ×`, () => {
        selected.splice(selected.indexOf(person), 1);
        renderSelected();
        panel.open = true;
        query.focus();
        void search();
      });
      remove.title = person.handle ? "@" + person.handle : mentionLabel(person);
      remove.setAttribute("aria-label", `Убрать упоминание ${mentionLabel(person)}`);
      return remove;
    }));
  }

  async function search() {
    if (query.disabled) return;
    const current = ++request;
    results.replaceChildren();
    feedback.textContent = "Ищем сотрудников…";
    try {
      const people = await api<MentionRecipient[]>(`${route}/mention-targets?${new URLSearchParams({ q: query.value })}`);
      if (request !== current || !root.isConnected) return;
      const options = people.filter(person => !selected.some(item => item.id === person.id));
      feedback.textContent = options.length ? "" : "Подходящих сотрудников нет.";
      results.replaceChildren(...options.map(person => {
        const add = button(mentionLabel(person), () => {
          selected.push(person);
          renderSelected();
          add.remove();
          query.focus();
        });
        add.prepend(personAvatar(mentionPerson(person),mentionLabel(person)));
        if (person.handle) { const tag=document.createElement("small");tag.textContent=" @"+person.handle;add.append(tag); }
        add.setAttribute("aria-label", `Упомянуть ${person.handle ? "@"+person.handle : mentionLabel(person)}`);
        return add;
      }));
    } catch {
      if (request === current && root.isConnected) feedback.textContent = "Не удалось найти сотрудников.";
    }
  }

  root.className = "task-comment-mentions";
  chosen.className = "task-comment-actions";
  panel.className = "task-picker";
  summary.textContent = "@ Упомянуть сотрудника";
  label.textContent = "Тег или имя";
  query.type = "search";
  query.maxLength = 254;
  const find = button("Найти сотрудника", () => { void search(); });
  feedback.className = "feedback";
  feedback.setAttribute("role", "status");
  results.className = "task-comment-actions";
  query.addEventListener("keydown", event => {
    if (event.key !== "Enter") return;
    event.preventDefault();
    void search();
  });
  panel.addEventListener("toggle", () => {
    if (panel.open && !results.childElementCount && !feedback.textContent) void search();
  });
  label.append(query);
  panel.append(summary, label, find, feedback, results);
  root.append(chosen, panel);
  renderSelected();
  return root;
}
