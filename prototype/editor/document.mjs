import { getSchema } from '@tiptap/core';
import StarterKit from '@tiptap/starter-kit';
import { TableKit } from '@tiptap/extension-table';
import { TaskItem, TaskList } from '@tiptap/extension-list';
import Image from '@tiptap/extension-image';
import { MarkdownManager } from '@tiptap/markdown';

export const extensions = [
  StarterKit.configure({ undoRedo: false, link: { openOnClick: false } }),
  TableKit,
  TaskList,
  TaskItem.configure({ nested: true }),
  Image,
];
export const schema = getSchema(extensions);
const markdown = new MarkdownManager({ extensions, markedOptions: { gfm: true } });

export const example = [
  '# Порядок релиза', '',
  'См. [план релиза](/documents/doc-release-plan).', '',
  '| Параметр | Значение |', '| --- | --- |', '| Тайм-аут | 30 с |', '',
  '- [x] Проверить сборку', '- [ ] Проверить восстановление', '',
  '```sh', 'phara check http://127.0.0.1:8080/readyz', '```', '',
  '![Скриншот проверки](/attachments/att-release-check.png)', '',
].join('\n');

export function parseMarkdown(text) {
  const node = schema.nodeFromJSON(markdown.parse(text));
  node.check();
  return node;
}

export function exportMarkdown(node) {
  node.check();
  const text = markdown.serialize(node.toJSON());
  if (!node.eq(parseMarkdown(text))) {
    throw new Error('Часть структуры или атрибутов теряется при преобразовании в Markdown.');
  }
  return text;
}
