import {accessFailure} from "./workspace-refresh.js";
import {folderEntries,reconcileLibraryList,validFolderContents,type Folder,type FolderContents,type LibraryEntry} from "./library-list.js";
import { pickEditorEmoji } from "./emoji-rich-text.js";
import { attachEmojiInput,emojiText } from "./emoji-picker.js";
import { setupDocumentTree, type TreeRef, type TreeRankTransport } from "./document-tree.js";
import { personLabel,personAvatar,type PersonRef } from "./person.js";
import { Editor, type JSONContent } from "@tiptap/core";
import { externalMediaURL, insertExternalMediaLink } from "./editor-media.js";
import Collaboration from "@tiptap/extension-collaboration";
import {
  documentHref, editorExtensions, internalDocumentHref, uploadDocumentImage,
  type DocumentLink, type MentionLocation,
} from "./document-media.js";
import { mountRichToolbar, type RichEditorActions } from "./rich-editor.js";
import { checklistSelector, copyChecklist } from "./document-structures.js";
import { DocumentHistory } from "./document-history.js";
import { DocumentRecovery } from "./document-recovery.js";
import { PublicationReview, type PublicationChoices } from "./publication-review.js";
import { CollaborativeEditor, deviceRecoveryCopies, keepManualCopy } from "./collaborative-editor.js";

import type {Request} from "./library-request.js";
export type {Request} from "./library-request.js";
type Content = { title: string; body: JSONContent };
export type DocumentDetails = {
  id: number;
  folderId: number | null;
  parentDocumentId?: number | null;
  version: number;
  mode: "manual" | "collaborative";
  generation: number;
  syncRevision?: number;
  retainedDrafts?: number[];
  merged?: boolean;
  canEdit: boolean;
  published: Content | null;
  draft: (Content & { baseVersion: number; revision: number }) | null;
};
type LinkedTask = { id: number; number: string; title: string; status: string; archived: boolean };
type Editing = {
  detail: DocumentDetails;
  editor: Editor;
  base: number;
  revision: number;
  changed: number;
  saved: number;
  saving?: Promise<boolean>;
  timer?: number;
  publishing: boolean;
  uploading: boolean;
  transitioning?: boolean;
  refreshing?: boolean;
  presenceTimer?: number;
  presenceLoading?: boolean;
  waiting?: boolean;
  collaboration?: CollaborativeEditor;
};
type LinkTarget = DocumentLink & { title: string; space: string };
type LinkSearch = { doc: Editing; from: number; to: number; request: number; timer?: number };
type Mention = DocumentLink & MentionLocation & { title: string; quote: string };
type MentionsRequest = Promise<Mention[] | Error>;

const section = document.querySelector<HTMLElement>("#library")!;
const folderName = document.querySelector<HTMLElement>("#library-folder")!;
const documents = document.querySelector<HTMLElement>("#library-documents")!;
const creation = document.querySelector<HTMLDialogElement>("#library-create")!;
const createFeedback = document.querySelector<HTMLElement>("#library-create-feedback")!;
const createControls = document.querySelectorAll<HTMLButtonElement>("[data-library-create]");
const overview = document.querySelector<HTMLElement>("#workspace-overview")!;
const overviewDocuments = document.querySelector<HTMLElement>("#workspace-documents")!;
const overviewFolder = document.querySelector<HTMLElement>("#workspace-folder-name")!;
const overviewUp = document.querySelector<HTMLButtonElement>("#workspace-folder-up")!;
const overviewEmpty = document.querySelector<HTMLElement>("#workspace-folder-empty")!;
const overviewLibrary = document.querySelector<HTMLElement>("#overview-library")!;
const overviewEntries = document.querySelector<HTMLElement>("#overview-entries")!;
const panel = document.querySelector<HTMLElement>("#document-panel")!;
const displayTitle = document.querySelector<HTMLElement>("#document-display-title")!;
const titleField = document.querySelector<HTMLElement>("#document-title-field")!;
const title = document.querySelector<HTMLInputElement>("#document-title")!;
const toolbar = document.querySelector<HTMLElement>("#document-toolbar")!;
const tableTools = document.querySelector<HTMLElement>("#document-table-tools")!;
const copyChecklistButton = document.querySelector<HTMLButtonElement>("#copy-checklist")!;
const content = document.querySelector<HTMLElement>("#document-editor")!;
const version = document.querySelector<HTMLElement>("#document-version")!;
const status = document.querySelector<HTMLElement>("#document-status")!;
const libraryStatus = document.querySelector<HTMLElement>("#library-status")!;
const publishButton = document.querySelector<HTMLButtonElement>("#publish-document")!;
const recoverCollaboration = document.querySelector<HTMLButtonElement>("#recover-collaboration")!;
const modeButton = document.querySelector<HTMLButtonElement>("#document-mode")!;
const documentActions = document.querySelector<HTMLDetailsElement>("#document-actions-menu")!;
const transitionStatus = document.querySelector<HTMLElement>("#document-transition-status")!;
const editors = document.querySelector<HTMLElement>("#document-editors")!;
const imageInput = document.querySelector<HTMLInputElement>("#document-image-file")!;
const linkPicker = document.querySelector<HTMLElement>("#document-link-picker")!;
const linkQuery = document.querySelector<HTMLInputElement>("#document-link-query")!;
const linkResults = document.querySelector<HTMLElement>("#document-link-results")!;
const linkStatus = document.querySelector<HTMLElement>("#document-link-status")!;
const mentionsPanel = document.querySelector<HTMLElement>("#document-mentions")!;
const mentionList = document.querySelector<HTMLElement>("#document-mention-list")!;
const documentTasks = document.querySelector<HTMLElement>("#document-tasks")!;
const documentTaskList = document.querySelector<HTMLElement>("#document-task-list")!;

export class Library {
  private readonly tree: ReturnType<typeof setupDocumentTree>;
  private renamePending?:number;
  private createParent: TreeRef = {kind:"root",id:0};
  private readonly history: DocumentHistory;
  private readonly recovery: DocumentRecovery;
  private readonly publicationReview: PublicationReview;
  private readonly richToolbar: ReturnType<typeof mountRichToolbar>;
  private scope?: { id: string; writable: boolean; identity: string };
  private folder?: Folder | null;
  private mountedFolder?: {scope:object;id:number|null;navigation:number};
  private current?: Editing;
  private checklistElement?: Element;
  private linkSearch?: LinkSearch;
  private navigation = 0;
  private pendingNavigation?:number;
  private loadingFolder?:number;
  private editorRequest = 0;
  private folderRequest = 0;
  private taskLinksRequest = 0;

  setRankTransport(value?:TreeRankTransport){this.tree.setRankTransport(value);}

