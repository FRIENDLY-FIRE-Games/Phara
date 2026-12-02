import { Editor, type JSONContent } from "@tiptap/core";
import { Slice } from "@tiptap/pm/model";
import { editorExtensions } from "./document-media.js";

type RecoveryCopy = { title: string; body: JSONContent };
type RecoverySource = { label: string; load: () => RecoveryCopy | undefined | Promise<RecoveryCopy | undefined> };

const open = document.querySelector<HTMLButtonElement>("#document-recovery-open")!;
const close = document.querySelector<HTMLButtonElement>("#document-recovery-close")!;
const section = document.querySelector<HTMLElement>("#document-recovery")!;
const current = document.querySelector<HTMLElement>("#document-current-heading")!;
const source = document.querySelector<HTMLSelectElement>("#document-recovery-source")!;
const content = document.querySelector<HTMLElement>("#document-recovery-editor")!;
const status = document.querySelector<HTMLElement>("#document-recovery-status")!;
const title = document.querySelector<HTMLElement>("#document-recovery-title")!;
const useTitle = document.querySelector<HTMLButtonElement>("#document-recovery-title-use")!;
const insert = document.querySelector<HTMLButtonElement>("#document-recovery-insert")!;

export class DocumentRecovery {
  private editor?: Editor;
  private path = "";
  private sources: RecoverySource[] = [];
  private request = 0;

  constructor(target: () => Editor | undefined, setTitle: (value: string) => void) {
    open.addEventListener("click", () => {
      section.hidden = false;
      current.hidden = false;
      source.focus();
      void this.load();
    });
    close.addEventListener("click", () => {
      this.hide();
      open.focus();
    });
    source.addEventListener("change", () => void this.load());
    useTitle.addEventListener("click", () => {
      if (!target()?.isEditable || !title.textContent) return;
      setTitle(title.textContent);
      status.textContent = "Название перенесено.";
    });
    insert.addEventListener("click", () => {
      const editor = target();
      if (!editor?.isEditable || !this.editor) return;
      const selected = this.editor.state.selection;
      if (selected.empty) {
        status.textContent = "Выделите нужный фрагмент в сохранённой копии.";
        return;
      }
      const slice = Slice.fromJSON(editor.schema, selected.content().toJSON());
      try {
        editor.view.dispatch(editor.state.tr.replaceSelection(slice).scrollIntoView());
        editor.commands.focus();
        status.textContent = "Фрагмент перенесён.";
      } catch {
        status.textContent = "Фрагмент нельзя вставить в это место. Выберите другое место в текущем тексте.";
      }
    });
  }

  setup(path: string, sources: RecoverySource[]) {
    this.hide();
    this.path = path;
    this.sources = sources;
    source.replaceChildren(...sources.map((copy, index) => new Option(copy.label, String(index))));
    open.hidden = !sources.length;
  }

  private hide() {
    this.request++;
    this.editor?.destroy();
    this.editor = undefined;
    content.replaceChildren();
    section.hidden = true;
    current.hidden = true;
  }

  private async load() {
    const request = ++this.request;
    this.editor?.destroy();
    this.editor = undefined;
    content.replaceChildren();
    title.textContent = "";
    useTitle.hidden = true;
    insert.hidden = true;
    status.textContent = "Открываем сохранённую копию…";
    try {
      const copy = await this.sources[Number(source.value)]?.load();
      if (request !== this.request) return;
      if (!copy) throw new Error("copy unavailable");
      this.editor = new Editor({
        element: content,
        extensions: editorExtensions(this.path, () => {}),
        content: copy.body,
        editable: false,
        enableContentCheck: true,
        editorProps: { attributes: { "aria-label": "Текст сохранённой копии" } },
      });
      title.textContent = copy.title;
      useTitle.hidden = !copy.title;
      insert.hidden = false;
      status.textContent = "Выберите место в текущем тексте, затем выделите фрагмент в сохранённой копии.";
    } catch {
      if (request === this.request) status.textContent = "Не удалось открыть сохранённую копию.";
    }
  }
}
