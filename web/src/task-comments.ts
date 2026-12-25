import { personAvatar, personLabel, setupMentionPicker, type PersonRef } from "./person.js";
import type { Request } from "./library.js";
import { taskAttachmentList, taskAttachmentUpload, uploadTaskAttachment, type TaskAttachment } from "./task-attachments.js";
import { taskCommentMentionPicker, mentionLabel, mentionPerson, type MentionRecipient } from "./task-comment-mentions.js";

type Comment = {
  id: number;
  version: number;
  author: string;
  authorPerson?: PersonRef|null;
  createdAt: string;
  editedAt?: string;
  state: "visible" | "removed" | "hidden";
  body?: string;
  canEdit: boolean;
  canHide: boolean;
  mentions?: MentionRecipient[];
  bodyMentions?: CommentAnchor[];
  attachments?: TaskAttachment[];
};
type CommentAnchor = { start:number; end:number; accountId:number; handleSnapshot:string };
type Page = { comments: Comment[]; previous: number | null; canWrite: boolean };
type Discussion = Page & {
  route: string; archived: boolean; loaded: boolean; busy: boolean;
  mentions: MentionRecipient[];
  draftBody: string;
  anchors: CommentAnchor[];
  attachmentLimit?: number;
  post?: { body: string; requestId: string; mentionIds: number[]; bodyMentions:CommentAnchor[] };
  edit?: { id: number; body: string; mentions: MentionRecipient[]; anchors:CommentAnchor[] };
  anchor?: number;
  pendingAnchor?: number;
};

const errors: Record<string, string> = {
  "task-comment": "Введите непустой комментарий длиной до 4000 символов.",
  "task-comment-conflict": "Комментарий обновился. Проверьте текущий текст перед повторным сохранением.",
  "task-comment-unavailable": "Комментарий уже убран из обсуждения.",
  "task-mention-recipient": "Тег сотрудника изменился или больше нет доступа. Проверьте упоминания.",
  "comment-mentions-conflict":"Обновите клиент для безопасного редактирования упоминаний.",
  "task-archived": "Задача в архиве. Восстановите её, чтобы изменить обсуждение.",
  "library-access": "Обсуждение недоступно.",
  "library-read-only": "Для этого действия недостаточно прав.",
};

