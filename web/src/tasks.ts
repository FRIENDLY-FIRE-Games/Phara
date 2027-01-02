import {accessFailure,sameWorkspaceAuthority,type WorkspaceAuthority} from "./workspace-refresh.js";
import {activeTaskReads,warmTaskEntry} from "./task-warm-refresh.js";
import type {TaskMentionRef} from "./task-mentions.js";
import { attachEmojiInput,emojiText,appendEmojiText } from "./emoji-picker.js";
import {compactDisplayText,equalRichBody,type RichBody} from "./compact-editor.js";
import { setupDescriptionMentions, sameDescriptionAnchors, renderTaskDescription, descriptionDisplayText, type DescriptionAnchor, type DescriptionPeople } from "./task-description-mentions.js";
import { personLabel, personAvatar, type PersonRef } from "./person.js";
import type { TaskLocation } from "./workspace-session.js";
import { setupTaskWorkspaceTabs } from "./task-workspace-tabs.js";
import type { Request } from "./library.js";
import { withIcon } from "./ui-icon.js";
import { setupPanelResize } from "./panel-resize.js";
import { setupSpaceLinks } from "./space-links.js";
import { documentHref } from "./document-media.js";
import { setupTaskWorkflow } from "./task-workflow.js";
import {
  setupTaskParentPicker, taskReferenceLabel,
  type RelatedTask, type TaskKind, type TaskParentChange, type TaskReference,
} from "./task-hierarchy.js";
import {
  setupTaskDependencies, type DependencyDirection, type TaskDependencies, type TaskDependencyChange,
} from "./task-dependencies.js";
import {type RankClient} from "./rank-client.js";
import { setupTaskBoard, type BoardWorkflow, type BoardRankView, type BoardRankPage, type BoardCrossRankResult, type BoardRankTransport } from "./task-board.js";
import { setupBoardCardFields, setupBoardFieldSettings, type BoardData, type BoardChange } from "./task-board-fields.js";
import { setupTaskTimeline, type TimelineAction } from "./task-timeline.js";
import { acceptsTimelineMoveReceipt } from "./task-timeline-receipt.js";
import { taskAssignee, assigneeOptionLabel, taskStatusBadge, taskTypeIcon } from "./task-presentation.js";
import { setupTaskBulk } from "./task-bulk.js";
import { setupTaskDiscussion } from "./task-comments.js";
import { setupTaskCopy, type TaskCopyReference } from "./task-copy.js";
import { taskAttachmentList, taskAttachmentUpload, uploadTaskAttachment, type TaskAttachment } from "./task-attachments.js";
import {
  setupTaskFieldSettings, taskChoiceLabel, taskFieldInputs, taskDateLabel, taskDeadlineLabel, taskCheckboxLabel, sameTaskFieldValue,
  type TaskChoice, type TaskFieldChange, type TaskField, type TaskFieldInput, type TaskFieldValue, type TaskFieldType, type TypedFieldValue,
} from "./task-fields.js";
import {
  setupTaskViews, standardTaskView, type TaskColumn, type TaskViewAction, type TaskViewCatalog, type TaskViewSettings,
} from "./task-views.js";
import { setupTaskFieldFilters, type TaskFieldFilterProblem } from "./task-field-filters.js";

import type {Card} from "./task-card.js";
export type {Card} from "./task-card.js";
type LinkedDocument = { documentId: number; title: string };
type Detail = Card & TaskDependencies & {
  notificationsMuted: boolean;
  attachments: TaskAttachment[];
  attachmentMaxBytes?: number;
  description: string;
  descriptionMentions?: DescriptionAnchor[]; descriptionBody?: RichBody|null; descriptionTasks?:Record<string,TaskMentionRef>;
  descriptionPeople?: DescriptionPeople;
  dateValues: TaskFieldValue[];
  textValues: TaskFieldValue[];
  numberValues: TaskFieldValue[];
  checkboxValues: TaskFieldValue[];
  listValues: TaskFieldValue[];
  employeeValues: TaskFieldValue[];
  parent: RelatedTask | null;
  children: RelatedTask[];
  documents: LinkedDocument[];
  statuses: { id: number; name: string }[];
  assignees: { id: number; email: string;person?:PersonRef|null }[];
  history: {
    version: number; title: string; statusId: number; status: string; author: string; authorPerson?:PersonRef|null; createdAt: string; agent?: boolean;
    assigneeEmail: string | null; documentChange?: LinkedDocument & { linked: boolean };
    archiveChange?: boolean;
    attachmentChange?: { name: string; removed: boolean };
    copyChange?: { direction: "incoming" | "outgoing"; task?: TaskCopyReference };
    parentChange?: TaskParentChange;
    dependencyChange?: TaskDependencyChange;
    dateChanges?: TaskFieldChange[];
    textChanges?: TaskFieldChange[];
  numberChanges?: TaskFieldChange[];
  checkboxChanges?: TaskFieldChange[];
  listChanges?: TaskFieldChange[];
  employeeChanges?: TaskFieldChange[];
    descriptionChange?: { from: string; to: string; fromMentions?: DescriptionAnchor[]; toMentions?: DescriptionAnchor[];fromBody?:RichBody;toBody?:RichBody };
    timelineChange?: { from: { start: string | null; end: string | null }; to: { start: string | null; end: string | null } };
  }[];
};
type Page = {
  code: string; locked: boolean; canManage: boolean; board?: BoardData; role: "" | "reader" | "editor";
  tasks: Card[]; next: number | null; workflow: BoardWorkflow | null;
  dateFields: TaskField[];
  textFields: TaskField[];
  numberFields: TaskField[];
  checkboxFields: TaskField[];
  listFields: TaskField[];
  employeeFields: TaskField[];
  employeeOptions: TaskChoice[];
  fieldFilterProblems?: TaskFieldFilterProblem[];
};
type TaskFilters = Pick<TaskViewSettings, "completion" | "mine" | "unassigned" | "archived" | "fieldFilters"> & {
  query: string; searchArchive: boolean;
};
function taskFilterSearch({ completion, mine, unassigned, archived, fieldFilters, query, searchArchive }: TaskFilters) {
  const search = new URLSearchParams();
  if (completion) search.set("completion", completion);
  if (mine) search.set("mine", mine);
  if (unassigned) search.set("assignee", "unassigned");
  if (query) search.set("q", query);
  if (fieldFilters.length) search.set("fieldFilters", JSON.stringify(fieldFilters));
  if (query && searchArchive) search.set("archive", "all");
  else if (archived) search.set("archive", "archived");
  return search;
}

type SpaceTasks = TaskViewSettings & {
  id: string; route: string; busy: boolean; query: string; searchArchive: boolean; authority?:WorkspaceAuthority;
  page?: Page; paged?:boolean; card?: Detail; views?: TaskViewCatalog; reopenView?: boolean; documentResults?: LinkedDocument[];
  pendingCard?: { id: number; commentId?: number };
};
type TaskEdits = { title?: string; description?: string; descriptionMentions?: DescriptionAnchor[]; descriptionBody?: RichBody|null; statusId?: number; assigneeId?: number; dateValues?: TaskFieldInput[]; textValues?: TaskFieldInput[]; numberValues?: TaskFieldInput[]; checkboxValues?: TaskFieldInput[]; listValues?: TaskFieldInput[]; employeeValues?: TaskFieldInput[] };

const taskDefinitions = (page: Page) => [...page.dateFields, ...page.textFields, ...page.numberFields, ...page.checkboxFields, ...page.listFields,
  ...page.employeeFields.map(field => ({ ...field, options: page.employeeOptions }))];
const taskViewsRoute = (spaceId: string) => `/api/spaces/${spaceId}/task-views`;
const unassignedLabel = "Без исполнителя";
const taskKindLabels: Record<TaskKind, string> = { task: "Задача", epic: "Эпик", subtask: "Подзадача" };
const taskKindObjects: Record<TaskKind, string> = { task: "задачу", epic: "эпик", subtask: "подзадачу" };

const errors: Record<string, string> = {
  "task-rich-text":"Проверьте форматирование описания задачи.",
  "task-rich-text-reference":"Упомянутая задача недоступна.",
  "task-field-filter": "Проверьте значение и условие фильтра по полю.",
  "task-field-filter-unavailable": "Поле фильтра больше недоступно. Обновите список и исправьте условие.",
  "task-space-code": "Начните код с латинской буквы. Можно использовать до 16 букв и цифр.",
  "task-space-code-exists": "Этот код уже используется в другом пространстве.",
  "task-space-code-locked": "Код уже закреплён за созданными карточками. Обновите список.",
  "task-space-not-configured": "Попросите владельца задать код пространства.",
  "task-title": "Укажите название длиной до 100 символов.",
  "task-update": "Проверьте название и статус задачи.",
  "task-description-mentions": "Проверьте положение упоминаний в описании.",
  "task-description-mention-recipient": "Указанный сотрудник или его тег изменился. Выберите его заново.",
  "task-description-mentions-upgrade": "Описание содержит упоминания. Обновите клиент, чтобы сохранить их корректно.",
  "task-status": "Выберите действующий статус этого пространства.",
  "task-transition-forbidden": "Переход запрещён текущими правилами. Выберите доступный статус.",
  "task-assignee": "Выбранный сотрудник больше не может редактировать задачи этого пространства. Выберите исполнителя снова.",
  "task-document": "Можно связать только опубликованный документ этого пространства.",
  "task-archived": "Задача в архиве. Восстановите её, чтобы внести изменения.",
  "task-parent": "Выберите родителя подходящего типа из рабочих карточек этого пространства.",
  "task-dependency": "Выберите другую рабочую карточку этого пространства.",
  "task-timeline-range": "Дата окончания не может быть раньше начала. Проверьте сроки на таймлайне.",
  "task-dependency-cycle": "Эта связь образует цикл зависимостей. Выберите другую карточку.",
  "task-view-settings": "Проверьте название и настройки вида.",
  "task-view-name-exists": "В этой группе уже есть вид с таким названием.",
  "task-view-conflict": "Вид изменился. Проверьте актуальные настройки перед повтором.",
  "task-view-unavailable": "Этот вид больше недоступен. Выберите другой вид.",
  "task-view-default": "Сначала назначьте другой общий вид по умолчанию.",
  "library-access": "Задачи этого пространства недоступны.",
  "library-read-only": "Для этого действия недостаточно прав.",
};

