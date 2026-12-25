import { Extension, getMarkRange, type Editor } from "@tiptap/core";
import Link from "@tiptap/extension-link";
import { Plugin, type EditorState } from "@tiptap/pm/state";
import type { EditorView } from "@tiptap/pm/view";

export const internalLinkPattern = /^\/\?space=[1-9]\d*&document=[1-9]\d*$/;
export type MediaPreview = "page" | "video" | "image";
const previewLabels: Record<MediaPreview, string> = { page: "Страница", video: "Видео", image: "Изображение" };
const isPreview = (value: unknown): value is MediaPreview => value === "page" || value === "video" || value === "image";

// URLs are data, never network requests. Do not fetch a favicon, metadata, image
// or embed automatically, and keep the existing same-origin native boundary.
export function externalMediaURL(raw: unknown): string | undefined {
  if (typeof raw !== "string" || raw.length > 2048 || !/^https?:\/\//i.test(raw) || /[\s\u0000-\u001f\u007f\\]/u.test(raw)) return;
  try {
    const url = new URL(raw);
    if (["https:", "http:"].includes(url.protocol) && url.hostname && !url.username && !url.password) return url.href;
  } catch { /* Invalid addresses are plain text. */ }
}

export function suggestedMediaPreview(href: string): MediaPreview {
  const url = new URL(href);
  const host = url.hostname.toLowerCase();
  if (["youtu.be", "youtube.com", "www.youtube.com", "m.youtube.com", "vimeo.com", "www.vimeo.com", "player.vimeo.com"].includes(host) || /\.(?:mp4|webm|mov|m4v|ogv)$/i.test(url.pathname)) return "video";
  if (/\.(?:png|jpe?g|gif|webp|avif|bmp)$/i.test(url.pathname)) return "image";
  return "page";
}

type NativeMediaWindow = Window & {
  pharaShell?: { openExternal?: (href: string) => Promise<boolean> };
  pharaShellAndroid?: { postMessage(message: string): void };
};

// Must run directly within the user's click/keyboard activation; native shell
// performs its own origin/session check and confirmation before opening the OS browser.
export function openExternalMedia(href: string, event: Event, report: (text: string) => void = () => {}) {
  const safe = externalMediaURL(href);
  if (!safe || !event.isTrusted || !navigator.userActivation.isActive) return;
  const native = window as NativeMediaWindow;
  if (native.pharaShell || native.pharaShellAndroid) {
    if (native.pharaShell?.openExternal) {
      void native.pharaShell.openExternal(safe).then(opened => { if (!opened) report("Ссылка не открыта."); })
        .catch(() => report("Не удалось открыть ссылку."));
    } else if (native.pharaShellAndroid) {
      try { native.pharaShellAndroid.postMessage(JSON.stringify({ action: "openExternal", url: safe })); }
      catch { report("Не удалось открыть ссылку."); }
    } else report("Обновите приложение, чтобы открывать внешние ссылки.");
    return;
  }
  window.open(safe, "_blank", "noopener,noreferrer");
}

// A preview is an optional presentation attribute of a normal link mark. This
// preserves the original linked text, surrounding content, formatting, and
// collaborative selection semantics; switching back to a link loses no data.
const EditorLink = Link.extend({
  addAttributes() {
    return {
      href: { default: null, parseHTML: el => el.getAttribute("href") },
      preview: {
        default: null,
        parseHTML: el => externalMediaURL(el.getAttribute("href")) && isPreview(el.dataset.mediaPreview) ? el.dataset.mediaPreview : null,
        renderHTML: attrs => isPreview(attrs.preview) ? { "data-media-preview": attrs.preview } : {},
      },
    };
  },
  renderHTML({ HTMLAttributes }) {
    const href = HTMLAttributes.href as string | undefined;
    if (href && internalLinkPattern.test(href)) return ["a", { href }, 0];
    const url = externalMediaURL(href);
    if (!url) return ["span", {}, 0];
    const attrs: Record<string, string> = { href: url, target: "_blank", rel: "noopener noreferrer", title: url, "data-external-link": "" };
    const preview = HTMLAttributes["data-media-preview"];
    if (isPreview(preview)) {
      attrs["data-media-preview"] = preview;
      attrs["data-media-host"] = new URL(url).hostname;
      attrs["data-media-caption"] = `${previewLabels[preview]} · ${new URL(url).hostname}`;
    }
    return ["a", attrs, 0];
  },
}).configure({
  autolink: false, openOnClick: false, linkOnPaste: false,
  HTMLAttributes: { target: null, rel: null },
  isAllowedUri: href => internalLinkPattern.test(href) || Boolean(externalMediaURL(href)),
});

export function insertExternalMediaLink(editor: Editor, raw: string, range: {from: number; to: number} = editor.state.selection): boolean {
  const href = externalMediaURL(raw);
  if (!href || !editor.isEditable || editor.isDestroyed) return false;
  const { from, to } = range;
  if (from < 1 || to > editor.state.doc.content.size || from > to) return false;
  const $from = editor.state.doc.resolve(from), $to = editor.state.doc.resolve(to);
  if (!$from.sameParent($to) || !$from.parent.inlineContent || $from.parent.type.spec.code) return false;
  const chain = editor.chain();
  if (from !== to) chain.setTextSelection({ from, to }).setMark("link", { href, preview: null }).setTextSelection(to);
  else chain.insertContentAt(to, { type: "text", text: raw, marks: [{ type: "link", attrs: { href, preview: null } }] });
  chain.command(({ tr, state }) => { tr.removeStoredMark(state.schema.marks.link); return true; }).run();
  editor.view.focus();
  return true;
}

function selectedLink(state: EditorState) {
  const { $from, $to, from, to } = state.selection;
  if (!$from.sameParent($to)) return;
  const type = state.schema.marks.link;
  const adjacent = [...$from.marks(), ...($from.nodeAfter?.marks ?? []), ...($from.nodeBefore?.marks ?? [])];
  for (const mark of adjacent) {
    if (mark.type !== type || !externalMediaURL(mark.attrs.href)) continue;
    const range = getMarkRange($from, type, mark.attrs);
    if (range && from >= range.from && to <= range.to) return { ...range, mark };
  }
}

const MediaActions = Extension.create({
  name: "pharaMediaActions",
  addProseMirrorPlugins() {
    const editor = this.editor;
    return [new Plugin({
      props: {
        handlePaste(_view, event) {
          if (!editor.isEditable || event.clipboardData?.files.length) return false;
          const text = event.clipboardData?.getData("text/plain").trim();
          if (!text || !externalMediaURL(text)) return false;
          if (!insertExternalMediaLink(editor, text)) return false;
          event.preventDefault();
          return true;
        },
        handleDOMEvents: {
          // ProseMirror handleClick runs on mouseup, not the subsequent DOM
          // click. Prevent default here to avoid double open (and uncontrolled
          // guest navigation) when delegating to the safe native/browser opener.
          click(view, event) {
            if (!(event.target instanceof Element)) return false;
            const link = event.target.closest<HTMLAnchorElement>("a[data-external-link]");
            if (!link || !view.dom.contains(link)) return false;
            event.preventDefault();
            if (!editor.isEditable || event.ctrlKey || event.metaKey) openExternalMedia(link.href, event);
            return true;
          },
          auxclick(view, event) {
            if (!(event.target instanceof Element) || !event.target.closest("a[data-external-link]")) return false;
            event.preventDefault();
            // Avoid uncontrolled guest navigation and require ordinary activation.
            return true;
          },
          keydown(view, event) {
            if (event.key !== "Enter" || !(event.target instanceof HTMLAnchorElement) || !event.target.hasAttribute("data-external-link")) return false;
            event.preventDefault();openExternalMedia(event.target.href, event);return true;
          },
        },
      },
      view(view: EditorView) {
        const tools = document.createElement("div");
        tools.className = "editor-media-tools";
        tools.setAttribute("role", "toolbar");tools.setAttribute("aria-label", "Вид ссылки");
        tools.hidden = true;
        const caption = document.createElement("span");caption.className = "editor-media-tools-caption";
        const message = document.createElement("span");message.setAttribute("role", "status");message.className = "editor-media-message";
        const controls: { button: HTMLButtonElement; kind: MediaPreview | null }[] = [];
        const make = (label: string, action: (event: MouseEvent) => void) => {
          const button = document.createElement("button");button.type = "button";button.className = "button-quiet";button.textContent = label;
          button.addEventListener("mousedown", event => event.preventDefault());
          button.addEventListener("click", action);
          tools.append(button);return button;
        };
        tools.append(caption);
        for (const kind of [null, "page", "video", "image"] as const) {
          const button = make(kind ? previewLabels[kind] : "Обычная ссылка", () => {
            const current = selectedLink(view.state);
            if (!editor.isEditable || !current) return;
            const { mark, from, to } = current;
            const tr = view.state.tr.removeMark(from, to, mark.type).addMark(from, to, mark.type.create({ href: mark.attrs.href, preview: kind }));
            tr.removeStoredMark(mark.type);
            view.dispatch(tr);view.focus();
          });
          button.dataset.mediaKind = kind ?? "link"; controls.push({ button, kind });
        }
        const open = make("Открыть", event => {
          const current = selectedLink(view.state);if (current) openExternalMedia(current.mark.attrs.href, event, text => { message.textContent = text; });
        });
        tools.append(message);
        view.dom.before(tools);
        const update = () => {
          const current = editor.isEditable ? selectedLink(view.state) : undefined;
          tools.hidden = !current;
          if (!current) return;
          const href = externalMediaURL(current.mark.attrs.href)!;
          const kind = isPreview(current.mark.attrs.preview) ? current.mark.attrs.preview : null;
          caption.textContent = new URL(href).hostname;
          const suggested = suggestedMediaPreview(href);
          for (const item of controls) {
            item.button.setAttribute("aria-pressed", String(item.kind === kind));
            item.button.toggleAttribute("data-suggested", item.kind === suggested);
          }
          open.textContent = kind === "video" ? "Смотреть видео" : kind === "image" ? "Открыть изображение" : "Открыть";
          message.textContent = "";
        };
        update();return { update, destroy() { tools.remove(); } };
      },
    })];
  },
});

export function editorMediaExtensions() { return [EditorLink, MediaActions]; }