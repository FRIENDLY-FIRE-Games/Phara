import { appendEmojiText,emojiText } from "./emoji-picker.js";
import { documentHref, type DocumentLink } from "./document-media.js";
import type { Request } from "./library.js";

type SearchSnippet = {
  title: string;
  space: string;
  inTitle: boolean;
  fieldName?: string;
  before: string;
  match: string;
  after: string;
};
type DocumentHit = SearchSnippet & DocumentLink;
type TaskHit = SearchSnippet & { spaceId: number; taskId: number; number: string; status: string; archived: boolean };
type SearchPage<Hit> = { results: Hit[]; nextOffset?: number };

export function setupDocumentSearch(api: Request, openTask: (space: number, task: number) => Promise<void>, tasksEnabled: () => boolean) {
  const form = document.querySelector<HTMLFormElement>("#document-search")!;
  const type = form.querySelector<HTMLSelectElement>("select[name=type]")!;
  const archive = form.querySelector<HTMLInputElement>("input[name=archive]")!;
  let query: URLSearchParams | undefined;

  function group<Hit>(id: string, route: string, render: (hit: Hit, report: (text: string) => void) => HTMLElement, empty: string) {
    const section = document.querySelector<HTMLElement>("#" + id + "-search-group")!;
    const status = document.querySelector<HTMLElement>("#" + id + "-search-status")!;
    const list = document.querySelector<HTMLUListElement>("#" + id + "-search-results")!;
    const more = document.querySelector<HTMLButtonElement>("#" + id + "-search-more")!;
    let request = 0;
    let params: URLSearchParams | undefined;
    let nextOffset: number | undefined;

    function clear() {
      request++;
      params = undefined;
      nextOffset = undefined;
      section.hidden = true;
      more.hidden = true;
      more.disabled = false;
      status.textContent = "";
      list.replaceChildren();
    }

    async function load(offset = 0) {
      if (!params) return;
      const started = ++request;
      const search = new URLSearchParams(params);
      if (offset) search.set("offset", String(offset));
      more.disabled = true;
      status.textContent = "Ищем…";
      try {
        const page = await api<SearchPage<Hit>>(route + "?" + search);
        if (started !== request) return;
        const rows = page.results.map(hit => render(hit, text => {
          if (started === request) status.textContent = text;
        }));
        list.append(...rows);
        nextOffset = page.nextOffset;
        more.hidden = nextOffset === undefined;
        status.textContent = list.childElementCount ? "" : empty;
        if (offset) rows[0]?.querySelector<HTMLElement>("button, a")?.focus();
      } catch (error) {
        if (started !== request) return;
        const code = error instanceof Error ? error.message : "";
        status.textContent = code.endsWith("-search-timeout")
          ? "Поиск занял слишком много времени. Уточните запрос."
          : "Не удалось выполнить поиск. Попробуйте снова.";
      } finally {
        if (started === request) more.disabled = false;
      }
    }

    more.addEventListener("click", () => { if (nextOffset !== undefined) void load(nextOffset); });
    return {
      clear,
      search(search?: URLSearchParams) {
        clear();
        if (!search) return;
        params = search;
        section.hidden = false;
        void load();
      },
    };
  }

  const documents = group<DocumentHit>("document", "/api/documents/search", hit => {
    const link = document.createElement("a");
    link.href = documentHref(hit);
    return searchResult(hit, link, hit.space);
  }, "Совпадений в доступных документах нет.");
  const tasks = group<TaskHit>("task", "/api/tasks/search", (hit, report) => {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "button-quiet";
    button.append(hit.number + " ");
    button.addEventListener("click", async () => {
      button.disabled = true;
      try {
        await openTask(hit.spaceId, hit.taskId);
      } catch {
        report("Не удалось открыть карточку из результатов поиска.");
      } finally {
        button.disabled = false;
      }
    });
    return searchResult(hit, button, [hit.space, hit.status, hit.archived ? "В архиве" : ""].filter(Boolean).join(" · "));
  }, "Совпадений в доступных карточках нет.");

  function search() {
    archive.disabled = !tasksEnabled() || type.value === "documents";
    if (!query) return;
    documents.search(!tasksEnabled() || type.value !== "tasks" ? query : undefined);
    const taskParams = new URLSearchParams(query);
    if (archive.checked) taskParams.set("archive", "all");
    tasks.search(tasksEnabled() && type.value !== "documents" ? taskParams : undefined);
  }

  form.addEventListener("submit", event => {
    event.preventDefault();
    const data = new FormData(form);
    const term = String(data.get("query")).trim();
    if (!term) return;
    query = new URLSearchParams({ q: term });
    if (data.has("exact")) query.set("exact", "1");
    search();
  });
  type.addEventListener("change", search);
  archive.addEventListener("change", search);

  return () => {
    query = undefined;
    form.reset();
    archive.disabled = false;
    documents.clear();
    tasks.clear();
  };
}

function searchResult(hit: SearchSnippet, control: HTMLElement, metadata: string) {
  const row = document.createElement("li");
  const space = document.createElement("span");
  emojiText(space," · "+metadata);
  const match = document.createElement("mark");
  emojiText(match,hit.match);
  if (hit.inTitle) {appendEmojiText(control,hit.before);control.append(match);appendEmojiText(control,hit.after);}
  else appendEmojiText(control,hit.title);
  row.append(control, space);
  if (!hit.inTitle && hit.match) {
    const snippet = document.createElement("p");
    snippet.className = "document-search-snippet";
    if (hit.fieldName) {
      const field = document.createElement("strong");
      field.textContent = hit.fieldName + " · ";
      snippet.append(field);
    }
    appendEmojiText(snippet,hit.before);snippet.append(match);appendEmojiText(snippet,hit.after);
    row.append(snippet);
  }
  return row;
}