  constructor(
    private readonly api: Request,
    private readonly showDocuments: () => void,
    private readonly showTask: (id: number) => void,
    private readonly tasksEnabled: () => boolean,
    private readonly readFolderPage: <T>(route:string,signal?:AbortSignal)=>Promise<T> = (route,signal)=>api(route,undefined,"GET",signal),
    private readonly readDocumentPage: <T>(route:string,signal?:AbortSignal,editable?:boolean)=>Promise<T> = (route,signal)=>api(route,undefined,"GET",signal),
    private readonly readDocumentVersion: <T>(route:string,signal?:AbortSignal)=>Promise<T> = (route,signal)=>api(route,undefined,"GET",signal),
  ) {
    this.history = new DocumentHistory(api,
      () => {
        const doc = this.current;
        if (!doc) return;
        if (doc.detail.mode === "collaborative") {
          doc.waiting = true;
          this.syncTransitionButtons(doc);
          void this.refreshPresence(doc);
        }
        return this.documentPath(doc);
      },
      () => this.current?.collaboration?.clientId,
      (restore, source) => this.applyRestoration(restore, source),this.readDocumentVersion);
    this.recovery = new DocumentRecovery(() => this.current?.editor, value => {
      title.value = value;
      title.dispatchEvent(new Event("input"));
    });
    this.publicationReview = new PublicationReview(choices => this.publish(choices), () => {
      status.textContent = "Личный черновик сохранён.";
      publishButton.disabled = false;
    });
    const createFolder = document.querySelector<HTMLFormElement>("#create-folder")!;
    const createDocument = document.querySelector<HTMLFormElement>("#create-document")!;
    attachEmojiInput(createFolder.querySelector<HTMLInputElement>("input[name=name]")!,api);
    attachEmojiInput(createDocument.querySelector<HTMLInputElement>("input[name=title]")!,api);
    attachEmojiInput(title,api);
    this.tree = setupDocumentTree(api, {
      open: node => { this.showDocuments(); if (node.kind === "folder") void this.browse(node.id); else void this.selectDocument(node.id,true); },
      create: (kind,parent) => this.openCreate(kind,parent),
      renameDocument: node => void this.renameDocumentFromTree(node.id),
      moved: node => {
        if (node.kind==="document" && this.current?.detail.id===node.id) {
          this.current.detail.folderId=node.parentKind==="folder"?node.parentId:null;
          this.current.detail.parentDocumentId=node.parentKind==="document"?node.parentId:null;
        }
        if (node.kind==="folder" && this.folder?.id===node.id) {
          this.folder.parentId=node.parentKind==="folder"?node.parentId:null;
          this.folder.parentDocumentId=node.parentKind==="document"?node.parentId:null;
        }
        void this.loadFolder(this.folder?.id??null);
      }
    });
    for (const button of createControls) button.addEventListener("click",()=>this.openCreate(button.dataset.libraryCreate==="folder"?"folder":"document",{kind:"root",id:0}));
    document.querySelector("#library-create-close")!.addEventListener("click", () => creation.close());
    creation.addEventListener("cancel", event => {
      if (creation.querySelector('form:not([hidden]) button[type="submit"]:disabled')) event.preventDefault();
    });
    this.onCreate(createFolder, async (data, scope, parent) => {
      const result=await this.api<Folder>(`${this.path(scope.id)}/folders`, {
        name: String(data.get("name")), parentId: parent.kind==="folder"?parent.id:null, parentDocumentId:parent.kind==="document"?parent.id:null,
      });
      if (this.scope === scope && this.createParent === parent) {
        creation.close();
        await this.tree.created({kind:"folder",id:result.id},parent);
        await this.loadFolder(this.folder?.id??null);
      }
    });
    this.onCreate(createDocument, async (data, scope, parent) => {
      const navigation = this.navigation;
      const detail = await this.api<DocumentDetails>(`${this.path(scope.id)}/documents`, {
        title: String(data.get("title")), folderId: parent.kind==="folder"?parent.id:null, parentDocumentId:parent.kind==="document"?parent.id:null, mode: String(data.get("mode")),
      });
      if (this.scope !== scope || this.createParent !== parent || navigation !== this.navigation) return;
      creation.close();
      this.open(detail);
      await this.tree.created({kind:"document",id:detail.id},parent);
      await this.loadFolder(detail.folderId);
      title.focus();
    });
    overviewUp.addEventListener("click", () => { if(this.folder?.parentDocumentId)void this.selectDocument(this.folder.parentDocumentId,true);else void this.browse(this.folder?.parentId??null); });
    document.querySelector("#close-document")!.addEventListener("click", async () => {
      if (await this.canLeave()) {this.closeEditor();this.tree.select(this.folder?{kind:"folder",id:this.folder.id}:undefined);}
    });
    title.addEventListener("input", () => {
      const session = this.current?.collaboration;
      if (session) session.setTitle(title.value);
      else this.schedule();
    });
    title.addEventListener("blur", () => {
      const session = this.current?.collaboration;
      if (session) title.value = session.title;
    });
    recoverCollaboration.addEventListener("click", () => this.current?.collaboration?.recover());
    modeButton.addEventListener("click", () => void this.changeMode());
    documentActions.addEventListener("click", event => {
      if (event.target instanceof HTMLButtonElement) documentActions.open = false;
    });
    publishButton.addEventListener("click", () => void this.publish());
    this.richToolbar = mountRichToolbar(toolbar, () => this.current?.editor, {profile:"document", tableTools, actions:this.richActions()});
    copyChecklistButton.addEventListener("click", () => void this.copyActiveChecklist());
    imageInput.addEventListener("change", () => {
      const file = imageInput.files?.[0];
      imageInput.value = "";
      if (file) void this.addImage(file);
    });
    document.querySelector("#document-link-close")!.addEventListener("click", () => this.closeLinkPicker(true));
    linkPicker.addEventListener("keydown", event => {
      if (event.key !== "Escape") return;
      this.closeLinkPicker(true);
    });
    linkQuery.addEventListener("input", () => {
      const search = this.linkSearch;
      if (!search) return;
      const request = ++search.request;
      window.clearTimeout(search.timer);
      linkResults.replaceChildren();
      search.timer = window.setTimeout(() => void this.searchLinks(search, request), 200);
    });
    content.addEventListener("click", event => {
      if (!(event.target instanceof Element)) return;
      this.checklistElement = event.target.closest(checklistSelector) ?? undefined;
      this.syncStructureButtons();
      const anchor = event.target.closest("a[href]");
      const href = anchor?.getAttribute("href");
      if (!href || !internalDocumentHref.test(href)) return;
      if (this.current?.detail.canEdit && !event.ctrlKey && !event.metaKey) event.preventDefault();
    });
    window.addEventListener("beforeunload", event => {
      if (this.current && (this.current.changed !== this.current.saved || this.current.collaboration?.canLeave === false)) {
        event.preventDefault();
      }
    });
  }