export function setupTaskDiscussion(api: Request) {
  const section = document.querySelector<HTMLElement>("#task-discussion")!;
  const refresh = document.querySelector<HTMLButtonElement>("#task-discussion-refresh")!;
  const more = document.querySelector<HTMLButtonElement>("#task-discussion-more")!;
  const message = document.querySelector<HTMLElement>("#task-discussion-message")!;
  const empty = document.querySelector<HTMLElement>("#task-discussion-empty")!;
  const list = document.querySelector<HTMLOListElement>("#task-comment-list")!;
  const create = document.querySelector<HTMLFormElement>("#task-comment-form")!;
  const draft = create.querySelector<HTMLTextAreaElement>("textarea")!;
  const mentions = document.querySelector<HTMLElement>("#task-comment-mentions")!;
  const date = new Intl.DateTimeFormat("ru", { dateStyle: "short", timeStyle: "short" });
  let state: Discussion | undefined;

  function adjustAnchors(anchors:CommentAnchor[],old:string,next:string) {
    const before=[...old],after=[...next];
    let left=0,right=0;
    while(left<before.length&&left<after.length&&before[left]===after[left])left++;
    while(right<before.length-left&&right<after.length-left&&before[before.length-1-right]===after[after.length-1-right])right++;
    const difference=after.length-before.length;
    return anchors.flatMap(anchor=>anchor.end<=left?[anchor]:anchor.start>=before.length-right?[{...anchor,start:anchor.start+difference,end:anchor.end+difference}]:[]);
  }
  function chooseAnchor(input:HTMLTextAreaElement,person:PersonRef,start:number,end:number,anchors:CommentAnchor[],previous:string) {
    const startPoint=[...previous.slice(0,start)].length;
    const token="@"+person.handle;
    input.setRangeText(token+" ",start,end,"end");
    return [...adjustAnchors(anchors,previous,input.value),
      {start:startPoint,end:startPoint+[...token].length,accountId:person.id,handleSnapshot:person.handle}]
      .sort((a,b)=>a.start-b.start);
  }
  function trimmedAnchors(anchors:CommentAnchor[],body:string) {
    const leading=[...body].length-[...body.trimStart()].length;
    return anchors.map(anchor=>({...anchor,start:anchor.start-leading,end:anchor.end-leading}));
  }
  function renderBody(body:HTMLElement,comment:Comment) {
    const text=[...(comment.body??"")];let at=0;
    for(const anchor of comment.bodyMentions??[]){
      if(anchor.start<at||anchor.end>text.length||anchor.end<=anchor.start)continue;
      body.append(text.slice(at,anchor.start).join(""));
      const chip=document.createElement("span"),person=comment.mentions?.find(item=>item.id===anchor.accountId);
      chip.className="person-mention-chip";chip.textContent="@"+(person?mentionLabel(person):"Пользователь недоступен");
      chip.title=person?.handle?"@"+person.handle:"Недоступное упоминание";
      body.append(chip);at=anchor.end;
    }
    body.append(text.slice(at).join(""));
  }
  const inlinePicker=setupMentionPicker(draft,query=>state?api<PersonRef[]>(state.route+"/mention-targets?"+new URLSearchParams({q:query})):Promise.resolve([]),(person,start,end)=>{
    if(!state)return;
    state.anchors=chooseAnchor(draft,person,start,end,state.anchors,state.draftBody);
    state.draftBody=draft.value;
  });
  draft.addEventListener("input",()=>{
    if(!state)return;
    state.anchors=adjustAnchors(state.anchors,state.draftBody,draft.value);
    state.draftBody=draft.value;
  });

  function action(label: string, handler: () => void) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "button-quiet";
    button.textContent = label;
    button.addEventListener("click", handler);
    return button;
  }

  function formControls(disabled: boolean) {
    for (const control of section.querySelectorAll<HTMLButtonElement | HTMLTextAreaElement | HTMLInputElement>("button, textarea, input")) {
      control.disabled = disabled;
    }
  }

  function render() {
    const current = state;
    section.hidden = !current;
    empty.hidden = !current?.loaded || current.comments.length > 0;
    more.hidden = !current?.previous;
    refresh.textContent = current?.anchor ? "К последним комментариям" : "Обновить обсуждение";
    create.hidden = !current?.canWrite || current.archived;
    list.replaceChildren(...(current ? current.comments.map(comment => renderComment(current, comment)) : []));
    formControls(Boolean(current?.busy));
  }

  function renderComment(current: Discussion, comment: Comment) {
    const row = document.createElement("li");
    row.dataset.commentId = String(comment.id);
    row.classList.toggle("task-comment-target", current.anchor === comment.id);
    const author = document.createElement("strong");
    author.textContent = personLabel(comment.authorPerson,comment.authorPerson===null?"Пользователь недоступен":comment.author);
    const posted = document.createElement("time");
    posted.className = "task-note";
    posted.dateTime = comment.createdAt;
    posted.textContent = date.format(new Date(comment.createdAt));
    const attribution = document.createElement("div");
    attribution.append(personAvatar(comment.authorPerson,author.textContent),author, " · ", posted);
    if (comment.editedAt) {
      const edited = document.createElement("time");
      edited.className = "task-note";
      edited.dateTime = comment.editedAt;
      edited.textContent = ` · Изменён ${date.format(new Date(comment.editedAt))}`;
      attribution.append(edited);
    }
    const body = document.createElement("p");
    body.className = comment.state === "visible" ? "task-comment-body" : "task-note";
    body.textContent = comment.state === "hidden" ? "Комментарий скрыт владельцем."
      : comment.state === "removed" ? "Комментарий удалён автором." : "";
    if(comment.state==="visible")renderBody(body,comment);
    row.append(attribution, body);
    if (comment.mentions?.length) {
      const addressed = document.createElement("p");
      addressed.className = "task-comment-recipients";
      const inlineIDs=new Set((comment.bodyMentions??[]).map(anchor=>anchor.accountId));
      addressed.textContent = comment.mentions.filter(person=>!inlineIDs.has(person.id)).map(person => `@${mentionLabel(person)}`).join(" · ");
      row.append(addressed);
    }
    const taskRoute = current.route.slice(0, -"/comments".length);
    if (comment.attachments?.length) row.append(taskAttachmentList(taskRoute, comment.attachments));
    if (current.archived || (!comment.canEdit && !comment.canHide)) return row;

    const actions = document.createElement("div");
    actions.className = "task-comment-actions";
    const edit = current.edit;
    if (comment.canEdit && edit?.id === comment.id) {
      const form = document.createElement("form");
      const label = document.createElement("label");
      label.textContent = "Редактировать комментарий";
      const input = document.createElement("textarea");
      input.rows = 3;
      input.maxLength = 4000;
      input.required = true;
      input.value = edit.body;
      label.append(input);
      input.addEventListener("input", () => {
        edit.anchors=adjustAnchors(edit.anchors,edit.body,input.value);edit.body=input.value;
      });
      setupMentionPicker(input,query=>api<PersonRef[]>(current.route+"/mention-targets?"+new URLSearchParams({q:query})),(person,start,end)=>{
        edit.anchors=chooseAnchor(input,person,start,end,edit.anchors,edit.body);edit.body=input.value;
      });
      const save = document.createElement("button");
      save.type = "submit";
      save.textContent = "Сохранить комментарий";
      form.append(label, taskCommentMentionPicker(api, current.route, edit.mentions), save);
      form.addEventListener("submit", event => {
        event.preventDefault();
        void mutate(current, comment, "edit", edit.body.trim(), edit.mentions.map(person => person.id),trimmedAnchors(edit.anchors,edit.body));
      });
      actions.append(action("Отменить правку", () => {
        current.edit = undefined;
        render();
        focusComment(comment.id);
      }));
      row.append(form, actions);
      return row;
    }
    if (comment.canEdit) {
      actions.append(action("Изменить комментарий", () => {
        current.edit = { id: comment.id, body: comment.body ?? "", mentions: (comment.mentions ?? []).filter(person=>!(comment.bodyMentions??[]).some(anchor=>anchor.accountId===person.id)), anchors:[...(comment.bodyMentions??[])] };
        render();
        list.querySelector<HTMLTextAreaElement>(`[data-comment-id="${comment.id}"] textarea`)?.focus();
      }));
      actions.append(action("Удалить комментарий", () => {
        if (window.confirm("Удалить свой комментарий?")) void mutate(current, comment, "remove");
      }));
    }
    if (comment.canHide) actions.append(action("Скрыть комментарий", () => {
      if (window.confirm("Скрыть комментарий из обсуждения?")) void mutate(current, comment, "hide");
    }));
    row.append(actions);
    if (comment.canEdit && current.attachmentLimit) {
      row.append(taskAttachmentUpload(current.attachmentLimit, async file => {
        await run(current, async () => {
          const saved = await uploadTaskAttachment(current.route + "/" + comment.id + "/attachments", file);
          comment.attachments = [...(comment.attachments ?? []), saved];
          message.textContent = "Файл прикреплён к комментарию.";
        }, "Не удалось прикрепить файл.");
      }));
    }
    return row;
  }

  function focusComment(id: number) {
    const row = list.querySelector<HTMLElement>(`[data-comment-id="${id}"]`);
    if (!row) return;
    row.tabIndex = -1;
    row.focus();
  }

  async function load(current: Discussion, before?: number, at?: number) {
    const page = await api<Page>(current.route + (at ? `?at=${at}` : before ? `?before=${before}` : ""));
    if (state !== current) return;
    current.comments = before ? [...page.comments, ...current.comments] : page.comments;
    current.previous = page.previous;
    current.canWrite = page.canWrite;
    current.loaded = true;
    if (!before) current.anchor = at;
    if (current.edit && current.comments.some(comment => comment.id === current.edit?.id && !comment.canEdit)) current.edit = undefined;
  }

  async function run(current: Discussion, perform: () => Promise<void>, fallback: string) {
    if (state !== current || current.busy) return;
    current.busy = true;
    message.textContent = "";
    formControls(true);
    try {
      await perform();
    } catch (error) {
      if (state !== current) return;
      const code = error instanceof Error ? error.message : "";
      if (code === "library-access") {
        current.comments = [];
        current.canWrite = false;
        current.loaded = false;
        current.previous = null;
        current.edit = undefined;
        current.anchor = undefined;
      }
      if (code === "task-archived" || code === "library-read-only") {
        current.canWrite = false;
        current.comments = current.comments.map(comment => ({ ...comment, canEdit: false, canHide: false }));
      }
      message.textContent = errors[code] ?? fallback;
    } finally {
      if (state === current) {
        current.busy = false;
        render();
        const pending = current.pendingAnchor;
        current.pendingAnchor = undefined;
        if (pending !== undefined) void openMention(current, pending);
      }
    }
  }

  async function openMention(current: Discussion, id: number) {
    if (current.busy) {
      current.pendingAnchor = id;
      return;
    }
    await run(current, async () => {
      try {
        await load(current, undefined, id);
      } catch (error) {
        if (!(error instanceof Error) || error.message !== "library-access") throw error;
        await load(current);
        if (state === current) message.textContent = "Комментарий больше недоступен.";
      }
    }, "Не удалось открыть упомянутый комментарий.");
    if (state === current && current.anchor === id && !current.busy) focusComment(id);
  }

  function refreshDiscussion(older = false) {
    const current = state;
    if (!current) return;
    return run(current, () => load(current, older ? current.previous ?? undefined : undefined), "Не удалось загрузить обсуждение.");
  }

  function keepComment(current: Discussion, comment: Comment) {
    const index = current.comments.findIndex(item => item.id === comment.id);
    if (index >= 0) current.comments[index] = comment;
    else {
      current.comments.push(comment);
      current.comments.sort((a, b) => a.id - b.id);
    }
  }

  async function mutate(current: Discussion, comment: Comment, kind: "edit" | "remove" | "hide", body?: string, mentionIds?: number[], bodyMentions?:CommentAnchor[]) {
    if (state !== current || current.busy || current.archived) return;
    if (kind === "edit" && !body) {
      message.textContent = errors["task-comment"];
      return;
    }
    await run(current, async () => {
      try {
        const path = `${current.route}/${comment.id}`;
        const result = await api<Comment>(kind === "hide" ? path + "/hide" : path,
          { version: comment.version, body, mentionIds, bodyMentions }, kind === "edit" ? "PUT" : kind === "hide" ? "POST" : "DELETE");
        if (state !== current) return;
        keepComment(current, result);
        if (current.edit?.id === comment.id) current.edit = undefined;
        message.textContent = kind === "edit" ? "Комментарий сохранён."
          : kind === "hide" ? "Комментарий скрыт." : "Комментарий удалён.";
      } catch (error) {
        const code = error instanceof Error ? error.message : "";
        if (code === "task-comment-conflict" || code === "task-comment-unavailable") await load(current);
        throw error;
      }
    }, "Не удалось изменить комментарий.");
    if (state === current) focusComment(comment.id);
  }

  refresh.addEventListener("click", () => void refreshDiscussion());
  more.addEventListener("click", () => void refreshDiscussion(true));
  create.addEventListener("submit", async event => {
    event.preventDefault();
    const current = state;
    if (!current?.canWrite || current.archived || current.busy) return;
    const body = draft.value.trim();
    if (!body) {
      message.textContent = errors["task-comment"];
      return;
    }
    const mentionIds = current.mentions.map(person => person.id).sort((a, b) => a - b);
    const bodyMentions=trimmedAnchors(current.anchors,draft.value);
    const post = current.post?.body === body && current.post.mentionIds.join() === mentionIds.join()&&JSON.stringify(current.post.bodyMentions)===JSON.stringify(bodyMentions)
      ? current.post : { body, mentionIds,bodyMentions, requestId: crypto.randomUUID() };
    current.post = post;
    await run(current, async () => {
      const comment = await api<Comment>(current.route, post);
      if (state !== current) return;
      keepComment(current, comment);
      current.post = undefined;
      create.reset();
      current.mentions = [];current.anchors=[];current.draftBody="";inlinePicker.clear();
      mentions.replaceChildren(taskCommentMentionPicker(api, current.route, current.mentions));
      message.textContent = "Комментарий отправлен.";
    }, "Не удалось подтвердить отправку. Повторите отправку комментария.");
    if (state === current && !create.hidden) draft.focus();
  });

  return {
    canLeave: () => !state || (!state.busy && !state.edit && !state.post && !draft.value.trim() && state.mentions.length === 0),
    show(route?: string, archived = false, mention?: number, attachmentLimit?: number) {
      if (!route && !state) return;
      if (route === state?.route && archived === state?.archived) {
        if (state && mention !== undefined) void openMention(state, mention);
        return;
      }
      state = route ? { route, archived, attachmentLimit, loaded: false, busy: false, comments: [], mentions: [], anchors:[],draftBody:"", previous: null, canWrite: false } : undefined;
      message.textContent = "";
      create.reset();inlinePicker.clear();
      mentions.replaceChildren(...(state ? [taskCommentMentionPicker(api, state.route, state.mentions)] : []));
      render();
      if (state && mention !== undefined) void openMention(state, mention);
      else if (state) void refreshDiscussion();
    },
    refresh: refreshDiscussion,
  };
}
