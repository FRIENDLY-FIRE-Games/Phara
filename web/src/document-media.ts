import { nativeSessionHeaders } from "./native-session.js";
import { Extension, InputRule } from "@tiptap/core";
import Image from "@tiptap/extension-image";
import { documentImageAttributes } from "./document-image-policy.js";
import { documentMentionExtensions } from "./document-person-mentions.js";
import { richEditorExtensions, type RichEditorActions } from "./rich-editor.js";
import { editorMediaExtensions, internalLinkPattern } from "./editor-media.js";

export type DocumentLink = { spaceId: number; documentId: number };
export type MentionLocation = { position: number; version: number; syncRevision?: number };
export type DocumentLocation = DocumentLink & { mention?: MentionLocation };

export const internalDocumentHref = internalLinkPattern;

export function documentHref(link: DocumentLink, mention?: MentionLocation) {
  const base = `/?space=${link.spaceId}&document=${link.documentId}`;
  if (!mention) return base;
  const href = `${base}&mention=${mention.position}&version=${mention.version}`;
  return mention.syncRevision ? `${href}&revision=${mention.syncRevision}` : href;
}

export function spaceLocation(): number | undefined {
  const id = parseInteger(new URLSearchParams(location.search).get("space"));
  return id || undefined;
}

export function documentLocation(): DocumentLocation | undefined {
  const params = new URLSearchParams(location.search);
  const spaceId = parseInteger(params.get("space"));
  const documentId = parseInteger(params.get("document"));
  if (!spaceId || !documentId) return;
  const position = parseInteger(params.get("mention"));
  const version = parseInteger(params.get("version"));
  const syncRevision = parseInteger(params.get("revision"));
  return {
    spaceId, documentId,
    mention: position !== undefined && version ? { position, version, syncRevision } : undefined,
  };
}

function parseInteger(value: string | null) {
  if (value === null || !/^(0|[1-9]\d*)$/.test(value)) return;
  const number = Number(value);
  return Number.isSafeInteger(number) ? number : undefined;
}

export function editorExtensions(path: string, openLinks: () => void, collaborative = false, actions: RichEditorActions = {}) {
  const DocumentImage = Image.extend({
    parseHTML() {
      return [{
        tag: "img[src]",
        getAttrs: element => {
          const src = (element as HTMLElement).getAttribute("src") ?? "";
          return documentImageAttributes(path,{src}) ? null : false;
        },
      }];
    },
    renderHTML({node}) {
      const safe=documentImageAttributes(path,node.attrs);
      return safe?["img",safe]:["span",{"aria-label":"Изображение недоступно"}];
    },
    addInputRules() { return []; },
  });

  const LinkShortcut = Extension.create({
    name: "pharaLinkShortcut",
    addInputRules() {
      return [new InputRule({
        find: /\[\[$/,
        undoable: false,
        handler: ({ state, range }) => {
          state.tr.delete(range.from, range.to);
          queueMicrotask(openLinks);
        },
      })];
    },
  });

  return richEditorExtensions({profile:"document", collaborative,
    actions:{...actions,openLink:actions.openLink??openLinks},link:false,
    extra:[...editorMediaExtensions(),DocumentImage,LinkShortcut,...documentMentionExtensions(path)],
  });
}

export async function uploadDocumentImage(path: string, image: File): Promise<{ src: string }> {
  const response = await fetch(`${path}/images`, {
    method: "POST",
    headers: nativeSessionHeaders(),
    body: image,
    cache: "no-store", redirect: "error",
    signal: AbortSignal.timeout(30000),
  });
  const payload = await response.json();
  if (!response.ok) throw new Error(payload.error);
  return payload as { src: string };
}