  show(space: string, role: string, identity: string, accountId?:number) {
    if (this.scope?.id === space && this.scope.identity === identity && role && this.scope.writable === (role === "editor")) return;
    this.clear();
    if (!role) return;
    this.scope = { id: space, writable: role === "editor", identity };
    section.hidden = false;
    this.tree.setScope({space,writable:role==="editor",accountId});
    for (const button of createControls) button.hidden=role!=="editor";
    void this.loadFolder(null);
  }

  revokeAuthority() { this.current?.collaboration?.revokeAuthority(); }

  clear() {
    this.scope = undefined;this.pendingNavigation=undefined;this.loadingFolder=undefined;
    this.renamePending=undefined;
    this.folder = undefined;this.mountedFolder=undefined;
    this.closeEditor();
    this.tree.setScope(undefined);
    overviewDocuments.replaceChildren();
    overview.hidden = true;
    overviewEntries.replaceChildren();
    overviewLibrary.hidden = true;
    folderName.textContent = "";
    libraryStatus.textContent = "";
    if (creation.open) creation.close();
    for (const form of creation.querySelectorAll("form")) form.reset();
    for (const button of createControls) button.hidden = true;
    section.hidden = true;
  }

  async canLeave() {
    if (this.current?.publishing || this.current?.uploading || this.current?.transitioning || this.history.restoring) return false;
    if (this.current?.collaboration) return this.current.collaboration.finish();
    return this.flush();
  }

  location() { return { document: this.current?.detail.id, folder: this.folder?.id }; }

  async restoreFolder(id: number, current = () => true) { await this.browse(id,current); }

  async follow(id: number, mention?: MentionLocation, current = () => true) {
    await this.selectDocument(id, true, mention,current);
  }

  async refreshTaskLinks() {
    const doc = this.current;
    if (!this.tasksEnabled() || !doc?.detail.version) return;
    const request = ++this.taskLinksRequest;
    try {
      const tasks = await this.api<LinkedTask[]>(`${this.documentPath(doc)}/tasks`);
      if (doc !== this.current || request !== this.taskLinksRequest) return;
      documentTaskList.replaceChildren(...tasks.map(task => {
        const row = document.createElement("li");
        const button = document.createElement("button");
        button.type = "button";
        button.className = "button-quiet";
        emojiText(button,`${task.number} ${task.title} · ${task.status}`);
        if (task.archived) button.textContent += " · В архиве";
        button.addEventListener("click", () => this.showTask(task.id));
        row.append(button);
        return row;
      }));
      documentTasks.hidden = tasks.length === 0;
    } catch (error) {
      if (doc !== this.current || request !== this.taskLinksRequest) return;
      documentTasks.hidden = true;
      libraryStatus.textContent = describe(error, "Не удалось загрузить связанные задачи.");
    }
  }

  private path(space: string) { return `/api/spaces/${space}`; }

  private documentPath(doc: Editing) {
    return `${this.path(this.scope!.id)}/documents/${doc.detail.id}`;
  }

  async refreshTree() { await this.tree.refresh(); }

  async refreshMounted(signal:AbortSignal){
    const scope=this.scope,doc=this.current,navigation=this.navigation;if(!scope||signal.aborted||this.pendingNavigation!==undefined||this.loadingFolder!==undefined)return;
    if(doc){
      let detail:DocumentDetails;try{detail=await (!scope.writable&&!doc.detail.canEdit&&doc.detail.mode==="manual"?this.readDocumentPage<DocumentDetails>(this.documentPath(doc),signal):this.api<DocumentDetails>(this.documentPath(doc),undefined,"GET",signal));}catch(error){if(signal.aborted||scope!==this.scope||doc!==this.current||navigation!==this.navigation)return;throw error;}
      if(signal.aborted||scope!==this.scope||doc!==this.current||navigation!==this.navigation)return;
      if(detail.id!==doc.detail.id||typeof detail.canEdit!=="boolean")throw new Error("invalid-document-detail");
      if(detail.canEdit!==doc.detail.canEdit){if(!detail.canEdit)doc.collaboration?.revokeAuthority();this.open(detail,"Права доступа к документу изменились.");return;}
      // Do not recreate an open editor or overwrite local/yjs drafts. Its
      // existing collaboration/revision mechanisms own body updates.
      void this.refreshTaskLinks();
    }else await this.loadFolder(this.folder?.id??null,navigation,signal);
    if(!signal.aborted&&scope===this.scope&&navigation===this.navigation)await this.tree.refreshMounted(signal);
  }

  private openCreate(kind:"folder"|"document",parent:TreeRef) {
    if(!this.scope?.writable || creation.open)return;
    this.createParent=parent;
    const folder=kind==="folder";
    const createFolder=document.querySelector<HTMLFormElement>("#create-folder")!,createDocument=document.querySelector<HTMLFormElement>("#create-document")!;
    document.querySelector("#library-create-title")!.textContent=folder?"Новая папка":"Новый документ";
    createFolder.hidden=!folder;createDocument.hidden=folder;
    createFeedback.textContent="";creation.showModal();
    (folder?createFolder:createDocument).querySelector("input")!.focus();
  }

  private async renameDocumentFromTree(id:number) {
    if(this.current?.detail.id!==id){this.renamePending=id;await this.selectDocument(id,true);}
    if(this.current?.detail.id===id&&this.current.detail.canEdit){this.renamePending=undefined;title.focus();title.select();}
  }

  async createChildPage(editor:Editor) {
    const doc=this.current,scope=this.scope;
    if(!scope?.writable||!doc?.editor.isEditable||doc.editor!==editor||doc.uploading||doc.publishing)return;
    const {from,to}=editor.state.selection,snapshot=editor.state.doc;
    const childTitle=Array.from(snapshot.textBetween(from,to," ").trim()||"Новая страница").slice(0,100).join("");
    doc.uploading=true;editor.setEditable(false,false);publishButton.disabled=true;
    try {
      const child=await this.api<DocumentDetails>(`${this.path(scope.id)}/documents`,{title:childTitle,mode:"collaborative",parentDocumentId:doc.detail.id});
      if(this.scope!==scope||this.current!==doc)return;
      if(editor.state.doc.eq(snapshot)&&(doc.collaboration?.writable??true)){
        editor.setEditable(true,false);
        this.insertLink({doc,from,to,request:0},{spaceId:Number(scope.id),documentId:child.id,title:childTitle,space:""});
      }else status.textContent="Дочерняя страница создана. Текст изменился; добавьте ссылку вручную.";
      await this.tree.created({kind:"document",id:child.id},{kind:"document",id:doc.detail.id});
    }catch(error){if(this.current===doc)status.textContent=describe(error,"Не удалось создать дочернюю страницу.");}
    finally{if(this.current===doc){doc.uploading=false;editor.setEditable(doc.collaboration?.writable??true,false);publishButton.disabled=!doc.revision&&doc.changed===doc.saved;}}
  }

