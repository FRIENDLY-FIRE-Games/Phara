import {emojiText} from "./emoji-picker.js";
import { personLabel,personAvatar,type PersonRef } from "./person.js";
import { Editor, type JSONContent } from "@tiptap/core";
import { editorExtensions } from "./document-media.js";
import type { DocumentDetails, Request } from "./library.js";

type VersionEntry = {
  version: number;
  title: string;
  author: string;
 authorPerson?:PersonRef|null;
  publishedAt: string;
  restoredFrom?: number;
  agentJobId?: number;
};
type HistoryPage = {
  currentVersion: number;
  currentRevision: number;
  generation: number;
  canRestore: boolean;
  versions: VersionEntry[];
  nextBefore?: number;
};
type HistoryState = {
  path: string;
  page?: HistoryPage;
  selected?: number;
  editor?: Editor;
  previewRequest: number;
  previewAbort?:AbortController;
  restoring: boolean;
};

const openButton = document.querySelector<HTMLButtonElement>("#document-history-open")!;
const closeButton = document.querySelector<HTMLButtonElement>("#document-history-close")!;
const section = document.querySelector<HTMLElement>("#document-history")!;
const status = document.querySelector<HTMLElement>("#document-history-status")!;
const list = document.querySelector<HTMLElement>("#document-history-list")!;
const more = document.querySelector<HTMLButtonElement>("#document-history-more")!;
const preview = document.querySelector<HTMLElement>("#document-history-preview")!;
const title = document.querySelector<HTMLElement>("#document-history-title")!;
const content = document.querySelector<HTMLElement>("#document-history-editor")!;
const restoreButton = document.querySelector<HTMLButtonElement>("#document-history-restore")!;
const formatTime = new Intl.DateTimeFormat("ru", { dateStyle: "medium", timeStyle: "short" });

export class DocumentHistory {
  private state?: HistoryState;
  private blocked = false;

  constructor(
    private readonly api: Request,
    path: () => string | undefined,
    private readonly client: () => string | undefined,
    private readonly apply: (restore: () => Promise<DocumentDetails>, source: number) => Promise<boolean>,
    private readonly readVersion:<T>(route:string,signal?:AbortSignal)=>Promise<T> = (route,signal)=>api(route,undefined,"GET",signal),
  ) {
    openButton.addEventListener("click", () => {
      const documentPath = path();
      if (documentPath && !this.state) this.show(documentPath);
    });
    closeButton.addEventListener("click", () => {
      if (this.restoring) return;
      this.clear();
      openButton.focus();
    });
    more.addEventListener("click", () => {
      const state = this.state;
      if (state?.page?.nextBefore && !state.restoring) {
        void this.loadPage(state, state.page.nextBefore);
      }
    });
    restoreButton.addEventListener("click", () => void this.restore());
  }

  get restoring() {
    return Boolean(this.state?.restoring);
  }

  showButton(published: boolean) {
    openButton.hidden = !published;
  }

  setBlocked(blocked: boolean) {
    this.blocked = blocked;
    restoreButton.disabled = blocked || this.restoring;
  }

  clear() {
    if (this.state) this.clearPreview(this.state);
    this.state = undefined;
    list.replaceChildren();
    status.textContent = "";
    more.hidden = true;
    closeButton.disabled = false;
    restoreButton.disabled = this.blocked;
    section.hidden = true;
  }

  private show(path: string) {
    this.clear();
    const state = { path, restoring: false, previewRequest: 0 };
    this.state = state;
    section.hidden = false;
    closeButton.focus();
    void this.loadPage(state);
  }

  private async loadPage(state: HistoryState, before?: number, notice = "") {
    more.disabled = true;
    status.textContent = "Загружаем историю…";
    try {
      const query = before ? `?before=${before}` : "";
      const page = await this.api<HistoryPage>(`${state.path}/versions${query}`);
      if (this.state !== state) return;
      const current = before ? state.page!.currentVersion : page.currentVersion;
      state.page = before ? { ...state.page!, nextBefore: page.nextBefore } : page;
      const rows = page.versions.map(entry => this.entry(state, entry, current));
      if (before) list.append(...rows);
      else list.replaceChildren(...rows);
      more.hidden = !page.nextBefore;
      status.textContent = notice;
    } catch (error) {
      if (this.state === state) status.textContent = describeHistoryError(error, "Не удалось загрузить версии.");
    } finally {
      if (this.state === state) more.disabled = false;
    }
  }

