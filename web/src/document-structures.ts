import type { Editor } from "@tiptap/core";
import { TaskItem, TaskList } from "@tiptap/extension-list";
import { TableKit } from "@tiptap/extension-table";
import { DOMSerializer, type Node } from "@tiptap/pm/model";

const DocumentTaskItem = TaskItem.extend({
  addNodeView() {
    const create = this.parent?.();
    if (!create) return null;
    return props => {
      const view = create(props);
      if (!props.editor.isEditable && view.dom instanceof HTMLElement) {
        const checkbox = view.dom.querySelector<HTMLInputElement>("input[type=checkbox]");
        if (checkbox) checkbox.disabled = true;
      }
      return view;
    };
  },
});

export const documentStructures = [
  TableKit.configure({ table: { renderWrapper: true } }),
  TaskList,
  DocumentTaskItem.configure({
    nested: true,
    a11y: { checkboxLabel: node => node.firstChild?.textContent || "Пункт чек-листа" },
  }),
];

export const checklistSelector = 'ul[data-type="taskList"]';

export async function copyChecklist(editor: Editor, element: Element) {
  let checklist: Node | undefined;
  editor.state.doc.descendants((node, position) => {
    if (checklist) return false;
    if (node.type.name === "taskList" && editor.view.nodeDOM(position) === element) {
      checklist = node;
      return false;
    }
  });
  if (!checklist) return false;
  const html = DOMSerializer.fromSchema(editor.schema).serializeNode(checklist) as HTMLElement;
  await navigator.clipboard.write([new ClipboardItem({
    "text/html": new Blob([html.outerHTML], { type: "text/html" }),
    "text/plain": new Blob([checklistText(checklist)], { type: "text/plain" }),
  })]);
  return true;
}

function checklistText(list: Node, indent = ""): string {
  const lines: string[] = [];
  list.forEach(item => {
    const mark = item.attrs.checked ? "x" : " ";
    lines.push(`${indent}- [${mark}] ${item.firstChild?.textContent ?? ""}`);
    item.forEach((block, _offset, index) => {
      if (!index) return;
      if (block.type.name === "taskList") {
        lines.push(checklistText(block, indent + "  "));
      } else {
        lines.push(`${indent}  ${block.textContent}`);
      }
    });
  });
  return lines.join("\n");
}