  private onCreate(
    form: HTMLFormElement,
    create: (data: FormData, scope: { id: string; writable: boolean }, parent: TreeRef) => Promise<void>,
  ) {
    const button = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
    const close = document.querySelector<HTMLButtonElement>("#library-create-close")!;
    form.addEventListener("submit", async event => {
      event.preventDefault();
      const scope = this.scope;
      const parent = this.createParent;
      if (!scope?.writable || button.disabled) return;
      button.disabled = close.disabled = true;
      createFeedback.textContent = "";
      const data = new FormData(form);
      try {
        if (await this.canLeave() && this.scope === scope && this.createParent === parent) {
          await create(data, scope, parent);
          form.reset();
        } else if (creation.open && this.scope === scope) {
          createFeedback.textContent = "Дождитесь сохранения текущего документа и попробуйте снова.";
        }
      } catch (error) {
        if (this.scope === scope && creation.open) createFeedback.textContent = describe(error, "Не удалось создать элемент.");
      } finally {
        button.disabled = close.disabled = false;
      }
    });
  }

  private async browse(folderId: number | null, current = () => true) {
    const scope = this.scope;
    const navigation = ++this.navigation;this.pendingNavigation=navigation;
    try{if (!current() || !await this.canLeave() || !current() || this.scope !== scope || this.navigation !== navigation) return;
    this.closeEditor();
    await this.loadFolder(folderId, navigation);
    if(current()&&this.scope===scope&&navigation===this.navigation)this.tree.select(folderId?{kind:"folder",id:folderId}:undefined);
    }finally{if(this.pendingNavigation===navigation)this.pendingNavigation=undefined;}
  }

  private async loadFolder(folderId: number | null, navigation = this.navigation, signal?:AbortSignal) {
    const scope = this.scope;
    if (!scope) return;
    const request = ++this.folderRequest;this.loadingFolder=request;
    try {
      const query = folderId ? `?folder=${folderId}` : "";
      const result = await this.readFolderPage<FolderContents>(`${this.path(scope.id)}/library${query}`,signal);
      if (signal?.aborted || scope !== this.scope || request !== this.folderRequest || navigation !== this.navigation) return;
      if(!validFolderContents(result,folderId))throw Error("invalid-library-folder");
      // Same current mounted folder only, after the actual bound, authorized
      // response. Explicit navigation/cold/account changes never reuse rows.
      const previous=this.mountedFolder,reuse=!!signal&&previous?.scope===scope&&previous.id===folderId&&previous.navigation===navigation;
      const priorLabel=this.folder?.name??"Папки и документы",nextLabel=result.folder?.name??"Папки и документы";
      this.folder = result.folder;
      if(folderName.textContent!=="Документы")folderName.textContent = "Документы";
      if(!reuse||priorLabel!==nextLabel)emojiText(overviewFolder,nextLabel);
      overviewUp.hidden = !result.folder;
      for (const button of createControls) button.hidden = !scope.writable;
      overviewEmpty.hidden = result.folders.length > 0 || result.documents.length > 0;
      const open=(item:LibraryEntry,quick=false)=>async()=>{
        if(quick)this.showDocuments();
        if(item.kind==="folder")await this.browse(item.id);else await this.selectDocument(item.id);
      };
      const create=(item:LibraryEntry,quick=false)=>{const row=entry(item.label,open(item,quick),item.kind==="document"?item.id:undefined);if(item.kind==="folder")row.querySelector("button")!.dataset.folderId=String(item.id);return row;};
      const update=(row:HTMLElement,item:LibraryEntry)=>emojiText(row.querySelector("button")!,item.label);
      reconcileLibraryList(overviewDocuments,folderEntries(result),reuse,item=>create(item),update);
      overview.hidden = false;
      reconcileLibraryList(overviewEntries,folderEntries(result,true),reuse,item=>create(item,true),update);
      this.mountedFolder={scope,id:folderId,navigation};
      overviewLibrary.hidden = overviewEntries.childElementCount === 0;
      highlightDocument(this.current?.detail.id);
      libraryStatus.textContent = "";
    } catch (error) {
      if (!signal?.aborted && scope === this.scope && request === this.folderRequest && navigation === this.navigation) {
        if(signal&&accessFailure(error))throw error;
        libraryStatus.textContent = describe(error, "Не удалось открыть папку.");
      }
    }finally{if(this.loadingFolder===request)this.loadingFolder=undefined;}
  }

  private async selectDocument(id: number, navigate = false, mention?: MentionLocation, current = () => true) {
    const scope = this.scope;
    const navigation = ++this.navigation;this.pendingNavigation=navigation;
    try {
      if (!current() || !scope || !await this.canLeave() || !current() || this.scope !== scope || navigation !== this.navigation) return;
      const path = `${this.path(scope.id)}/documents/${id}`;
            // Editable snapshots are used only for a detached explicit selection;
      // never for an existing editor (including a dirty or conflicting draft),
      // mounted refresh, or the published-only mention navigation.
      const detailRequest = scope.writable?(this.current||mention?this.api<DocumentDetails>(path):this.readDocumentPage<DocumentDetails>(path,undefined,true)):this.readDocumentPage<DocumentDetails>(path);
      const mentions = this.requestMentions(path);
      const detail = await detailRequest;
      if (!current() || scope !== this.scope || navigation !== this.navigation || !await this.canLeave()) return;
      if (!current() || scope !== this.scope || navigation !== this.navigation) return;
      if (navigate) await this.loadFolder(detail.folderId, navigation);
      if (!current() || scope !== this.scope || navigation !== this.navigation) return;
      if (mention && detail.published) {
        this.open({ ...detail, canEdit: false, draft: null }, "", mentions);
        this.highlightMention(detail, mention);
      } else {
        this.open(detail, "", mentions);
      }
    } catch (error) {
      if (current() && scope === this.scope && navigation === this.navigation) {
        libraryStatus.textContent = describe(error, "Не удалось открыть документ.");
      }
    }finally{if(this.pendingNavigation===navigation)this.pendingNavigation=undefined;}
  }

