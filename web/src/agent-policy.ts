import type { Request } from "./library.js";

type Policy = { configured: boolean; enabled: boolean; models: string[]; imageModels: string[]; model?: string };

export function setupOpenAIPolicy(api: Request) {
  const server = setupPolicy("#server-agent-policy", api, false);
  const space = setupPolicy("#space-agent-policy", api, true);
  return {
    showServer(admin: boolean) { server.setRoute(admin ? "/api/agent/openai" : undefined); },
    showSpace(id?: string) { space.setRoute(id ? `/api/spaces/${id}/agent/openai` : undefined); },
    clear() { server.setRoute(); space.setRoute(); },
  };
}

function setupPolicy(selector: string, api: Request, bySpace: boolean) {
  const panel = document.querySelector<HTMLDetailsElement>(selector)!;
  const form = panel.querySelector<HTMLFormElement>("form")!;
  const button = form.querySelector<HTMLButtonElement>("button")!;
  const status = panel.querySelector<HTMLElement>("[role=status]")!;
  const enabled = form.querySelector<HTMLInputElement>('[name="enabled"]');
  const models = form.querySelector<HTMLTextAreaElement>('[name="models"]');
  const imageModels = form.querySelector<HTMLTextAreaElement>('[name="imageModels"]');
  const model = form.querySelector<HTMLSelectElement>('[name="model"]');
  let route: string | undefined;
  let request = 0;

  function render(value: Policy) {
    form.hidden = false;
    if (model) {
      const choices = value.enabled ? value.models : [];
      model.replaceChildren(new Option("Передача выключена", ""), ...choices.map(id => new Option(id, id)));
      if (value.model && !choices.includes(value.model)) {
        const old = new Option(`${value.model} · недоступна`, value.model);
        old.disabled = true;
        model.add(old);
      }
      model.value = value.model ?? "";
    }
    if (enabled && models && imageModels) {
      enabled.checked = value.enabled;
      models.value = value.models.join("\n");
      imageModels.value = value.imageModels.join("\n");
    }
    status.textContent = value.configured ? "" : "Ключ OpenAI ещё не задан на сервере.";
  }

  async function load() {
    if (!route || !panel.open) return;
    const current = ++request;
    try {
      const policy = await api<Policy>(route);
      if (request === current) render(policy);
    } catch {
      if (request === current) status.textContent = "Не удалось загрузить настройки OpenAI.";
    }
  }

  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (!route || button.disabled) return;
    button.disabled = true;
    const current = ++request;
    const payload = bySpace ? { model: model!.value } : {
      enabled: enabled!.checked,
      models: models!.value.split("\n").map(line => line.trim()).filter(Boolean),
      imageModels: imageModels!.value.split("\n").map(line => line.trim()).filter(Boolean),
    };
    try {
      const policy = await api<Policy>(route, payload, "PUT");
      if (request === current) {
        render(policy);
        status.append(" Настройки сохранены.");
      }
    } catch (error) {
      if (request === current) status.textContent = error instanceof Error && error.message === "agent-model"
        ? "Укажите хотя бы одну модель для OpenAI. Модели для изображений должны входить в общий список."
        : "Не удалось сохранить настройки. Проверьте, что модель ещё разрешена.";
    } finally {
      if (request === current) button.disabled = false;
    }
  });
  panel.addEventListener("toggle", () => { if (!button.disabled) void load(); });
  return {
    setRoute(next?: string) {
      if (route === next) return;
      route = next;
      ++request;
      panel.hidden = !route;
      form.hidden = true;
      button.disabled = false;
      status.textContent = "";
      if (!route) panel.open = false;
      void load();
    },
  };
}
