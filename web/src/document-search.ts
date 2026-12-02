import { documentHref, type DocumentLink } from "./document-media.js";
import type { Request } from "./library.js";

type SearchHit = DocumentLink & {
  title: string;
  space: string;
  inTitle: boolean;
  before: string;
  match: string;
  after: string;
};
type SearchPage = { results: SearchHit[]; nextOffset?: number };

export function setupDocumentSearch(api: Request) {
  const form = document.querySelector<HTMLFormElement>("#document-search")!;
  const status = document.querySelector<HTMLElement>("#document-search-status")!;
  const list = document.querySelector<HTMLUListElement>("#document-search-results")!;
  const more = document.querySelector<HTMLButtonElement>("#document-search-more")!;
  const submit = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
  let request = 0;
  let query = new URLSearchParams();
  let nextOffset: number | undefined;

  async function search(offset: number) {
    const started = ++request;
    submit.disabled = offset === 0;
    more.disabled = true;
    status.textContent = "Ищем документы…";
    const params = new URLSearchParams(query);
    if (offset) params.set("offset", String(offset));
    try {
      const page = await api<SearchPage>(`/api/documents/search?${params}`);
      if (started !== request) return;
      list.append(...page.results.map(searchResult));
      nextOffset = page.nextOffset;
      more.hidden = nextOffset === undefined;
      status.textContent = list.childElementCount ? "" : "Совпадений в доступных документах нет.";
    } catch (error) {
      if (started === request) {
        status.textContent = error instanceof Error && error.message === "document-search-timeout"
          ? "Поиск занял слишком много времени. Попробуйте уточнить запрос."
          : "Не удалось выполнить поиск. Попробуйте снова.";
      }
    } finally {
      if (started === request) {
        submit.disabled = false;
        more.disabled = false;
      }
    }
  }

  form.addEventListener("submit", event => {
    event.preventDefault();
    const data = new FormData(form);
    const term = String(data.get("query")).trim();
    if (!term) {
      status.textContent = "Введите слово, фразу или команду.";
      return;
    }
    query = new URLSearchParams({ q: term });
    if (data.has("exact")) query.set("exact", "1");
    list.replaceChildren();
    nextOffset = undefined;
    more.hidden = true;
    void search(0);
  });
  more.addEventListener("click", () => {
    if (nextOffset !== undefined) void search(nextOffset);
  });

  return () => {
    request++;
    query = new URLSearchParams();
    nextOffset = undefined;
    form.reset();
    list.replaceChildren();
    status.textContent = "";
    more.hidden = true;
    submit.disabled = false;
    more.disabled = false;
  };
}

function searchResult(hit: SearchHit) {
  const row = document.createElement("li");
  const link = document.createElement("a");
  link.href = documentHref(hit);
  const space = document.createElement("span");
  space.textContent = ` · ${hit.space}`;
  const match = document.createElement("mark");
  match.textContent = hit.match;
  if (hit.inTitle) link.append(hit.before, match, hit.after);
  else link.textContent = hit.title;
  row.append(link, space);
  if (!hit.inTitle) {
    const snippet = document.createElement("p");
    snippet.className = "document-search-snippet";
    snippet.append(hit.before, match, hit.after);
    row.append(snippet);
  }
  return row;
}