  private open(detail: DocumentDetails, notice = "", prefetched?: MentionsRequest) {
    this.closeEditor();
    const scope = this.scope!;
    const path = `${this.path(scope.id)}/documents/${detail.id}`;
    const mentions = detail.version ? prefetched ?? this.requestMentions(path) : undefined;
    if (detail.mode === "collaborative" && detail.canEdit) {
      const request = this.editorRequest;
      libraryStatus.textContent = "Подключаем совместный редактор…";
      void CollaborativeEditor.open(path, scope.identity, detail.generation).then(session => {
        if (this.scope !== scope || request !== this.editorRequest) {
          session.close();
          return;
        }
        try {
          this.mount(detail, path, session, notice, mentions);
        } catch (error) {
          session.close();
          throw error;
        }
      }).catch(async error => {
        if (this.scope !== scope || request !== this.editorRequest) return;
        if (error instanceof Error && error.message === "collaboration-reset") {
          try {
            const fresh = await this.api<DocumentDetails>(path);
            if (this.scope !== scope || request !== this.editorRequest) return;
            if (fresh.generation !== detail.generation || fresh.mode !== detail.mode) {
              this.open(fresh, "Общая версия или режим изменились.");
              return;
            }
          } catch {
            // The current version could also have become inaccessible.
          }
        }
        if (this.scope === scope && request === this.editorRequest) libraryStatus.textContent = "Не удалось подключить совместный редактор.";
      });
      return;
    }
    this.mount(detail, path, undefined, notice, mentions);
  }

