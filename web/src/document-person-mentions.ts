import { Node as TiptapNode } from "@tiptap/core";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import type { Node as PMNode } from "@tiptap/pm/model";
import type { EditorView } from "@tiptap/pm/view";
import { nativeAccountID, nativeSessionHeaders } from "./native-session.js";
import { personAvatar, personLabel, type PersonRef } from "./person.js";
import { reversibleMentionPlugin } from "./reversible-mentions.js";
import {richTaskDirectory, taskMentionExtension, taskLiteral, resolveTaskLiteral, type TaskDirectory} from "./task-mentions.js";

const handlePattern = /^[a-z0-9][a-z0-9._-]{0,31}$/;
const scopePattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export type PersonMentionAttrs = { accountId: number; handleSnapshot: string; serverScope: string };
type Resolution = { scope: string; people: Record<string, PersonRef> };
const unavailable = "Пользователь недоступен";

export function personMentionAttrs(value: Record<string, unknown>): PersonMentionAttrs | undefined {
  if (!Number.isSafeInteger(value.accountId) || Number(value.accountId) <= 0 ||
    typeof value.handleSnapshot !== "string" || !handlePattern.test(value.handleSnapshot) ||
    typeof value.serverScope !== "string" || !scopePattern.test(value.serverScope)) return;
  return value as PersonMentionAttrs;
}

// One cache per editor, not shared across sessions, documents or server origins.
function documentPeople(path: string) {
  const account = nativeAccountID();
  const abort = new AbortController();
  const listeners = new Map<number, Set<(person?: PersonRef) => void>>();
  const cache = new Map<number, PersonRef>();
  const pending = new Set<number>();
  let scope: string | undefined, timer = 0, destroyed = false;
  async function get<T>(url: string): Promise<T> {
    const response = await fetch(url, { cache: "no-store", redirect: "error", headers: nativeSessionHeaders(undefined, account), signal: abort.signal });
    if (!response.ok) throw Error("document-person-query");
    return response.json() as Promise<T>;
  }
  async function refresh() {
    timer = 0;
    if (destroyed) return;
    const ids = [...pending].slice(0, 100); ids.forEach(id => pending.delete(id));
    try {
      const response = await get<Resolution>(`${path}/people?ids=${ids.join(",")}`);
      if (destroyed || !scopePattern.test(response.scope)) return;
      if (scope && scope !== response.scope) cache.clear();
      scope = response.scope;
      for (const id of ids) {
        const person = response.people[id];
        if (person?.id === id) cache.set(id, person); else cache.delete(id);
        listeners.get(id)?.forEach(listener => listener(cache.get(id)));
      }
    } catch { for (const id of ids) { cache.delete(id); listeners.get(id)?.forEach(listener => listener()); } }
    if (pending.size) queue();
  }
  function queue() { if (!timer && !destroyed) timer = window.setTimeout(() => void refresh(), 25); }
  const onFocus = () => { if (!document.hidden) { for (const id of listeners.keys()) pending.add(id); queue(); } };
  const poll = window.setInterval(onFocus, 30_000);
  document.addEventListener("visibilitychange", onFocus);
  window.addEventListener("focus", onFocus);
  const scopeReady = refresh();
  return {
    get scope() { return scope; }, scopeReady,
    async search(query: string) {
      await scopeReady;
      if (!scope || destroyed) return [];
      const space = path.match(/^\/api\/spaces\/([1-9]\d*)\/documents\/([1-9]\d*)$/)?.[1];
      if (!space) return [];
      return get<PersonRef[]>(`/api/spaces/${space}/people/mention-targets?q=${encodeURIComponent(query)}`);
    },
    remember(person: PersonRef) { cache.set(person.id, person); },
    observe(attrs: PersonMentionAttrs, listener: (person?: PersonRef) => void) {
      const id = attrs.accountId;
      const callback = (person?: PersonRef) => listener(scope === attrs.serverScope ? person : undefined);
      const set = listeners.get(id) ?? new Set(); set.add(callback); listeners.set(id, set);
      const cached = cache.get(id); callback(cached);
      if (!cached) { pending.add(id); queue(); }
      return () => { set.delete(callback); if (!set.size) { listeners.delete(id); pending.delete(id); } };
    },
    destroy() { destroyed = true; abort.abort(); window.clearTimeout(timer); window.clearInterval(poll); document.removeEventListener("visibilitychange", onFocus); window.removeEventListener("focus", onFocus); cache.clear(); listeners.clear(); pending.clear(); },
  };
}

