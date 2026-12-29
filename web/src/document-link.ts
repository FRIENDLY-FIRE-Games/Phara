export type DocumentLink = { spaceId: number; documentId: number };
export type MentionLocation = { position: number; version: number; syncRevision?: number };
export function documentHref(link: DocumentLink, mention?: MentionLocation) {
  const base = `/?space=${link.spaceId}&document=${link.documentId}`;
  if (!mention) return base;
  return `${base}&mention=${mention.position}&version=${mention.version}${mention.syncRevision ? `&revision=${mention.syncRevision}` : ""}`;
}