  private richActions(): RichEditorActions {
    return {
      openLink:()=>this.openLinkPicker(), uploadImage:()=>imageInput.click(), pickEmoji:(editor,anchor)=>pickEditorEmoji(editor,this.api,anchor),
      mentionPerson:editor=>{ const {$from}=editor.state.selection; const previous=$from.parent.textBetween(0,$from.parentOffset,"\n","\uFFFC"); editor.chain().focus().insertContent(previous && !/[\s(\[{]$/.test(previous)?" @":"@").run(); },
      mentionTask:editor=>{if(!this.tasksEnabled())return;const {$from}=editor.state.selection;const previous=$from.parent.textBetween(0,$from.parentOffset,"\n","\uFFFC");editor.chain().focus().insertContent(previous&&!/[\s(\[{]$/.test(previous)?" #":"#").run();},
      createChildPage:editor=>this.createChildPage(editor),
    };
  }
  private mount(detail: DocumentDetails, path: string, session?: CollaborativeEditor, notice = "", mentions?: MentionsRequest) {
    const source = detail.draft ?? detail.published!;
    const extensions = editorExtensions(path, () => this.openLinkPicker(), Boolean(session), this.richActions());
    if (session) extensions.push(Collaboration.configure({ document: session.document, field: "default" }));
    const editor = new Editor({
      element: content,
      extensions,
      content: session ? undefined : source.body,
      editable: detail.canEdit && (session?.writable ?? true),
      enableContentCheck: true,
      editorProps: {
        attributes: { "aria-label": "Текст документа" },
        handlePaste: (_view, event) => {
          const image = Array.from(event.clipboardData?.files ?? []).find(file => file.type.startsWith("image/"));
          if (!image || !this.current?.editor.isEditable) return false;
          event.preventDefault();
          void this.addImage(image);
          return true;
        },
      },
      onUpdate: () => {
        this.closeLinkPicker();
        this.syncStructureButtons();
        if (!session) this.schedule();
      },
      onSelectionUpdate: () => this.syncStructureButtons(),
    });
    const active: Editing = {
      detail, editor, base: detail.draft?.baseVersion ?? detail.version,
      revision: detail.draft?.revision ?? 0, changed: 0, saved: 0, publishing: false, uploading: false,
      collaboration: session,
    };
    this.current = active;
    highlightDocument(detail.id);
    this.tree.select({kind:"document",id:detail.id});
    this.tree.updateTitle(detail.id,detail.published?.title??source.title,detail.version>0);
    const identity = this.scope!.identity;
    const retained = detail.retainedDrafts ?? [];
    this.recovery.setup(path, detail.canEdit ? [
      ...deviceRecoveryCopies(path, identity, detail.generation),
      ...retained.map((generation, index) => ({
        label: retained.length === 1 ? "Сохранённый личный черновик" : `Сохранённый личный черновик ${index + 1}`,
        load: () => this.api<Content>(`${path}/retained-drafts/${generation}`),
      })),
    ] : []);
    title.value = session?.title ?? source.title;
    title.disabled = !detail.canEdit;
    titleField.hidden = !detail.canEdit;
    emojiText(displayTitle,source.title);
    displayTitle.hidden = detail.canEdit;
    toolbar.hidden = !detail.canEdit;
    this.syncStructureButtons();
    publishButton.hidden = !detail.canEdit || detail.mode === "collaborative";
    publishButton.disabled = !detail.draft;
    modeButton.hidden = !detail.canEdit;
    modeButton.textContent = session ? "Перейти к ручной публикации" : "Включить совместное редактирование";
    transitionStatus.textContent = notice;
    active.waiting = detail.mode === "collaborative";
    this.syncTransitionButtons(active);
    this.history.showButton(detail.version > 0);
    version.textContent = detail.mode === "collaborative" ? `Совместный документ · версия ${detail.version}`
      : detail.version ? `Общая версия ${detail.version}` : "Первая публикация";
    status.textContent = detail.draft ? "Личный черновик сохранён." : "";
    libraryStatus.textContent = "";
    panel.hidden = false;
    if(this.renamePending===detail.id&&detail.canEdit){this.renamePending=undefined;title.focus();title.select();}else this.renamePending=undefined;
    if (window.matchMedia("(max-width: 720px)").matches) panel.scrollIntoView({ block: "start" });
    if (detail.version) {
      void this.loadMentions(active, path, mentions);
      void this.refreshTaskLinks();
    }
    if (active.waiting) void this.refreshPresence(active);
    session?.start(state => {
      if (this.current !== active) return;
      title.disabled = !state.writable || Boolean(active.transitioning);
      if (document.activeElement !== title) title.value = session.title;
      this.tree.updateTitle(detail.id,session.title,true);
      const editable = state.writable && !active.uploading && !active.transitioning;
      if (editor.isEditable !== editable) editor.setEditable(editable, false);
      version.textContent = `Совместный документ · версия ${session.version}`;
      if (!active.uploading) status.textContent = state.text;
      recoverCollaboration.hidden = !state.recover;
      this.syncStructureButtons();
      this.syncTransitionButtons(active);
      if (state.reload) void this.reloadDocument(active, "Общая версия или режим изменились. Сохранённые правки можно сравнить с текущим текстом.");
    });
  }

  private closeEditor() {
    this.editorRequest++;
    this.publicationReview.clear();
    this.history.clear();
    this.history.showButton(false);
    this.history.setBlocked(false);
    this.recovery.setup("", []);
    this.closeLinkPicker();
    highlightDocument();
    mentionsPanel.hidden = true;
    mentionList.replaceChildren();
    documentTasks.hidden = true;
    documentTaskList.replaceChildren();
    if (this.current) {
      window.clearTimeout(this.current.timer);
      window.clearTimeout(this.current.presenceTimer);
      this.current.editor.destroy();
      this.current.collaboration?.close();
      this.current = undefined;
    }
    content.replaceChildren();
    this.checklistElement = undefined;
    this.syncStructureButtons();
    title.value = "";
    displayTitle.textContent = "";
    status.textContent = "";
    recoverCollaboration.hidden = true;
    modeButton.hidden = true;
    documentActions.open = false;
    editors.hidden = true;
    transitionStatus.textContent = "";
    panel.hidden = true;
  }

  private syncTransitionButtons(doc: Editing) {
    modeButton.disabled = Boolean(doc.waiting || doc.transitioning || doc.collaboration?.writable === false);
    this.history.setBlocked(Boolean(doc.waiting));
  }

  private async refreshPresence(doc: Editing) {
    if (this.current !== doc || doc.detail.mode !== "collaborative" || doc.presenceLoading) return;
    window.clearTimeout(doc.presenceTimer);
    doc.presenceLoading = true;
    try {
      const client = doc.collaboration?.clientId;
      const query = client ? `?client=${client}` : "";
      const others = await this.api<{ email: string; waitUntil?: string;person?:PersonRef|null }[]>(`${this.documentPath(doc)}/editors${query}`);
      if (this.current !== doc) return;
      doc.waiting = Boolean(others.length);
      editors.replaceChildren();
      if(others.length)editors.append("Другие редакторы: ");
      others.forEach(({email,person,waitUntil},index)=>{
        if(index)editors.append(", ");
        const row=document.createElement("span");row.className="document-person-presence";
        const label=personLabel(person,email);
        row.append(personAvatar(person,label),waitUntil?`${label} (потеряна связь, ожидание до ${new Date(waitUntil).toLocaleTimeString("ru")})`:label);
        editors.append(row);
      });
      editors.hidden=!others.length;
    } catch {
      if (this.current !== doc) return;
      doc.waiting = true;
      editors.hidden = false;
      editors.textContent = "Проверяем, кто редактирует документ…";
    } finally {
      doc.presenceLoading = false;
      if (this.current === doc) {
        this.syncTransitionButtons(doc);
        doc.presenceTimer = window.setTimeout(() => void this.refreshPresence(doc), 2500);
      }
    }
  }

  private async reloadDocument(doc: Editing, notice: string) {
    if (this.current !== doc || doc.refreshing) return;
    doc.refreshing = true;
    try {
      const detail = await this.api<DocumentDetails>(this.documentPath(doc));
      if (this.current === doc) this.open(detail, notice);
      return true;
    } catch {
      if (this.current === doc) transitionStatus.textContent = "Не удалось обновить документ. Повторно откройте его, когда он будет доступен.";
    } finally {
      doc.refreshing = false;
    }
    return false;
  }

  private activeChecklist(editor: Editor) {
    if (editor.isEditable) {
      const { $from } = editor.state.selection;
      for (let depth = $from.depth; depth > 0; depth--) {
        if ($from.node(depth).type.name !== "taskList") continue;
        const element = editor.view.nodeDOM($from.before(depth));
        if (element instanceof Element) return element;
      }
    }
    if (this.checklistElement && content.contains(this.checklistElement)) return this.checklistElement;
    const lists = Array.from(content.querySelectorAll(checklistSelector))
      .filter(list => !list.parentElement?.closest(checklistSelector));
    return lists.length === 1 ? lists[0] : undefined;
  }

  private syncStructureButtons() {
    const editor = this.current?.editor;
    this.richToolbar?.refresh();
    tableTools.hidden = !editor?.isEditable || !editor.isActive("table");
    copyChecklistButton.hidden = !editor || !this.activeChecklist(editor);
  }

  private async copyActiveChecklist() {
    const doc = this.current;
    if (!doc) return;
    const element = this.activeChecklist(doc.editor);
    if (!element) return;
    try {
      if (await copyChecklist(doc.editor, element) && this.current === doc) status.textContent = "Чек-лист скопирован.";
    } catch {
      if (this.current === doc) status.textContent = "Буфер обмена недоступен. Выделите и скопируйте чек-лист вручную.";
    }
  }

  private openLinkPicker() {
    const doc = this.current;
    if (!doc?.editor.isEditable) return;
    const { from, to, $from, $to } = doc.editor.state.selection;
    if (!$to.parent.inlineContent || $to.parent.type.spec.code) return;
    this.closeLinkPicker();
    const search = { doc, from: $from.sameParent($to) ? from : to, to, request: 0 };
    this.linkSearch = search;
    linkQuery.value = "";
    linkPicker.hidden = false;
    linkQuery.focus();
    void this.searchLinks(search, 0);
  }

  private closeLinkPicker(focus = false) {
    if (!this.linkSearch) return;
    const search = this.linkSearch;
    this.linkSearch = undefined;
    window.clearTimeout(search.timer);
    linkPicker.hidden = true;
    linkResults.replaceChildren();
    linkStatus.textContent = "";
    if (focus && !search.doc.editor.isDestroyed) search.doc.editor.view.focus();
  }

  private async searchLinks(search: LinkSearch, request: number) {
    if (this.linkSearch !== search || search.request !== request) return;
    const query = linkQuery.value.trim();
    const external = externalMediaURL(query);
    if (external) {
      // Do not send an external URL (possibly containing a private query) to
      // search/metadata services. The link can be inserted directly as data.
      linkResults.replaceChildren(entry("Вставить ссылку · " + new URL(external).hostname, async () => {
        if (this.linkSearch !== search || this.current !== search.doc || search.request !== request) return;
        this.closeLinkPicker();
        insertExternalMediaLink(search.doc.editor, query, search);
      }));
      linkStatus.textContent = "После вставки можно выбрать вид ссылки, не загружая внешний сайт.";
      return;
    }
    if (query.length > 100 || /^[a-z][a-z0-9+.-]*:/i.test(query)) {
      linkResults.replaceChildren();linkStatus.textContent = "Введите корректный HTTP(S)-адрес или название документа до 100 символов.";
      return;
    }
    linkStatus.textContent = "Поиск…";
    try {
      const results = await this.api<LinkTarget[]>(`/api/document-link-targets?q=${encodeURIComponent(linkQuery.value)}`);
      if (this.linkSearch !== search || search.request !== request) return;
      linkResults.replaceChildren(...results.map(target => entry(`${target.title} · ${target.space}`, async () => {
        if (this.linkSearch === search && this.current === search.doc) this.insertLink(search, target);
      })));
      linkStatus.textContent = results.length ? "" : "Документы не найдены.";
    } catch (error) {
      if (this.linkSearch === search && search.request === request) {
        linkStatus.textContent = describe(error, "Не удалось найти документы.");
      }
    }
  }

  private insertLink(search: LinkSearch, target: LinkTarget) {
    const { editor } = search.doc;
    const href = documentHref(target);
    this.closeLinkPicker();
    const commands = editor.chain();
    if (search.from !== search.to) {
      commands.setTextSelection({ from: search.from, to: search.to }).setLink({ href }).setTextSelection(search.to);
    } else {
      commands.insertContentAt(search.to, {
        type: "text", text: target.title, marks: [{ type: "link", attrs: { href } }],
      });
    }
    commands.command(({ tr, state }) => {
      tr.removeStoredMark(state.schema.marks.link);
      return true;
    }).run();
    editor.view.focus();
  }

  private async addImage(file: File) {
    const doc = this.current;
    if (!doc?.editor.isEditable || doc.uploading || doc.publishing) return;
    if (file.size > 10 * 1024 * 1024) {
      status.textContent = "Выберите скриншот размером до 10 МБ.";
      return;
    }
    this.closeLinkPicker();
    doc.uploading = true;
    doc.editor.setEditable(false, false);
    publishButton.disabled = true;
    status.textContent = "Загружаем скриншот…";
    try {
      const result = await uploadDocumentImage(this.documentPath(doc), file);
      if (this.current !== doc) return;
      if (doc.collaboration?.writable ?? true) {
        doc.editor.setEditable(true, false);
        doc.editor.chain().focus().setImage({ src: result.src, alt: "Скриншот" }).run();
      }
    } catch (error) {
      if (this.current === doc) status.textContent = describe(error, "Не удалось загрузить скриншот.");
    } finally {
      if (this.current === doc) {
        doc.uploading = false;
        doc.editor.setEditable(doc.collaboration?.writable ?? true, false);
        publishButton.disabled = !doc.revision && doc.changed === doc.saved;
      }
    }
  }

  private requestMentions(path: string): MentionsRequest {
    // Settle even if navigation changes before the editor mounts.
    return this.api<Mention[]>(`${path}/mentions`).catch((error: unknown) =>
      error instanceof Error ? error : new Error("mentions"));
  }

  private async loadMentions(doc: Editing, path: string, pending?: MentionsRequest) {
    try {
      const mentions = await (pending ?? this.requestMentions(path));
      if (mentions instanceof Error) throw mentions;
      if (this.current !== doc) return;
      mentionList.replaceChildren(...mentions.map(mention => {
        const row = document.createElement("li");
        const anchor = document.createElement("a");
        anchor.href = documentHref(mention, mention);
        emojiText(anchor,mention.title);
        const quote = document.createElement("div");
        quote.textContent = mention.quote;
        row.append(anchor, quote);
        return row;
      }));
      mentionsPanel.hidden = mentions.length === 0;
    } catch (error) {
      if (this.current === doc) libraryStatus.textContent = describe(error, "Не удалось загрузить упоминания.");
    }
  }

  private highlightMention(detail: DocumentDetails, mention: MentionLocation) {
    const sameRevision = !mention.syncRevision || detail.syncRevision === mention.syncRevision;
    const anchor = detail.version === mention.version && sameRevision ? content.querySelectorAll("a[href]")[mention.position] : undefined;
    if (!anchor) {
      status.textContent = "Упоминание изменилось. Открыта текущая версия документа.";
      return;
    }
    anchor.setAttribute("data-highlighted-mention", "");
    requestAnimationFrame(() => anchor.scrollIntoView({ block: "center" }));
  }

  private schedule() {
    const doc = this.current;
    if (!doc || !doc.detail.canEdit || doc.publishing) return;
    this.publicationReview.clear();
    doc.changed++;
    publishButton.disabled = false;
    status.textContent = "Сохраняем личный черновик…";
    window.clearTimeout(doc.timer);
    doc.timer = window.setTimeout(() => void this.flush(), 700);
  }

  private async flush(): Promise<boolean> {
    const doc = this.current;
    if (!doc || doc.changed === doc.saved) return true;
    if (doc.saving) {
      if (!await doc.saving) return false;
      return this.current !== doc || this.flush();
    }
    window.clearTimeout(doc.timer);
    const name = title.value.trim();
    if (!name) {
      status.textContent = "Укажите название, чтобы сохранить черновик.";
      return false;
    }
    const change = doc.changed;
    const saving = this.api<{ revision: number }>(`${this.documentPath(doc)}/draft`, {
      title: name, body: doc.editor.getJSON(), generation: doc.detail.generation, baseVersion: doc.base, revision: doc.revision,
    }, "PUT").then(result => {
      doc.revision = result.revision;
      doc.saved = change;
      if (this.current === doc && doc.changed === doc.saved) {status.textContent = "Личный черновик сохранён.";if(!doc.detail.version)this.tree.updateTitle(doc.detail.id,name,false);}
      return true;
    }).catch(async error => {
      if (this.current !== doc) return false;
      if (error instanceof Error && error.message === "collaboration-reset") {
        const recoverable = keepManualCopy(this.documentPath(doc), this.scope!.identity, doc.detail.generation,
          { title: title.value.trim() || name, body: doc.editor.getJSON() });
        if (recoverable) {
          await this.reloadDocument(doc, "Режим изменился. Личные правки сохранены на устройстве и доступны для сравнения.");
          return false;
        }
      }
      status.textContent = describe(error, "Черновик пока в этой вкладке. Нажмите «Сохранить», чтобы повторить.");
      return false;
    });
    doc.saving = saving;
    const success = await saving;
    doc.saving = undefined;
    return success && (this.current !== doc || this.flush());
  }

  private async publish(choices?: PublicationChoices) {
    const doc = this.current;
    if (!doc?.detail.canEdit || doc.collaboration || doc.publishing || doc.uploading || doc.transitioning || this.history.restoring) return;
    this.closeLinkPicker();
    doc.publishing = true;
    publishButton.disabled = true;
    title.disabled = true;
    doc.editor.setEditable(false, false);
    try {
      if (!await this.flush()) return;
      const result = await this.api<DocumentDetails>(`${this.documentPath(doc)}/publish`, {
        generation: doc.detail.generation, baseVersion: doc.base, revision: doc.revision, ...choices,
      });
      if (this.current !== doc) return;
      this.open(result);
      status.textContent = result.merged ? "Правки объединены. Документ опубликован." : "Документ опубликован.";
      await this.loadFolder(this.folder?.id ?? null);
      await this.refreshTree();
    } catch (error) {
      if (this.current !== doc) return;
      if (error instanceof Error && error.message === "collaboration-reset") {
        await this.reloadDocument(doc, "Режим изменился. Сохранённый личный черновик доступен для сравнения.");
        return;
      }
      if (this.publicationReview.show(error, doc.editor)) {
        status.textContent = "Выберите вариант для каждого пересекающегося фрагмента.";
      } else {
        if (choices && error instanceof Error && ["publish-review-changed", "draft-conflict"].includes(error.message)) {
          this.publicationReview.clear();
        }
        status.textContent = describe(error, "Не удалось опубликовать документ.");
      }
    } finally {
      if (this.current === doc) {
        doc.publishing = false;
        title.disabled = false;
        doc.editor.setEditable(true, false);
        publishButton.disabled = this.publicationReview.active;
      }
    }
  }

  private async applyRestoration(restore: () => Promise<DocumentDetails>, source: number) {
    const doc = this.current;
    if (!doc || doc.publishing || doc.uploading || doc.transitioning || doc.waiting) return false;
    this.setTransition(doc, true);
    try {
      const saved = doc.collaboration ? await doc.collaboration.freeze() : await this.flush();
      if (!saved || this.current !== doc) return false;
      const detail = await restore();
      if (this.current !== doc) return false;
      this.open(detail, `Версия ${source} восстановлена как версия ${detail.version}.${detail.draft ? " Личный черновик сохранён." : ""}`);
      await this.loadFolder(this.folder?.id ?? null);
      await this.refreshTree();
      return true;
    } finally {
      if (this.current === doc) {
        this.setTransition(doc, false);
        void this.refreshPresence(doc);
      }
    }
  }

  private async changeMode() {
    const doc = this.current;
    if (!doc?.detail.canEdit || doc.publishing || doc.uploading || doc.transitioning || doc.waiting || this.history.restoring) return;
    const session = doc.collaboration;
    this.setTransition(doc, true);
    transitionStatus.textContent = "";
    try {
      const saved = session ? await session.freeze() : await this.flush();
      if (this.current !== doc) return;
      if (!saved) {
        transitionStatus.textContent = "Дождитесь сохранения правок перед сменой режима.";
        return;
      }
      const question = session ? "Перейти к ручной публикации с последней общей версией?"
        : doc.revision ? "Сохранить личный черновик как общую версию и включить совместное редактирование?"
        : "Включить совместное редактирование с текущей общей версией?";
      if (!window.confirm(question)) return;
      const detail = await this.api<DocumentDetails>(`${this.documentPath(doc)}/mode`, {
        mode: session ? "manual" : "collaborative", client: session?.clientId,
        expectedVersion: session?.version ?? doc.detail.version, expectedGeneration: doc.detail.generation,
        expectedRevision: session?.revision ?? 0, expectedDraftRevision: doc.revision,
      });
      if (this.current !== doc) return;
      this.open(detail, session ? "Включена ручная публикация." : "Совместное редактирование включено.");
      await this.loadFolder(this.folder?.id ?? null);
      await this.refreshTree();
    } catch (error) {
      if (this.current !== doc) return;
      if (error instanceof Error && error.message === "document-changed") {
        await this.reloadDocument(doc, "Текст изменился. Проверьте актуальную версию перед сменой режима.");
        return;
      }
      transitionStatus.textContent = error instanceof Error && error.message === "publish-conflict"
        ? "Разрешите пересечения через «Сохранить» и повторите смену режима."
        : describe(error, "Не удалось сменить режим документа.");
      void this.refreshPresence(doc);
    } finally {
      if (this.current === doc) this.setTransition(doc, false);
    }
  }

  private setTransition(doc: Editing, transitioning: boolean) {
    doc.transitioning = transitioning;
    if (transitioning) this.closeLinkPicker();
    else doc.collaboration?.resume();
    const editable = !transitioning && doc.detail.canEdit && (doc.collaboration?.writable ?? true);
    title.disabled = !editable;
    doc.editor.setEditable(editable, false);
    publishButton.disabled = transitioning || this.publicationReview.active || (!doc.revision && doc.changed === doc.saved);
    this.syncStructureButtons();
    this.syncTransitionButtons(doc);
  }
}

function highlightDocument(id?: number) {
  for (const row of documents.querySelectorAll<HTMLButtonElement>("[data-document-id]")) {
    if (row.dataset.documentId === String(id)) row.setAttribute("aria-current", "page");
    else row.removeAttribute("aria-current");
  }
}

function entry(label: string, open: () => Promise<void>, documentId?: number) {
  const row = document.createElement("li");
  const button = document.createElement("button");
  button.type = "button";
  emojiText(button,label);
  if (documentId !== undefined) button.dataset.documentId = String(documentId);
  button.addEventListener("click", () => void open());
  row.append(button);
  return row;
}

function describe(error: unknown, fallback: string) {
  const messages: Record<string, string> = {
    "library-access": "Папка или документ недоступны.",
    "library-read-only": "Для сохранения нужна роль «Редактор».",
    "folder-exists": "В этом разделе уже есть папка с таким названием.",
    "folder-name": "Укажите название папки до 100 символов.",
    "document-title": "Укажите название документа до 100 символов.",
    "document-content": "Проверьте размер и структуру документа. Правки пока в этой вкладке.",
    "draft-conflict": "Черновик изменился в другой вкладке. Откройте сохранённый черновик отдельно и перенесите нужные правки.",
    "publish-conflict": "Общая версия изменилась. Ваш личный черновик сохранён.",
    "publish-review-changed": "Общая версия снова изменилась. Нажмите «Сохранить», чтобы повторить сравнение.",
    "publish-choices": "Выберите вариант для каждого фрагмента после нового сравнения.",
    "document-link": "Одна из страниц по ссылке недоступна. Проверьте ссылки перед сохранением.",
    "document-image": "Один из скриншотов недоступен в этом документе.",
    "document-image-size": "Выберите скриншот размером до 10 МБ.",
    "document-image-type": "Используйте PNG или JPEG с допустимыми размерами.",
    "document-person-mention": "Упомянутый пользователь недоступен в этом пространстве или относится к другому серверу. Проверьте упоминание перед сохранением.",
    "document-rich-client-update": "Обновите страницу приложения перед редактированием нового форматирования.",
    "document-media-client-update": "Обновите страницу приложения перед редактированием внешних ссылок.",
    "document-person-client-update": "Обновите страницу приложения перед редактированием упоминаний людей.",
    "document-references": "В документе слишком много ссылок и скриншотов.",
    "document-mode": "Выберите режим документа.",
    "collaboration-active-editors": "Дождитесь завершения сеансов остальных редакторов.",
    "collaboration-reset": "Режим изменился. Скопируйте правки из этой вкладки перед повторным открытием документа.",
  };
  return error instanceof Error ? messages[error.message] ?? fallback : fallback;
}
