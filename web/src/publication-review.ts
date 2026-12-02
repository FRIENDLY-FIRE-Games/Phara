import type { Editor, JSONContent } from "@tiptap/core";
import { DOMSerializer } from "@tiptap/pm/model";

export type PublicationChoices = { expectedVersion: number; choices: string[] };
type Variant = { text?: string; blocks?: JSONContent[] };
type Conflict = { kind: "title" | "text" | "blocks"; context?: string; common: Variant; draft: Variant };
type Review = { currentVersion: number; conflicts: Conflict[] };

const form = document.querySelector<HTMLFormElement>("#publication-review")!;
const list = document.querySelector<HTMLElement>("#publication-conflicts")!;
const submit = document.querySelector<HTMLButtonElement>("#publication-review-publish")!;
const close = document.querySelector<HTMLButtonElement>("#publication-review-close")!;

export class PublicationReview {
  private review?: Review;

  constructor(publish: (choices: PublicationChoices) => Promise<void>, cancelled: () => void) {
    close.addEventListener("click", () => {
      this.clear();
      cancelled();
    });
    form.addEventListener("submit", async event => {
      event.preventDefault();
      if (!this.review || submit.disabled) return;
      const data = new FormData(form);
      const choices = this.review.conflicts.map((_, index) => String(data.get(choiceName(index))));
      if (choices.some(value => value !== "common" && value !== "draft")) return;
      submit.disabled = true;
      close.disabled = true;
      try {
        await publish({ expectedVersion: this.review.currentVersion, choices });
      } finally {
        submit.disabled = false;
        close.disabled = false;
      }
    });
  }

  get active() {
    return this.review !== undefined;
  }

  clear() {
    this.review = undefined;
    list.replaceChildren();
    form.hidden = true;
  }

  show(error: unknown, editor: Editor) {
    if (!(error instanceof Error) || error.message !== "publish-conflict" || !("payload" in error)) return false;
    const review = error.payload as Partial<Review> | null;
    if (!review || !review.currentVersion || !Array.isArray(review.conflicts) || !review.conflicts.length) return false;
    const serializer = DOMSerializer.fromSchema(editor.schema);
    this.review = review as Review;
    list.replaceChildren(...review.conflicts.map((conflict, index) => {
      const field = document.createElement("fieldset");
      const legend = document.createElement("legend");
      legend.textContent = conflict.kind === "title" ? "Название документа" : `Фрагмент ${index + 1}`;
      field.append(legend);
      if (conflict.context) {
        const original = document.createElement("p");
        original.textContent = `Исходный текст · ${conflict.context}`;
        field.append(original);
      }
      const options = document.createElement("div");
      options.className = "publication-options";
      options.append(
        option(index, "common", "Общая версия", conflict.common, editor, serializer),
        option(index, "draft", "Мой черновик", conflict.draft, editor, serializer),
      );
      field.append(options);
      return field;
    }));
    form.hidden = false;
    list.querySelector<HTMLInputElement>('input[type="radio"]')?.focus();
    return true;
  }
}

function choiceName(index: number) {
  return `publication-conflict-${index}`;
}

function option(index: number, value: string, caption: string, variant: Variant, editor: Editor, serializer: DOMSerializer) {
  const option = document.createElement("div");
  option.className = "publication-option";
  const label = document.createElement("label");
  const input = document.createElement("input");
  input.type = "radio";
  input.name = choiceName(index);
  input.value = value;
  input.required = true;
  const preview = document.createElement("div");
  preview.className = "publication-variant";
  if (variant.blocks?.length) {
    for (const block of variant.blocks) preview.append(serializer.serializeNode(editor.schema.nodeFromJSON(block)));
    preview.querySelectorAll<HTMLInputElement>('input[type="checkbox"]').forEach(checkbox => { checkbox.disabled = true; });
  } else if (variant.text) {
    const text = document.createElement("pre");
    text.textContent = variant.text;
    preview.append(text);
  } else {
    preview.textContent = "Фрагмент удалён";
  }
  label.append(input, document.createTextNode(" " + caption));
  option.append(label, preview);
  return option;
}