export function setupTaskView(api: Request, showDocument: (id: number) => void, openRelatedTask: (card: TaskCopyReference) => void, readTaskPage: <T>(route:string,signal?:AbortSignal)=>Promise<T> = (route,signal)=>api(route,undefined,"GET",signal), readTaskDetail:<T>(route:string,signal?:AbortSignal)=>Promise<T> = (route,signal)=>api(route,undefined,"GET",signal)) {
  const discussion = setupTaskDiscussion(api);
  const area = document.querySelector<HTMLElement>("#task-area")!;
  const phone = window.matchMedia("(max-width: 720px)");
  const cardSize = setupPanelResize(document.querySelector<HTMLElement>("#task-card-resize")!, document.querySelector<HTMLElement>("#task-card")!, () => phone.matches
    ? { property: "--task-card-height", axis: "y", min: 176, max: () => window.innerHeight - 96 }
    : { property: "--task-card-width", axis: "x", min: 320, max: () => window.innerWidth * .6 }, "phara:task-card-size");
  const message = document.querySelector<HTMLElement>("#task-message")!;
  const editMessage = document.querySelector<HTMLElement>("#task-edit-message")!;
  const refresh = document.querySelector<HTMLButtonElement>("#task-refresh")!;
  const more = document.querySelector<HTMLButtonElement>("#task-more")!;
  const settings = document.querySelector<HTMLFormElement>("#task-settings")!;
  const taskAdmin = document.querySelector<HTMLElement>("#task-admin")!;
  const adminTab = document.querySelector<HTMLButtonElement>("#task-admin-tab")!;
  const contextualToolbar = document.querySelector<HTMLElement>("#task-contextual-toolbar")!;
  const createSlot = document.querySelector<HTMLElement>("#task-list-create-slot")!;
  const create = document.querySelector<HTMLFormElement>("#task-create")!;
  const createDialog = document.querySelector<HTMLDialogElement>("#task-create-dialog")!;
  const createOpen = document.querySelector<HTMLButtonElement>("#task-create-open")!;
  const createClose = document.querySelector<HTMLButtonElement>("#task-create-close")!;
  const createMessage = document.querySelector<HTMLElement>("#task-create-message")!;
  const createAssignee = create.elements.namedItem("assignee") as HTMLSelectElement;
  const createStart = create.elements.namedItem("timelineStart") as HTMLInputElement;
  const createEnd = create.elements.namedItem("timelineEnd") as HTMLInputElement;
  const inlinePanel = document.createElement("section");
  inlinePanel.id = "task-inline-create";
  inlinePanel.hidden = true;
  const inlineActions = document.createElement("div");inlineActions.className="action-row";
  const inlineMore = document.createElement("button");inlineMore.type="button";inlineMore.className="button-quiet";inlineMore.textContent="Все поля";
  const inlineCancel = document.createElement("button");inlineCancel.type="button";inlineCancel.className="button-quiet";inlineCancel.textContent="Отмена";
  inlineActions.append(inlineMore,inlineCancel);inlinePanel.append(inlineActions);
  let inlineCreating = false, inlineAll = false;
  const inlineExpanded = new Set<string>();
  const inlineChips = document.createElement("div");
  inlineChips.className = "task-create-chips";
  inlineChips.hidden = true;
  create.append(inlineChips);
  const edit = document.querySelector<HTMLFormElement>("#task-edit")!;
  const editOpen = document.querySelector<HTMLButtonElement>("#task-edit-open")!;
  const editCancel = document.querySelector<HTMLButtonElement>("#task-edit-cancel")!;
  const hierarchy = document.querySelector<HTMLElement>("#task-hierarchy")!;
  const parentLink = document.querySelector<HTMLElement>("#task-parent")!;
  const children = document.querySelector<HTMLUListElement>("#task-children")!;
  const progress = document.querySelector<HTMLElement>("#task-child-progress")!;
  const createChild = document.querySelector<HTMLButtonElement>("#task-create-child")!;
  const parentForm = document.querySelector<HTMLFormElement>("#task-change-parent")!;
  const parentMessage = document.querySelector<HTMLElement>("#task-parent-message")!;
  const createKind = create.querySelector<HTMLSelectElement>('[name="kind"]')!;
  const createButton = create.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  const createParent = setupTaskParentPicker(create, api);
  const editParent = setupTaskParentPicker(parentForm, api);
  const dependencies = setupTaskDependencies(api, showCard, changeDependency);
  const documentSearch = document.querySelector<HTMLFormElement>("#task-document-search")!;
  const documentQuery = documentSearch.querySelector<HTMLInputElement>("input")!;
  const documentList = document.querySelector<HTMLUListElement>("#task-document-list")!;
  const documentResults = document.querySelector<HTMLUListElement>("#task-document-results")!;
  const documentMessage = document.querySelector<HTMLElement>("#task-document-message")!;
  const codeInput = settings.querySelector<HTMLInputElement>("input")!;
  const createInput = create.querySelector<HTMLInputElement>("input")!;
  const titleInput = edit.querySelector<HTMLInputElement>("input")!;
  attachEmojiInput(createInput,api);attachEmojiInput(titleInput,api);
  const statusInput = edit.querySelector<HTMLSelectElement>('[name="status"]')!;
  const quickStatus = document.createElement("select");
  quickStatus.className = "task-quick-status";
  quickStatus.id = "task-quick-status";
  quickStatus.setAttribute("aria-label", "Изменить статус карточки");
  const assigneeInput = edit.querySelector<HTMLSelectElement>('[name="assignee"]')!;
  const filter = document.querySelector<HTMLSelectElement>("#task-filter")!;
  const filterField = document.querySelector<HTMLElement>("#task-filter-field")!;
  const mineFilter = document.querySelector<HTMLSelectElement>("#task-mine-filter")!;
  const mineFilterField = document.querySelector<HTMLElement>("#task-mine-filter-field")!;
  const watchButton = document.querySelector<HTMLButtonElement>("#task-watch")!;
  const muteNotifications = document.querySelector<HTMLInputElement>("#task-notification-mute")!;
  const notificationPreference = muteNotifications.closest("label")!;
  const archiveFilter = document.querySelector<HTMLSelectElement>("#task-archive-filter")!;
  const archiveFilterField = document.querySelector<HTMLElement>("#task-archive-filter-field")!;
  const archiveButton = document.querySelector<HTMLButtonElement>("#task-archive-button")!;
  const assigneeFilter = document.querySelector<HTMLInputElement>("#task-assignee-filter")!;
  const assigneeFilterField = document.querySelector<HTMLElement>("#task-assignee-filter-field")!;
  const links = setupSpaceLinks(api);
  const boardFields = setupBoardCardFields(api, applyBoardChange, () => Boolean(state?.page?.role && !state.busy && !editing && !inlineCreating && !createDialog.open && discussion.canLeave()), draft => tabs.setBusy(draft||inlineCreating||Boolean(state?.busy)));
  const boardSettings = setupBoardFieldSettings(saveBoardSettings);
  let extraLayout: string | undefined;
  let pendingLocation: TaskLocation | undefined;
  let settingsOpen = false;
  let accountKey: string | undefined,accountGeneration:number|undefined;
  const tabs = setupTaskWorkspaceTabs(id => {
    if (!state?.page || state.busy || state.archived) return;
    if (!links.canLeave() || inlineCreating || !boardFields.canLeave()) return;
    settingsOpen = false;
    extraLayout = id === "table" || id === "board" ? undefined : id;
    if (!extraLayout) state.layout = id as TaskViewSettings["layout"];
    render();
  },()=>render(),()=>Boolean(state?.page&&!state.busy&&!state.archived&&links.canLeave()&&!inlineCreating&&boardFields.canLeave()&&!editing&&!createDialog.open&&discussion.canLeave()));
  const resultCount = document.querySelector<HTMLElement>("#task-result-count")!;
  const boardTip = document.querySelector<HTMLElement>("#task-board-tip")!;
  const board = setupTaskBoard(showCard, moveTask, boardFields.render,()=>Boolean(active&&state?.page?.role==="editor"&&!state.busy&&!state.archived&&!inlineCreating&&boardFields.canLeave()&&!editing&&!createDialog.open&&discussion.canLeave()),()=>render());
  tabs.register({ id: "timeline", label: "Таймлайн", icon: "icon-timeline", defaultVisible: true });
  const timeline = setupTaskTimeline(api, showCard, changeTimeline);
  let timelineRevision = 0;
  const viewPanel = setupTaskViews(changeView, columns => {
    if (!state?.views || state.busy) return;
    state.hiddenColumns = columns;
    render();
  });
  const fieldFiltersPanel = setupTaskFieldFilters(fieldFilters => {
    void run(scope => loadPage(scope, undefined, { fieldFilters }), "Не удалось применить фильтр по полю.", fieldFiltersPanel.message);
  });
  const controls = [refresh, more, createInput, titleInput, statusInput, quickStatus, assigneeInput, filter, mineFilter, watchButton, muteNotifications, archiveFilter, archiveButton, assigneeFilter,
    documentQuery, createKind, createChild, createOpen, createClose, createAssignee, createStart, createEnd, inlineMore, inlineCancel, editOpen, editCancel,
    ...viewPanel.controls, ...createParent.controls, ...editParent.controls, ...dependencies.controls,
    ...[settings, create, edit, documentSearch, parentForm].map(form => form.querySelector<HTMLButtonElement>('button[type="submit"]')!)];
  const table = document.querySelector<HTMLElement>("#task-table")!;
  const tableColumns = Array.from(table.querySelectorAll<HTMLElement>("[data-task-column]"));
  const list = document.querySelector<HTMLTableSectionElement>("#task-list")!;
  const empty = document.querySelector<HTMLElement>("#task-empty")!;
  const cardPanel = document.querySelector<HTMLElement>("#task-card")!;
  const listPanel = document.querySelector<HTMLElement>("#task-list-panel")!;
  const cardBack = document.querySelector<HTMLButtonElement>("#task-card-back")!;
  const cardJumps = Array.from(cardPanel.querySelectorAll<HTMLButtonElement>("[data-task-jump]"));
  controls.push(cardBack, ...cardJumps);
  const cardActions = document.querySelector<HTMLDetailsElement>("#task-card-actions")!;
  const historyPanel = document.querySelector<HTMLDetailsElement>("#task-history-panel")!;
  const number = document.querySelector<HTMLElement>("#task-number")!;
  const title = document.querySelector<HTMLElement>("#task-title")!;
  const meta = document.querySelector<HTMLElement>("#task-meta")!;
  const history = document.querySelector<HTMLOListElement>("#task-history")!;
  const attachments = document.querySelector<HTMLElement>("#task-attachments")!;
  const attachmentContent = document.querySelector<HTMLElement>("#task-attachment-content")!;
  const date = new Intl.DateTimeFormat("ru", { dateStyle: "short", timeStyle: "short" });
  let state: SpaceTasks | undefined;
  let detailOpen:AbortController|undefined;
  const cancelDetailOpen=()=>{detailOpen?.abort();detailOpen=undefined;};
  let taskRevision=0, warmReturnPending=false;
  let rankClient:RankClient|undefined,rankView:BoardRankView|undefined,rankKey="",rankRead=0;
  // Use only the complete standard active board. The actual component applies
  // an additional exact card/version/status validation before offering lines.
  const rankSignature=(scope:SpaceTasks|undefined)=>{
    const p=scope?.page;if(!rankClient?.enabled("kanbanSibling")||!active||!scope||!p?.workflow||!p.role||scope.card||scope.views?.selectedId!==0||scope.query||scope.completion||scope.mine||scope.unassigned||scope.archived||scope.searchArchive||scope.fieldFilters.length||scope.paged||p.next!==null||p.fieldFilterProblems?.length||!p.tasks.length||p.tasks.length>50||!accountKey)return "";
    return JSON.stringify([accountKey,accountGeneration,scope.id,taskRevision,p.workflow.version,p.tasks.map(c=>[c.id,c.version,c.statusId])]);
  };
  function readRanks(show:boolean){const scope=state,key=show?rankSignature(scope):"";if(!key){rankKey="";rankView=undefined;rankRead++;return;}if(rankKey===key)return;rankKey=key;rankView=undefined;const ticket=++rankRead,client=rankClient!,accountId=Number(accountKey),space=scope!.id;
    void Promise.all(scope!.page!.workflow!.statuses.map(s=>client.boardRead(accountId,space,s.id))).then(pages=>{if(ticket===rankRead&&scope===state&&rankSignature(scope)===key&&rankKey===key){rankView={accountId,space,complete:true,unfiltered:true,pages};render();}}).catch(()=>{/* leave legacy ordering on unavailable or unauthorized snapshot */});
  }
  function rankScope(view:BoardRankView){const scope=state;if(!scope||rankView!==view||rankKey!==rankSignature(scope)||scope.page?.role!=="editor"||scope.busy||!rankClient?.enabled("kanbanSibling"))throw Error("task-version-conflict");return scope;}
  async function rankWrite<T>(view:BoardRankView,write:(client:RankClient)=>Promise<T>){const scope=rankScope(view),client=rankClient!;let result:T|undefined,failure:unknown;await run(async()=>{try{result=await write(client);}catch(e){failure=e;}},"Card order not saved",board.feedback);if(failure)throw failure;if(result===undefined||state!==scope||rankView!==view||client!==rankClient)throw Error("task-version-conflict");return result;}
  function rankAck(view:BoardRankView,pages:BoardRankPage[],cross?:BoardCrossRankResult){const scope=state;if(!scope||rankView!==view||!scope.page)throw Error("task-version-conflict");if(cross)updateList(scope,cross.card);rankView={...view,pages:view.pages.map(p=>pages.find(x=>x.statusId===p.statusId)??p)};rankKey=rankSignature(scope);rankRead++;}
  function bindRank(client?:RankClient){rankClient=client;rankView=undefined;rankKey="";rankRead++;const transport:BoardRankTransport={move:(view,c)=>rankWrite(view,api=>api.boardMove(view.accountId,view.space,c)),ack:(view,p)=>rankAck(view,[p]),refresh:async view=>{const scope=state;rankView=undefined;rankKey="";rankRead++;if(scope&&String(view.accountId)===accountKey&&view.space===scope.id&&!scope.busy)await run(async()=>loadPage(scope),"Card order not saved",board.feedback);}};
    if(client?.enabled("kanbanCross")){transport.crossMove=(view,c)=>rankWrite(view,api=>api.boardCross(view.accountId,view.space,c));transport.ackCross=(view,result)=>rankAck(view,[result.source,result.target],result);}
    board.setRankTransport(client?transport:undefined);
  }
  let editing = false;
  const bulk = setupTaskBulk(api, id => showCard(id), () => void refreshTasks());
  const copy = setupTaskCopy(api, openRelatedTask, id => {
    void run(async scope => {
      if (scope.card?.id === id) await reloadCardWithEdits(scope, id, taskEdits(scope.card));
    }, "Не удалось обновить историю исходной карточки.");
  });
  let active = false;
  const fieldSettings = setupTaskFieldSettings(api, () => {
    if (state?.busy) state.reopenView = true;
    else if (active) void refreshTasks();
  });
  const createFields = taskFieldInputs(document.querySelector("#task-create-fields")!);
  const editFields = taskFieldInputs(document.querySelector("#task-edit-fields")!);
  const fieldList = document.querySelector<HTMLElement>("#task-field-values")!;
  const due = document.querySelector<HTMLElement>("#task-due-date")!;
  const description = document.querySelector<HTMLElement>("#task-description")!;
  const createDescription = create.querySelector<HTMLTextAreaElement>("textarea[name=description]")!;
  const editDescription = edit.querySelector<HTMLTextAreaElement>("textarea[name=description]")!;
  async function lookupDescriptionPeople(query:string) {
    const scope=state;if(!scope?.page?.role || scope.page.role!=="editor")return [];
    const people=await api<PersonRef[]>(`/api/spaces/${scope.id}/people/mention-targets?q=${encodeURIComponent(query)}`);
    return state===scope?people:[];
  }
  const createMentions=setupDescriptionMentions(createDescription,lookupDescriptionPeople,()=>state?.id,api);
  const editMentions=setupDescriptionMentions(editDescription,lookupDescriptionPeople,()=>state?.id,api);
  const searchForm = document.querySelector<HTMLFormElement>("#task-filter-search")!;
  const searchInput = searchForm.querySelector<HTMLInputElement>("input[name=query]")!;
  const searchArchiveField = document.querySelector<HTMLElement>("#task-search-archive-field")!;
  const searchArchiveInput = searchArchiveField.querySelector<HTMLInputElement>("input")!;
  const searchControls = [searchArchiveInput, ...searchForm.querySelectorAll<HTMLInputElement | HTMLButtonElement>("input, button")];
  const filtersPanel = document.querySelector<HTMLDetailsElement>("#task-filters-panel")!;
  const filterCount = document.querySelector<HTMLElement>("#task-filters-count")!;
  const workflow = setupTaskWorkflow(api, () => {
    const card = state?.card;
    const changes = card ? taskEdits(card) : {};
    void run(async scope => {
      await loadPage(scope);
      if (state === scope && card && scope.page?.role) await reloadCardWithEdits(scope, card.id, changes);
    }, "Не удалось обновить задачи после сохранения настроек.");
  });

  function cardFieldValues(card: Detail): TypedFieldValue[] {
    return [...card.dateValues.map(field => ({ ...field, type: "date" as const })),
      ...card.textValues.map(field => ({ ...field, type: "text" as const })),
      ...card.numberValues.map(field => ({ ...field, type: "number" as const })),
      ...card.checkboxValues.map(field => ({ ...field, type: "checkbox" as const })),
      ...card.listValues.map(field => ({ ...field, type: "list" as const })),
      ...card.employeeValues.map(field => ({ ...field, type: "employee" as const }))];
  }

  function renderBulkTools(page:Page|undefined,showTable:boolean,blocked:boolean,cards:Card[]){
    const bulkEditor=active&&showTable&&page?.role==="editor";
    const bulkSearch = state ? taskFilterSearch(state) : undefined;
    bulk.render(active && state && page?.role && page.code && showTable && !blocked ? {
      route: state.route + "/bulk",
      search: bulkSearch?.size ? "?" + bulkSearch : "",
      editor: bulkEditor,
      hasCards: cards.length > 0,
      statuses: page.workflow?.statuses ?? [],
      fields: taskDefinitions(page).filter(field => !field.hidden && !field.archived),
    } : undefined);
  }
  function resumeWarmTools(scope:SpaceTasks,copyAuthorized:boolean){
    const page=scope.page,visibleViews=tabs.shown(),tabsVisible=!filterField.hidden&&!scope.archived,blocked=Boolean(page?.fieldFilterProblems?.length),showTable=!settingsOpen&&(!tabsVisible||visibleViews.includes("table"));
    renderBulkTools(page,showTable,blocked,blocked?[]:page?.tasks??[]);
    links.setSpace(active&&!settingsOpen&&tabsVisible&&page?.role?scope.id:undefined);
    const card=scope.card;if(copyAuthorized&&card&&page?.role==="editor")copy.render(`${scope.route}/${card.id}/copy`,{...card,values:cardFieldValues(card)});else copy.render();
  }
  function configureBoardSettings(page:Page|undefined,busy:boolean){
    boardSettings.configure(Boolean(page?.canManage),page?taskDefinitions(page):[],page?.board,busy);
  }
  function render(commentId?: number) {
    const page = state?.page;
    const card = state?.card;
    const filterProblems = page?.fieldFilterProblems ?? [];
    const blocked = filterProblems.length > 0;
    refresh.hidden = !state;
    area.hidden = !page;
    settings.hidden = !page?.canManage || page.locked;
    workflow.setRoute(state && page?.canManage && page.code ? state.route + "/transitions" : undefined);
    fieldSettings(state && page?.canManage ? "/api/spaces/" + state.id + "/task-fields" : undefined,
      page ? taskDefinitions(page) : []);
    configureBoardSettings(page,Boolean(state?.busy));
    if (!page?.canManage) settingsOpen = false;
    if (!settings.hidden && !page?.code) settingsOpen = true;
    taskAdmin.hidden = !settingsOpen;
    adminTab.hidden = !page?.canManage;
    adminTab.setAttribute("aria-pressed", String(settingsOpen));
    create.hidden = page?.role !== "editor" || !page.code || Boolean(state?.archived);
    createOpen.hidden = create.hidden || settingsOpen;
    createSlot.append(createOpen);
    if (inlineCreating) createSlot.append(inlinePanel);
    if (create.hidden && createDialog.open) createDialog.close();
    filterField.hidden = !page?.code || !(page.role || page.canManage);
    filtersPanel.hidden = filterField.hidden;
    if (blocked) filtersPanel.open = true;
    const activeFilters = (state?.fieldFilters.length ?? 0) + Number(Boolean(state?.completion)) + Number(Boolean(state?.mine))
      + Number(Boolean(state?.archived)) + Number(Boolean(state?.unassigned)) + Number(Boolean(state?.searchArchive));
    filterCount.hidden = activeFilters === 0;
    filterCount.textContent = String(activeFilters);
    filter.value = state?.completion ?? "";
    mineFilterField.hidden = filterField.hidden;
    mineFilter.value = state?.mine ?? "";
    archiveFilterField.hidden = filterField.hidden;
    archiveFilter.value = state?.archived ? "archived" : "active";
    assigneeFilterField.hidden = filterField.hidden;
    assigneeFilter.checked = state?.unassigned ?? false;
    const tabsVisible = !filterField.hidden && !state?.archived;
    const selectedLayout = tabs.render({
      scopeKey: accountKey && state ? `phara.task-tabs.v1:${accountKey}:${state.id}` : undefined,
      activeId: tabsVisible?(extraLayout ?? state?.layout ?? "table"):"table", disabled: Boolean(state?.busy || inlineCreating), visible: tabsVisible || Boolean(page?.canManage), suppressActive: settingsOpen, contentVisible:tabsVisible&&!settingsOpen, ready:tabsVisible,
      // Board is available only when the workflow is configured.
      availableIds: page?.workflow ? (page.role ? undefined : ["table", "board"]) : ["table"],
    });
    const visibleViews=tabs.shown();
    const showBoard = !settingsOpen && tabsVisible && visibleViews.includes("board") && Boolean(page?.workflow);
    const showTable = !settingsOpen && (!tabsVisible || visibleViews.includes("table"));
    area.dataset.layout = settingsOpen ? "settings" : !tabsVisible ? "table" : selectedLayout;
    area.toggleAttribute("data-task-docked",tabsVisible&&!settingsOpen&&visibleViews.length>1);
    area.toggleAttribute("data-task-tabs-unavailable", !tabsVisible);
    const standardLayout = showTable || showBoard;
    contextualToolbar.hidden = !standardLayout || filterField.hidden;
    if (!standardLayout) filtersPanel.open = false;
    createSlot.hidden = !showTable || showBoard || create.hidden;
    createOpen.hidden = create.hidden || !standardLayout;
    adminTab.disabled = Boolean(state?.busy);

    const hiddenColumns = state?.hiddenColumns ?? [];
    viewPanel.render(page ? state?.views : undefined, hiddenColumns);
    fieldFiltersPanel.render(page?.code && (page.role || page.canManage) ? taskDefinitions(page) : undefined, state?.fieldFilters ?? [], filterProblems);
    more.hidden = settingsOpen || !standardLayout || !page?.next;
    empty.hidden = settingsOpen || !showTable || blocked || !page || page.tasks.length > 0;
    if (page) {
      empty.textContent = !page.role ? "Назначьте роль в пространстве, чтобы открыть карточки."
        : !page.code ? "Для создания задач нужен код пространства."
        : state?.query ? "Совпадений в задачах нет."
        : state?.completion || state?.unassigned || state?.mine || state?.fieldFilters.length ? "Нет задач по выбранным фильтрам."
        : state?.archived ? "В архиве пока нет задач." : "В рабочем списке пока нет задач.";
    }
    const cards = blocked ? [] : page?.tasks ?? [];
    resultCount.textContent = standardLayout && page?.role && page.code && !blocked ? `Показано карточек: ${cards.length}${page.next ? " · есть ещё" : ""}` : "";
    boardTip.hidden = !showBoard || page?.role !== "editor";
    table.hidden = !showTable || cards.length === 0;
    for (const column of tableColumns) column.hidden = hiddenColumns.includes(column.dataset.taskColumn as TaskColumn);
    const bulkEditor = active && showTable && page?.role === "editor";
    list.replaceChildren(...(table.hidden ? [] : cards.map(item => renderTableRow(item, hiddenColumns, card?.id, bulkEditor))));
    renderBulkTools(page,showTable,blocked,cards);
    boardFields.configure(state?.route ?? "", page ? taskDefinitions(page) : [], page?.board);
    readRanks(showBoard&&!blocked);
    board.render(showBoard && !blocked ? page?.workflow ?? undefined : undefined, cards, card?.id, page?.role === "editor",rankView);
    links.setSpace(active && !settingsOpen && tabsVisible && page?.role ? state?.id : undefined);
    if (showBoard && !create.hidden && !blocked) {
      // The server always creates cards in the configured starting status.
      const start = page?.workflow?.statuses.find(status => status.start) ?? page?.workflow?.statuses[0];
      const column = start && document.querySelector<HTMLElement>(`#task-board [data-status-id="${start.id}"]`);
      if (column) {
        column.append(createOpen);
        createOpen.hidden = inlineCreating;
        if (inlineCreating) column.append(inlinePanel);
      }
      updateInlineFields();
    } else if (inlineCreating) finishInline();

    timeline.render(active && state && page?.role && !settingsOpen && tabsVisible && visibleViews.includes("timeline") ? { route: state.route, search: "", revision: String(timelineRevision), selected: card?.id } : undefined);
    cardPanel.hidden = !card;
    listPanel.hidden = false;
    area.toggleAttribute("data-card-open", Boolean(card));
    if (!card || card.archived || page?.role !== "editor") editing = false;
    const taskRoute = card && page?.role ? `${state!.route}/${card.id}` : undefined;
    discussion.show(taskRoute ? taskRoute + "/comments" : undefined, card?.archived, commentId, card?.attachmentMaxBytes);
    renderAttachments(taskRoute, card, page?.role === "editor" && !card?.archived);
    if (taskRoute && card && page?.role === "editor") copy.render(taskRoute + "/copy", { ...card, values: cardFieldValues(card) });
    else copy.render();
    watchButton.hidden = !card || !page?.role;
    watchButton.textContent = card?.watchingManually ? "Снять личное наблюдение"
      : card?.watching ? "Наблюдаю через поле · включить личное наблюдение" : "Наблюдать";
    watchButton.setAttribute("aria-pressed", String(Boolean(card?.watchingManually)));
    notificationPreference.hidden = !card || !page?.role;
    muteNotifications.checked = Boolean(card?.notificationsMuted);
    archiveButton.hidden = !card || page?.role !== "editor";
    archiveButton.textContent = `${card?.archived ? "Восстановить" : "Архивировать"} ${taskKindObjects[card?.kind ?? "task"]}`;
    editOpen.hidden = archiveButton.hidden || Boolean(card?.archived) || editing;
    edit.hidden = !editing;
    number.textContent = card ? `${taskKindLabels[card.kind]} · ${card.number}` : "";
    emojiText(title,card?.title ?? "");
    meta.replaceChildren();
    if (card) {
      const version = document.createElement("span");
      version.className = "task-note task-version";
      version.textContent = `Версия ${card.version}`;
      const rules = page?.workflow;
      const available = rules?.statuses.filter(status => status.id === card.statusId ||
        (!rules.restricted || rules.transitions.some(transition => transition.from === card.statusId && transition.to === status.id))) ?? [];
      if (page?.role === "editor" && !card.archived && !state?.archived && !editing && available.length > 1 &&
          available.some(status => status.id === card.statusId)) {
        quickStatus.replaceChildren(...available.map(status => new Option(status.name, String(status.id))));
        quickStatus.value = String(card.statusId);
        quickStatus.disabled = Boolean(state?.busy);
        quickStatus.dataset.state = card.completed ? "completed" : card.statusId === rules?.statuses[0]?.id ? "initial" : "active";
        meta.append(quickStatus);
      } else {
        meta.append(taskStatusBadge(card, rules?.statuses[0]?.id));
      }
      meta.append(taskAssignee(card.assigneeEmail,false,card.assigneePerson), version);
    }
    searchForm.hidden = !standardLayout || !page?.role || !page.code;
    searchArchiveField.hidden = searchForm.hidden;
    description.hidden = !edit.hidden || !card?.description;
    description.parentElement!.hidden = description.hidden;
    renderTaskDescription(description,card?.description??"",card?.descriptionMentions,card?.descriptionPeople,card?.descriptionBody,()=>state?.id);
    due.hidden = !card?.dueDate;
    due.textContent = card?.dueDate ? taskDeadlineLabel(card.dueDate, card.overdue) : "";
    due.classList.toggle("task-overdue", Boolean(card?.overdue));
    const visibleFields = card ? cardFieldValues(card).filter(field => Array.isArray(field.value) ? field.value.length : field.value !== null) : [];
    visibleFields.sort((a, b) => a.position - b.position || a.id - b.id);
    fieldList.hidden = visibleFields.length === 0 || !edit.hidden;
    fieldList.replaceChildren(...visibleFields.flatMap(field => {
      const name = document.createElement("dt");
      name.textContent = field.name;
      const value = document.createElement("dd");
      if (Array.isArray(field.value)) {
        value.textContent = field.value.map(id => {
          const option = field.options?.find(item => item.id === id);
          return (option ? taskChoiceLabel(option) : String(id)) + (option?.excluded ? " (исключён, замените)" : "");
        }).join(", ");
      } else if (field.value !== null) {
        value.textContent = field.type === "date" ? taskDateLabel(field.value)
          : field.type === "checkbox" ? taskCheckboxLabel(field.value) : field.value;
      }
      return [name, value];
    }));
    renderHierarchy(card);
    renderDocuments();
    dependencies.render(state?.route, card, Boolean(card && !card.archived && page?.role === "editor"));
    const versions = card?.history ?? [];
    history.replaceChildren(...versions.map((version, index) => {
      const entry = document.createElement("li");
      const name = document.createElement("div");
      emojiText(name,version.title);
      const attribution = document.createElement("small");
      attribution.className = "task-note";
      const previous = versions[index + 1];
      const actorName=personLabel(version.authorPerson,version.author);
      const actor = version.agent ? "Агент по поручению " + actorName : actorName;
      const status = previous && previous.statusId !== version.statusId ? `${previous.status} → ${version.status}` : version.status;
      attribution.textContent = `Версия ${version.version} · ${status} · ${actor} · ${date.format(new Date(version.createdAt))}`;
      if(version.authorPerson)attribution.prepend(personAvatar(version.authorPerson));
      entry.append(name, attribution);
      if (previous && previous.assigneeEmail !== version.assigneeEmail) {
        const assignment = document.createElement("div");
        assignment.className = "task-note";
        assignment.textContent = `Исполнитель: ${previous.assigneeEmail ?? unassignedLabel} → ${version.assigneeEmail ?? unassignedLabel}`;
        entry.append(assignment);
      }
      if (version.documentChange) {
        const change = document.createElement("div");
        change.className = "task-note";
        change.textContent = `${version.documentChange.linked ? "Связан документ" : "Связь с документом удалена"}: ${version.documentChange.title}`;
        entry.append(change);
      }
      if (version.copyChange) {
        const change = document.createElement("div");
        change.className = "task-note";
        change.textContent = version.copyChange.direction === "outgoing" ? "Создана копия карточки" : "Карточка создана копированием";
        const related = version.copyChange.task;
        if (related) {
          const link = document.createElement("button");
          link.type = "button";
          link.className = "button-quiet";
          link.textContent = taskReferenceLabel(related);
          link.addEventListener("click", () => openRelatedTask(related));
          change.append(" · ", link);
        }
        entry.append(change);
      }
      if (version.attachmentChange) {
        const change = document.createElement("div");
        change.className = "task-note";
        change.textContent = (version.attachmentChange.removed ? "Вложение снято · " : "Файл прикреплён · ") + version.attachmentChange.name;
        entry.append(change);
      }
      if (version.archiveChange !== undefined) {
        const change = document.createElement("div");
        change.className = "task-note";
        change.textContent = version.archiveChange ? "Задача перенесена в архив" : "Задача восстановлена из архива";
        entry.append(change);
      }
      if (version.parentChange) {
        const change = document.createElement("div");
        change.className = "task-note";
        const { from, to } = version.parentChange;
        const label = (parent: TaskReference | null) => parent ? taskReferenceLabel(parent) : "Без родителя";
        change.textContent = `Родитель: ${label(from)} → ${label(to)}`;
        entry.append(change);
      }
      if (version.dependencyChange) {
        const change = document.createElement("div");
        change.className = "task-note";
        const dependency = version.dependencyChange;
        const relation = dependency.direction === "blocks" ? "блокирует" : "зависит от";
        change.textContent = `${dependency.linked ? "Добавлена связь" : "Удалена связь"} «${relation}» с карточкой ${taskReferenceLabel(dependency)}`;
        entry.append(change);
      }
      if (version.descriptionChange) entry.append(renderTextChange("Описание изменено", {from:version.descriptionChange.fromBody?compactDisplayText(version.descriptionChange.fromBody,card?.descriptionPeople,card?.descriptionTasks):descriptionDisplayText(version.descriptionChange.from,version.descriptionChange.fromMentions,card?.descriptionPeople),to:version.descriptionChange.toBody?compactDisplayText(version.descriptionChange.toBody,card?.descriptionPeople,card?.descriptionTasks):descriptionDisplayText(version.descriptionChange.to,version.descriptionChange.toMentions,card?.descriptionPeople)}));
      if (version.timelineChange) {
        const format = (range: { start: string | null; end: string | null }) => range.start || range.end ? `${range.start ? taskDateLabel(range.start) : "—"} — ${range.end ? taskDateLabel(range.end) : "—"}` : "Без дат";
        entry.append(renderTextChange("Сроки таймлайна", { from: format(version.timelineChange.from), to: format(version.timelineChange.to) }));
      }
      for (const field of version.textChanges ?? []) entry.append(renderTextChange(field.name, field));
      for (const field of [...(version.numberChanges ?? []), ...(version.listChanges ?? []), ...(version.employeeChanges ?? [])]) {
        const change = document.createElement("div");
        change.className = "task-note";
        change.textContent = `${field.name} · ${field.from ?? "Пусто"} → ${field.to ?? "Пусто"}`;
        if (field.reason === "edit-access-revoked") change.textContent += " · Снято при отзыве права редактирования";
        entry.append(change);
      }
      for (const field of version.checkboxChanges ?? []) {
        const change = document.createElement("div");
        change.className = "task-note";
        const label = (value: string | null) => value === null ? "Пусто" : taskCheckboxLabel(value);
        change.textContent = `${field.name} · ${label(field.from)} → ${label(field.to)}`;
        entry.append(change);
      }
      for (const date of version.dateChanges ?? []) {
        const change = document.createElement("div");
        change.className = "task-note";
        const from = date.from ? taskDateLabel(date.from) : "Без даты";
        const to = date.to ? taskDateLabel(date.to) : "Без даты";
        change.textContent = date.name + " · " + from + " → " + to;
        entry.append(change);
      }
      return entry;
    }));
  }

  function renderTextChange(title: string, values: { from: string | null; to: string | null }) {
    const change = document.createElement("details");
    const summary = document.createElement("summary");
    summary.textContent = title;
    change.append(summary);
    for (const [label, value] of [["Было", values.from], ["Стало", values.to]]) {
      const caption = document.createElement("strong");
      caption.textContent = label;
      const text = document.createElement("p");
      text.className = "task-description-text";
      emojiText(text,value || "Пусто");
      change.append(caption, text);
    }
    return change;
  }

  function renderAttachments(route: string | undefined, card: Detail | undefined, writable: boolean) {
    const canUpload = Boolean(writable && card?.attachmentMaxBytes);
    attachments.hidden = !route || (!canUpload && !card?.attachments.length);
    attachmentContent.replaceChildren();
    if (!route || !card) return;
    const scope = state!;
    const files = card.attachments;
    if (files.length) {
      attachmentContent.append(taskAttachmentList(route, files, writable ? file => {
        void run(async current => {
          if (current !== scope || current.card?.id !== card.id) return;
          const edits = taskEdits(card);
          await api(route + "/attachments/" + file.id, undefined, "DELETE");
          await reloadCardWithEdits(scope, card.id, edits);
        }, "Не удалось снять вложение.");
      } : undefined));
    }
    if (canUpload) {
      attachmentContent.append(taskAttachmentUpload(card.attachmentMaxBytes!, async (file, feedback) => {
        if (state !== scope || scope.card?.id !== card.id || scope.busy) return;
        await run(async () => {
          try {
            await uploadTaskAttachment(route + "/attachments", file);
          } catch (error) {
            feedback.textContent = error instanceof Error ? error.message : "Не удалось прикрепить файл.";
            return;
          }
          if (state === scope && scope.card?.id === card.id) {
            await reloadCardWithEdits(scope, card.id, taskEdits(card));
          }
        }, "Файл прикреплён. Обновите карточку, чтобы увидеть его.");
      }));
    }
  }

  function renderTableRow(card: Card, hiddenColumns: TaskColumn[], selected: number | undefined, bulkEditor: boolean) {
    const row = document.createElement("tr");
    row.dataset.taskNumber = card.number;
    if (bulkEditor) {
      const selection = bulk.selectionCell(card);
      selection.className = "task-selection-cell";
      row.append(selection);
    }
    row.addEventListener("click", event => {
      if (!(event.target instanceof Element) || event.target.closest("button, input, a, label, select")) return;
      showCard(card.id);
    });
    const number = row.insertCell();
    number.className = "task-number";
    number.append(taskTypeIcon(card.kind, taskKindLabels[card.kind]), document.createTextNode(card.number));
    const name = row.insertCell();
    const button = document.createElement("button");
    button.type = "button";
    button.className = "button-quiet";
    button.dataset.taskId = String(card.id);
    emojiText(button,card.title);
    button.setAttribute("aria-label", `${card.number} ${card.title}`);
    if (card.id === selected) {
      button.setAttribute("aria-current", "true");
      row.dataset.selected = "";
    }
    button.addEventListener("click", () => showCard(card.id));
    name.className = "task-summary-cell";
    name.append(button);
    if (!hiddenColumns.includes("status")) {
      const status = row.insertCell();
      status.className = "task-status-cell";
      status.append(taskStatusBadge(card, state?.page?.workflow?.statuses[0]?.id));
    }
    if (!hiddenColumns.includes("assignee")) {
      const assignee = row.insertCell();
      assignee.className = "task-assignee-cell";
      assignee.append(taskAssignee(card.assigneeEmail,false,card.assigneePerson));
    }
    const due = row.insertCell();
    due.className = "task-due-cell";
    if (card.dueDate) {
      const deadline = document.createElement("span");
      deadline.className = card.overdue ? "task-due task-overdue" : "task-due";
      deadline.textContent = taskDateLabel(card.dueDate);
      deadline.title = taskDeadlineLabel(card.dueDate, card.overdue);
      due.append(deadline);
    }
    return row;
  }

  function relationButton(card: RelatedTask, prefix = "") {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "button-quiet";
    button.textContent = `${prefix}${taskReferenceLabel(card)} · ${card.status}`;
    button.addEventListener("click", () => showCard(card.id));
    return button;
  }

  function renderHierarchy(card?: Detail) {
    const writable = Boolean(card && !card.archived && state?.page?.role === "editor");
    const descendants = card?.children ?? [];
    parentForm.hidden = !writable || card?.kind === "epic";
    createChild.hidden = !writable || card?.kind === "subtask" || create.hidden;
    createChild.textContent = card?.kind === "epic" ? "Добавить задачу" : "Добавить подзадачу";
    parentLink.hidden = !card?.parent;
    parentLink.replaceChildren(...(card?.parent ? [relationButton(card.parent, "Родитель · ")] : []));
    children.replaceChildren(...descendants.map(child => {
      const row = document.createElement("li");
      row.append(relationButton(child));
      return row;
    }));
    progress.hidden = descendants.length === 0;
    progress.textContent = `Завершено ${descendants.filter(child => child.completed).length} из ${descendants.length}`;
    hierarchy.hidden = !card || (parentForm.hidden && createChild.hidden && parentLink.hidden && progress.hidden);
  }

  function renderDocuments() {
    const card = state?.card;
    const writable = Boolean(card && !card.archived && state?.page?.role === "editor");
    const linked = card?.documents ?? [];
    documentSearch.hidden = !writable;
    documentList.replaceChildren(...linked.map(item => {
      const row = document.createElement("li");
      const link = document.createElement("a");
      link.href = documentHref({ spaceId: Number(state!.id), documentId: item.documentId });
      emojiText(link,item.title);
      link.addEventListener("click", event => {
        if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        showDocument(item.documentId);
      });
      row.append(link);
      if (writable) {
        const remove = document.createElement("button");
        remove.type = "button";
        remove.className = "icon-button icon-button-danger";
        remove.title = "Убрать связь";
        withIcon(remove, "unlink");
        remove.setAttribute("aria-label", `Убрать связь с документом «${item.title}»`);
        remove.addEventListener("click", () => void changeDocumentLink(item.documentId, false));
        row.append(remove);
      }
      return row;
    }));
    const linkedIDs = new Set(linked.map(item => item.documentId));
    const results = writable ? state?.documentResults : undefined;
    documentResults.replaceChildren(...(results ?? []).filter(item => !linkedIDs.has(item.documentId)).map(item => {
      const row = document.createElement("li");
      const add = document.createElement("button");
      add.type = "button";
      emojiText(add,item.title);
      add.setAttribute("aria-label", `Связать с документом «${item.title}»`);
      add.addEventListener("click", () => void changeDocumentLink(item.documentId, true));
      row.append(add);
      return row;
    }));
  }

  function showCard(id: number, commentId?: number) {
    if (!links.canLeave() || inlineCreating || !boardFields.canLeave()) return;
    if (state?.card?.id === id && commentId === undefined) {
      (editing ? titleInput : title).focus();
      return;
    }
    if (state?.card && state.card.id !== id && !canCloseEdit()) return;
    if (state?.busy) {
      state.pendingCard = { id, commentId };
      return;
    }
    void run(async scope => {
      if (!scope.page) await loadPage(scope);
      if (state !== scope) return;
      await openCard(scope, id, commentId);
      if (state === scope && active && commentId === undefined) title.focus({ preventScroll: window.matchMedia("(min-width: 80rem)").matches });
    }, "Не удалось открыть карточку.");
  }

  async function run(action: (scope: SpaceTasks) => Promise<void>, fallback: string, feedback = message, allowBoardDraft = false) {
    const scope = state;
    if (!scope || scope.busy || (!allowBoardDraft && (inlineCreating || !boardFields.canLeave()))) return;
    taskRevision++;scope.busy = true;
    configureBoardSettings(scope.page,true);
    bulk.setBusy(true);
    adminTab.disabled = true;
    tabs.setBusy(true);
    for (const control of controls) control.disabled = true;
    createFields.setBusy(true);
    createDescription.disabled = true;
    editDescription.disabled = true;
    for (const control of searchControls) control.disabled = true;
    editFields.setBusy(true);
    board.setBusy(true);
    timeline.setBusy(true);
    fieldFiltersPanel.setBusy(true);
    fieldFiltersPanel.message.textContent = "";
    board.showMessage("");
    timeline.showMessage("");
    message.textContent = "";
    editMessage.textContent = "";
    createMessage.textContent = "";
    documentMessage.textContent = "";
    parentMessage.textContent = "";
    dependencies.feedback.textContent = "";
    viewPanel.message.textContent = "";
    try {
      await action(scope);
    } catch (error) {
      if (state !== scope) return;
      const code = error instanceof Error ? error.message : "";
      if (code === "library-access") {
        scope.page = undefined;
        cancelDetailOpen(); scope.card = undefined;
        scope.views = undefined;
        render();
      }
      const payload = (error as { payload?: { fieldName?: string } } | undefined)?.payload;
      const field = payload?.fieldName ?? "Поле";
      const text = code.endsWith("-required") ? "Заполните поле «" + field + "»."
        : code === "task-date-value" ? "Проверьте дату в поле «" + field + "»."
        : code === "task-text-value" ? "Проверьте длину текста в поле «" + field + "»."
        : code === "task-number-value" ? "Проверьте число в поле «" + field + "»."
        : code === "task-checkbox-value" ? "Выберите «Да» или «Нет» в поле «" + field + "»."
        : code === "task-list-value" ? "Выберите действующие варианты в поле «" + field + "»."
        : code === "task-list-limit" ? "Оставьте одно значение в поле «" + field + "»."
        : code === "task-employee-value" ? "Выберите действующих редакторов в поле «" + field + "»."
        : code === "task-employee-limit" ? "Оставьте одного сотрудника в поле «" + field + "»."
        : code.endsWith("-field") ? "Набор полей изменился. Обновите карточку и проверьте введённые значения."
        : errors[code] ?? fallback;
      if (feedback === board.feedback && scope.page) board.showMessage(text);
      else if (feedback === timeline.feedback && scope.page) timeline.showMessage(text);
      else if (feedback === viewPanel.message && scope.views) feedback.textContent = text;
      else if (feedback === fieldFiltersPanel.message || feedback === boardSettings.message) feedback.textContent = text;
      else if (feedback === createMessage && (createDialog.open || inlineCreating)) feedback.textContent = text;
      else (cardPanel.hidden || feedback === board.feedback ? message : feedback).textContent = text;
    } finally {
      if (state === scope) {
        scope.busy = false;
        // loadPage may have rendered dynamically generated board-field controls
        // while busy. They are not members of the static `controls` array.
        configureBoardSettings(scope.page,false);
        bulk.setBusy(false);
        adminTab.disabled = false;
        tabs.setBusy(inlineCreating||!boardFields.canLeave());
        filter.value = scope.completion;
        mineFilter.value = scope.mine;
        archiveFilter.value = scope.archived ? "archived" : "active";
        assigneeFilter.checked = scope.unassigned;
        if (scope.views) viewPanel.render(scope.views, scope.hiddenColumns);
        for (const control of controls) control.disabled = false;
        createFields.setBusy(false);
        createDescription.disabled = false;
        editDescription.disabled = false;
        for (const control of searchControls) control.disabled = false;
        editFields.setBusy(false);
        board.setBusy(false);
        timeline.setBusy(false);
        fieldFiltersPanel.setBusy(false);
        const pending = scope.pendingCard;
        scope.pendingCard = undefined;
        const reopen = scope.reopenView;
        scope.reopenView = false;
        if (reopen && active) void refreshTasks(true);
        if (pending) showCard(pending.id, pending.commentId);
        if (pendingLocation && scope.page && active) applyLocation(pendingLocation);
      }
    }
  }

  async function loadPage(scope: SpaceTasks, before?: number, filters: Partial<TaskFilters> = {}, openedView?: TaskViewCatalog, prefetched?: Page) {
    const { completion = scope.completion, mine = scope.mine, unassigned = scope.unassigned, archived = scope.archived,
      fieldFilters = scope.fieldFilters, query = scope.query, searchArchive = scope.searchArchive } = filters;
    const search = taskFilterSearch({ completion, mine, unassigned, archived, fieldFilters, query, searchArchive });
    if (before) search.set("before", String(before));
    search.set("board", "1");
    const page = prefetched ?? await readTaskPage<Page>(scope.route + (search.size ? "?" + search : ""));
    if (state !== scope) return;
    let catalog = openedView ?? scope.views;
    if (catalog && (catalog.canRead !== Boolean(page.role) || catalog.canManage !== page.canManage || !page.code)) {
      catalog = undefined;
    }
    if (!catalog && page.code && (page.role || page.canManage)) {
      catalog = await api<TaskViewCatalog>(taskViewsRoute(scope.id));
      if (state !== scope) return;
      openedView = catalog;
      const preset = viewSettings(catalog);
      if (preset.completion !== completion || preset.mine !== mine || preset.unassigned !== unassigned || preset.archived !== archived || preset.fieldFilters.length) {
        return loadPage(scope, undefined, { ...preset, query, searchArchive }, catalog);
      }
    }
    if (before && scope.page && page.role && !page.fieldFilterProblems?.length) {
      if (page.workflow?.version !== scope.page.workflow?.version) return loadPage(scope, undefined, filters, openedView);
      page.tasks = [...scope.page.tasks, ...page.tasks];
      if (page.board && scope.page.board) page.board.cards = [...scope.page.board.cards, ...page.board.cards];
    }
    if (!page.role) { cancelDetailOpen(); scope.card = undefined; }
    codeInput.value = page.code;
    scope.completion = completion;
    scope.mine = mine;
    scope.unassigned = unassigned;
    scope.archived = archived;
    scope.fieldFilters = fieldFilters;
    scope.query = query;
    scope.searchArchive = searchArchive;
    scope.views = catalog;
    if (openedView && catalog) {
      const preset = viewSettings(catalog);
      scope.layout = preset.layout;
      extraLayout = undefined;
      scope.hiddenColumns = preset.hiddenColumns;
    }
    scope.page = page;scope.paged=Boolean(before);
    const priorAssignee = createAssignee.value;
    createAssignee.replaceChildren(new Option(unassignedLabel, "0"), ...(page.board?.assignees ?? []).map(person => new Option(assigneeOptionLabel(person), String(person.id))));
    if (Array.from(createAssignee.options).some(option => option.value === priorAssignee)) createAssignee.value = priorAssignee;
    timelineRevision++;
    renderCreateFields();
    render();
  }

  function viewSettings(catalog: TaskViewCatalog) {
    const preset = catalog.views.find(view => view.id === catalog.selectedId)?.settings;
    return preset ? { ...preset, fieldFilters: preset.fieldFilters ?? [] } : standardTaskView;
  }

  function changeView(action: TaskViewAction) {
    void run(async scope => {
      const route = taskViewsRoute(scope.id);
      const previous = scope.views;
      const settings: TaskViewSettings = {
        layout: scope.archived ? "table" : scope.layout, completion: scope.completion, archived: scope.archived,
        mine: scope.mine, unassigned: scope.unassigned, hiddenColumns: scope.hiddenColumns,
        fieldFilters: scope.fieldFilters,
      };
      let catalog: TaskViewCatalog;
      try {
        switch (action.kind) {
          case "select":
          case "default":
            catalog = await api<TaskViewCatalog>(`${route}/${action.kind === "select" ? "current" : "default"}`, { id: action.id }, "PUT");
            break;
          case "create":
            catalog = await api<TaskViewCatalog>(route, { name: action.name, shared: action.shared, settings });
            break;
          case "update":
            catalog = await api<TaskViewCatalog>(`${route}/${action.view.id}`, { name: action.name, version: action.view.version, settings }, "PUT");
            break;
          case "delete":
            catalog = await api<TaskViewCatalog>(`${route}/${action.view.id}`, { version: action.view.version }, "DELETE");
            break;
        }
      } catch (error) {
        const code = error instanceof Error ? error.message : "";
        if (code !== "task-view-conflict" && code !== "task-view-unavailable") throw error;
        catalog = await api<TaskViewCatalog>(route);
        if (state !== scope) return;
        if (previous?.selectedId !== catalog.selectedId || code === "task-view-conflict") {
          await loadPage(scope, undefined, viewSettings(catalog), catalog);
        } else {
          scope.views = catalog;
          render();
        }
        if (state === scope) viewPanel.message.textContent = errors[code];
        return;
      }
      if (state !== scope) return;
      if (action.kind === "create") viewPanel.clearNewName();
      if (action.kind === "select" || previous?.selectedId !== catalog.selectedId) {
        if (action.kind === "select") tabs.reveal(viewSettings(catalog).layout);
        await loadPage(scope, undefined, viewSettings(catalog), catalog);
      } else {
        scope.views = catalog;
        render();
      }
      if (state === scope && action.kind !== "select") {
        viewPanel.message.textContent = action.kind === "delete" ? "Вид удалён."
          : action.kind === "default" ? "Общий вид по умолчанию выбран." : "Вид сохранён.";
      }
    }, "Не удалось изменить вид задач.", viewPanel.message);
  }

  function matchesFilters(scope: SpaceTasks, card: Card) {
    return (!scope.completion || card.completed === (scope.completion === "completed"))
      && (!scope.unassigned || card.assigneeId === null) && (scope.archived === card.archived || Boolean(scope.query && scope.searchArchive))
      && (scope.mine !== "assigned" || card.assignedToMe)
      && (scope.mine !== "created" || card.createdByMe)
      && (scope.mine !== "watching" || card.watching);
  }

  function taskSummary(card:Card):Card{const {id,number,title,statusId,status,completed,version,assigneeId,assigneeEmail,archived,kind,parentId,assignedToMe,createdByMe,watching,watchingManually,dueDate,overdue,assigneePerson}=card;return {id,number,title,statusId,status,completed,version,assigneeId,assigneeEmail,archived,kind,parentId,assignedToMe,createdByMe,watching,watchingManually,dueDate,overdue,assigneePerson};}
  function updateList(scope: SpaceTasks, card: Card, created = false) {
    if (!scope.page) return;
    const items = scope.page.tasks;
    const index = items.findIndex(item => item.id === card.id);
    const matches = matchesFilters(scope, card);
    if (index >= 0) {
      if (matches) items[index] = taskSummary(card);
      else items.splice(index, 1);
    } else if (created && matches && !scope.query && !scope.fieldFilters.length) {
      items.unshift(taskSummary(card));
    }
    if (scope.page.board && "dateValues" in card) {
      const detail=card as Detail;
      const meta=scope.page.board.cards.find(item=>item.id===card.id);
      if(meta)Object.assign(meta,{version:card.version,parent:detail.parent,description:detail.description,descriptionMentions:detail.descriptionMentions,descriptionBody:detail.descriptionBody,descriptionTasks:detail.descriptionTasks,descriptionPeople:detail.descriptionPeople,dateValues:detail.dateValues,textValues:detail.textValues,numberValues:detail.numberValues,checkboxValues:detail.checkboxValues,listValues:detail.listValues,employeeValues:detail.employeeValues,notificationsMuted:detail.notificationsMuted});
    }
    scope.page.locked = true;
    timelineRevision++;
  }

  async function openCard(scope: SpaceTasks, id: number, commentId?: number) {
    cancelDetailOpen();const controller=new AbortController();detailOpen=controller;
    const current=()=>state===scope&&detailOpen===controller&&!controller.signal.aborted;
    settingsOpen = false;
    try{
      const card = await (scope.card?.id===id?api<Detail>(`${scope.route}/${id}`,undefined,"GET",controller.signal):readTaskDetail<Detail>(`${scope.route}/${id}`,controller.signal));
      if (!current()) return;
      const status = scope.page?.workflow?.statuses.find(status => status.id === card.statusId);
      if (scope.page?.workflow && (!status || status.name !== card.status || status.completed !== card.completed)) {
        await loadPage(scope);
        if (!current() || !scope.page?.role) return;
      }
      installCard(scope,card,commentId);
    }catch(error){if(current())throw error;}
    finally{if(detailOpen===controller)detailOpen=undefined;}
  }

  function installCard(scope:SpaceTasks,card:Detail,commentId?:number){
    if (scope.card?.id !== card.id) {
      cardPanel.scrollTop = 0;
      editing = false;
      cardActions.open = false;
      historyPanel.open = false;
      scope.documentResults = undefined;
      documentSearch.reset();
      editParent.panel.open = false;
    }
    scope.card = card;
    editParent.configure(scope.route, card.kind, card.parent);
    titleInput.value = card.title;
    editMentions.set(card.description,card.descriptionMentions,card.descriptionPeople,card.descriptionBody);
    statusInput.replaceChildren(...card.statuses.map(status => new Option(status.name, String(status.id))));
    statusInput.value = String(card.statusId);
    assigneeInput.replaceChildren(new Option(unassignedLabel, "0"),
      ...card.assignees.map(person => new Option(assigneeOptionLabel(person), String(person.id))));
    assigneeInput.value = String(card.assigneeId ?? 0);
    renderEditFields(card, scope.busy);
    updateList(scope, card);
    render(commentId);
  }

  function renderEditFields(card: Detail, busy: boolean) {
    editFields.render(cardFieldValues(card).map(field => field.type === "employee"
      ? { ...field, options: card.assignees.map(person => ({ id: person.id, name: person.email, person:person.person })) } : field));
    editFields.setBusy(busy);
  }

  function saveBoardSettings(fields: string[], version: number) {
    void run(async scope => {
      try { await api("/api/spaces/" + scope.id + "/task-board-fields",{fields,version},"PUT"); }
      catch(error) {
        if (String(error).includes("task-board-fields-conflict")) await loadPage(scope);
        throw error;
      }
      await loadPage(scope);
      if(state===scope)boardSettings.message.textContent="Вид карточек сохранён для пространства.";
    },"Не удалось сохранить вид карточек. Обновите настройки и повторите.",boardSettings.message);
  }

  async function applyBoardChange(card: Card, change: BoardChange) {
    const origin=state;
    if(!origin?.page?.role||origin.busy||editing||inlineCreating||(!change.suffix&&origin.page.role!=="editor")||
      (change.suffix==="/timeline"&&origin.page.role!=="editor"))return false;
    let saved=false;
    await run(async scope=>{
      try {
        await api(scope.route+"/"+card.id+(change.suffix??""),{
          ...change.body,...(!change.suffix||change.suffix==="/timeline"?{version:card.version}:{})
        },"PUT");
      }catch(error){
        if(String(error).includes("task-version-conflict")){
          boardFields.close();
          await loadPage(scope);
          if(state===scope)board.showMessage("Карточка уже изменена. Актуальные данные загружены.");
          return;
        }
        throw error;
      }
      if(state!==scope)return;
      saved=true;
      boardFields.close();
      await loadPage(scope);
      if(scope.card&&scope.page?.role)await openCard(scope,scope.card.id);
      if(state===scope){board.showMessage("Карточка обновлена.");board.focusCard(card.id);}
    },"Не удалось изменить поле. Проверьте значение и права доступа.",board.feedback,true);
    return saved;
  }

  function updateInlineFields(){
    const page=state?.page;
    const visible=new Set(page?.board?.fields??["parent","dueDate","number","kind","assignee"]);
    const fieldDefinitions=page?taskDefinitions(page):[];
    const deadline=fieldDefinitions.find(field=>field.kind===createKind.value&&field.type==="date"&&field.deadline&&!field.hidden&&!field.archived);
    inlineChips.hidden=!inlineCreating;
    const chips: HTMLButtonElement[]=[];
    const currentChips=new Map(Array.from(inlineChips.querySelectorAll<HTMLButtonElement>("button")).map(chip=>[chip.dataset.quickField,chip]));
    const fieldChip=(key:string,label:string,control:HTMLElement,input:HTMLInputElement|HTMLTextAreaElement|HTMLSelectElement|undefined,available:boolean,required=false)=>{
      control.toggleAttribute("data-quick-hidden",inlineCreating&&!inlineAll&&!required&&(!available||!inlineExpanded.has(key)));
      if(!inlineCreating||!available)return;
      const chip=currentChips.get(key)??document.createElement("button");chip.type="button";chip.className="button-quiet task-create-chip";chip.dataset.quickField=key;
      const value=input instanceof HTMLSelectElement?Array.from(input.selectedOptions).filter(option=>option.value&&option.value!=="0").map(option=>option.textContent).join(", "):input?.value;
      chip.textContent=label+(value?": "+value:"");
      chip.title=label;chip.setAttribute("aria-expanded",String(inlineAll||required||inlineExpanded.has(key)));
      chip.disabled=Boolean(state?.busy);
      chip.onclick=()=>{
        if(inlineExpanded.has(key))inlineExpanded.delete(key);else inlineExpanded.add(key);
        updateInlineFields();
        if(inlineExpanded.has(key)){if(control instanceof HTMLDetailsElement)control.open=true;if(input===createDescription)createMentions.focus();else input?.focus();}
        else inlineChips.querySelector<HTMLButtonElement>('[data-quick-field="'+key+'"]')?.focus();
      };
      chips.push(chip);
    };
    for(const input of create.querySelectorAll<HTMLInputElement|HTMLTextAreaElement|HTMLSelectElement>("[data-field-id]")){
      const def=fieldDefinitions.find(field=>String(field.id)===input.dataset.fieldId);
      const label=input.closest("label");
      if(label&&def)fieldChip("field:"+def.id,def.name,label,input,visible.has("field:"+def.id)||Boolean(def.deadline&&visible.has("dueDate")),def.required);
    }
    fieldChip("description","Описание",createDescription.closest("label")!,createDescription,visible.has("description"));
    fieldChip("assignee","Исполнитель",createAssignee.closest("label")!,createAssignee,visible.has("assignee"));
    fieldChip("timelineStart","Начало",createStart.closest("label")!,createStart,visible.has("timelineStart"));
    createEnd.closest("label")!.hidden=Boolean(deadline);
    if(!deadline)fieldChip("dueDate","Срок",createEnd.closest("label")!,createEnd,visible.has("dueDate")||visible.has("timelineStart"));
    fieldChip("parent","Родитель",createParent.panel,createParent.controls[2] as HTMLSelectElement,visible.has("parent")&&createKind.value!=="epic",createKind.value==="subtask");
    // Updating a title or a select on blur must not detach the chip the user is clicking.
    if(chips.length!==inlineChips.children.length||chips.some((chip,index)=>chip!==inlineChips.children[index]))inlineChips.replaceChildren(...chips);
    inlineMore.textContent=inlineAll?"Только видимые поля":"Все поля";
  }
  create.addEventListener("input",()=>{if(inlineCreating)updateInlineFields();});
  create.addEventListener("change",()=>{if(inlineCreating)updateInlineFields();});
  function finishInline(reset=true){
    inlineCreating=false;inlineAll=false;inlineExpanded.clear();
    inlinePanel.hidden=true;createDialog.append(createMessage,create);
    create.classList.remove("task-create-inline");
    if(reset){create.reset();setCreateKind("task");createMessage.textContent="";}
    updateInlineFields();
  }
  inlineCancel.addEventListener("click",()=>{if(!state?.busy){finishInline();render();createOpen.focus();}});
  inlineMore.addEventListener("click",()=>{inlineAll=!inlineAll;updateInlineFields();});
  inlinePanel.addEventListener("keydown",event=>{if(event.key==="Escape"&&!state?.busy){event.stopPropagation();finishInline();render();createOpen.focus();}});
  async function moveTask(card: Card, statusId: number, fromCard = false) {
    const origin = state;
    if (inlineCreating || !boardFields.canLeave()) return false;
    if (origin?.page?.role !== "editor" || origin.busy || origin.archived || card.archived || statusId === card.statusId) return false;
    let committed=false;const selected = origin.card;
    const edits = selected ? taskEdits(selected) : {};
    const feedback = fromCard ? editMessage : board.feedback;
    const report = (text: string) => {
      if (fromCard) editMessage.textContent = text;
      else board.showMessage(text);
    };
    await run(async scope => {
      let saved: Card;
      try {
        saved = await api<Card>(`${scope.route}/${card.id}`, { version: card.version, statusId }, "PUT");
      } catch (error) {
        if (state !== scope) return;
        const code = error instanceof Error ? error.message : "";
        if (!["task-version-conflict", "task-transition-forbidden", "task-status", "task-archived", "library-read-only"].includes(code)) {
          // Unknown write outcomes are never retried. Re-read the same scoped
          // page, if still available, before the pending visual settles.
          if(!fromCard&&board.dragging()){try{await loadPage(scope);}catch{/* Existing error stays visible. */}}
          throw error;
        }
        await loadPage(scope);
        if (state !== scope) return;
        if (selected && scope.page?.role) await reloadCardWithEdits(scope, selected.id, edits);
        if (state !== scope) return;
        const text = errors[code] ?? "Карточка изменилась. Доска обновлена.";
        if (scope.page?.role) report(text);
        else message.textContent = text;
        return;
      }
      if (state !== scope) return;
      committed=true;if (selected?.id === saved.id) {
        scope.card = { ...selected, ...saved };
        delete edits.statusId;
      }
      updateList(scope, saved);
      render();
      try {
        if (matchesFilters(scope, card) !== matchesFilters(scope, saved)) await loadPage(scope);
        if (state !== scope || !scope.page?.role) return;
        if (selected) await reloadCardWithEdits(scope, selected.id, edits);
        if (state === scope) report(`${saved.number} перемещена в «${saved.status}».`);
      } catch {
        if (state === scope) report("Статус сохранён. Обновите задачи, чтобы увидеть актуальные данные.");
      }
    }, "Не удалось переместить карточку. Обновите задачи перед повтором.", feedback);
    if (state === origin && active) {
      if (fromCard) {
        quickStatus.value = String(origin.card?.statusId ?? card.statusId);
        (quickStatus.isConnected ? quickStatus : title).focus({ preventScroll: true });
      } else if(!board.dragging())board.focusCard(card.id);
    }
    return committed&&state===origin&&active;
  }

  function taskEdits(card: Detail): TaskEdits {
    const changes: TaskEdits = {};
    const title = titleInput.value.trim();
    const statusId = Number(statusInput.value);
    if (title !== card.title) changes.title = title;
    const editedDescription=editMentions.value();
    if (editedDescription.description!==card.description || !sameDescriptionAnchors(editedDescription.descriptionMentions,card.descriptionMentions)||editedDescription.descriptionBody!==undefined&&!equalRichBody(editedDescription.descriptionBody,card.descriptionBody)) Object.assign(changes,editedDescription);
    if (statusId !== card.statusId) changes.statusId = statusId;
    const assignee = assigneeInput.value;
    if (assignee && Number(assignee) !== (card.assigneeId ?? 0)) changes.assigneeId = Number(assignee);
    const changed = (type: TaskFieldType, fields: TaskFieldValue[]) => editFields.values(type)
      .filter(value => fields.some(field => field.id === value.id && !sameTaskFieldValue(field.value, value.value)));
    const dates = changed("date", card.dateValues);
    const text = changed("text", card.textValues);
    const numbers = changed("number", card.numberValues);
    const checkboxes = changed("checkbox", card.checkboxValues);
    const lists = changed("list", card.listValues);
    const employees = changed("employee", card.employeeValues);
    if (dates.length) changes.dateValues = dates;
    if (text.length) changes.textValues = text;
    if (numbers.length) changes.numberValues = numbers;
    if (checkboxes.length) changes.checkboxValues = checkboxes;
    if (lists.length) changes.listValues = lists;
    if (employees.length) changes.employeeValues = employees;
    return changes;
  }

  async function reloadCardWithEdits(scope: SpaceTasks, id: number, changes: TaskEdits) {
    await openCard(scope, id);
    if (state !== scope) return;
    if (changes.title !== undefined) titleInput.value = changes.title;
    if (changes.description !== undefined) editMentions.set(changes.description,changes.descriptionMentions,scope.card?.descriptionPeople,changes.descriptionBody);
    if (changes.statusId !== undefined && scope.card?.statuses.some(status => status.id === changes.statusId)) {
      statusInput.value = String(changes.statusId);
    }
    if (changes.assigneeId === 0 || scope.card?.assignees.some(person => person.id === changes.assigneeId)) {
      assigneeInput.value = String(changes.assigneeId);
    }
    editFields.apply([...(changes.dateValues ?? []), ...(changes.textValues ?? []), ...(changes.numberValues ?? []), ...(changes.checkboxValues ?? []), ...(changes.listValues ?? []), ...(changes.employeeValues ?? [])]);
  }

  async function changeTimeline(action: TimelineAction) {
    const origin = state;
    if (!origin || origin.busy || origin.page?.role !== "editor" || action.task.archived) return false;
    const selected = origin.card;
    const changes = selected && editing ? taskEdits(selected) : {};
    let acknowledged=false;
    await run(async scope => {
      try {
        const route = `${scope.route}/${action.task.id}`;
        if (action.kind === "range") {
          const saved=await api<Card>(`${route}/timeline`, { version: action.task.version, start: action.start, end: action.end, clear: action.start === null && action.end === null }, "PUT");
          // Only the shared whole-range move necessarily changes the date range.
          // The card receipt contains dueDate, not timelineStart. A mismatch
          // is uncertain acknowledgement, not evidence that the write rolled back.
          acknowledged=!action.sharedWholeMove||acceptsTimelineMoveReceipt(action.task.id,action.task.version,action.end,saved);
        } else {
          await api<Card>(`${route}/dependencies`, { version: action.task.version, taskId: action.target, direction: action.direction, linked: action.linked }, "PUT");
          acknowledged=true;
        }
      } catch (error) {
        if (state !== scope) return;
        const code = error instanceof Error ? error.message : "";
        if (!["task-version-conflict", "task-archived", "task-dependency", "task-dependency-cycle", "library-read-only"].includes(code)) throw error;
        await loadPage(scope);
        if (state !== scope) return;
        if (selected && scope.page?.role) await reloadCardWithEdits(scope, selected.id, changes);
        if (state === scope) timeline.showMessage(errors[code] ?? "Карточка изменилась. Таймлайн обновлён; повторите действие.");
        return;
      }
      if (state !== scope) return;
      try {
        await loadPage(scope);
        if (state === scope && selected && scope.page?.role) await reloadCardWithEdits(scope, selected.id, changes);
      } catch {
        if (state === scope) timeline.showMessage(!acknowledged?"Подтверждение переноса не получено. Обновите список задач перед повторным действием.":"Изменение сохранено. Обновите список задач, если карточка ещё не изменилась.");
        return;
      }
      if (state === scope) timeline.showMessage(!acknowledged?"Подтверждение переноса не получено. Проверьте обновлённое состояние таймлайна.":action.kind === "range" ? "Сроки сохранены." : action.linked ? "Связь создана." : "Связь удалена.");
    }, "Не удалось изменить таймлайн. Проверьте данные и повторите.", timeline.feedback);
    return acknowledged&&state===origin;
  }

  function changeDependency(taskId: number, direction: DependencyDirection, linked: boolean) {
    const card = state?.card;
    if (!card || card.archived || state?.page?.role !== "editor") return;
    const edits = taskEdits(card);
    void run(async scope => {
      try {
        const saved = await api<Card>(`${scope.route}/${card.id}/dependencies`, { version: card.version, taskId, direction, linked }, "PUT");
        if (state !== scope) return;
        scope.card = { ...card, ...saved };
        updateList(scope, saved);
      } catch (error) {
        if (!(error instanceof Error) || !["task-version-conflict", "task-archived"].includes(error.message)) throw error;
        if (state !== scope) return;
        await reloadCardWithEdits(scope, card.id, edits);
        if (state === scope) {
          dependencies.feedback.textContent = scope.card?.archived ? errors["task-archived"] : "Карточка обновилась. Проверьте её зависимости.";
          render();
        }
        return;
      }
      try {
        await reloadCardWithEdits(scope, card.id, edits);
        if (state === scope) dependencies.feedback.textContent = linked ? "Зависимость сохранена." : "Зависимость удалена.";
      } catch {
        if (state === scope) {
          dependencies.feedback.textContent = "Изменение сохранено. Обновите карточку.";
          render();
        }
      }
    }, "Не удалось изменить зависимость.", dependencies.feedback);
  }

  async function changeDocumentLink(documentId: number, linked: boolean) {
    const scope = state;
    const card = scope?.card;
    if (!card || card.archived || scope.busy || scope.page?.role !== "editor") return;
    const edits = taskEdits(card);
    await run(async scope => {
      try {
        await api<Card>(`${scope.route}/${card.id}`, { version: card.version, documentLink: { documentId, linked } }, "PUT");
      } catch (error) {
        if (!(error instanceof Error) || !["task-version-conflict", "task-archived"].includes(error.message)) throw error;
        if (state !== scope) return;
        await reloadCardWithEdits(scope, card.id, edits);
        if (state === scope) {
          documentMessage.textContent = scope.card?.archived ? errors["task-archived"] : "Карточка обновилась. Проверьте связи и повторите действие.";
        }
        return;
      }
      if (state !== scope) return;
      await reloadCardWithEdits(scope, card.id, edits);
      if (state === scope) {
        documentMessage.textContent = linked ? "Документ связан с карточкой." : "Связь удалена.";
      }
    }, "Не удалось сохранить связь с документом.", documentMessage);
    if (state === scope && active && !documentSearch.hidden && !documentQuery.disabled) documentQuery.focus();
  }

  documentSearch.addEventListener("submit", event => {
    event.preventDefault();
    const query = documentQuery.value.trim();
    void run(async scope => {
      const params = new URLSearchParams({ space: scope.id, q: query });
      const results = await api<LinkedDocument[]>(`/api/document-link-targets?${params}`);
      if (state !== scope) return;
      scope.documentResults = results;
      renderDocuments();
      if (!documentResults.childElementCount) documentMessage.textContent = "Нет подходящих документов для связывания.";
    }, "Не удалось найти документы.", documentMessage);
  });

  parentForm.addEventListener("submit", event => {
    event.preventDefault();
    const card = state?.card;
    if (!card || card.archived) return;
    const parentId = editParent.value();
    if (parentId === (card.parentId ?? 0)) {
      parentMessage.textContent = "Родитель уже выбран.";
      return;
    }
    const edits = taskEdits(card);
    void run(async scope => {
      try {
        await api<Card>(`${scope.route}/${card.id}`, { version: card.version, parentId }, "PUT");
      } catch (error) {
        if (!(error instanceof Error) || !["task-version-conflict", "task-archived"].includes(error.message)) throw error;
        if (state !== scope) return;
        await reloadCardWithEdits(scope, card.id, edits);
        if (state === scope) parentMessage.textContent = scope.card?.archived ? errors["task-archived"] : "Карточка обновилась. Проверьте её родителя.";
        return;
      }
      if (state !== scope) return;
      await reloadCardWithEdits(scope, card.id, edits);
      if (state === scope) {
        editParent.panel.open = false;
        parentMessage.textContent = "Связь с родителем сохранена.";
      }
    }, "Не удалось изменить родителя.", parentMessage);
  });

  function renderCreateFields(preserve = true) {
    const page = state?.page;
    const fields = page ? taskDefinitions(page) : [];
    const visible = fields.filter(field => field.kind === createKind.value && !field.hidden && !field.archived);
    createFields.render(visible.map(field => ({ ...field, value: null })), preserve ? createFields.values() : []);
    createFields.setBusy(Boolean(state?.busy));
    updateInlineFields();
  }

  function setCreateKind(kind: TaskKind, parent?: TaskReference) {
    createKind.value = kind;
    createButton.textContent = `Создать ${taskKindObjects[kind]}`;
    createParent.configure(state?.route, kind, parent);
    createParent.panel.open = kind === "subtask" || Boolean(parent);
    renderCreateFields(false);
  }

  function canCloseEdit() {
    return !editing || !state?.card || !Object.keys(taskEdits(state.card)).length
      || window.confirm("Закрыть редактирование без сохранения?");
  }

  function focusAfterUpdate(target: HTMLElement) {
    const scope = state;
    requestAnimationFrame(() => { if (state === scope && active) target.focus(); });
  }

  for (const jump of cardJumps) jump.addEventListener("click", () => {
    const target = document.getElementById(jump.dataset.taskJump!);
    if (!target || target.hidden) return;
    if (target instanceof HTMLDetailsElement) target.open = true;
    const heading = target.querySelector<HTMLElement>("h3, summary") ?? target;
    heading.tabIndex = -1;
    heading.focus({ preventScroll: true });
    target.scrollIntoView({ block: "start" });
  });
  cardBack.addEventListener("click", () => {
    if (!state?.card || state.busy || !canCloseEdit()) return;
    const id = state.card.id;
    cancelDetailOpen(); state.card = undefined;
    render();
    const previous = list.querySelector<HTMLButtonElement>(`button[data-task-id="${id}"]`);
    if (previous?.getClientRects().length) previous.focus();
    else if (tabs.shown().includes("board")) board.focusCard(id);
    else if (tabs.shown().includes("timeline")) timeline.focusCard(id);
    else searchInput.focus();
  });
  editOpen.addEventListener("click", () => {
    editing = true;
    render();
    titleInput.focus();
  });
  editCancel.addEventListener("click", () => {
    if (!canCloseEdit() || !state?.card) return;
    const card = state.card;
    titleInput.value = card.title;
    editMentions.set(card.description,card.descriptionMentions,card.descriptionPeople,card.descriptionBody);
    statusInput.value = String(card.statusId);
    assigneeInput.value = String(card.assigneeId ?? 0);
    renderEditFields(card, false);
    editing = false;
    editMessage.textContent = "";
    render();
    editOpen.focus();
  });
  adminTab.addEventListener("click", () => {
    if (!state?.page?.canManage || state.busy || inlineCreating || !boardFields.canLeave() || !links.canLeave() || !canCloseEdit() || !discussion.canLeave() || !workflow.canLeave()) return;
    if (!settingsOpen) { cancelDetailOpen(); state.card = undefined; editing = false; }
    settingsOpen = !settingsOpen;
    render();
  });
  document.addEventListener("click", event => {
    if (event.target instanceof Node && !filtersPanel.contains(event.target) && !contextualToolbar.contains(event.target)) filtersPanel.open = false;
  });
  filtersPanel.addEventListener("keydown", event => {
    if (event.key === "Escape" && filtersPanel.open) {
      filtersPanel.open = false;
      filtersPanel.querySelector("summary")?.focus();
      event.stopPropagation();
    }
  });
  createOpen.addEventListener("click", () => {
    if (!canCloseEdit() || !boardFields.canLeave()) return;
    if (createOpen.closest("#task-board")) {
      extraLayout=undefined;if(state)state.layout="board";tabs.reveal("board");
      inlineCreating=true;inlineAll=false;inlineExpanded.clear();
      inlinePanel.hidden=false;inlinePanel.append(createMessage,create);create.classList.add("task-create-inline");
      updateInlineFields();render();createInput.focus();
    } else { createDialog.showModal();createInput.focus(); }
  });
  createClose.addEventListener("click", () => createDialog.close());
  createDialog.addEventListener("cancel", event => { if (state?.busy) event.preventDefault(); });
  createDialog.addEventListener("close", () => {
    createMessage.textContent = "";
    create.reset();
    setCreateKind("task");
  });
  createKind.addEventListener("change", () => setCreateKind(createKind.value as TaskKind));
  createChild.addEventListener("click", () => {
    const card = state?.card;
    if (!card || createChild.hidden) return;
    setCreateKind(card.kind === "epic" ? "task" : "subtask", card);
    createDialog.showModal();
    createInput.focus();
  });

  const refreshTasks = (reopenView = false) => run(async scope => {
    if (inlineCreating || !boardFields.canLeave()) return;
    if (!scope.page) message.textContent = "Загружаем задачи…";
    const card = scope.card;
    const edits = card ? taskEdits(card) : {};
    let openedView: TaskViewCatalog | undefined;
    let prefetched: Page | undefined;
    if (scope.views) {
      const previous = scope.views;
      const search = taskFilterSearch(scope);
      search.set("board", "1");
      // A regular refresh can load the current filter and catalog concurrently.
      // Discard the page if a different saved view was selected in the meantime.
      const [catalog, page] = await Promise.all([
        api<TaskViewCatalog>(taskViewsRoute(scope.id)),
        reopenView ? undefined : readTaskPage<Page>(scope.route + (search.size ? "?" + search : "")),
      ]);
      if (state !== scope) return;
      if (reopenView || previous.selectedId !== catalog.selectedId) openedView = catalog;
      else {
        scope.views = catalog;
        prefetched = page;
      }
    }
    await loadPage(scope, undefined, openedView ? viewSettings(openedView) : {}, openedView, prefetched);
    if (state === scope && card && scope.page?.role) {
      await reloadCardWithEdits(scope, card.id, edits);
      if (state === scope) void discussion.refresh();
    }
    if (state === scope) message.textContent = "";
  }, "Не удалось загрузить список задач.");
  // Server denies this selected object: scrub its display, editor, document
  // search, history/comments/attachments and any cached row immediately.
  function denyMountedCard(scope:SpaceTasks,card:Detail){
    if(state!==scope||scope.card!==card)return;
    taskRevision++;cancelDetailOpen();scope.card=undefined;scope.documentResults=undefined;scope.pendingCard=undefined;
    if(scope.page){scope.page.tasks=scope.page.tasks.filter(item=>item.id!==card.id);if(scope.page.board)scope.page.board.cards=scope.page.board.cards.filter(item=>item.id!==card.id);}
    editing=false;edit.reset();editMentions.clear();editFields.render([]);editParent.configure(undefined,"task");documentSearch.reset();
    cardActions.open=false;historyPanel.open=false;timelineRevision++;render();message.textContent="Доступ к карточке изменился.";
  }
  async function refreshMounted(signal:AbortSignal,authority:WorkspaceAuthority){
    const scope=state,revision=taskRevision,previous=scope?.page,catalog=scope?.views,card=scope?.card,reenter=warmReturnPending;
    const idle=()=>Boolean(scope&&state===scope&&active&&!scope.busy&&!editing&&!inlineCreating&&!createDialog.open&&!settingsOpen&&links.canLeave()&&boardFields.canLeave()&&discussion.canLeave()&&workflow.canLeave());
    if(!scope||!scope.authority||!sameWorkspaceAuthority(scope.authority,authority)||String(authority.accountId)!==accountKey||!previous||!catalog||!idle()||signal.aborted)return;
    const search=taskFilterSearch(scope);search.set("board","1");const query=search.toString(),layout=scope.layout,extra=extraLayout;
    const selectedCurrent=()=>!signal.aborted&&state===scope&&scope.card===card;
    const current=()=>selectedCurrent()&&idle()&&taskRevision===revision&&scope.page===previous&&scope.views===catalog&&scope.layout===layout&&extraLayout===extra;
    const sameRole=(page:Page)=>page.role===previous.role&&page.canManage===previous.canManage&&page.code===previous.code;
    const resetScope=()=>{setSpace(undefined);setSpace(scope.id,authority);};
    try{
      let page=await readTaskPage<Page>(scope.route+(query?"?"+query:""),signal);
      if(signal.aborted||state!==scope)return;
      if(!sameRole(page)){resetScope();return;}
      if(!current()||catalog.canRead!==Boolean(page.role)||catalog.canManage!==page.canManage||!page.code)return;
      // On an actual warm return, reconcile catalog and selected object after
      // the page's fresh role proof. On ordinary focus refresh only the selected
      // object is additionally checked. Denial never waits for catalog.
      const secondary=await activeTaskReads({signal,current,selectedCurrent,
        catalog:reenter?()=>api<TaskViewCatalog>(taskViewsRoute(scope.id),undefined,"GET",signal):undefined,
        detail:card?()=>api<Detail>(`${scope.route}/${card.id}`,undefined,"GET",signal):undefined,
        denySelected:()=>{if(card)denyMountedCard(scope,card);}});
      if(!secondary||!current())return;
      const freshCatalog=secondary.catalog,detail=secondary.card;
      if(freshCatalog&&(freshCatalog.canRead!==Boolean(page.role)||freshCatalog.canManage!==page.canManage)){resetScope();return;}
      const latest=taskFilterSearch(scope);latest.set("board","1");if(latest.toString()!==query)return;
      const selectedChanged=Boolean(freshCatalog&&freshCatalog.selectedId!==catalog.selectedId);
      let openedView:TaskViewCatalog|undefined,filters:Partial<TaskFilters>={};
      if(selectedChanged&&freshCatalog){
        filters=viewSettings(freshCatalog);openedView=freshCatalog;
        const nextSearch=taskFilterSearch({...scope,...filters});nextSearch.set("board","1");
        page=await readTaskPage<Page>(scope.route+"?"+nextSearch,signal);
        if(signal.aborted||state!==scope)return;if(!sameRole(page)){resetScope();return;}if(!current())return;
      }
      if(reenter&&freshCatalog)warmReturnPending=false;
      const columns=Array.from(area.querySelectorAll<HTMLElement>("[data-status-id]")).map(el=>[el.dataset.statusId,el.scrollTop] as const),scroll=[area.scrollLeft,area.scrollTop] as const,detailScroll=cardPanel.scrollTop;
      const pageChanged=selectedChanged||(!scope.paged&&JSON.stringify(previous)!==JSON.stringify(page));
      const catalogChanged=freshCatalog&&JSON.stringify(freshCatalog)!==JSON.stringify(catalog);
      if(freshCatalog&&!selectedChanged)scope.views=freshCatalog;
      if(pageChanged){await loadPage(scope,undefined,filters,openedView,page);if(state!==scope||signal.aborted||taskRevision!==revision||!idle()||scope.card!==card)return;}
      else if(catalogChanged)viewPanel.render(scope.views,scope.hiddenColumns);
      let copyAuthorized=false;
      if(card&&detail&&detail.id===card.id&&Number.isSafeInteger(detail.version)&&detail.version>=card.version&&state===scope&&scope.card===card&&idle()&&taskRevision===revision){
        const listed=scope.page?.tasks.find(item=>item.id===card.id);const roleStatus=scope.page?.workflow?.statuses.find(status=>status.id===detail.statusId);
        if((!listed||listed.version<=detail.version)&&(!scope.page?.workflow||roleStatus&&roleStatus.name===detail.status&&roleStatus.completed===detail.completed)){
          copyAuthorized=true;if(JSON.stringify(card)!==JSON.stringify(detail))installCard(scope,detail);
          void discussion.refresh();
        }
      }
      if(state!==scope||signal.aborted||taskRevision!==revision)return;
      if(reenter)resumeWarmTools(scope,copyAuthorized);
      if(pageChanged||card!==scope.card){area.scrollLeft=scroll[0];area.scrollTop=scroll[1];cardPanel.scrollTop=detailScroll;for(const [id,top] of columns){const el=area.querySelector<HTMLElement>(`[data-status-id="${id}"]`);if(el)el.scrollTop=top;}}
    }catch(error){if(!signal.aborted&&state===scope&&accessFailure(error))throw error;}
  }
  refresh.addEventListener("click", () => void refreshTasks());
  quickStatus.addEventListener("change", () => {
    const card = state?.card;
    if (card && !state?.busy) void moveTask(card, Number(quickStatus.value), true);
  });
  filter.addEventListener("change", () => {
    const completion = filter.value as TaskViewSettings["completion"];
    void run(scope => loadPage(scope, undefined, { completion }), "Не удалось применить фильтр.");
  });
  mineFilter.addEventListener("change", () => {
    const mine = mineFilter.value as TaskViewSettings["mine"];
    void run(scope => loadPage(scope, undefined, { mine, unassigned: mine === "assigned" ? false : scope.unassigned }),
      "Не удалось применить личный фильтр.");
  });
  archiveFilter.addEventListener("change", () => {
    const archived = archiveFilter.value === "archived";
    void run(scope => loadPage(scope, undefined, { archived }), "Не удалось загрузить список задач.");
  });
  assigneeFilter.addEventListener("change", () => {
    const unassigned = assigneeFilter.checked;
    void run(scope => loadPage(scope, undefined, { unassigned, mine: unassigned && scope.mine === "assigned" ? "" : scope.mine }),
      "Не удалось применить фильтр.");
  });
  more.addEventListener("click", () => {
    const cursor = state?.page?.next;
    if (cursor) void run(scope => loadPage(scope, cursor), "Не удалось загрузить следующие задачи.");
  });
  settings.addEventListener("submit", event => {
    event.preventDefault();
    const code = codeInput.value.trim();
    void run(async scope => {
      await api(scope.route + "/settings", { code }, "PUT");
      await loadPage(scope);
    }, "Не удалось подтвердить сохранение кода. Обновите список перед повтором.");
  });
  searchForm.addEventListener("submit", event => {
    event.preventDefault();
    const query = searchInput.value.trim();
    const searchArchive = searchArchiveInput.checked;
    void run(scope => loadPage(scope, undefined, { query, searchArchive }), "Не удалось выполнить поиск задач.");
  });
  searchForm.addEventListener("reset", () => {
    void run(scope => loadPage(scope, undefined, { query: "", searchArchive: false }), "Не удалось сбросить поиск.");
  });
  searchArchiveInput.addEventListener("change", () => searchForm.requestSubmit());

  create.addEventListener("submit", event => {
    event.preventDefault();
    const newTitle = createInput.value.trim();
    const inline = inlineCreating;
    const {description,descriptionMentions,descriptionBody}=createMentions.value();
    const kind = createKind.value as TaskKind;
    const parentId = createParent.value();
    const dateValues = createFields.values("date").filter(field => field.value !== null);
    const textValues = createFields.values("text").filter(field => field.value !== null);
    const numberValues = createFields.values("number").filter(field => field.value !== null);
    const checkboxValues = createFields.values("checkbox").filter(field => field.value !== null);
    const listValues = createFields.values("list");
    const employeeValues = createFields.values("employee");
    void run(async scope => {
      const card = await api<Card>(scope.route, { title: newTitle, description, descriptionMentions, descriptionBody, kind, parentId, assigneeId:Number(createAssignee.value), timelineStart:createStart.value||null, timelineEnd:createEnd.closest("label")!.hidden?null:createEnd.value||null, dateValues, textValues, numberValues, checkboxValues, listValues, employeeValues });
      if (state !== scope) return;
      if (inline) finishInline(); else createDialog.close();
      updateList(scope, card, true);
      render();
      try {
        if (inline || scope.query || scope.fieldFilters.length) await loadPage(scope);
        if (state !== scope) return;
        if (inline) { board.showMessage("Карточка создана.");createOpen.focus();return; }
        await openCard(scope, card.id);
        if (state === scope && active) title.focus();
      } catch {
        if (state === scope) message.textContent = "Карточка создана. Откройте её из списка.";
      }
    }, "Не удалось подтвердить создание карточки. Обновите список перед повтором.", createMessage, true);
  });
  edit.addEventListener("submit", event => {
    event.preventDefault();
    const card = state?.card;
    if (!card || card.archived) return;
    const changes = taskEdits(card);
    if (Object.keys(changes).length === 0) {
      editMessage.textContent = "Нет изменений для сохранения.";
      return;
    }
    void run(async scope => {
      let filterChanged = false;
      try {
        const saved = await api<Card>(`${scope.route}/${card.id}`, { version: card.version, ...changes }, "PUT");
        if (state !== scope) return;
        filterChanged = matchesFilters(scope, card) !== matchesFilters(scope, saved);
        const updated = (values: TaskFieldValue[], updates?: TaskFieldInput[]) => values.map(field => {
          const change = updates?.find(value => value.id === field.id);
          return change ? { ...field, value: change.value } : field;
        });
        scope.card = { ...card, ...saved, description: changes.description ?? card.description,
          dateValues: updated(card.dateValues, changes.dateValues), textValues: updated(card.textValues, changes.textValues),
          numberValues: updated(card.numberValues, changes.numberValues),
          checkboxValues: updated(card.checkboxValues, changes.checkboxValues), listValues: updated(card.listValues, changes.listValues),
          employeeValues: updated(card.employeeValues.map(field => ({ ...field, options: card.assignees.map(person => ({ id: person.id, name: person.email, person:person.person })) })), changes.employeeValues) };
        editing = false;
        updateList(scope, saved);
        render();
      } catch (error) {
        if (state !== scope) return;
        const code = error instanceof Error ? error.message : "";
        if (!["task-version-conflict", "task-transition-forbidden", "task-assignee", "task-archived"].includes(code)) throw error;
        await reloadCardWithEdits(scope, card.id, changes);
        if (state !== scope) return;
        editMessage.textContent = scope.card?.archived ? errors["task-archived"] : code === "task-transition-forbidden"
          ? "Переход запрещён текущими правилами. Выберите доступный статус."
          : errors[code] ?? "Карточка изменилась. Сверьте внесённые правки с текущей версией и сохраните снова.";
        return;
      }
      try {
        if (filterChanged || scope.query || scope.fieldFilters.length) await loadPage(scope);
        if (state !== scope || !scope.page?.role) return;
        await openCard(scope, card.id);
        if (state === scope) editMessage.textContent = "Карточка сохранена.";
      } catch {
        if (state === scope) editMessage.textContent = "Задача сохранена. Откройте карточку заново, чтобы обновить историю.";
      }
      if (state === scope) focusAfterUpdate(title);
    }, "Не удалось сохранить задачу.", editMessage);
  });

  watchButton.addEventListener("click", async () => {
    const origin = state;
    const card = origin?.card;
    if (!card || origin.busy || !origin.page?.role) return;
    await run(async scope => {
      const following = await api<Pick<Card, "watching" | "watchingManually">>(`${scope.route}/${card.id}/watch`, { watching: !card.watchingManually }, "PUT");
      if (state !== scope) return;
      scope.card = { ...card, ...following };
      updateList(scope, scope.card);
      render();
      if (scope.mine === "watching") {
        try {
          await loadPage(scope);
        } catch {
          if (state === scope) editMessage.textContent = "Наблюдение изменено. Обновите список задач.";
        }
      }
    }, "Не удалось изменить наблюдение за карточкой.", editMessage);
    if (state === origin && active && !watchButton.hidden && !watchButton.disabled) watchButton.focus();
  });

  muteNotifications.addEventListener("change", async () => {
    const origin = state;
    const card = origin?.card;
    if (!card || origin.busy || !origin.page?.role) return;
    const muted = muteNotifications.checked;
    await run(async scope => {
      const saved = await api<{ muted: boolean }>(`${scope.route}/${card.id}/notifications`, { muted }, "PUT");
      if (state === scope) scope.card = { ...card, notificationsMuted: saved.muted };
    }, "Не удалось изменить личную настройку уведомлений.", editMessage);
    if (state === origin && origin.card?.id === card.id) {
      muteNotifications.checked = origin.card.notificationsMuted;
      if (active && !muteNotifications.disabled) muteNotifications.focus();
    }
  });

  archiveButton.addEventListener("click", async () => {
    const origin = state;
    const card = origin?.card;
    if (!card || origin.busy || origin.page?.role !== "editor") return;
    const archived = !card.archived;
    const edits = taskEdits(card);
    await run(async scope => {
      try {
        const saved = await api<Card>(`${scope.route}/${card.id}`, { version: card.version, archived }, "PUT");
        if (state !== scope) return;
        scope.card = { ...card, ...saved };
        updateList(scope, saved);
        render();
      } catch (error) {
        if (!(error instanceof Error) || error.message !== "task-version-conflict") throw error;
        if (state !== scope) return;
        await reloadCardWithEdits(scope, card.id, edits);
        if (state === scope) editMessage.textContent = "Карточка обновилась. Проверьте её состояние.";
        return;
      }
      try {
        await loadPage(scope);
        if (state !== scope || !scope.page?.role) return;
        await reloadCardWithEdits(scope, card.id, edits);
        if (state === scope) editMessage.textContent = archived ? "Задача перемещена в архив." : "Задача возвращена в рабочий список.";
      } catch {
        if (state === scope) editMessage.textContent = "Состояние задачи сохранено. Обновите список и карточку.";
      }
    }, "Не удалось изменить состояние архива.", editMessage);
    if (state === origin && active && !archiveButton.hidden && !archiveButton.disabled) archiveButton.focus();
  });

  function applyLocation(value: TaskLocation) {
    if (!state?.page?.role || state.busy || !active) { pendingLocation = value; return; }
    pendingLocation = undefined;
    // Restore the unsaved presentation only within the same saved view. An
    // explicit selection or a newer shared/personal preset on the server
    // takes priority over an older device snapshot.
    const viewId=state.views?.selectedId??0;
    const viewVersion=state.views?.views.find(view=>view.id===viewId)?.version??0;
    if ((value.viewId!==undefined && value.viewId!==viewId) || (value.viewVersion!==undefined && value.viewVersion!==viewVersion)) return;
    if (value.layout === "settings" && state.page.canManage) { settingsOpen = true; render(); return; }
    // Links used to be a tab. Saved locations now open the list with the links menu.
    const layout = value.layout === "links" ? "table" : value.layout;
    if (!state.archived && layout && ["table", "board", "timeline"].includes(layout)) {
      extraLayout = layout === "table" || layout === "board" ? undefined : layout;
      if (!extraLayout) state.layout = layout as TaskViewSettings["layout"];
      tabs.reveal(layout);
      render();
      if (value.layout === "links" && !value.card) links.open();
      if (value.timeline && tabs.shown().includes("timeline")) timeline.restoreLocation(value.timeline);
    }
    if (value.card) showCard(value.card);
  }
  return {
    setRankClient:bindRank,
    location(): TaskLocation | undefined { return state?.page?.role && !state.busy && !pendingLocation ? { layout: area.dataset.layout, card: state.card?.id, viewId: state.views?.selectedId??0, viewVersion: state.views?.views.find(view=>view.id===state?.views?.selectedId)?.version??0, timeline: tabs.shown().includes("timeline") ? timeline.location() : undefined } : undefined; },
    restoreLocation: applyLocation,
    canLeave: () => links.canLeave() && boardFields.canLeave() && !inlineCreating && !state?.busy && !editing && !createDialog.open && discussion.canLeave() && workflow.canLeave(),
    showCard,
    refreshMounted,
    setActive(next: boolean, bound?:WorkspaceAuthority) {
      const entered = next && !active;
      if(next!==active)taskRevision++;active = next;
      if (!next) {
        warmReturnPending=false;board.resetDrag();boardFields.close();if(inlineCreating)finishInline();
        links.setSpace();
        bulk.render();
        copy.render();
      }
      if (entered && state) {
        if(bound&&String(bound.accountId)===accountKey&&(!state.authority||!sameWorkspaceAuthority(bound,state.authority))){setSpace(bound.space,bound);return;}
        if (state.busy) state.reopenView = true;
        else if(warmTaskEntry({bound:Boolean(bound&&state.authority&&bound.space===state.id&&String(bound.accountId)===accountKey&&sameWorkspaceAuthority(bound,state.authority)),hasPage:Boolean(state.page),hasCatalog:Boolean(state.views),canRead:Boolean(state.page?.role),busy:state.busy,settings:settingsOpen}))warmReturnPending=true;
        else void refreshTasks(!state.page);
      }
    },
    showAccount(email?: string, accountId?: number, generation?:number) {
      const next=email ? String(accountId ?? email.toLowerCase()) : undefined;
      if((accountKey!==next||accountGeneration!==generation)&&state)setSpace();accountKey=next;accountGeneration=generation;cardSize.setAccount(next);
    },
    setSpace,
  };
  function setSpace(id?:string,authority?:WorkspaceAuthority){
      if(state?.id===id&&(!state?.authority&&!authority||state?.authority&&authority&&sameWorkspaceAuthority(state.authority,authority)))return;taskRevision++;cancelDetailOpen();warmReturnPending=false;
      board.resetDrag();boardFields.close();if(inlineCreating)finishInline();
      extraLayout = undefined;
      createMentions.clear(); editMentions.clear();
      pendingLocation = undefined;
      state = id ? { ...standardTaskView, query: "", searchArchive: false, id, route: `/api/spaces/${id}/tasks`, busy: false,authority:authority?{...authority}:undefined } : undefined;
      editing = false;
      if (createDialog.open) createDialog.close();
      settingsOpen = false;
      filtersPanel.open = false;
      for (const control of controls) control.disabled = false;
      board.setBusy(false);
      timeline.setBusy(false);
      bulk.setBusy(false);
      for (const form of [settings, create, edit, documentSearch]) form.reset();
      editFields.render([]);
      searchInput.value = "";
      searchArchiveInput.checked = false;
      for (const control of [...searchControls, createDescription, editDescription]) control.disabled = false;
      setCreateKind("task");
      editParent.configure(undefined, "task");
      editMessage.textContent = "";
      documentMessage.textContent = "";
      parentMessage.textContent = "";
      dependencies.feedback.textContent = "";
      viewPanel.message.textContent = "";
      message.textContent = id ? "" : "Выберите пространство.";
      render();
      if (id && active) void refreshTasks();
  }
}