export type PeopleDirectory = {readonly scope:string|undefined; search(query:string):Promise<PersonRef[]>;remember(person:PersonRef):void;observe(attrs:PersonMentionAttrs,listener:(person?:PersonRef)=>void):()=>void;destroy():void};
type Query = { from: number; to: number; query: string };
function mentionQuery(view: EditorView): Query | undefined {
  const { selection, schema } = view.state;
  const { $from } = selection;
  if (!view.editable || !selection.empty || !$from.parent.isTextblock || $from.parent.type.spec.code || view.composing) return;
  if ((view.state.storedMarks ?? $from.marks()).some(mark => mark.type === schema.marks.code)) return;
  const before = $from.parent.textBetween(0, $from.parentOffset, "\n", "\uFFFC");
  const match = /(?:^|[\s(\[{])(@[\p{L}\p{N}._-]{0,32})$/u.exec(before);
  if (!match) return;
  return { from: selection.from - match[1].length, to: selection.from, query: match[1].slice(1) };
}
export type ReviewMentionOption={key:string;label:string;literal:string;node:PMNode};
export type ReviewMentionOptions={options(view:EditorView):readonly ReviewMentionOption[]};
type PickerResult={type:"person";person:PersonRef}|{type:"review";option:ReviewMentionOption};
function picker(directory: PeopleDirectory,review?:ReviewMentionOptions) {
  const key = new PluginKey("pharaDocumentPeople");
  let popup: HTMLDivElement, ticket = 0, timer = 0, selected = 0, visible = false;
  let current: Query | undefined, results: PickerResult[] = [];
  const same = (a?: Query, b?: Query) => a?.from === b?.from && a?.to === b?.to && a?.query === b?.query;
  function close() { ticket++; clearTimeout(timer); visible = false; current = undefined; results = []; if (popup) { popup.hidden = true; popup.replaceChildren(); } }
  function highlight(index: number) { selected = index; [...popup.children].forEach((row, i) => row.setAttribute("aria-selected", String(i === index))); popup.children[index]?.scrollIntoView({block:"nearest"}); }
  function accept(view: EditorView, index: number) {
    const selected = results[index], range = current, scope = directory.scope;
    if (!selected || !scope || !range || !same(mentionQuery(view), range)) { close(); return; }
    let atom:PMNode;
    if(selected.type==="review"){
      const fresh=review?.options(view).find(option=>option.key===selected.option.key);
      if(!fresh||fresh.literal!==selected.option.literal){close();return;}
      atom=fresh.node;
    }else{
      const person=selected.person,attrs = personMentionAttrs({ accountId: person.id, handleSnapshot: person.handle, serverScope: scope });
      if (!attrs) { close(); return; }
      directory.remember(person);
      atom = view.state.schema.nodes.userMention.create(attrs);
    }
    close();
    view.dispatch(view.state.tr.replaceWith(range.from, range.to, [atom, view.state.schema.text(" ")]).scrollIntoView());
    view.focus();
  }
  function render(view: EditorView, data: PersonRef[]) {
    const layer=view.dom.closest("dialog[open]")??document.body;if(popup.parentElement!==layer)layer.append(popup);
    results = [...data.map(person=>({type:"person",person} as const)),...(review?.options(view)??[]).map(option=>({type:"review",option} as const))]; popup.replaceChildren(...results.map((result, i) => {
      const row = document.createElement("button"); row.type = "button"; row.tabIndex = -1; row.setAttribute("role", "option");
      const label = document.createElement("span"), name = document.createElement("strong"), handle = document.createElement("small");
      if(result.type==="review"){name.textContent=result.option.label;handle.textContent=result.option.literal;label.append(name,handle);row.append(label);}else{const person=result.person;name.textContent=personLabel(person);handle.textContent="@"+person.handle;label.append(name,handle);row.append(personAvatar(person),label);}
      row.addEventListener("pointerdown", event => event.preventDefault()); row.addEventListener("click", () => accept(view, i)); return row;
    }));
    if (!results.length) return;
    const pos = view.coordsAtPos(current!.from);
    popup.hidden = false; visible = true;
    popup.style.left = `${Math.max(4, Math.min(pos.left, innerWidth - popup.offsetWidth - 8))}px`;
    popup.style.top = `${Math.max(4, pos.bottom + popup.offsetHeight < innerHeight ? pos.bottom + 5 : pos.top - popup.offsetHeight - 5)}px`;
    highlight(0);
  }
  function update(view: EditorView) {
    const range = mentionQuery(view);
    if (!range) { close(); return; }
    if (same(range, current)) return;
    close(); current = range; const sequence = ticket;
    timer = window.setTimeout(() => void directory.search(range.query).then(data => {
      if (ticket === sequence && same(mentionQuery(view), range) && view.hasFocus()) render(view, data);
    }).catch(() => { if (ticket === sequence) { if(review&&same(mentionQuery(view),range)&&view.hasFocus())render(view,[]);else close(); } }), 150);
  }
  return new Plugin({ key,
    props: { handleKeyDown(view, event) {
      if (!visible || !results.length) return false;
      if (event.key === "Escape") { close(); return true; }
      if (event.key === "ArrowDown" || event.key === "ArrowUp") { highlight((selected + (event.key === "ArrowDown" ? 1 : results.length - 1)) % results.length); return true; }
      if (event.key === "Enter" || event.key === "Tab") { if(results[selected]?.type==="review"&&current?.query==="")return true; accept(view, selected); return true; }
      return false;
    } },
    appendTransaction(transactions, _old, state) {
      if (!transactions.some(tr => tr.docChanged)) return null;
      const tr = state.tr;
      state.doc.descendants((node, pos) => { if (node.type.name === "userMention" && node.marks.length) tr.removeMark(pos, pos + node.nodeSize); });
      return tr.docChanged ? tr : null;
    },
    view(view) {
      popup = document.createElement("div"); popup.className = "person-mention-picker document-person-picker"; popup.setAttribute("role", "listbox"); popup.hidden = true; document.body.append(popup);
      const blur = () => close(); view.dom.addEventListener("blur", blur);
      return { update, destroy() { close(); popup.remove(); view.dom.removeEventListener("blur", blur); directory.destroy(); } };
    },
  });
}

export function personMentionExtension(directory:PeopleDirectory,tasks?:TaskDirectory,review?:ReviewMentionOptions) {
  return TiptapNode.create({
    name: "userMention", priority: 1001, group: "inline", inline: true, atom: true, selectable: true, marks: "",
    addAttributes() { return { accountId: { default: null }, handleSnapshot: { default: null }, serverScope: { default: null } }; },
    parseHTML() { return [{ tag: "span[data-phara-person]", getAttrs(element) {
      const attrs = personMentionAttrs({accountId: Number(element.getAttribute("data-phara-person")), handleSnapshot: element.getAttribute("data-phara-handle"), serverScope: element.getAttribute("data-phara-scope") });
      return attrs && attrs.serverScope === directory.scope ? attrs : false;
    } }]; },
    renderHTML({ node }) {
      const attrs = personMentionAttrs(node.attrs);
      return attrs ? ["span", { "data-phara-person": String(attrs.accountId), "data-phara-handle": attrs.handleSnapshot, "data-phara-scope": attrs.serverScope, class: "document-person-mention" }, `@${attrs.handleSnapshot}`] : ["span", {}, unavailable];
    },
    renderText({ node }) { const attrs = personMentionAttrs(node.attrs); return attrs ? "@" + attrs.handleSnapshot : unavailable; },
    addNodeView() { return ({ node }) => {
      const dom = document.createElement("span"); dom.className = "document-person-mention"; dom.contentEditable = "false";
      let unsubscribe = () => {};
      function paint(person?: PersonRef) {
        dom.replaceChildren(personAvatar(person), document.createTextNode(personLabel(person, unavailable)));
        dom.title = person ? `@${person.handle}` : unavailable;
      }
      function bind(current: PMNode) { unsubscribe(); const attrs = personMentionAttrs(current.attrs); paint(); if (attrs) unsubscribe = directory.observe(attrs, paint); }
      bind(node);
      return { dom, update(next: PMNode) { if (next.type.name !== "userMention") return false; bind(next); return true; }, destroy() { unsubscribe(); }, ignoreMutation() { return true; } };
    }; },
    addProseMirrorPlugins() { return [reversibleMentionPlugin({
      literal(node) { const attrs=node.type.name==="userMention"&&personMentionAttrs(node.attrs);return attrs?"@"+attrs.handleSnapshot:taskLiteral(node); },
      async resolve(view,literal) {
        if(literal.startsWith("#"))return tasks?resolveTaskLiteral(view,tasks,literal):undefined;
        if(!literal.startsWith("@"))return;
        const target=literal.slice(1).toLowerCase(),people=await directory.search(target);
        const person=people.find(p=>p.handle===target),scope=directory.scope;
        if(!person||!scope)return;
        directory.remember(person);
        return view.state.schema.nodes.userMention.create({accountId:person.id,handleSnapshot:person.handle,serverScope:scope});
      },
    }),picker(directory,review)]; },
    onDestroy() { directory.destroy(); },
  });
}

export function documentPersonMention(path:string){return personMentionExtension(documentPeople(path));}
export function documentMentionExtensions(path:string){
 const tasks=richTaskDirectory(()=>path.match(/^\/api\/spaces\/([1-9]\d*)\/documents\/([1-9]\d*)$/)?.[1]);
 return [personMentionExtension(documentPeople(path),tasks),taskMentionExtension(tasks)];
}