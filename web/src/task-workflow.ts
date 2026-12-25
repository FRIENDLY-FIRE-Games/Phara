import type { Request } from "./library.js";

type Transition = { from: number; to: number };
type Policy = {
  version: number;
  restricted: boolean;
  statuses: { id: number; name: string; start: boolean; completed: boolean }[];
  transitions: Transition[];
  maxStatuses: number;
  usage: Record<string, number>;
};
type Scope = { route: string; busy: boolean; dirty: boolean; policy?: Policy };

export function setupTaskWorkflow(api: Request, onSaved: () => void) {
  const panel = document.querySelector<HTMLDetailsElement>("#task-workflow")!;
  const form = document.querySelector<HTMLFormElement>("#task-workflow-form")!;
  const start = form.querySelector<HTMLSelectElement>("select[name=startStatus]")!;
  const completed = document.querySelector<HTMLElement>("#task-completed-options")!;
  const restricted = form.querySelector<HTMLInputElement>("input[name=restricted]")!;
  const options = document.querySelector<HTMLElement>("#task-transition-options")!;
  const submit = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
  const feedback = document.querySelector<HTMLElement>("#task-workflow-message")!;
  const statusList = document.querySelector<HTMLFieldSetElement>("#task-status-list")!;
  const order = document.querySelector<HTMLOListElement>("#task-status-order")!;
  const newStatus = form.querySelector<HTMLInputElement>("input[name=newStatus]")!;
  const newStatusField = document.querySelector<HTMLElement>("#task-new-status")!;
  const statusLimit = document.querySelector<HTMLElement>("#task-status-limit")!;
  const archivePanel = document.querySelector<HTMLDetailsElement>("#task-status-archive")!;
  const archiveForm = document.querySelector<HTMLFormElement>("#task-status-archive-form")!;
  const archiveSource = archiveForm.querySelector<HTMLSelectElement>("select[name=source]")!;
  const replacement = archiveForm.querySelector<HTMLSelectElement>("select[name=replacement]")!;
  const archivePreview = document.querySelector<HTMLElement>("#task-archive-preview")!;
  const archiveFeedback = document.querySelector<HTMLElement>("#task-archive-message")!;
  let state: Scope | undefined;

  function renderArchive(policy: Policy, selected = archiveSource.value, target = replacement.value) {
    archivePanel.hidden = policy.statuses.length < 2;
    archiveSource.replaceChildren(new Option("Выберите статус", ""), ...policy.statuses.map(status =>
      new Option(status.name, String(status.id))));
    archiveSource.value = policy.statuses.some(status => String(status.id) === selected) ? selected : "";
    replacement.replaceChildren(new Option("Выберите замену", ""), ...policy.statuses
      .filter(status => String(status.id) !== archiveSource.value)
      .map(status => new Option(status.name, String(status.id))));
    replacement.value = [...replacement.options].some(option => option.value === target) ? target : "";
    const source = policy.statuses.find(status => String(status.id) === archiveSource.value);
    const count = policy.usage[archiveSource.value] ?? 0;
    archivePreview.textContent = source
      ? `Карточек для переноса: ${count}.${source.start ? " Замена также станет стартовым статусом." : ""}`
      : "";
  }

  function updateOrderButtons() {
    const rows = [...order.children];
    for (const [index, row] of rows.entries()) {
      const buttons = row.querySelectorAll<HTMLButtonElement>("button");
      buttons[0].disabled = index === 0;
      buttons[1].disabled = index === rows.length - 1;
    }
  }

  function renderStatusList(policy: Policy) {
    order.replaceChildren(...policy.statuses.map(status => {
      const row = document.createElement("li");
      row.dataset.id = String(status.id);
      const input = document.createElement("input");
      input.value = status.name;
      input.required = true;
      input.maxLength = 100;
      input.setAttribute("aria-label", `Название статуса «${status.name}»`);
      const controls = document.createElement("span");
      controls.className = "status-order-controls";
      for (const direction of ["up", "down"] as const) {
        const button = document.createElement("button");
        button.type = "button";
        const label = `Переместить «${status.name}» ${direction === "up" ? "выше" : "ниже"}`;
        button.setAttribute("aria-label", label);
        button.title = label;
        button.textContent = direction === "up" ? "↑" : "↓";
        button.addEventListener("click", () => {
          if (direction === "up") row.previousElementSibling?.before(row);
          else row.nextElementSibling?.after(row);
          if (state) state.dirty = true;
          updateOrderButtons();
          if (button.disabled) input.focus();
          else button.focus();
        });
        controls.append(button);
      }
      row.append(input, controls);
      return row;
    }));
    updateOrderButtons();
    newStatus.value = "";
    newStatusField.hidden = policy.statuses.length >= policy.maxStatuses;
    statusLimit.hidden = !newStatusField.hidden;
    statusLimit.textContent = `Достигнут предел: ${policy.maxStatuses} статусов.`;
  }

  function render(policy: Policy) {
    form.hidden = false;
    renderArchive(policy);
    renderStatusList(policy);
    start.replaceChildren(...policy.statuses.map(status =>
      new Option(status.name, String(status.id), status.start, status.start)));
    completed.replaceChildren(...policy.statuses.map(status => {
      const label = document.createElement("label");
      const input = document.createElement("input");
      input.type = "checkbox";
      input.value = String(status.id);
      input.checked = status.completed;
      label.append(input, status.name);
      return label;
    }));
    restricted.checked = policy.restricted;
    options.hidden = !policy.restricted;
    const enabled = new Set(policy.transitions.map(edge => `${edge.from}:${edge.to}`));
    options.replaceChildren(...policy.statuses.map(source => {
      const field = document.createElement("fieldset");
      const legend = document.createElement("legend");
      legend.textContent = `Из «${source.name}»`;
      field.append(legend);
      for (const target of policy.statuses) {
        if (target.id === source.id) continue;
        const label = document.createElement("label");
        const input = document.createElement("input");
        input.type = "checkbox";
        input.dataset.from = String(source.id);
        input.value = String(target.id);
        input.checked = !policy.restricted || enabled.has(`${source.id}:${target.id}`);
        label.append(input, target.name);
        field.append(label);
      }
      return field;
    }));
  }

  async function load(scope: Scope) {
    const policy = await api<Policy>(scope.route);
    if (state !== scope) return;
    scope.policy = policy;
    scope.dirty = false;
    render(policy);
  }

  function setBusy(scope: Scope, busy: boolean) {
    scope.busy = busy;
    archiveForm.inert = busy;
    statusList.inert = busy;
    start.disabled = busy;
    completed.inert = busy;
    restricted.disabled = busy;
    submit.disabled = busy;
    options.inert = busy;
  }

  panel.addEventListener("toggle", async () => {
    const scope = state;
    if (!panel.open || !scope || scope.busy) return;
    setBusy(scope, true);
    feedback.textContent = "Загружаем настройки статусов…";
    try {
      await load(scope);
      if (state === scope) feedback.textContent = "";
    } catch {
      if (state === scope) feedback.textContent = "Не удалось загрузить статусы. Откройте настройки заново.";
    } finally {
      if (state === scope) setBusy(scope, false);
    }
  });

  restricted.addEventListener("change", () => { options.hidden = !restricted.checked; });
  form.addEventListener("input", () => { if (state) state.dirty = true; });
  archivePanel.addEventListener("toggle", async event => {
    if (event.target !== archivePanel) return;
    const scope = state;
    if (!archivePanel.open || !scope?.policy || scope.busy) return;
    if (scope.dirty) {
      archiveFeedback.textContent = "Сначала сохраните изменения настроек статусов.";
      return;
    }
    setBusy(scope, true);
    archiveFeedback.textContent = "Проверяем число карточек…";
    try {
      const policy = await api<Policy>(scope.route);
      if (state !== scope) return;
      if (policy.version !== scope.policy.version) {
        scope.policy = policy;
        render(policy);
      } else {
        scope.policy = policy;
        renderArchive(policy);
      }
      archiveFeedback.textContent = "";
    } catch {
      if (state === scope) archiveFeedback.textContent = "Не удалось обновить число карточек. Откройте блок заново.";
    } finally {
      if (state === scope) setBusy(scope, false);
    }
  });
  archiveSource.addEventListener("change", () => {
    if (state?.policy) renderArchive(state.policy, archiveSource.value, "");
  });
  archiveForm.addEventListener("submit", async event => {
    event.preventDefault();
    const scope = state;
    if (!scope?.policy || scope.busy) return;
    if (scope.dirty) {
      archiveFeedback.textContent = "Сначала сохраните изменения настроек статусов.";
      return;
    }
    setBusy(scope, true);
    archiveFeedback.textContent = "";
    try {
      const policy = await api<Policy>(scope.route + "/archive", {
        version: scope.policy.version,
        statusId: Number(archiveSource.value),
        replacementId: Number(replacement.value),
        expectedCount: scope.policy.usage[archiveSource.value] ?? 0,
      });
      if (state !== scope) return;
      scope.policy = policy;
      render(policy);
      archivePanel.open = false;
      feedback.textContent = "Статус перенесён в архив.";
      onSaved();
    } catch (error) {
      if (state !== scope) return;
      const code = error instanceof Error ? error.message : "";
      if (code === "task-status-archive-changed") {
        try {
          await load(scope);
          if (state === scope) archiveFeedback.textContent = "Настройки или число карточек изменились. Проверьте перенос перед подтверждением.";
        } catch {
          if (state === scope) archiveFeedback.textContent = "Не удалось обновить данные для переноса.";
        }
      } else {
        archiveFeedback.textContent = code === "task-status-archive-completed"
          ? "Сначала отметьте другой статус как завершающий и сохраните настройки."
          : "Не удалось архивировать статус. Проверьте выбранную замену.";
      }
    } finally {
      if (state === scope) setBusy(scope, false);
    }
  });
  form.addEventListener("submit", async event => {
    event.preventDefault();
    const scope = state;
    if (!scope?.policy || scope.busy) return;
    const completedStatusIds = [...completed.querySelectorAll<HTMLInputElement>("input:checked")]
      .map(input => Number(input.value));
    if (!completedStatusIds.length) {
      feedback.textContent = "Отметьте хотя бы один завершающий статус.";
      return;
    }
    const enabled = restricted.checked;
    const statusOrder = [...order.querySelectorAll<HTMLLIElement>("li")].map(row => ({
      id: Number(row.dataset.id),
      name: row.querySelector<HTMLInputElement>("input")!.value.trim(),
    }));
    const added = newStatus.value.trim();
    const transitions = enabled ? [...options.querySelectorAll<HTMLInputElement>("input:checked")]
      .map(input => ({ from: Number(input.dataset.from), to: Number(input.value) })) : [];
    setBusy(scope, true);
    feedback.textContent = "";
    try {
      const saved = await api<Policy>(scope.route, {
        version: scope.policy.version,
        restricted: enabled,
        transitions,
        startStatusId: Number(start.value),
        completedStatusIds,
        statusOrder,
        ...(added ? { newStatus: added } : {}),
      }, "PUT");
      if (state !== scope) return;
      scope.policy = saved;
      scope.dirty = false;
      render(saved);
      archiveFeedback.textContent = "";
      feedback.textContent = "Настройки статусов сохранены.";
      onSaved();
    } catch (error) {
      if (state !== scope) return;
      if (error instanceof Error && error.message === "task-transition-rules-changed") {
        form.hidden = true;
        try {
          await load(scope);
          if (state === scope) feedback.textContent = "Правила изменились. Проверьте текущие настройки перед повтором.";
        } catch {
          if (state === scope) feedback.textContent = "Не удалось обновить правила. Откройте настройки заново.";
        }
      } else if (error instanceof Error && error.message === "task-status-list") {
        feedback.textContent = "Проверьте, что у всех статусов разные непустые названия длиной до 100 символов.";
      } else if (error instanceof Error && error.message === "task-status-settings") {
        feedback.textContent = "Проверьте стартовый статус и отметьте хотя бы один завершающий.";
      } else {
        feedback.textContent = "Не удалось сохранить настройки статусов.";
      }
    } finally {
      if (state === scope) setBusy(scope, false);
    }
  });

  return {
    canLeave: () => !state || (!state.busy && !state.dirty),
    setRoute(route?: string) {
      if (route === state?.route) return;
      state = route ? { route, busy: false, dirty: false } : undefined;
      panel.hidden = !route;
      panel.open = false;
      form.hidden = true;
      archivePanel.hidden = true;
      archivePanel.open = false;
      archiveFeedback.textContent = "";
      archiveSource.replaceChildren();
      replacement.replaceChildren();
      order.replaceChildren();
      completed.replaceChildren();
      options.replaceChildren();
      feedback.textContent = "";
    },
  };
}
