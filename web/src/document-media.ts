import { nativeSessionHeaders } from "./native-session.js";
import { Extension, InputRule } from "@tiptap/core";
import Image from "@tiptap/extension-image";
import StarterKit from "@tiptap/starter-kit";
import { documentMentionExtensions } from "./document-person-mentions.js";
import { documentStructures } from "./document-structures.js";

export type DocumentLink = { spaceId: number; documentId: number };
export type MentionLocation = { position: number; version: number; syncRevision?: number };
export type DocumentLocation = DocumentLink & { mention?: MentionLocation };

export const internalDocumentHref = /^\/\?space=[1-9]\d*&document=[1-9]\d*$/;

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

export function editorExtensions(path: string, openLinks: () => void, collaborative = false) {
  const imagePrefix = `${path}/images/`;
  const DocumentImage = Image.extend({
    parseHTML() {
      return [{
        tag: "img[src]",
        getAttrs: element => {
          const src = (element as HTMLElement).getAttribute("src") ?? "";
          return src.startsWith(imagePrefix) && /^[A-Za-z0-9_-]{43}$/.test(src.slice(imagePrefix.length))
            ? null : false;
        },
      }];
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

  return [
    StarterKit.configure({
      undoRedo: collaborative ? false : {},
      link: {
        autolink: false,
        openOnClick: false,
        linkOnPaste: false,
        HTMLAttributes: { target: null, rel: null },
        isAllowedUri: url => internalDocumentHref.test(url),
      },
    }),
    DocumentImage,
    LinkShortcut,
    ...documentMentionExtensions(path),
    ...documentStructures,
  ];
}

export async function uploadDocumentImage(path: string, image: File): Promise<{ src: string }> {
  const response = await fetch(`${path}/images`, {
    method: "POST",
    headers: nativeSessionHeaders(),
    body: image,
    cache: "no-store",
    signal: AbortSignal.timeout(30000),
  });
  const payload = await response.json();
  if (!response.ok) throw new Error(payload.error);
  return payload as { src: string };
}