  private entry(state: HistoryState, entry: VersionEntry, current: number) {
    const row = document.createElement("li");
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = entry.version === current
      ? `Версия ${entry.version} · текущая · ${entry.title}`
      : `Версия ${entry.version} · ${entry.title}`;
    button.addEventListener("click", () => void this.select(state, entry.version));
    const date = document.createElement("time");
    date.dateTime = entry.publishedAt;
    date.textContent = formatTime.format(new Date(entry.publishedAt));
    const author = document.createElement("span");
    const label=personLabel(entry.authorPerson,entry.author);
    author.textContent = entry.restoredFrom
      ? ` · ${label} · восстановлена из версии ${entry.restoredFrom}`
      : entry.agentJobId
        ? ` · Агент · ${label} · поручение №${entry.agentJobId}`
        : ` · ${label}`;
    if(entry.authorPerson)author.prepend(personAvatar(entry.authorPerson));
    row.append(button, date, author);
    return row;
  }

  private async select(state: HistoryState, version: number) {
    if (this.state !== state || state.restoring) return;
    this.clearPreview(state);
    const request = state.previewRequest;
    state.selected = version;
    const abort=new AbortController();state.previewAbort=abort;
    status.textContent = "Загружаем версию…";
    try {
      const detail = await this.readVersion<VersionEntry & { body: JSONContent }>(`${state.path}/versions/${version}`,abort.signal);
      if (this.state !== state || state.previewRequest !== request) return;
      state.editor = new Editor({
        element: content,
        extensions: editorExtensions(state.path, () => {}),
        content: previewBody(detail.body, detail.version),
        editable: false,
        enableContentCheck: true,
        editorProps: { attributes: { "aria-label": "Текст сохранённой версии" } },
      });
      emojiText(title,`Версия ${detail.version} · ${detail.title}`);
      restoreButton.hidden = !state.page?.canRestore || version >= state.page.currentVersion;
      preview.hidden = false;
      status.textContent = "";
    } catch (error) {
      if (this.state === state && state.previewRequest === request) {
        status.textContent = describeHistoryError(error, "Не удалось открыть версию.");
      }
    }
  }

  private clearPreview(state: HistoryState) {
    state.previewAbort?.abort();state.previewAbort=undefined;
    state.previewRequest++;
    state.editor?.destroy();
    state.editor = undefined;
    state.selected = undefined;
    content.replaceChildren();
    restoreButton.hidden = true;
    preview.hidden = true;
  }

  private async restore() {
    const state = this.state;
    const page = state?.page;
    const selected = state?.selected;
    const current = page?.currentVersion;
    if (!state || this.blocked || state.restoring || !state.editor || !page?.canRestore || !selected || !current || selected >= current) return;
    if (!window.confirm(`Восстановить версию ${selected}? Текущая версия ${current} останется в истории.`)) return;
    state.restoring = true;
    restoreButton.disabled = true;
    closeButton.disabled = true;
    status.textContent = "Восстанавливаем версию…";
    try {
      const applied = await this.apply(
        () => this.api<DocumentDetails>(`${state.path}/versions/${selected}/restore`, {
          expectedVersion: current, expectedRevision: page.currentRevision, expectedGeneration: page.generation, client: this.client(),
        }),
        selected,
      );
      if (!applied && this.state === state) status.textContent = "Дождитесь сохранения правок и повторите.";
    } catch (error) {
      if (this.state !== state) return;
      if (error instanceof Error && error.message === "restore-conflict") {
        this.clearPreview(state);
        await this.loadPage(state, undefined, "Общая версия изменилась. Проверьте историю перед восстановлением.");
      } else {
        status.textContent = describeHistoryError(error, "Не удалось восстановить версию.");
      }
    } finally {
      state.restoring = false;
      if (this.state === state) {
        restoreButton.disabled = this.blocked;
        closeButton.disabled = false;
      }
    }
  }
}

function previewBody(node: JSONContent, version: number): JSONContent {
  if (node.type === "image") {
    return { ...node, attrs: { ...node.attrs, src: `${node.attrs?.src}?version=${version}` } };
  }
  if (!node.content) return node;
  return { ...node, content: node.content.map(child => previewBody(child, version)) };
}

function describeHistoryError(error: unknown, fallback: string) {
  if (!(error instanceof Error)) return fallback;
  switch (error.message) {
    case "library-access": return "Документ или версия недоступны.";
    case "restore-forbidden": return "Для восстановления нужна роль владельца пространства или администратора.";
    case "restore-current": return "Эта версия уже опубликована.";
    case "collaboration-active-editors": return "Дождитесь завершения сеансов остальных редакторов.";
    default: return fallback;
  }
}
