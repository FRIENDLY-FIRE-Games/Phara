import {androidPersonalPagePort,readAndroidPersonalPage} from "./android-personal-page-cache.js";
import {parsePresenceReviewCapabilities} from "./presence-composition-review.js";
import {createPresenceChromeReview} from "./presence-chrome-review.js";
import {createWorkspaceAlertChrome} from "./workspace-alert-chrome.js";
import {createPresenceAdminReview} from "./presence-admin-review.js";
import {setupNativeTabWidthSettings} from "./native-tab-width-settings.js";
import {setupAdminDiagnostics} from "./admin-diagnostics.js";
import {setupAdminUsers} from "./admin-users.js";
import {setupAdminAudit} from "./admin-audit.js";
import {setupPersonalCLIConnections} from "./personal-cli-connections.js";
import {setupVoicePreferencesSettings} from "./voice-preferences-settings.js";
import {accountView,hasMessengerReturn,writeAccountRoute,messengerReturnRoute,finishAccountSession} from "./account-chrome.js";
import { setupProfileIdentity } from "./profile-identity.js";
import {makeProfileDetailsDraftAPI,verifiedProfileDetailsScope} from "./profile-details-draft-api.js";
import {mountProfileDetailsDraft} from "./profile-details-draft.js";
import {installLiveAccountPanels} from "./live-account-panels.js";
import {setupDeviceShortcutSettings} from "./device-shortcut-settings.js";
import {mountLiveAccountOverlay} from "./live-account-overlay.js";
import type { AccountProfile } from "./person.js";
import {workspaceRefreshFence,refreshAuthorizedWorkspace,sameWorkspaceAuthority,accessFailure,spaceSelectionView,sessionRevalidationQueue,changedVerifiedAccount,type WorkspaceAuthority} from "./workspace-refresh.js";
import { workspaceSession, workspaceViewMemory, rememberedSpaceView, type WorkspaceLocation } from "./workspace-session.js";
import { Library } from "./library.js";
import { documentLocation, spaceLocation, type DocumentLocation } from "./document-media.js";
import { setupDocumentSearch } from "./document-search.js";
import { setupCLIAccess } from "./cli-access.js";
import {setupPersonalCLIApproval} from "./personal-cli-approval.js";
import { setupAudit } from "./audit.js";
import { setupWorkspaceView, type View } from "./workspace-view.js";
import {mountWorkspaceBoardRead,completeBoardReadBundle} from "./visual-board/workspace-board-read.js";
import {currentBoardModuleScope,boardRequestInView} from "./workspace-board-gate.js";
import {BoardFailure,type Scope} from "./visual-board/structural-client.js";
import {isLiveAdmissionBusy} from "./visual-board/live-client.js";
import { launcherRequested, consoleRequested, calendarRequested, consoleRoute, serverConsoleAllowed, messengerRoute, setupServiceLauncher, writeServiceRoute } from "./service-launcher.js";
import { mountCalendarView } from "./calendar-view.js";
import { setupMenus } from "./menu.js";
import { setupOfflineCalendar } from "./calendar-offline.js";
import { setupSpaceNavigation, type SpaceRole, type SpaceSummary as Space } from "./space-navigation.js";
import { setupTaskView } from "./tasks.js";
import {androidTaskPagePort,readAndroidTaskPage,readAndroidTaskDetail} from "./android-task-page-cache.js";
import {androidLibraryPagePort,readAndroidLibraryPage} from "./android-library-page-cache.js";
import {createTaskPageCache,createFolderPageCache,createDocumentPageCache,createEditableDocumentPageCache,createDocumentVersionCache,createTaskDetailCache,assertEmptyScoped304,taskDetailPageRoute,versionPageRoute,taskPageRoute,folderPageRoute,documentPageRoute,type ScopedPageExchange} from "./task-page-cache.js";
import { setupTaskNotifications } from "./task-notifications.js";
import {setupWorkspaceQuietControl} from "./workspace-quiet-control.js";
import {setupVirginEpochOperator} from "./quiet-virgin-epoch-operator.js";
import {setupWorkspaceInboxPreference} from "./workspace-inbox-preference.js";
import {setupNotificationBadgePreference} from "./notification-badge-preference.js";
import {setupCallDeviceSettings} from "./call-device-settings.js";
import {setupChatPreferences} from "./chat-preferences-settings.js";
import { setupClientUpdates } from "./client-updates.js";
import { setupSettingsPages } from "./settings-pages.js";
import {setupPanelLayoutReset} from "./panel-layout-reset.js";
import {setupNavigationCacheSettings} from "./navigation-cache-settings.js";
import {setupCurrentSessionSettings} from "./current-session-settings.js";
import { setupSidebarLayout } from "./sidebar-layout.js";
import { setupNativeShell } from "./native-shell.js";
import { accountLink } from "./account-link.js";
import { nativeWorkspaceLink } from "./native-workspace-link.js";
import {createRankClient} from "./rank-client.js";
import { bindNativeAccount, nativeSessionHeaders } from "./native-session.js";

const readiness = document.querySelector<HTMLElement>("#status")!;
const bootShell = document.querySelector<HTMLElement>("#boot-shell")!;
const bootRetry = document.querySelector<HTMLElement>("#boot-retry")!;
let confirmedAccount: number | undefined;
let profileDetailsScope: string | undefined;
let notificationServerScope: string | undefined;
let visualBoardReadEnabled=false,visualBoardCommentsEnabled=false,visualBoardLiveEnabled=false,visualBoardRootCreateEnabled=false,visualBoardRootLabelEnabled=false,visualBoardRootDeleteEnabled=false,visualBoardConnectorCreateEnabled=false,visualBoardConnectorMutationEnabled=false,visualBoardConnectorReanchorEnabled=false,visualBoardChildCreateEnabled=false,visualBoardLeafReparentEnabled=false,visualBoardLeafGroupEnabled=false,visualBoardLeafUngroupEnabled=false,visualBoardLeafInverseEnabled=false,visualBoardHistoryEnabled=false;
let verifiedSession = false, verifiedAdmin = false;
let restoringWorkspace = false;
let sessionEpoch = 0;
const taskPageCache=createTaskPageCache(),folderPageCache=createFolderPageCache(),documentPageCache=createDocumentPageCache(),editableDocumentPageCache=createEditableDocumentPageCache(),documentVersionCache=createDocumentVersionCache(),taskDetailCache=createTaskDetailCache();
const ranks=createRankClient(()=>verifiedSession&&confirmedAccount?{account:confirmedAccount,epoch:sessionEpoch}:undefined,()=>invalidateBoundSession());
let booting = false;
let bootRetryTimer = 0;
const offlineCalendar = setupOfflineCalendar(() => void start());
const message = document.querySelector<HTMLElement>("#auth-message")!;
const login = document.querySelector<HTMLFormElement>("#login")!;
const nativeAccountLink = document.querySelector<HTMLFormElement>("#native-account-link")!;
const registration = document.querySelector<HTMLFormElement>("#registration")!;
const totp = document.querySelector<HTMLFormElement>("#totp")!;
const activation = document.querySelector<HTMLFormElement>("#activation")!;
const account = document.querySelector<HTMLElement>("#account")!;
const presenceChrome=createPresenceChromeReview(account),presenceAdmin=createPresenceAdminReview();let currentPresenceReview:unknown;
const workspaceAlerts=createWorkspaceAlertChrome(account,presenceChrome,()=>verifiedSession&&confirmedAccount&&notificationServerScope&&!account.hidden&&currentPresenceReview?{accountId:confirmedAccount,serverScope:notificationServerScope,epoch:sessionEpoch}:undefined);
const accountPanels=installLiveAccountPanels();
const logout = document.querySelector<HTMLButtonElement>("#logout")!;
const switchAccount = document.querySelector<HTMLButtonElement>("#switch-account")!;
const domains = document.querySelector<HTMLFormElement>("#registration-domains")!;
const domainsInput = domains.querySelector<HTMLTextAreaElement>("textarea")!;
const sessionSettings = document.querySelector<HTMLFormElement>("#session-settings")!;
const rememberDays = sessionSettings.querySelector<HTMLInputElement>("input[name=rememberDays]")!;
const passwordPolicySettings = document.querySelector<HTMLFormElement>("#password-policy-settings")!;
const passwordMinimum = passwordPolicySettings.querySelector<HTMLInputElement>("input[name=minimumLength]")!;
const passwordPolicySubmit = passwordPolicySettings.querySelector<HTMLButtonElement>("button[type=submit]")!;
const passwordPolicyWarning = document.querySelector<HTMLElement>("#password-policy-warning")!;
const passwordPolicyStatus = document.querySelector<HTMLElement>("#password-policy-status")!;
const invite = document.querySelector<HTMLFormElement>("#invite")!;
const openRegistration = document.querySelector<HTMLButtonElement>("#open-registration")!;
const resetRequest = document.querySelector<HTMLFormElement>("#password-reset-request")!;
const passwordRecovery = document.querySelector<HTMLFormElement>("#password-recovery")!;
const totpRecovery = document.querySelector<HTMLFormElement>("#totp-recovery")!;
const recoveryEnrollment = document.querySelector<HTMLElement>("#recovery-totp-enrollment")!;
const recoverySecret = document.querySelector<HTMLElement>("#recovery-secret")!;
const recoveryPassword = totpRecovery.querySelector<HTMLInputElement>("input[name=password]")!;
const recoveryCode = totpRecovery.querySelector<HTMLInputElement>("input[name=code]")!;
const recoverySubmit = totpRecovery.querySelector<HTMLButtonElement>("button[type=submit]")!;
const createTeam = document.querySelector<HTMLFormElement>("#create-team")!;
const emptyTeams = document.querySelector<HTMLElement>("#empty-teams")!;
const teamPicker = document.querySelector<HTMLElement>("#team-picker")!;
const teamSelect = document.querySelector<HTMLSelectElement>("#team-select")!;
const teamRoster = document.querySelector<HTMLElement>("#team-roster")!;
const teamMembers = document.querySelector<HTMLElement>("#team-members")!;
const emptyTeamRoster = document.querySelector<HTMLElement>("#empty-team-roster")!;
const addTeamMember = document.querySelector<HTMLFormElement>("#add-team-member")!;
const createSpace = document.querySelector<HTMLFormElement>("#create-space")!;
const spaceSelect = document.querySelector<HTMLSelectElement>("#space-select")!;
const spaceAccess = document.querySelector<HTMLElement>("#space-access")!;
const spaceSettings = document.querySelector<HTMLElement>("#space-settings")!;
const spaceOwner = document.querySelector<HTMLElement>("#space-owner")!;
const spaceTimeZone = document.querySelector<HTMLFormElement>("#space-time-zone")!;
const spaceTimeZoneInput = spaceTimeZone.querySelector<HTMLInputElement>("input")!;
const timeZoneOptions = document.querySelector<HTMLDataListElement>("#space-time-zones")!;
const timeZones = new Set(["UTC", ...(Intl.supportedValuesOf?.("timeZone") ?? [])]);
timeZoneOptions.replaceChildren(...Array.from(timeZones, zone => new Option(zone, zone)));
const spaceDomains = document.querySelector<HTMLFormElement>("#space-domains")!;
const spaceDomainInput = spaceDomains.querySelector<HTMLTextAreaElement>("textarea")!;
const spaceTeam = document.querySelector<HTMLFormElement>("#space-team")!;
const spaceTeamSelect = spaceTeam.querySelector<HTMLSelectElement>("select[name=team]")!;
const spaceRoleSelect = spaceTeam.querySelector<HTMLSelectElement>("select[name=role]")!;
const spaceOwnerChange = document.querySelector<HTMLFormElement>("#space-owner-change")!;
const spaceOwnerTOTP = document.querySelector<HTMLFormElement>("#space-owner-totp")!;
type SpaceDetail = Space & { timeZone: string; settings?: SpaceSettings };
type SpaceSettings = { ownerEmail: string; domains: string[]; teams: { id: number; name: string; role: SpaceRole }[] };
type SpaceView = { admin: boolean; email: string; accountId?:number; request: number; selected?: string; loaded?: string; role?: SpaceRole; detail?: SpaceDetail; settings?: SpaceSettings; spaces?: Space[] };
let spaceView: SpaceView | undefined;
let navigationSelection = 0;
const mountedRefresh=workspaceRefreshFence();
const spaceViewMemory=workspaceViewMemory();
let displayedSpaceView:{authority:WorkspaceAuthority;view:View}|undefined;
let pendingSpaceDocumentRestore:WorkspaceAuthority|undefined;
let tasksEnabled = false;
const roleLabels = { "": "Без доступа", reader: "Читатель", editor: "Редактор" };
type Team = { id: number; name: string; canManage: boolean };
type Member = { id: number; email: string; leader: boolean };
type TeamView = { admin: boolean; teams: Team[]; rosterRequest: number };
let teamView: TeamView | undefined;
let activationToken = new URLSearchParams(location.hash.slice(1)).get("activate") ?? "";
let activationRequiresTOTP = false;
let recoveryToken = "";

function clearRecovery() {
  recoveryToken = "";
  resetRequest.reset();
  passwordRecovery.reset();
  totpRecovery.reset();
  recoveryPassword.readOnly = false;
  recoveryCode.required = false;
  recoveryEnrollment.hidden = true;
  recoverySecret.textContent = "";
  recoverySubmit.textContent = "Подтвердить пароль";
}

function show(view: HTMLElement) {
  bootShell.hidden = true;
  bootRetry.hidden = true;
  window.clearTimeout(bootRetryTimer);
  offlineCalendar.close();
  nativeShell.setSignedIn(view === account, confirmedAccount);
  if(view===account&&verifiedSession)nativeTabWidth.show(confirmedAccount);else nativeTabWidth.clear();
  clientUpdates.setAccount(view === account ? confirmedAccount : undefined);
  taskNotifications.setSignedIn(view === account);
  if (view !== account) {
virginEpochOperator.clear();quietControl.clear();workspaceAlerts.clear();presenceChrome.clear();presenceAdmin.clear();currentPresenceReview=undefined;
    sessionEpoch++;ranks.clear();taskPageCache.clear();folderPageCache.clear();documentPageCache.clear();editableDocumentPageCache.clear();documentVersionCache.clear();taskDetailCache.clear();
    spaceViewMemory.clear();displayedSpaceView=undefined;pendingSpaceDocumentRestore=undefined;
    mountedRefresh.cancel();
    cancelSessionChecks();
    confirmedAccount = undefined; profileDetailsScope = undefined;notificationServerScope=undefined; visualBoardReadEnabled=visualBoardCommentsEnabled=visualBoardLiveEnabled=visualBoardRootCreateEnabled=visualBoardRootLabelEnabled=visualBoardRootDeleteEnabled=visualBoardConnectorCreateEnabled=visualBoardConnectorMutationEnabled=visualBoardConnectorReanchorEnabled=visualBoardChildCreateEnabled=visualBoardLeafReparentEnabled=visualBoardLeafGroupEnabled=visualBoardLeafUngroupEnabled=visualBoardLeafInverseEnabled=visualBoardHistoryEnabled=false; boardRead.clear();
    verifiedSession = false; workspace.setBoardAvailable(false); verifiedAdmin = false;
    serviceLauncher.clear();
    calendar.clear();
    restoringWorkspace = false;
    for (const dialog of account.querySelectorAll<HTMLDialogElement>("dialog[open]")) dialog.close();
    liveSettings.clear();currentSessionSettings.clear();
    settingsPages.clear();
    shortcutSettings.clear();voicePreferences.clear();inboxPreference.clear();badgePreference.clear();personalCLI.clear();chatPreferences.clear();
    profileIdentity.clear();profileDetails.clear();
    sidebarLayout.clear();panelLayoutReset.clear();navigationCacheSettings.clear();
    workspace.identity("");workspace.space();
    workspace.setAdmin(false);
    spaceNavigation.clear();
    navigationSelection++;
    library.clear();library.setRankTransport();
    tasks.setRankClient();
    tasks.showAccount();
    tasks.setSpace();
    clearDocumentSearch();
    cliApproval.clear();cliAccess.clearAccount();
    serverAudit.clear();adminUsers.clear();adminDiagnostics.clear();
    spaceAudit.clear();
    teamView = undefined;
    spaceView = undefined;
    teamMembers.replaceChildren(); teamSelect.replaceChildren(); spaceSelect.replaceChildren();
    spaceOwner.textContent = ""; spaceDomainInput.value = "";spaceTimeZoneInput.value=""; spaceTeamSelect.replaceChildren();spaceRoleSelect.value="";spaceOwnerChange.reset();spaceOwnerTOTP.reset();
    spaceAccess.textContent="";spaceAccess.hidden = true; spaceSettings.hidden = true;
    bindNativeAccount();
  }
  for (const section of [login, registration, totp, activation, account, resetRequest, passwordRecovery, totpRecovery]) {
    section.hidden = section !== view;
  }
  nativeAccountLink.reset();
  nativeAccountLink.hidden = view !== login || !nativeShell.available;
  workspace.showAccount(view === account);
}

class APIError extends Error {
  constructor(readonly status: number, readonly code: string, readonly payload: unknown) {
    super(code);
  }
}

async function api<T>(route: string, body?: Record<string, unknown>, method = body === undefined ? "GET" : "POST", signal?:AbortSignal, scopedPage?:ScopedPageExchange<T>): Promise<T> {
  const sessionCheck = route === "session" || route === "/api/auth/session";
  const publicRoute = sessionCheck || ["registration", "login", "totp", "activation", "activate", "register", "password-reset", "password-reset/complete", "password-policy", "totp-recovery/prepare", "totp-recovery/complete"].includes(route);
  const epoch = sessionEpoch;
  if (!publicRoute && !verifiedSession) throw new APIError(401,"auth",null);
  // Dedicated zero-argument native selectors only. Badge summary and
  // pagination stay on their ordinary routes; no arbitrary renderer body.
  if(method==="GET"&&body===undefined&&!scopedPage&&verifiedSession&&confirmedAccount&&notificationServerScope){
    const fixed=route==="navigation"?"/api/auth/navigation":route;
    const native=(window as Window&{pharaPersonalPageCache?:{readNavigation:()=>Promise<unknown>;readInbox:()=>Promise<unknown>;readUnreadInbox:()=>Promise<unknown>}}).pharaPersonalPageCache;
    const read=native&&(fixed==="/api/auth/navigation"?native.readNavigation:fixed==="/api/content-notifications"?native.readInbox:fixed==="/api/content-notifications?unread=1"?native.readUnreadInbox:undefined);
    const android=androidPersonalPagePort(fixed);
    if(read||android){
      const actor=confirmedAccount,server=notificationServerScope;let result:unknown;
      try{result=await (read?read():readAndroidPersonalPage(android!,fixed,signal));}catch{/* current ordinary route remains available */}
      if(signal?.aborted)throw new DOMException("Request cancelled","AbortError");
      if(!verifiedSession||epoch!==sessionEpoch||confirmedAccount!==actor||notificationServerScope!==server)throw new APIError(401,"auth",null);
      if(result&&typeof result==="object"){
        const value=result as {page?:unknown;route?:unknown;accountId?:unknown;serverScope?:unknown;source?:unknown};
        if(value.route===fixed&&value.accountId===actor&&value.serverScope===server&&value.page&&typeof value.page==="object"&&(value.source==="live-304"||value.source==="live-200"))return value.page as T;
      }
    }
  }
  if(method==="GET"&&body===undefined&&!scopedPage&&spaceView?.role&&notificationServerScope){
    const a=mountedAuthority(spaceView),server=notificationServerScope;
    if(a&&route===`/api/spaces/${a.space}/library/tree?kind=root`){
      const current=()=>{const now=spaceView&&mountedAuthority(spaceView);return !signal?.aborted&&notificationServerScope===server&&!!now&&sameWorkspaceAuthority(a,now);};
      const native=await nativeLibraryRead<T>(route,server,current,true);if(native!==undefined)return native;
    }
  }
  if(scopedPage&&(method!=="GET"||body!==undefined||!(scopedPage.kind==="task"?taskPageRoute(route):scopedPage.kind==="folder"?folderPageRoute(route):scopedPage.kind==="version"?versionPageRoute(route):scopedPage.kind==="taskDetail"?taskDetailPageRoute(route):(scopedPage.kind==="document"||scopedPage.kind==="editableDocument")&&documentPageRoute(route))))throw new Error("scoped-page-route");
  const headers:Record<string,string>|undefined=scopedPage?{[scopedPage.kind==="task"?"X-Phara-Task-Page-Cache":scopedPage.kind==="folder"?"X-Phara-Folder-Page-Cache":scopedPage.kind==="editableDocument"?"X-Phara-Editable-Document-Page-Cache":scopedPage.kind==="version"?"X-Phara-Document-Version-Cache":scopedPage.kind==="taskDetail"?"X-Phara-Task-Detail-Cache":"X-Phara-Document-Page-Cache"]:"1",...(scopedPage.tag?{"If-None-Match":scopedPage.tag}:{})}:body===undefined?undefined:{"Content-Type":"application/json"};
  const response = await fetch(route.startsWith("/") ? route : `/api/auth/${route}`, {
    method,
    headers: sessionCheck ? headers : nativeSessionHeaders(headers),
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
    redirect: "error",
    signal: signal?AbortSignal.any([signal,AbortSignal.timeout(10000)]):AbortSignal.timeout(10000),
  });
  if(signal?.aborted)throw new DOMException("Request cancelled","AbortError");
  if(epoch===sessionEpoch&&verifiedSession&&((!publicRoute&&response.status===401)||(sessionCheck&&[401,403].includes(response.status)))){
    if(sessionCheck)invalidateConfirmedSession();else invalidateBoundSession();
    throw new APIError(response.status,"auth",null);
  }
  if(signal&&[403,404].includes(response.status))throw new APIError(response.status,"library-access",null);
  if(scopedPage&&response.status===304){
    if(!verifiedSession||epoch!==sessionEpoch)throw new APIError(401,"auth",null);
    if(scopedPage.kind==="version"||scopedPage.kind==="taskDetail"){
      await assertEmptyScoped304(response);
      if(signal?.aborted)throw new DOMException("Request cancelled","AbortError");
      if(!verifiedSession||epoch!==sessionEpoch)throw new APIError(401,"auth",null);
    }
    return scopedPage.notModified(response.headers.get("ETag"));
  }
  const data = await response.json().catch(error => { if(response.ok) throw error; return {error:[401,403].includes(response.status)?"auth":"request-failed"}; });
  if(signal?.aborted)throw new DOMException("Request cancelled","AbortError");
  if (!publicRoute && epoch !== sessionEpoch) throw new APIError(401,"auth",null);
  if (!response.ok) {
    throw new APIError(response.status, data.error, data);
  }
  // Known successful library writes invalidate any previously fetched list
  // for that space. External writers are still detected by the new live tag.
  const changedLibrary=method!=="GET"&&/^\/api\/spaces\/([1-9][0-9]*)\/(?:folders|documents|library\/tree)(?:\/|\?|$)/.exec(route);
  if(changedLibrary){folderPageCache.forgetSpace(changedLibrary[1]);documentPageCache.forgetSpace(changedLibrary[1]);editableDocumentPageCache.forgetSpace(changedLibrary[1]);documentVersionCache.forgetSpace(changedLibrary[1]);taskDetailCache.forgetSpace(changedLibrary[1]);}
  const changedTask=method!=="GET"&&/^\/api\/spaces\/([1-9][0-9]*)\/(?:tasks|task-[a-z-]+)(?:\/|\?|$)/.exec(route);
  if(changedTask)taskDetailCache.forgetSpace(changedTask[1]);
  scopedPage?.full((scopedPage.kind==="version"||scopedPage.kind==="taskDetail")&&response.headers.get("Cache-Control")!=="no-store"?null:response.headers.get("ETag"),data as T);
  return data as T;
}

// A current mounted Workspace detail is necessary to ask for a detached
// snapshot revalidation, but only the new task-list response may release it.
async function taskPageRead<T>(route:string,signal?:AbortSignal):Promise<T>{
  const a=spaceView&&mountedAuthority(spaceView),server=notificationServerScope;
  if(!a||!server||!spaceView?.role||!taskPageRoute(route)||!route.startsWith(`/api/spaces/${a.space}/tasks?`))return api<T>(route,undefined,"GET",signal);
  const bound=JSON.stringify([a.accountId,a.origin,a.epoch,server]);
  const current=()=>{
    const now=spaceView&&mountedAuthority(spaceView);
    return !signal?.aborted&&notificationServerScope===server&&!!now&&sameWorkspaceAuthority(a,now);
  };
  const native=(window as Window&{pharaTaskPageCache?:{read():Promise<{page:T;source:"live-200"|"live-304";serverScope:string}|undefined>}}).pharaTaskPageCache;
  const android=androidTaskPagePort();
  if((native||android)&&route===`/api/spaces/${a.space}/tasks?board=1`&&current()){
    const result=await (native?native.read():readAndroidTaskPage<T>(android!,signal)).catch(()=>undefined);
    if(!current())throw new DOMException("Request cancelled","AbortError");
    if(result&&result.serverScope===server&&(result.source==="live-200"||result.source==="live-304"))return result.page;
  }
  return taskPageCache.read<T>(bound,route,current,exchange=>api<T>(route,undefined,"GET",signal,exchange));
}

// Folder listing uses an independent exact DTO/tag namespace. Current
// authorization, exact navigation request and library's own folder-request
// fence still precede applying any detached previously received list.
// No argument crosses the native boundary. Only the exact current frame
// selector may match the ordinary read; unsupported navigation stays in web.
async function nativeLibraryRead<T>(route:string,server:string,current:()=>boolean,tree=false,editable=false):Promise<T|undefined>{
  const native=(window as Window&{pharaLibraryPageCache?:{read():Promise<{page:T;route:string;source:"live-200"|"live-304";serverScope:string}|undefined>;readTree?():Promise<{page:T;route:string;source:"live-200"|"live-304";serverScope:string}|undefined>;readEditable?():Promise<{page:T;route:string;source:"live-200"|"live-304";serverScope:string}|undefined>}}).pharaLibraryPageCache;
  const android=androidLibraryPagePort();if((!native&&!android)||!current())return undefined;
  const p=new URL(location.href).searchParams,space=p.get("space"),doc=p.get("document"),folder=p.get("folder"),version=p.get("version");
  if(!space||p.has("service")||p.has("mention")||p.has("revision")||p.has("returnService")||p.has("accountView"))return undefined;
  const base=`/api/spaces/${space}`,selected=tree?`${base}/library/tree?kind=root`:doc?(version?`${base}/documents/${doc}/versions/${version}`:`${base}/documents/${doc}`):folder?`${base}/library?folder=${folder}`:`${base}/library`;
  if(selected!==route)return undefined;
  const result=await (native?(tree?native.readTree?.():editable?native.readEditable?.():native.read()):android?readAndroidLibraryPage<T>(android,tree?"readTree":editable?"readEditable":"read"):undefined)?.catch(()=>undefined);
  if(!current())throw new DOMException("Request cancelled","AbortError");
  if(result&&result.route===route&&result.serverScope===server&&(result.source==="live-200"||result.source==="live-304"))return result.page;
  return undefined;
}
async function folderPageRead<T>(route:string,signal?:AbortSignal):Promise<T>{
  const a=spaceView&&mountedAuthority(spaceView),server=notificationServerScope;
  if(!a||!server||!spaceView?.role||!folderPageRoute(route)||!(route===`/api/spaces/${a.space}/library`||route.startsWith(`/api/spaces/${a.space}/library?folder=`)))return api<T>(route,undefined,"GET",signal);
  const bound=JSON.stringify([a.accountId,a.origin,a.epoch,server]);
  const current=()=>{
    const now=spaceView&&mountedAuthority(spaceView);
    return !signal?.aborted&&notificationServerScope===server&&!!now&&sameWorkspaceAuthority(a,now);
  };
  const native=await nativeLibraryRead<T>(route,server,current);if(native!==undefined)return native;
  return folderPageCache.read<T>(bound,route,current,exchange=>api<T>(route,undefined,"GET",signal,exchange));
}

// Separate read-only and detached editable lanes; current exact role and
// route must still be authorized, and the live server must match the DTO.
async function documentPageRead<T>(route:string,signal?:AbortSignal,editable=false):Promise<T>{
  const role=editable?"editor":"reader",cache=editable?editableDocumentPageCache:documentPageCache;
  const a=spaceView&&mountedAuthority(spaceView),server=notificationServerScope;
  if(!a||!server||spaceView?.role!==role||!documentPageRoute(route)||!route.startsWith(`/api/spaces/${a.space}/documents/`))return api<T>(route,undefined,"GET",signal);
  const bound=JSON.stringify([a.accountId,a.origin,a.epoch,server]);
  const current=()=>{
    const now=spaceView&&mountedAuthority(spaceView);
    return !signal?.aborted&&spaceView?.role===role&&notificationServerScope===server&&!!now&&sameWorkspaceAuthority(a,now);
  };
  const native=await nativeLibraryRead<T>(route,server,current,false,editable);if(native!==undefined)return native;
  return cache.read<T>(bound,route,current,exchange=>api<T>(route,undefined,"GET",signal,exchange));
}

// Only published saved-version previews. The ordinary endpoint still
// verifies current ACL and records its read audit for every conditional GET.
async function documentVersionRead<T>(route:string,signal?:AbortSignal):Promise<T>{
  const a=spaceView&&mountedAuthority(spaceView),server=notificationServerScope,role=spaceView?.role;
  if(!a||!server||role!=="reader"&&role!=="editor"||!versionPageRoute(route)||!route.startsWith(`/api/spaces/${a.space}/documents/`))return api<T>(route,undefined,"GET",signal);
  const bound=JSON.stringify([a.accountId,a.origin,a.epoch,server,role]);
  const current=()=>{
    const now=spaceView&&mountedAuthority(spaceView);
    return !signal?.aborted&&spaceView?.role===role&&notificationServerScope===server&&!!now&&sameWorkspaceAuthority(a,now);
  };
  const native=await nativeLibraryRead<T>(route,server,current);if(native!==undefined)return native;
  return documentVersionCache.read<T>(bound,route,current,exchange=>api<T>(route,undefined,"GET",signal,exchange));
}

// Only detached card opens; the mounted editor, live refresh and mutation
// receipts retain their ordinary GETs and existing conflict handling.
let detachedTaskDetailRequest=0;
async function taskDetailRead<T>(route:string,signal?:AbortSignal):Promise<T>{
  const request=++detachedTaskDetailRequest,a=spaceView&&mountedAuthority(spaceView),server=notificationServerScope,role=spaceView?.role;
  if(!a||!server||role!=="reader"&&role!=="editor"||!taskDetailPageRoute(route)||!route.startsWith(`/api/spaces/${a.space}/tasks/`))return api<T>(route,undefined,"GET",signal);
  const bound=JSON.stringify([a.accountId,a.origin,a.epoch,server,role]);
  const current=()=>{
    const now=spaceView&&mountedAuthority(spaceView);
    return request===detachedTaskDetailRequest&&!signal?.aborted&&spaceView?.role===role&&notificationServerScope===server&&!!now&&sameWorkspaceAuthority(a,now);
  };
  const taskId=Number(route.slice(route.lastIndexOf('/')+1)),native=(window as Window&{pharaTaskPageCache?:{readDetail?(id:number):Promise<{page:T;source:"live-200"|"live-304";serverScope:string;admittedRole:"reader"|"editor"}|undefined>}}).pharaTaskPageCache;
  const android=androidTaskPagePort();
  if((native?.readDetail||android)&&Number.isSafeInteger(taskId)&&taskId>0&&current()){
    const result=await (native?.readDetail?native.readDetail(taskId):readAndroidTaskDetail<T>(android!,taskId,signal)).catch(()=>undefined);
    if(!current())throw new DOMException("Request cancelled","AbortError");
    if(result&&result.serverScope===server&&result.admittedRole===role&&(result.source==="live-200"||result.source==="live-304"))return result.page;
  }
  return taskDetailCache.read<T>(bound,route,current,exchange=>api<T>(route,undefined,"GET",signal,exchange));
}
const tasks = setupTaskView(api, (id): void => {
  workspace.open("documents", true);
  void library.follow(id);
}, card => {
  void openTaskFromView("tasks", card.spaceId, card.id).catch(error => showError(error, "Не удалось открыть карточку."));
},taskPageRead,taskDetailRead);
// A structured task reference is navigated inside the authenticated workspace.
window.addEventListener("phara-open-rich-task",event=>{
 const detail=(event as CustomEvent<{spaceId:number;taskId:number}>).detail;
 if(!Number.isSafeInteger(detail?.spaceId)||detail.spaceId<1||!Number.isSafeInteger(detail.taskId)||detail.taskId<1)return;
 const view=account.dataset.activeView as View;
 void (async()=>{
  if(!await library.canLeave()||!tasks.canLeave())return;
  await openTaskFromView(view,detail.spaceId,detail.taskId);
 })().catch(error=>showError(error,"Не удалось открыть задачу."));
});
const clientUpdates = setupClientUpdates(api, prepareCurrentTab);
const returnMessenger = document.querySelector<HTMLButtonElement>("#return-messenger")!;
const boardRead=mountWorkspaceBoardRead(document.querySelector<HTMLElement>("#board-view-content")!,async(scope,q,signal)=>boardReadRequest(scope,"snapshot",q,signal),async(scope,q,signal)=>boardReadRequest(scope,"presentation",q,signal),{policy:(s,body,signal)=>boardReadRequest(s,"policy",undefined,signal,body,body?"PUT":"GET"),comments:{read:(s,q,signal)=>boardReadRequest(s,"comments",q,signal),apply:(s,q,signal)=>boardReadRequest(s,"comments",undefined,signal,q,"POST")},live:{request:(s,q,signal)=>boardReadRequest(s,"live",undefined,signal,q,"POST")},history:(s,q,signal)=>boardReadRequest(s,"history",q,signal),bundle:boardReadBundle});
async function boardReadBundle(scope:Scope,signal:AbortSignal){
 const authority=spaceView&&mountedAuthority(spaceView),server=notificationServerScope;
 if(!authority||!server||!boardRequestInView(scope,currentBoardModuleScope(visualBoardReadEnabled,authority,spaceView?.role),account.dataset.activeView))return;
 const current=()=>{const now=spaceView&&mountedAuthority(spaceView);return !signal.aborted&&notificationServerScope===server&&!!now&&sameWorkspaceAuthority(authority,now)&&boardRequestInView(scope,currentBoardModuleScope(visualBoardReadEnabled,now,spaceView?.role),account.dataset.activeView);};
 const native=(window as Window&{pharaLibraryPageCache?:{readBoard?:()=>Promise<{page:unknown;route:string;serverScope:string;source:string}|undefined>}}).pharaLibraryPageCache;
 const android=androidLibraryPagePort();if(!native?.readBoard&&!android)return;
 if(!current())return;let result;try{result=await (native?.readBoard?native.readBoard():readAndroidLibraryPage<unknown>(android!,"readBoard",signal));}catch{return;}
 if(!current())return;if(result?.serverScope!==server||result.route!==`/api/spaces/${scope.spaceId}/board/cache-snapshot`||!['live-200','live-304'].includes(result.source))return;
 return completeBoardReadBundle(result.page);
}
async function boardReadRequest(scope:Scope,path:"snapshot"|"presentation"|"policy"|"comments"|"live"|"history",q:object|undefined,signal:AbortSignal,body?:Record<string,unknown>,method="GET"){
 const current=currentBoardModuleScope(visualBoardReadEnabled,spaceView&&mountedAuthority(spaceView),spaceView?.role);
 if(!boardRequestInView(scope,current,account.dataset.activeView)||((path==="policy"||path==="comments")&&!visualBoardCommentsEnabled)||(path==="live"&&!visualBoardLiveEnabled)||(path==="history"&&!visualBoardHistoryEnabled))throw new BoardFailure("denied");
 const query=new URLSearchParams(Object.entries(q??{}).map(([k,v])=>[k,String(v)]));
 try{return await api<unknown>(`/api/spaces/${scope.spaceId}/board/${path}`+(q?"?"+query:""),body,method,signal);}catch(e){if(e instanceof APIError){if([401,403,404].includes(e.status))throw new BoardFailure("denied");if(e.status===409)throw new BoardFailure("conflict");if(e.status===400&&path==="live"&&body?.action==="presence")throw new BoardFailure("invalid-presence");if(path==="live"&&isLiveAdmissionBusy(body?.action,e.status,e.payload))throw new BoardFailure("admission-busy");}throw new BoardFailure("network");}
}
function refreshBoardRead(){
 const state=spaceView,a=state&&mountedAuthority(state);
 const scope=currentBoardModuleScope(visualBoardReadEnabled,a,state?.role);
 workspace.setBoardAvailable(!!scope);
 if(!scope||!a||!state||account.dataset.activeView!=="board"){boardRead.clear();return;}
 const key=JSON.stringify(a);
 void boardRead.update({scope,key,comments:visualBoardCommentsEnabled,live:visualBoardLiveEnabled,rootCreate:visualBoardRootCreateEnabled,rootLabel:visualBoardRootLabelEnabled,rootDelete:visualBoardRootDeleteEnabled,connectorCreate:visualBoardConnectorCreateEnabled,connectorMutation:visualBoardConnectorMutationEnabled,connectorReanchor:visualBoardConnectorReanchorEnabled,childCreate:visualBoardChildCreateEnabled,leafReparent:visualBoardLeafReparentEnabled,leafGroup:visualBoardLeafGroupEnabled,leafUngroup:visualBoardLeafUngroupEnabled,leafInverse:visualBoardLeafInverseEnabled,history:visualBoardHistoryEnabled,valid:()=>visualBoardReadEnabled&&account.dataset.activeView==="board"&&!!spaceView?.role&&JSON.stringify(mountedAuthority(state))===key});
}
setupMenus();
const calendar = mountCalendarView(document.querySelector<HTMLElement>("#calendar-view")!, {
  epoch: () => verifiedSession && confirmedAccount && !account.hidden ? sessionEpoch : undefined,
  accountId: () => confirmedAccount,
  headers: nativeSessionHeaders,
  expired: invalidateBoundSession,
});
const workspace = setupWorkspaceView(view => {
  trackDisplayedSpaceView(view);
  refreshBoardRead();
  if(view==="system-console"||view==="calendar"||consoleRequested()||calendarRequested()){const url=new URL(location.href);writeServiceRoute(url,view==="system-console"||view==="calendar"||view==="launcher"?view:"workspace");history.replaceState(history.state,"",url);}
  nativeShell.setService(view === "launcher" || view === "system-console" ? view : "workspace");
  returnMessenger.hidden = !hasMessengerReturn(location.search) || !["profile","account-settings","appearance","system-console"].includes(view);
  if (view === "launcher") serviceLauncher.refresh(); else serviceLauncher.clear();
  if (view === "account-settings") {clientUpdates.openSettings();personalCLI.refreshIfOpen();} else personalCLI.cancel();
  if (view === "profile") {profileIdentity.open();void profileDetails.open();} else profileDetails.clear();
  if (view === "appearance") settingsPages.openAppearance();else settingsPages.cancelAppearanceTransfer();
  if (view === "system-console") settingsPages.openConsole();else settingsPages.closeConsole();
presenceAdmin.sync(currentPresenceReview,confirmedAccount,sessionEpoch,verifiedSession&&verifiedAdmin,view==="system-console");virginEpochOperator.setVisible();
  const warmTaskAuthority=view==="tasks"&&!restoringWorkspace&&spaceView?.loaded?mountedAuthority(spaceView):undefined;
  tasks.setActive(view === "tasks",warmTaskAuthority);
  calendar.setActive(view === "calendar");
  taskNotifications.setActive(view === "notifications");
  if (view === "documents") void library.refreshTaskLinks();
  if(verifiedSession&&!restoringWorkspace&&spaceView?.loaded&&["overview","documents","tasks"].includes(view))void revalidateSession();
},(panel,from)=>liveSettings.open(panel,from));
returnMessenger.addEventListener("click",()=>{const target=messengerReturnRoute(location.search,nativeShell.available),epoch=sessionEpoch;if(target&&verifiedSession)void prepareCurrentTab().then(allowed=>{if(allowed&&verifiedSession&&epoch===sessionEpoch)location.assign(target);});});
const launcherActive = () => verifiedSession && Number.isSafeInteger(confirmedAccount) && !!confirmedAccount && !account.hidden && account.dataset.activeView === "launcher";
const serviceLauncher = setupServiceLauncher(
  () => { workspace.open("spaces-directory", true); rememberWorkspace(); },
  () => api<unknown>("/api/platform/services"), launcherActive,
  () => location.assign(messengerRoute(location.search, nativeShell.available)),
  ()=>verifiedAdmin,
  ()=>{const epoch=sessionEpoch,actor=confirmedAccount;void api<{accountId:number;admin:boolean}>("session").then(fresh=>{if(!launcherActive()||epoch!==sessionEpoch)return;if(fresh.accountId!==actor||!serverConsoleAllowed(fresh)){invalidateVerifiedSession();return;}location.assign(consoleRoute(location.search,nativeShell.available));}).catch(()=>void revalidateSession());},
  () => { workspace.open("calendar", true); rememberWorkspace(); },
);
const workspaceLinkForm = document.querySelector<HTMLFormElement>("#native-workspace-link")!;
workspaceLinkForm.addEventListener("submit", event => {
  event.preventDefault();
  if (!nativeShell.available || !launcherActive()) return;
  const note = workspaceLinkForm.querySelector<HTMLElement>("[role=status]")!;
  const target = nativeWorkspaceLink(String(new FormData(workspaceLinkForm).get("link") ?? ""), location.origin, new URLSearchParams(location.search).get("nativeInstance"));
  workspaceLinkForm.reset();
  if (!target) { note.textContent = "Ссылка должна вести на документ, пространство или канал выбранного сервера."; return; }
  note.textContent = "";
  const epoch = sessionEpoch;
  void prepareCurrentTab().then(allowed => { if (allowed && launcherActive() && epoch === sessionEpoch) location.assign(target); });
});
window.addEventListener("focus", serviceLauncher.refresh);
window.addEventListener("online", serviceLauncher.refresh);
document.addEventListener("visibilitychange", () => { if (!document.hidden) serviceLauncher.refresh(); });
window.setInterval(() => { if (!document.hidden) serviceLauncher.refresh(); }, 60000);
window.addEventListener("focus", calendar.refresh);
window.addEventListener("online", calendar.refresh);
document.addEventListener("visibilitychange", () => { if (!document.hidden) calendar.refresh(); });
window.setInterval(() => { if (!document.hidden) calendar.refresh(); }, 60000);
document.querySelector<HTMLButtonElement>("#services-launcher-button")!.addEventListener("click", () => {
  const epoch = sessionEpoch;
  void prepareCurrentTab().then(allowed => {
    if (!allowed || account.hidden || epoch !== sessionEpoch) return;
    workspace.open("launcher", true);
    rememberWorkspace();
  });
});
async function loadAdminOverview(route:"/api/auth/admin/overview"|"/api/messenger/v1/admin/overview"){
  const epoch=sessionEpoch,actor=confirmedAccount;
  if(!verifiedSession||!verifiedAdmin||!actor)throw new APIError(403,"admin",null);
  try{return await api<unknown>(route);}catch(error){if(error instanceof APIError&&[401,403].includes(error.status)&&epoch===sessionEpoch&&actor===confirmedAccount&&verifiedSession&&verifiedAdmin)invalidateVerifiedSession();throw error;}
}
const settingsPages = setupSettingsPages(()=>api<unknown>("/api/platform/services"),()=>loadAdminOverview("/api/auth/admin/overview"),()=>loadAdminOverview("/api/messenger/v1/admin/overview"),()=>serverAudit.leave());
const profileIdentity = setupProfileIdentity(api,()=>void revalidateSession());
const memberProfileHost=document.createElement("div");teamMembers.after(memberProfileHost);
const profileDetails=mountProfileDetailsDraft(accountPanels.profile,memberProfileHost,makeProfileDetailsDraftAPI(()=>verifiedSession&&confirmedAccount&&profileDetailsScope&&!account.hidden?{accountId:confirmedAccount,serverScope:profileDetailsScope,epoch:sessionEpoch,origin:location.origin}:undefined,invalidateBoundSession));
const shortcutSettings=setupDeviceShortcutSettings(accountPanels.shortcuts);
const voicePreferences=setupVoicePreferencesSettings(accountPanels.voice,()=>verifiedSession?confirmedAccount:undefined,()=>void revalidateSession());
const personalCLI=setupPersonalCLIConnections(accountPanels.security,()=>verifiedSession?confirmedAccount:undefined,()=>void revalidateSession());
const cliApproval=setupPersonalCLIApproval(accountPanels.security,()=>verifiedSession&&confirmedAccount&&!account.hidden?{accountId:confirmedAccount,epoch:sessionEpoch}:undefined,invalidateBoundSession,prepareCurrentTab);
const chatPreferences=setupChatPreferences(accountPanels.chat,()=>verifiedSession&&confirmedAccount?{accountId:confirmedAccount,epoch:sessionEpoch}:undefined,async(signal,actor)=>{
 const response=await fetch("/api/messenger/v1/session",{credentials:"same-origin",cache:"no-store",redirect:"error",headers:{"X-Phara-Account":String(actor)},signal:AbortSignal.any([signal,AbortSignal.timeout(10000)])});
 if(!response.ok)throw Error("chat-unavailable");return response.json();
});
const callDevices=setupCallDeviceSettings(accountPanels.devices,()=>undefined);
const currentSessionSettings=setupCurrentSessionSettings(accountPanels.security,()=>verifiedSession&&!account.hidden?confirmedAccount:undefined,()=>void revalidateSession());
function navigationCacheTarget(){
 if(!verifiedSession||account.hidden||!confirmedAccount||restoringWorkspace||pendingSpaceDocumentRestore||spaceView?.selected&&!spaceView.loaded&&!spaceView.settings)return;
 const authority=spaceView&&mountedAuthority(spaceView),view=account.dataset.activeView as View;
 if(rememberedSpaceView(view)&&!authority)return;
 return {scope:{accountId:confirmedAccount,origin:location.origin,epoch:sessionEpoch},current:authority?Number(authority.space):undefined};
}
const navigationCacheSettings=setupNavigationCacheSettings(accountPanels.cache,{count:()=>{const target=navigationCacheTarget();return target&&spaceViewMemory.inactiveCount(target.scope,target.current);},clearInactive:()=>{const target=navigationCacheTarget();return target&&spaceViewMemory.clearInactive(target.scope,target.current);}});
const liveSettings=mountLiveAccountOverlay({panels:accountPanels,allowed:()=>verifiedSession&&!account.hidden,restoreHidden:id=>id!=="security"&&id!=="updates"&&account.dataset.activeView!==id,onLeaveSection:panel=>{if(panel==="cache")navigationCacheSettings.clear();if(panel==="appearance")panelLayoutReset.cancelTransfer();if(panel==="profile")profileDetails.clear();if(panel==="security"){cliApproval.pause();currentSessionSettings.clear();}if(panel==="voice"){voicePreferences.cancelExclusionReset();quietControl.pause();}},onClose:()=>{cliApproval.pause();profileDetails.clear();if(account.dataset.activeView==="profile"&&verifiedSession)void profileDetails.open();currentSessionSettings.clear();voicePreferences.cancelExclusionReset();quietControl.pause();personalCLI.cancel();chatPreferences.clear();callDevices.clear();shortcutSettings.cancelImport();settingsPages.cancelAppearanceTransfer();panelLayoutReset.cancelTransfer();navigationCacheSettings.clear();},onSelect:panel=>{if(panel!=="cache")navigationCacheSettings.clear();if(panel!=="profile")profileDetails.clear();if(panel!=="voice"){voicePreferences.cancelExclusionReset();quietControl.pause();}if(panel!=="security"){cliApproval.pause();personalCLI.cancel();currentSessionSettings.clear();}if(panel!=="chat")chatPreferences.clear();if(panel!=="devices")callDevices.clear();if(panel!=="shortcuts")shortcutSettings.cancelImport();if(panel!=="appearance"){settingsPages.cancelAppearanceTransfer();panelLayoutReset.cancelTransfer();}if(panel==="profile"){profileIdentity.open();void profileDetails.open();}else if(panel==="appearance"){settingsPages.openAppearance();panelLayoutReset.open();}else if(panel==="shortcuts")shortcutSettings.open();else if(panel==="voice"){voicePreferences.open();inboxPreference.open();badgePreference.open();quietControl.open();}else if(panel==="updates")clientUpdates.openSettings();else if(panel==="chat")void chatPreferences.open();else if(panel==="devices")callDevices.open();else if(panel==="cache")navigationCacheSettings.open();else {personalCLI.open();currentSessionSettings.open();cliApproval.focusIfPending();}}});
document.querySelector<HTMLButtonElement>("#personal-settings-button")!.addEventListener("click",event=>liveSettings.open("profile",event.currentTarget as HTMLElement));
const sidebarLayout = setupSidebarLayout();
const panelLayoutActor=()=>verifiedSession&&!account.hidden&&account.dataset.activeView!=="launcher"&&account.dataset.activeView!=="system-console"&&account.dataset.activeView!=="calendar"?confirmedAccount:undefined;
const panelLayoutReset=setupPanelLayoutReset(accountPanels.appearance,"На этом устройстве: ширина и сворачивание боковой панели командного пространства. Документы, задачи и окно не сбрасываются.",()=>sidebarLayout.canReset(panelLayoutActor()),()=>sidebarLayout.reset(panelLayoutActor()),{module:"workspace",snapshot:()=>sidebarLayout.portableSnapshot(panelLayoutActor()),apply:(before,desired)=>sidebarLayout.applyPortable(panelLayoutActor(),before,desired)});
const spaceNavigation = setupSpaceNavigation(api, (id, view) => void switchSpace(id, view), workspace.setSidebarTabs, space => nativeShell.setSpace(space));
const taskNotifications = setupTaskNotifications(api, (space, task, comment, current) => openTaskFromView(account.dataset.activeView as View, space, task, comment, current),
  (space, doc, current) => openDocumentNotification(account.dataset.activeView as View, space, doc, current), () => nativeShell.refreshUnread());
const inboxPreference=setupWorkspaceInboxPreference(accountPanels.voice,taskNotifications.setDefaultUnreadOnly);
const virginEpochOperator=setupVirginEpochOperator(document.querySelector<HTMLElement>("#console-sessions")!,()=>verifiedSession&&verifiedAdmin&&confirmedAccount&&notificationServerScope&&!account.hidden?{accountId:confirmedAccount,serverScope:notificationServerScope,epoch:sessionEpoch}:undefined,()=>account.dataset.activeView==="system-console"&&!document.querySelector<HTMLElement>("#console-sessions")!.hidden);
const quietControl=setupWorkspaceQuietControl(accountPanels.voice,()=>verifiedSession&&confirmedAccount&&notificationServerScope&&!account.hidden?{accountId:confirmedAccount,serverScope:notificationServerScope,epoch:sessionEpoch}:undefined);
const badgePreference=setupNotificationBadgePreference(accountPanels.voice,taskNotifications.setBadgeVisibility);
const library = new Library(api, () => workspace.open("documents", true), id => {
  workspace.open("tasks", true);
  tasks.showCard(id);
}, () => tasksEnabled,folderPageRead,documentPageRead,documentVersionRead);
const clearDocumentSearch = setupDocumentSearch(api, (space, task) => openTaskFromView("search", space, task), () => tasksEnabled);
const cliAccess = setupCLIAccess(api);
const serverAudit=setupAdminAudit(async<T>(route:string)=>{
  const epoch=sessionEpoch,actor=confirmedAccount;
  if(!verifiedSession||!verifiedAdmin||!actor)throw new APIError(403,"admin",null);
  try{return await api<T>(route);}catch(error){if(error instanceof APIError&&[401,403].includes(error.status)&&epoch===sessionEpoch&&actor===confirmedAccount&&verifiedSession&&verifiedAdmin)invalidateVerifiedSession();throw error;}
});
const adminUsers=setupAdminUsers(async<T>(route:string)=>{
  const epoch=sessionEpoch,actor=confirmedAccount;
  if(!verifiedSession||!verifiedAdmin||!actor)throw new APIError(403,"admin",null);
  try{return await api<T>(route);}catch(error){if(error instanceof APIError&&[401,403].includes(error.status)&&epoch===sessionEpoch&&actor===confirmedAccount&&verifiedSession&&verifiedAdmin)invalidateVerifiedSession();throw error;}
},()=>document.querySelector<HTMLButtonElement>('[data-console-section="invite"]')?.click());
const adminDiagnostics=setupAdminDiagnostics(async<T>(route:string)=>{
  const epoch=sessionEpoch,actor=confirmedAccount;
  if(!verifiedSession||!verifiedAdmin||!actor)throw new APIError(403,"admin",null);
  try{return await api<T>(route);}catch(error){if(error instanceof APIError&&[401,403].includes(error.status)&&epoch===sessionEpoch&&actor===confirmedAccount&&verifiedSession&&verifiedAdmin)invalidateVerifiedSession();throw error;}
});
const spaceAudit = setupAudit("space-audit", api);
async function prepareCurrentTab() {
  if (!tasks.canLeave()) {
    message.textContent = "Сохраните или отмените незавершённые изменения задачи перед закрытием, выходом или обновлением.";
    return false;
  }
  const allowed = await library.canLeave();
  if (!allowed) message.textContent = "Дождитесь сохранения документа, прежде чем закрыть или обновить вкладку.";
  return allowed;
}
const sessionChecks=sessionRevalidationQueue();
let boundSessionProbe:AbortController|undefined;
function cancelSessionChecks(){sessionChecks.cancel();boundSessionProbe?.abort();boundSessionProbe=undefined;}
function clearPrivateRoute() {
  const url = new URL(location.href);
  for (const key of ["space", "document", "mention", "version", "revision", "accountView", "returnService", "returnChannel"]) url.searchParams.delete(key);
  if(consoleRequested(url.search))writeServiceRoute(url,"launcher");
  history.replaceState(null, "", url);
}
function forgetWorkspace() {
  spaceViewMemory.clear();displayedSpaceView=undefined;pendingSpaceDocumentRestore=undefined;
  sessionCache.clear(confirmedAccount);
  clearPrivateRoute();
}
function invalidateVerifiedSession(){forgetWorkspace();show(login);window.location.reload();}
function invalidateConfirmedSession(){
  if(!verifiedSession)return;
  forgetWorkspace();login.reset();totp.reset();message.textContent="Сеанс завершён. Войдите снова.";
  void showLogin(); // showLogin clears mounted private data synchronously, before its optional registration request.
}
function invalidateBoundSession(){
  if(!verifiedSession)return;
  const previous=confirmedAccount;
  // A private 401 is authoritative denial of the old scope. Scrub it
  // synchronously, then check only the public session endpoint. Never retry
  // the failed request or restore the same account from a private 401.
  invalidateConfirmedSession();
  const epoch=sessionEpoch,controller=new AbortController();boundSessionProbe=controller;
  void api<unknown>("session",undefined,"GET",controller.signal).then(fresh=>{
    if(boundSessionProbe===controller&&!controller.signal.aborted&&epoch===sessionEpoch&&!verifiedSession&&!login.hidden&&changedVerifiedAccount(previous,fresh))window.location.reload();
  }).catch(()=>{}).finally(()=>{if(boundSessionProbe===controller)boundSessionProbe=undefined;});
}
async function revalidateSession() {
  if (account.hidden || !verifiedSession) return;
  profileDetails.closeMember();
  const controller=sessionChecks.begin();if(!controller)return;
  boardRead.pause(); // private Board pixels wait for fresh session/workspace proof
  const expected = confirmedAccount, epoch = sessionEpoch, state=spaceView;
  try {
    const session = await api<{accountId: number;admin:boolean;tasksEnabled?:boolean;profileDetailsScope?:unknown;serverScope?:unknown;visualBoardReadEnabled?:unknown;visualBoardCommentsEnabled?:unknown;visualBoardLiveEnabled?:unknown;visualBoardRootCreateEnabled?:unknown;visualBoardRootLabelEnabled?:unknown;visualBoardRootDeleteEnabled?:unknown;visualBoardConnectorCreateEnabled?:unknown;visualBoardConnectorMutationEnabled?:unknown;visualBoardConnectorReanchorEnabled?:unknown;visualBoardChildCreateEnabled?:unknown;visualBoardLeafReparentEnabled?:unknown;visualBoardLeafGroupEnabled?:unknown;visualBoardLeafUngroupEnabled?:unknown;visualBoardLeafInverseEnabled?:unknown;presenceReview?:unknown;workspaceAlertReview?:unknown;workspaceQuietControl?:unknown;virginEpochOperator?:unknown;visualBoardHistoryEnabled?:unknown}>("session",undefined,"GET",controller.signal);
    if (controller.signal.aborted||epoch !== sessionEpoch || account.hidden) return;
    if(verifiedProfileDetailsScope(session.profileDetailsScope)!==profileDetailsScope||verifiedProfileDetailsScope(session.serverScope)!==notificationServerScope){profileDetails.clear();show(login);window.location.reload();return;}
    if((session.visualBoardReadEnabled===true)!==visualBoardReadEnabled||(session.visualBoardCommentsEnabled===true)!==visualBoardCommentsEnabled||(session.visualBoardLiveEnabled===true)!==visualBoardLiveEnabled||(session.visualBoardRootCreateEnabled===true)!==visualBoardRootCreateEnabled||(session.visualBoardRootLabelEnabled===true)!==visualBoardRootLabelEnabled||(session.visualBoardRootDeleteEnabled===true)!==visualBoardRootDeleteEnabled||(session.visualBoardConnectorCreateEnabled===true)!==visualBoardConnectorCreateEnabled||(session.visualBoardConnectorMutationEnabled===true)!==visualBoardConnectorMutationEnabled||(session.visualBoardConnectorReanchorEnabled===true)!==visualBoardConnectorReanchorEnabled||(session.visualBoardChildCreateEnabled===true)!==visualBoardChildCreateEnabled||(session.visualBoardLeafReparentEnabled===true)!==visualBoardLeafReparentEnabled||(session.visualBoardLeafGroupEnabled===true)!==visualBoardLeafGroupEnabled||(session.visualBoardLeafUngroupEnabled===true)!==visualBoardLeafUngroupEnabled||(session.visualBoardLeafInverseEnabled===true)!==visualBoardLeafInverseEnabled||(session.visualBoardHistoryEnabled===true)!==visualBoardHistoryEnabled){boardRead.clear();visualBoardReadEnabled=session.visualBoardReadEnabled===true;visualBoardCommentsEnabled=session.visualBoardCommentsEnabled===true;visualBoardLiveEnabled=session.visualBoardLiveEnabled===true;visualBoardRootCreateEnabled=session.visualBoardRootCreateEnabled===true;visualBoardRootLabelEnabled=session.visualBoardRootLabelEnabled===true;visualBoardRootDeleteEnabled=session.visualBoardRootDeleteEnabled===true;visualBoardConnectorCreateEnabled=session.visualBoardConnectorCreateEnabled===true;visualBoardConnectorMutationEnabled=session.visualBoardConnectorMutationEnabled===true;visualBoardConnectorReanchorEnabled=session.visualBoardConnectorReanchorEnabled===true;visualBoardChildCreateEnabled=session.visualBoardChildCreateEnabled===true;visualBoardLeafReparentEnabled=session.visualBoardLeafReparentEnabled===true;visualBoardLeafGroupEnabled=session.visualBoardLeafGroupEnabled===true;visualBoardLeafUngroupEnabled=session.visualBoardLeafUngroupEnabled===true;visualBoardLeafInverseEnabled=session.visualBoardLeafInverseEnabled===true;visualBoardHistoryEnabled=session.visualBoardHistoryEnabled===true;}
    if(session.accountId!==expected || typeof session.admin!=="boolean" || serverConsoleAllowed(session)!==verifiedAdmin || (state&&spaceView===state&&session.admin!==state.admin)){
      // Account or administrative authority changed: scrub old private route,
      // including console, and re-enter only through a newly verified boot.
      invalidateVerifiedSession();return;
    }
    if(state&&spaceView===state&&(session.tasksEnabled!==false)!==tasksEnabled){
      // A feature change cannot retain an old privileged DOM. Preserve only the
      // ordinary account-scoped location hint for the newly verified boot.
      show(login);window.location.reload();return;
    }
    nativeTabWidth.show(expected);
    if(!visualBoardReadEnabled)workspace.setBoardAvailable(false);
currentPresenceReview=notificationServerScope&&parsePresenceReviewCapabilities(session.presenceReview,notificationServerScope)?session.presenceReview:undefined;presenceChrome.sync(currentPresenceReview,{accountId:confirmedAccount,epoch:sessionEpoch,serverScope:notificationServerScope});void workspaceAlerts.sync(session.workspaceAlertReview);quietControl.sync(session.workspaceQuietControl);virginEpochOperator.sync(session.virginEpochOperator);presenceAdmin.sync(currentPresenceReview,confirmedAccount,sessionEpoch,verifiedSession&&verifiedAdmin,account.dataset.activeView==="system-console");
    if(state&&spaceView===state&&!sessionChecks.pending(controller))void refreshMountedSpace(state);
  } catch (error) {
    if (error instanceof APIError && [401,403].includes(error.status) && epoch === sessionEpoch && !account.hidden) invalidateConfirmedSession();
    if(epoch===sessionEpoch){virginEpochOperator.clear();quietControl.clear();workspaceAlerts.clear();presenceChrome.clear();presenceAdmin.clear();currentPresenceReview=undefined;}
// Transport failures are not proof of revocation; retry on reconnect/focus.
  } finally { if(sessionChecks.finish(controller)&&epoch===sessionEpoch&&verifiedSession&&!account.hidden)void revalidateSession(); }
}
const nativeShell = setupNativeShell({
  prepareLeave: prepareCurrentTab,
  sessionInvalidated: () => {if(verifiedSession){forgetWorkspace();show(login);window.location.reload();}},
  checkUpdates() {
    if (!account.hidden) {liveSettings.open("updates");}
    else message.textContent = "Войдите на сервер, чтобы проверить обновления приложения.";
  },
});
const nativeTabWidth=setupNativeTabWidthSettings(accountPanels.appearance,nativeShell);
workspaceLinkForm.hidden = !nativeShell.available;
const sessionCache = workspaceSession(nativeShell.available);
const skeletonTitles = { board:"Доска", launcher: "Приложения", overview: "Обзор", documents: "Документы", tasks: "Задачи", notifications: "Уведомления", search: "Поиск", settings: "Настройки пространства", "spaces-directory": "Все разделы", profile: "Профиль", "account-settings": "Настройки аккаунта", appearance: "Внешний вид", "system-console": "Настройки", calendar: "Календарь" };
const cachedView = sessionCache.hint();
if (cachedView) document.querySelector<HTMLElement>("#boot-title")!.textContent = skeletonTitles[cachedView];
function rememberSpaceLocation(authority:WorkspaceAuthority,view:View) {
  const state=spaceView,current=state&&mountedAuthority(state);
  if(!state||!current||!sameWorkspaceAuthority(authority,current)||restoringWorkspace||!rememberedSpaceView(view)||!state.role)return;
  if(view==="documents"&&pendingSpaceDocumentRestore&&sameWorkspaceAuthority(authority,pendingSpaceDocumentRestore))return;
  const value:WorkspaceLocation={view,space:Number(authority.space)};
  if(view==="documents")Object.assign(value,library.location());
  if(view==="tasks")value.tasks=tasks.location();
  spaceViewMemory.save(authority,state.role,value);
}
function trackDisplayedSpaceView(view:View) {
  const authority=spaceView&&mountedAuthority(spaceView);
  // The view callback runs before deactivating the previous task/library view.
  // Never associate a previous module with a newly loaded space/request.
  if(displayedSpaceView&&authority&&sameWorkspaceAuthority(displayedSpaceView.authority,authority))rememberSpaceLocation(authority,displayedSpaceView.view);
  displayedSpaceView=authority&&rememberedSpaceView(view)?{authority,view}:undefined;
}
function rememberCurrentSpaceView() {
  const authority=spaceView&&mountedAuthority(spaceView),view=account.dataset.activeView as View;
  if(!authority||!rememberedSpaceView(view)||restoringWorkspace)return;
  if(displayedSpaceView&&!sameWorkspaceAuthority(displayedSpaceView.authority,authority))return;
  displayedSpaceView={authority,view};rememberSpaceLocation(authority,view);
}
function forgetSpaceView(id:string) {
  taskPageCache.forgetSpace(id);folderPageCache.forgetSpace(id);documentPageCache.forgetSpace(id);editableDocumentPageCache.forgetSpace(id);documentVersionCache.forgetSpace(id);taskDetailCache.forgetSpace(id);
  if(confirmedAccount)spaceViewMemory.forget({accountId:confirmedAccount,origin:location.origin,epoch:sessionEpoch},Number(id));
  if(displayedSpaceView?.authority.space===id)displayedSpaceView=undefined;
  if(pendingSpaceDocumentRestore?.space===id)pendingSpaceDocumentRestore=undefined;
}
function pruneSpaceViews(spaces:readonly Space[]) {
  const authorized=new Set(spaces.filter(s=>s.role==="reader"||s.role==="editor").map(s=>String(s.id)));taskPageCache.prune(authorized);folderPageCache.prune(authorized);documentPageCache.prune(authorized);documentVersionCache.prune(authorized);taskDetailCache.prune(authorized);editableDocumentPageCache.prune(new Set(spaces.filter(s=>s.role==="editor").map(s=>String(s.id))));
  if(verifiedSession&&confirmedAccount)spaceViewMemory.prune({accountId:confirmedAccount,origin:location.origin,epoch:sessionEpoch},spaces);
}
function rememberWorkspace() {
  rememberCurrentSpaceView();
  if (!confirmedAccount || restoringWorkspace || account.hidden || !spaceView) return;
  const view = account.dataset.activeView as WorkspaceLocation["view"];
  const space = view === "launcher" || view === "system-console" || view === "calendar" ? undefined : Number(spaceView.loaded ?? spaceView.selected) || undefined;
  // Avoid overwriting a valid location during an unresolved space transition.
  if (space && spaceView.selected && !spaceView.loaded && !spaceView.settings) return;
  const location: WorkspaceLocation = { view, space };
  if (view === "documents") Object.assign(location, library.location());
  if (view === "tasks") {
    const context = tasks.location();
    if (space && !context) return;
    location.tasks = context;
  }
  sessionCache.save(confirmedAccount,location);
  // The URL remains a meaningful reload/deep-link target, while the cache
  // supplies the account-scoped module, task tab and folder/card selection.
  const url = new URL(window.location.href);
  const oldSpace=url.searchParams.get("space"), oldDocument=url.searchParams.get("document");
  writeServiceRoute(url, view === "launcher" || view === "system-console" || view === "calendar" ? view : "workspace");
  writeAccountRoute(url,view);
  if (space) url.searchParams.set("space",String(space)); else url.searchParams.delete("space");
  if (location.document) url.searchParams.set("document",String(location.document)); else url.searchParams.delete("document");
  if (location.folder&&!location.document&&((window as Window&{pharaLibraryPageCache?:unknown}).pharaLibraryPageCache||androidLibraryPagePort())) url.searchParams.set("folder",String(location.folder));else url.searchParams.delete("folder");
  if (oldSpace !== (space ? String(space) : null) || oldDocument !== (location.document ? String(location.document) : null)) for (const key of ["mention","version","revision"]) url.searchParams.delete(key);
  if (url.href !== window.location.href || history.state?.pharaWorkspaceAccount !== confirmedAccount) history.replaceState({pharaWorkspaceAccount: confirmedAccount},"",url);
}
window.addEventListener("focus", () => void revalidateSession());
window.addEventListener("online", () => { if (!bootShell.hidden) void start(); else void revalidateSession(); });
window.addEventListener("pagehide", event => {
  taskPageCache.clear();folderPageCache.clear();documentPageCache.clear();editableDocumentPageCache.clear();documentVersionCache.clear();taskDetailCache.clear();
virginEpochOperator.clear();quietControl.clear();workspaceAlerts.clear();presenceChrome.clear(true);presenceAdmin.clear(true);currentPresenceReview=undefined;
  profileDetails.clear();navigationCacheSettings.clear();mountedRefresh.cancel();cancelSessionChecks();rememberWorkspace();spaceViewMemory.clear();displayedSpaceView=undefined;pendingSpaceDocumentRestore=undefined;
  // BFCache retains a live DOM. Never flash the prior user's private view on
  // a back/forward navigation before the cookie is validated again.
  if (event.persisted && verifiedSession) { account.hidden = true; bootShell.hidden = false; }
});
window.addEventListener("pageshow", event => { if (event.persisted && verifiedSession) window.location.reload(); });
document.addEventListener("visibilitychange", () => { if (document.hidden) rememberWorkspace(); else void revalidateSession(); });
window.setInterval(() => { if (!document.hidden) { rememberWorkspace(); } }, 1500);
window.setInterval(() => { if (!document.hidden) void revalidateSession(); }, 60000);
document.querySelector<HTMLButtonElement>("#boot-retry-button")!.addEventListener("click", () => void start());

function validPasswordMinimum(value: unknown): value is number {
  return typeof value === "number" && Number.isInteger(value) && value >= 8 && value <= 256;
}

function passwordPolicyHint(minimum: number) {
  const hint = `Минимальная длина: ${minimum} символов. Максимум — 1024 байта.`;
  document.querySelectorAll<HTMLElement>("[data-password-policy-hint]").forEach(node => node.textContent = hint);
}

async function refreshPasswordPolicyHint() {
  document.querySelectorAll<HTMLElement>("[data-password-policy-hint]").forEach(node => node.textContent = "Требования к длине пароля задаёт администратор.");
  try {
    const policy = await api<{minimumLength:number}>("password-policy");
    if (validPasswordMinimum(policy.minimumLength)) passwordPolicyHint(policy.minimumLength);
  } catch { /* The server always validates against current policy. */ }
}

function showError(error: unknown, fallback: string) {
  if (error instanceof APIError && error.code === "password") {
    const minimum = (error.payload as {minimumLength?:unknown}|null)?.minimumLength;
    if (validPasswordMinimum(minimum)) {
      passwordPolicyHint(minimum);
      message.textContent = `Выберите пароль длиной не менее ${minimum} символов и не длиннее 1024 байт.`;
      return;
    }
  }
  if (error instanceof APIError) {
    const text: Record<string, string> = {
      activation: "Ссылка недействительна или больше не действует. Запросите новое письмо у оператора.",
      password: "Пароль не соответствует требованиям сервера.",
      "password-minimum": "Укажите целое число от 8 до 256.",
      "password-policy-unavailable": "Настройка требований пока недоступна на сервере.",
      totp: "Код не подошёл. Проверьте настройку аутентификатора.",
      rate: "Слишком много одновременных попыток. Повторите немного позже.",
      origin: "Откройте Phara по настроенному адресу сервиса.",
      email: "Проверьте адрес электронной почты.",
      "remember-days": "Укажите срок от 1 до 365 дней.",
      domains: "Укажите обычные домены без подстановок, по одному на строку.",
      existing: "На этот адрес уже заведена активная учётная запись.",
      mail: "Почтовый сервер не подтвердил отправку. Повторите позже.",
      recovery: "Ссылка восстановления недействительна. Запросите новую ссылку.",
      confirmation: "Пароли должны совпадать.",
      team: "Команда недоступна или право управления отозвано.",
      "team-name": "Укажите название команды длиной до 100 символов.",
      "team-exists": "Команда с таким названием уже существует.",
      "team-member": "Участник недоступен или адрес ещё не подтверждён.",
      "team-leader": "Менять состав руководителей может только администратор.",
      space: "Пространство недоступно или право управления отозвано.",
      "space-name": "Укажите название пространства длиной до 100 символов.",
      "space-exists": "Пространство с таким названием уже существует.",
      "space-owner": "Нужен действующий владелец с подтверждённой почтой.",
      "space-time-zone": "Укажите часовой пояс из справочника, например Asia/Vladivostok или UTC.",
      "space-team": "Команда недоступна.",
      "space-role": "Выберите роль команды.",
      "owner-identity": "Сначала подтвердите личность владельца.",
    };
    message.textContent = text[error.code] ?? fallback;
  } else {
    message.textContent = "Не удалось связаться с Phara. Попробуйте снова.";
  }
}

function onSubmit(form: HTMLFormElement, submit: (data: FormData) => Promise<void>, fallback: string, reset = true) {
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const button = form.querySelector<HTMLButtonElement>("button[type=submit]")!;
    if (button.disabled) return;
    button.disabled = true;
    message.textContent = "";
    try {
      await submit(new FormData(form));
      if (reset) form.reset();
    } catch (error) {
      showError(error, fallback);
    } finally {
      button.disabled = false;
    }
  });
}

async function loadAccount() {
  const session = await api<{ email: string; admin: boolean; tasksEnabled?: boolean; accountId?: number; profile?: AccountProfile; profileDetailsScope?:unknown;serverScope?:unknown;visualBoardReadEnabled?:unknown;visualBoardCommentsEnabled?:unknown;visualBoardLiveEnabled?:unknown;visualBoardRootCreateEnabled?:unknown;visualBoardRootLabelEnabled?:unknown;visualBoardRootDeleteEnabled?:unknown;visualBoardConnectorCreateEnabled?:unknown;visualBoardConnectorMutationEnabled?:unknown;visualBoardConnectorReanchorEnabled?:unknown;visualBoardChildCreateEnabled?:unknown;visualBoardLeafReparentEnabled?:unknown;visualBoardLeafGroupEnabled?:unknown;visualBoardLeafUngroupEnabled?:unknown;visualBoardLeafInverseEnabled?:unknown;presenceReview?:unknown;workspaceAlertReview?:unknown;workspaceQuietControl?:unknown;virginEpochOperator?:unknown;visualBoardHistoryEnabled?:unknown }>("session");
  if (recoveryToken || activationToken) return;
virginEpochOperator.clear();quietControl.clear();workspaceAlerts.clear();presenceChrome.clear();presenceAdmin.clear();currentPresenceReview=undefined;
sessionEpoch++;ranks.clear();taskPageCache.clear();folderPageCache.clear();documentPageCache.clear();editableDocumentPageCache.clear();documentVersionCache.clear();taskDetailCache.clear();
  mountedRefresh.cancel();cancelSessionChecks();
  serviceLauncher.clear();
  verifiedSession = true; verifiedAdmin = serverConsoleAllowed(session);
  confirmedAccount = session.accountId;
  visualBoardReadEnabled=session.visualBoardReadEnabled===true;visualBoardCommentsEnabled=session.visualBoardCommentsEnabled===true;visualBoardLiveEnabled=session.visualBoardLiveEnabled===true;visualBoardRootCreateEnabled=session.visualBoardRootCreateEnabled===true;visualBoardRootLabelEnabled=session.visualBoardRootLabelEnabled===true;visualBoardRootDeleteEnabled=session.visualBoardRootDeleteEnabled===true;visualBoardConnectorCreateEnabled=session.visualBoardConnectorCreateEnabled===true;visualBoardConnectorMutationEnabled=session.visualBoardConnectorMutationEnabled===true;visualBoardConnectorReanchorEnabled=session.visualBoardConnectorReanchorEnabled===true;visualBoardChildCreateEnabled=session.visualBoardChildCreateEnabled===true;visualBoardLeafReparentEnabled=session.visualBoardLeafReparentEnabled===true;visualBoardLeafGroupEnabled=session.visualBoardLeafGroupEnabled===true;visualBoardLeafUngroupEnabled=session.visualBoardLeafUngroupEnabled===true;visualBoardLeafInverseEnabled=session.visualBoardLeafInverseEnabled===true;visualBoardHistoryEnabled=session.visualBoardHistoryEnabled===true;
  profileDetails.clear();profileDetailsScope=verifiedProfileDetailsScope(session.profileDetailsScope);notificationServerScope=verifiedProfileDetailsScope(session.serverScope);
  bindNativeAccount(session.accountId);
  library.clear();library.setRankTransport();
  const rankEpoch=sessionEpoch;
  const capabilities=session.accountId?await ranks.start({account:session.accountId,epoch:rankEpoch}):undefined;
  if(rankEpoch!==sessionEpoch||!verifiedSession||confirmedAccount!==session.accountId)return;
  if(capabilities?.treeSibling)library.setRankTransport(capabilities.treeCross?ranks.tree:{read:ranks.tree.read,move:ranks.tree.move});
  shortcutSettings.show(session.accountId);
  inboxPreference.show(session.accountId);
  badgePreference.show(session.accountId,notificationServerScope);
  const saved = session.accountId ? sessionCache.load(session.accountId) : undefined;
  const previous = sessionCache.previousAccount();
  // An internally-generated URL belongs to its verified account, unlike a
  // fresh explicit deep link. Native restart URLs likewise identify old tabs.
  const routeOwner = history.state?.pharaWorkspaceAccount;
  if ((Number.isSafeInteger(routeOwner) && routeOwner !== session.accountId) || (nativeShell.available && previous && previous !== session.accountId)) clearPrivateRoute();
  const link = documentLocation();
  const explicitSpace = spaceLocation();
  const consoleEntry=consoleRequested(); const launcher = launcherRequested() || (consoleEntry&&!verifiedAdmin);
  const calendarEntry=calendarRequested();
  const requestedAccount = !link && !launcher && !calendarEntry ? (consoleEntry?"system-console":accountView(location.search)) : undefined;
  const explicitAccount = requestedAccount === "system-console" && !verifiedAdmin ? undefined : requestedAccount;
  const restore = !explicitAccount && !launcher && !calendarEntry && !link && !nativeShell.newTab && (!explicitSpace || explicitSpace === saved?.space) ? saved : undefined;
  const restoredLauncher = restore?.view === "launcher" || (restore?.view==="system-console"&&!verifiedAdmin);
  restoringWorkspace = true;
  tasksEnabled = session.tasksEnabled !== false;
  for (const control of account.querySelectorAll<HTMLElement>("[data-task-feature]")) control.hidden = !tasksEnabled;
  workspace.setTasksEnabled(tasksEnabled);
  workspace.identity(session.email);
  settingsPages.showAccount(session.email, verifiedAdmin,session.accountId);
  profileIdentity.show(session.email,session.accountId,session.profile);
  sidebarLayout.showAccount(session.email, session.accountId);
  tasks.setRankClient(tasksEnabled&&capabilities?.kanbanSibling?ranks:undefined);
  tasks.showAccount(session.email, session.accountId,sessionEpoch);
  workspace.setAdmin(verifiedAdmin);
  if(consoleEntry&&!verifiedAdmin){const url=new URL(location.href);writeServiceRoute(url,"launcher");history.replaceState(null,"",url);nativeShell.setService("launcher");}
  show(account);
currentPresenceReview=notificationServerScope&&parsePresenceReviewCapabilities(session.presenceReview,notificationServerScope)?session.presenceReview:undefined;presenceChrome.sync(currentPresenceReview,{accountId:confirmedAccount,epoch:sessionEpoch,serverScope:notificationServerScope});void workspaceAlerts.sync(session.workspaceAlertReview);quietControl.sync(session.workspaceQuietControl);virginEpochOperator.sync(session.virginEpochOperator);presenceAdmin.sync(currentPresenceReview,confirmedAccount,sessionEpoch,verifiedSession&&verifiedAdmin,account.dataset.activeView==="system-console");
cliAccess.showAccount(session.admin);
  const explicitCLI=cliApproval.sync();
  if (documentLocation()) workspace.open("documents");
  else if (explicitAccount) workspace.open(explicitAccount);
  else if (launcher || restoredLauncher) workspace.open("launcher");
  else if (calendarEntry) workspace.open("calendar");
  else if (nativeShell.newTab) workspace.open("spaces-directory");
  else if (restore) workspace.open(restore.view);
  // Old account view remains a compatibility shell for explicit return URLs
  // and saved view enums. The user-facing destination is the shared overlay.
  const legacyView=explicitAccount??restore?.view;
  if(explicitCLI||legacyView==="account-settings"||legacyView==="appearance"){
    const opened=liveSettings.open(explicitCLI||legacyView==="account-settings"?"security":"appearance");
    if(opened&&explicitCLI)requestAnimationFrame(()=>{if(verifiedSession&&liveSettings.isOpen()&&!accountPanels.security.hidden)cliApproval.focusIfPending();});
  }
  if (verifiedAdmin) {serverAudit.show();adminUsers.show();adminDiagnostics.show();}
  if (verifiedAdmin) {
    void loadDomains();
    void loadSessionSettings();
    void loadPasswordPolicySettings();
  }
  const spaces: SpaceView = { ...session, request: 0 };
  spaceView = spaces;
  createSpace.hidden = !session.admin;
  createSpace.reset();
  spaceNavigation.startAccount(session.admin, tasksEnabled);
  if(capabilities?.personalRail&&session.accountId)void spaceNavigation.startRank(ranks.rail,session.accountId,tasksEnabled);
  spaceAccess.hidden = true;
  spaceSettings.hidden = true;
  settingsPages.setSpace(false, true);
  workspace.space();
  spaceSelect.replaceChildren();
  // A restored directory without a selected space must not implicitly mount
  // the first option and overwrite a later search on its authority response.
  void loadSpaces(spaces, explicitSpace ?? restore?.space, link, Boolean(explicitAccount || launcher || calendarEntry || restoredLauncher || restore?.view==="calendar" || restore?.view==="system-console" || (restore?.view==="spaces-directory"&&!explicitSpace&&!restore.space) || nativeShell.newTab) && !link, restore).catch(error => {
    if (spaceView === spaces) {
      settingsPages.setSpace(false);
      showError(error, "Не удалось загрузить пространства.");
    }
  }).finally(() => { if (spaceView === spaces) { restoringWorkspace = false; rememberWorkspace(); } });
  const state = { admin: session.admin, teams: [], rosterRequest: 0 };
  teamView = state;
  createTeam.hidden = !session.admin;
  createTeam.reset();
  addTeamMember.reset();
  teamPicker.hidden = true;
  teamRoster.hidden = true;
  emptyTeams.hidden = true;
  teamSelect.replaceChildren();
  teamMembers.replaceChildren();
  void loadTeams(state).catch(error => {
    if (teamView === state) showError(error, "Не удалось загрузить команды.");
  });
}

async function loadSpaces(state: SpaceView, preferred?: number, link?: DocumentLocation, chooseSpace = false, restore?: WorkspaceLocation) {
  const request=state.request;
  const [spaces, recent] = await Promise.all([api<Space[]>("/api/spaces"), spaceNavigation.preferredSpace()]);
  if (spaceView !== state||state.request!==request) return;
  state.spaces=spaces;pruneSpaceViews(spaces);
  settingsPages.consoleMetric("spaces",spaces.length);spaceSelect.replaceChildren(...spaces.map(space => new Option(space.name, String(space.id))));
  const candidate = preferred ?? recent;
  if (chooseSpace) spaceSelect.value = "";
  else if (spaces.some(space => space.id === candidate)) spaceSelect.value = String(candidate);
  spaceNavigation.setSpaces(spaces);
  const accessible = link && spaces.some(space => space.id === link.spaceId && space.role);
  const loaded = await loadSpace(state, "", accessible ? link : undefined);
  if (restore?.space && String(restore.space) === state.loaded && loaded && spaceView === state && account.dataset.activeView === restore.view) {
    if (restore.view === "documents" && !link) {
      if (restore.document) await library.follow(restore.document);
      else if (restore.folder) await library.restoreFolder(restore.folder);
    } else if (restore.view === "tasks" && restore.tasks) tasks.restoreLocation(restore.tasks);
  }
  if (link && !accessible && spaceView === state) message.textContent = "Документ недоступен.";
}

async function openTaskFromView(view: View, spaceID: number, taskID: number, commentId?: number, current = () => true) {
  const state = spaceView;
  const id = String(spaceID);
  const stillOpen = () => current() && spaceView === state && account.dataset.activeView === view;
  if (!tasksEnabled || !state || !stillOpen()) return;
  if (state.loaded !== id) {
    const request = state.request;
    if (!await library.canLeave() || !stillOpen() || state.request !== request) return;
    if (!Array.from(spaceSelect.options).some(option => option.value === id)) {
      const spaces = await api<Space[]>("/api/spaces");
      if (!stillOpen() || state.request !== request) return;
      if (!spaces.some(space => space.id === spaceID && space.role)) throw new Error("library-access");
      state.spaces=spaces;settingsPages.consoleMetric("spaces",spaces.length);spaceSelect.replaceChildren(...spaces.map(space => new Option(space.name, String(space.id))));
      spaceNavigation.setSpaces(spaces);
    }
    spaceSelect.value = id;
    library.clear();
    const loaded = await loadSpace(state);
    if (!stillOpen() || state.request !== request + 1) return;
    if (!loaded) throw new Error("library-access");
  }
  workspace.open("tasks", true);
  tasks.showCard(taskID, commentId);
}

async function openDocumentNotification(view: View, spaceID: number, documentID: number, current = () => true) {
  const state = spaceView;
  const id = String(spaceID);
  const stillOpen = () => current() && spaceView === state && account.dataset.activeView === view;
  if (!state || !stillOpen() || !await library.canLeave() || !stillOpen()) return;
  if (state.loaded !== id) {
    const request = state.request;
    if (!Array.from(spaceSelect.options).some(option => option.value === id)) {
      const spaces = await api<Space[]>("/api/spaces");
      if (!stillOpen() || state.request !== request) return;
      if (!spaces.some(space => space.id === spaceID && space.role)) throw new Error("library-access");
      state.spaces=spaces;settingsPages.consoleMetric("spaces",spaces.length);spaceSelect.replaceChildren(...spaces.map(space => new Option(space.name, String(space.id))));
      spaceNavigation.setSpaces(spaces);
    }
    spaceSelect.value = id; library.clear();
    const loaded = await loadSpace(state);
    if (!stillOpen() || state.request !== request + 1) return;
    if (!loaded) throw new Error("library-access");
  }
  workspace.open("documents", true);
  await library.follow(documentID);
}

function mountedAuthority(state:SpaceView):WorkspaceAuthority|undefined{
  const id=state.loaded??(state.settings?state.selected:undefined);
  if(!verifiedSession||account.hidden||spaceView!==state||!Number.isSafeInteger(confirmedAccount)||!confirmedAccount||state.accountId!==confirmedAccount||!id||state.selected!==id||spaceSelect.value!==id||(!state.role&&!state.settings))return;
  return {accountId:confirmedAccount,origin:location.origin,space:id,epoch:sessionEpoch,request:state.request};
}
function clearSpaceSettings(){
  cliAccess.clearSpace();spaceAudit.clear();spaceOwner.textContent="";spaceTimeZoneInput.value="";spaceDomainInput.value="";spaceTeamSelect.replaceChildren();spaceRoleSelect.value="";spaceOwnerChange.reset();spaceOwnerTOTP.reset();spaceSettings.hidden=true;settingsPages.setSpace(false);
}
function clearMountedSpace(state:SpaceView){
 boardRead.clear();
  state.loaded=undefined;state.role=undefined;state.detail=undefined;state.settings=undefined;spaceAccess.hidden=true;spaceAccess.textContent="";workspace.space();library.clear();tasks.setSpace();clearDocumentSearch();clearSpaceSettings();workspace.setBoardAvailable(false);
}
function applySpaceDetail(state:SpaceView,detail:SpaceDetail,preferredTeam="",warm=false,explicitSettings=false){
  const previous=state.detail,priorSettings=state.settings,id=String(detail.id),settings=detail.settings;
  state.detail=detail;state.role=detail.role;state.loaded=detail.role?id:undefined;state.settings=settings;
  workspace.space(detail.name);
  if(!warm){spaceNavigation.selected(detail.id);spaceNavigation.visited(detail.id);library.show(id,detail.role,state.email,state.accountId);if(tasksEnabled)tasks.setSpace(id,mountedAuthority(state));}
  spaceAccess.textContent=detail.role?`Роль для документов · ${roleLabels[detail.role]}`:"Доступ к документам отсутствует.";spaceAccess.classList.toggle("visually-hidden",Boolean(detail.role));spaceAccess.hidden=false;
 refreshBoardRead();
  if(!settings){clearSpaceSettings();if(warm&&priorSettings&&account.dataset.activeView==="settings")workspace.open("overview");return;}
  if(!warm||!priorSettings){cliAccess.showSpace(id);spaceAudit.show(`/api/spaces/${id}/audit`);}
  spaceOwner.textContent=`Владелец · ${settings.ownerEmail}`;
  // Refresh only unchanged controls. A focus refresh must not wipe a form the
  // user is editing, but a revoked manager loses its whole settings surface.
  if(!warm||explicitSettings||!previous||spaceTimeZoneInput.value===previous.timeZone)spaceTimeZoneInput.value=detail.timeZone;
  if(!warm||explicitSettings||!priorSettings||spaceDomainInput.value===priorSettings.domains.join("\n"))spaceDomainInput.value=settings.domains.join("\n");
  const selectedTeam=preferredTeam||spaceTeamSelect.value,oldRole=spaceRoleSelect.value,previousTeamRole=priorSettings?.teams.find(team=>String(team.id)===selectedTeam)?.role;
  if(!warm||explicitSettings||JSON.stringify(priorSettings?.teams)!==JSON.stringify(settings.teams)){
    spaceTeamSelect.replaceChildren(...settings.teams.map(team=>new Option(`${team.name} · ${roleLabels[team.role]}`,String(team.id))));
    if(settings.teams.some(team=>String(team.id)===selectedTeam))spaceTeamSelect.value=selectedTeam;
    if(!warm||explicitSettings||oldRole===previousTeamRole||spaceTeamSelect.value!==selectedTeam)spaceRoleSelect.value=settings.teams.find(team=>String(team.id)===spaceTeamSelect.value)?.role??"";
  }
  spaceTeam.hidden=settings.teams.length===0;
  if(!warm||explicitSettings){spaceOwnerChange.reset();spaceOwnerTOTP.reset();}
  spaceOwnerChange.hidden=!state.admin;spaceOwnerTOTP.hidden=!state.admin||state.email===settings.ownerEmail;spaceSettings.hidden=false;settingsPages.setSpace(true);
}
function validSpaceSummary(space:Space){return !!space&&Number.isSafeInteger(space.id)&&space.id>0&&typeof space.name==="string"&&typeof space.emoji==="string"&&["","reader","editor"].includes(space.role)&&typeof space.canManage==="boolean";}
function validSpaceDetail(detail:SpaceDetail,id:string){const settings=detail?.settings;return validSpaceSummary(detail)&&String(detail.id)===id&&typeof detail.timeZone==="string"&&detail.canManage===Boolean(settings)&&(!settings||typeof settings.ownerEmail==="string"&&Array.isArray(settings.domains)&&settings.domains.every(v=>typeof v==="string")&&Array.isArray(settings.teams)&&settings.teams.every(t=>Number.isSafeInteger(t.id)&&t.id>0&&typeof t.name==="string"&&["","reader","editor"].includes(t.role)));}
function setWarmSpaces(state:SpaceView,spaces:Space[]){
  pruneSpaceViews(spaces);
  if(JSON.stringify(state.spaces)===JSON.stringify(spaces))return;
  state.spaces=spaces;const id=spaceSelect.value;spaceSelect.replaceChildren(...spaces.map(space=>new Option(space.name,String(space.id))));spaceSelect.value=id;spaceNavigation.setSpaces(spaces);
}
function revokeMountedSpace(state:SpaceView,id:string){
  forgetSpaceView(id);
  mountedRefresh.cancel();state.request++;navigationSelection++;library.revokeAuthority();clearMountedSpace(state);
  state.selected=undefined;settingsPages.consoleMetric("spaces",undefined);setWarmSpaces(state,(state.spaces??[]).filter(s=>String(s.id)!==id));spaceSelect.value="";spaceNavigation.selected();
  if(["overview","documents","tasks","board","settings","search"].includes(account.dataset.activeView??""))workspace.open("spaces-directory");
  message.textContent="Доступ к пространству изменился. Выберите доступное пространство.";rememberWorkspace();
}
async function refreshMountedSpace(state:SpaceView,preferredTeam="",explicitSettings=false){
  const authority=mountedAuthority(state);if(!authority)return false;
  const id=authority.space,ticket=mountedRefresh.begin(authority,()=>mountedAuthority(state));let authorized=true;
  try{await refreshAuthorizedWorkspace({signal:ticket.signal,valid:ticket.valid,
    detail:signal=>api<SpaceDetail>(`/api/spaces/${id}`,undefined,"GET",signal),
    apply(detail){
      if(!validSpaceDetail(detail,id)){authorized=false;revokeMountedSpace(state,id);return false;}
      if(!detail.role&&!detail.settings){authorized=false;revokeMountedSpace(state,id);return false;}
      if(detail.role!==state.role||Boolean(detail.settings)!==Boolean(state.settings)){
        forgetSpaceView(id);
        // Clear all data belonging to the former privilege before mounting the
        // newly authorized scope, without waiting for any secondary response.
        mountedRefresh.cancel();state.request++;navigationSelection++;if(state.role==="editor"&&detail.role!=="editor")library.revokeAuthority();clearMountedSpace(state);setWarmSpaces(state,(state.spaces??[]).map(space=>String(space.id)===id?{id:detail.id,name:detail.name,emoji:detail.emoji,role:detail.role,canManage:detail.canManage}:space));applySpaceDetail(state,detail,preferredTeam);
        if(!detail.role&&["overview","documents","tasks","board","search"].includes(account.dataset.activeView??""))workspace.open("settings");
        authorized=Boolean(detail.role);return false;
      }
      applySpaceDetail(state,detail,preferredTeam,true,explicitSettings);return true;
    },
    async secondary(signal,valid){
      try{const spaces=await api<Space[]>("/api/spaces",undefined,"GET",signal);if(!valid())return;
        if(!Array.isArray(spaces)||spaces.some(space=>!validSpaceSummary(space))||new Set(spaces.map(space=>space.id)).size!==spaces.length){authorized=false;revokeMountedSpace(state,id);setWarmSpaces(state,[]);return;}
        const selected=spaces.find(space=>String(space.id)===id);
        if(!selected||selected.role!==state.role||selected.canManage!==Boolean(state.settings)){
          authorized=false;revokeMountedSpace(state,id);settingsPages.consoleMetric("spaces",spaces.length);setWarmSpaces(state,spaces);return;
        }
        settingsPages.consoleMetric("spaces",spaces.length);setWarmSpaces(state,spaces);
      }catch(error){if(!valid())return;const status=accessFailure(error);if(status){if(status===401)invalidateBoundSession();else{authorized=false;revokeMountedSpace(state,id);setWarmSpaces(state,[]);}return;}/* A temporary list failure cannot erase an authorized mounted view. */}
      if(!valid())return;
      const view=account.dataset.activeView;if(view==="documents"||view==="overview")await library.refreshMounted(signal);else if(view==="tasks")await tasks.refreshMounted(signal,authority);
    },
    revoke(status){authorized=false;if(status===401)invalidateBoundSession();else revokeMountedSpace(state,id);},
    failure(error){if(explicitSettings)showError(error,"Не удалось обновить пространство.");},
  });return authorized&&spaceView===state&&state.loaded===id;}
  finally{ticket.finish();}
}
async function loadSpace(state: SpaceView, preferredTeam = "", link?: DocumentLocation) {
  const id=spaceSelect.value;
  if(!link&&state.selected===id&&mountedAuthority(state))return refreshMountedSpace(state,preferredTeam,true);
  mountedRefresh.cancel();const request=++state.request;state.selected=id;clearMountedSpace(state);settingsPages.setSpace(false,true);
  if(!id){settingsPages.setSpace(false);spaceNavigation.selected();return;}
  try{
    const detail=await api<SpaceDetail>(`/api/spaces/${id}`);
    if(spaceView!==state||request!==state.request)return;
    if(!validSpaceDetail(detail,id)){forgetSpaceView(id);throw new Error("invalid-space-detail");}
    if(!detail.role&&!detail.settings){revokeMountedSpace(state,id);return;}
    if(!detail.role)forgetSpaceView(id);
    applySpaceDetail(state,detail,preferredTeam);
    if(link&&detail.role)await library.follow(link.documentId,link.mention);
    return Boolean(detail.role);
  }catch(error){if(spaceView===state&&request===state.request){const status=accessFailure(error);if(status===403||status===404){revokeMountedSpace(state,id);return;}if(status)forgetSpaceView(id);spaceNavigation.selected();settingsPages.setSpace(false);showError(error,"Не удалось открыть пространство.");}}
}
async function switchSpace(spaceID: number, view: View) {
  const state = spaceView;
  const id = String(spaceID);
  const selection = ++navigationSelection;
  if (!state || !Array.from(spaceSelect.options).some(option => option.value === id)) return;
  rememberCurrentSpaceView();
  const remembered=(authority:WorkspaceAuthority)=>{
    // Only the generic space name navigation uses the remembered content view.
    // Direct links, notifications, explicit settings and sidebar modules never do.
    const value=view==="overview"?spaceViewMemory.load(authority,state.role):undefined;
    return value?.view==="tasks"&&!tasksEnabled?undefined:value;
  };
  if (state.selected === id && (state.loaded === id || state.settings)) {
    const authority=mountedAuthority(state);if(!authority)return;
    const target=spaceSelectionView(remembered(authority)?.view??view,state.role,Boolean(state.settings));
    if(!target)return;
    spaceNavigation.visited(spaceID, true);
    // The existing mounted view already owns its document/card/layout state.
    if(account.dataset.activeView!==target)workspace.open(target,true);
    void revalidateSession();return;
  }
  const request = state.request;
  if (!await library.canLeave() || state !== spaceView || oldSelection(selection, request, state)) return;
  rememberCurrentSpaceView();
  spaceSelect.value = id;
  library.clear();
  await loadSpace(state);
  const authority=mountedAuthority(state);
  if (state !== spaceView || selection !== navigationSelection || state.request !== request + 1 || !authority || authority.space!==id) return;
  // The actual fresh space detail is applied before even reading the memory.
  // Task/document IDs remain navigation intent; their own fresh fetches decide
  // whether the selected object is accessible, never a cached content body.
  const saved=remembered(authority),target=spaceSelectionView(saved?.view??view,state.role,Boolean(state.settings));
  if(!target)return;
  workspace.open(target,true);
  // The initial selection was fenced above; subsequent same-space clicks
  // retain this mounted request. A real scope/view change still cancels it.
  const current=()=>{const now=spaceView===state&&mountedAuthority(state);return account.dataset.activeView===target&&!!now&&sameWorkspaceAuthority(authority,now);};
  if(!saved||saved.view!==target||!current())return;
  if(target==="documents"&&(saved.document||saved.folder)){
    pendingSpaceDocumentRestore=authority;
    try{
      if(saved.document)await library.follow(saved.document,undefined,current);
      else if(saved.folder)await library.restoreFolder(saved.folder,current);
    }finally{
      if(pendingSpaceDocumentRestore===authority){pendingSpaceDocumentRestore=undefined;if(current())rememberCurrentSpaceView();}
    }
  }else if(target==="tasks"&&saved.tasks)tasks.restoreLocation(saved.tasks);
}
function oldSelection(selection: number, request: number, state: SpaceView) {
  return selection !== navigationSelection || request !== state.request;
}
spaceTeamSelect.addEventListener("change", () => {
  spaceRoleSelect.value = spaceView?.settings?.teams.find(team => String(team.id) === spaceTeamSelect.value)?.role ?? "";
});

onSubmit(createSpace, async (data) => {
  const state = spaceView;
  if (!await library.canLeave() || !state || spaceView !== state) return;
  const space = await api<Space>("/api/spaces", { name: String(data.get("name")) });
  if (!state || spaceView !== state) return;
  message.textContent = "Пространство создано.";
  spaceNavigation.clearFilter();
  await loadSpaces(state, await library.canLeave() ? space.id : Number(state.selected));
}, "Не удалось создать пространство.");

onSubmit(spaceTimeZone, async (data) => {
  const state = spaceView;
  const id = state?.selected;
  if (!state?.settings || !id || id !== spaceSelect.value) return;
  const request = state.request;
  const timeZone = String(data.get("timeZone")).trim();
  await api(`/api/spaces/${id}/time-zone`, { timeZone }, "PUT");
  if (state !== spaceView || state.request !== request || id !== spaceSelect.value) return;
  if (spaceTimeZoneInput.value.trim() === timeZone) spaceTimeZoneInput.value = timeZone;
  message.textContent = "Часовой пояс пространства сохранён.";
}, "Не удалось сохранить часовой пояс пространства.", false);

onSubmit(spaceDomains, async (data) => {
  const state = spaceView;
  const id = spaceSelect.value;
  if (!await library.canLeave() || state !== spaceView || id !== spaceSelect.value) return;
  const domains = String(data.get("domains")).split(/\r?\n/).map(value => value.trim()).filter(Boolean);
  await api(`/api/spaces/${id}/domains`, { domains }, "PUT");
  if (!state || state !== spaceView || id !== spaceSelect.value) return;
  message.textContent = "Домены пространства сохранены.";
  await loadSpace(state, spaceTeamSelect.value);
}, "Не удалось сохранить домены пространства.", false);

onSubmit(spaceTeam, async (data) => {
  const state = spaceView;
  const id = spaceSelect.value;
  if (!await library.canLeave() || state !== spaceView || id !== spaceSelect.value) return;
  const team = String(data.get("team"));
  const role = String(data.get("role"));
  const route = `/api/spaces/${id}/teams/${team}`;
  if (role) await api(route, { role }, "PUT");
  else await api(route, undefined, "DELETE");
  if (!state || state !== spaceView || id !== spaceSelect.value) return;
  message.textContent = "Роль команды сохранена.";
  await loadSpace(state, team);
}, "Не удалось сохранить роль команды.", false);

onSubmit(spaceOwnerChange, async (data) => {
  const state = spaceView;
  const id = spaceSelect.value;
  await api(`/api/spaces/${id}/owner`, { email: String(data.get("email")) }, "PUT");
  if (!state || state !== spaceView || id !== spaceSelect.value) return;
  message.textContent = "Владелец назначен.";
  await loadSpace(state, spaceTeamSelect.value);
}, "Не удалось назначить владельца.", false);

onSubmit(spaceOwnerTOTP, async (data) => {
  const state = spaceView;
  const ownerEmail = state?.settings?.ownerEmail;
  if (!ownerEmail) return;
  await api("admin/owner-totp", { email: ownerEmail, identityConfirmed: data.has("identityConfirmed") });
  if (spaceView === state) message.textContent = "Ссылка для настройки TOTP отправлена владельцу.";
}, "Не удалось отправить ссылку для настройки TOTP.");

async function loadTeams(state: TeamView, preferredTeam?: number) {
  const teams = await api<Team[]>("teams");
  if (teamView !== state) return;
  state.teams = teams;settingsPages.consoleMetric("teams",teams.length);
  teamSelect.replaceChildren(...teams.map(team => new Option(team.name, String(team.id))));
  if (teams.some(team => team.id === preferredTeam)) teamSelect.value = String(preferredTeam);
  teamPicker.hidden = teams.length === 0;
  emptyTeams.hidden = teams.length > 0;
  await loadTeamRoster(state);
}

async function loadTeamRoster(state: TeamView) {
  const request = ++state.rosterRequest;
  const team = state.teams.find(item => item.id === Number(teamSelect.value));
  teamRoster.hidden = true;
  profileDetails.closeMember();teamMembers.replaceChildren();
  if (!team?.canManage) return;
  const route = `teams/${team.id}/members`;
  try {
    const members = await api<Member[]>(route);
    if (teamView !== state || request !== state.rosterRequest) return;
    emptyTeamRoster.hidden = members.length > 0;
    for (const member of members) {
      const row = document.createElement("li");
      row.textContent = member.leader ? member.email + " (руководитель)" : member.email;
      if (state.admin) {
        row.append(teamAction(state, team, member.leader ? "Снять роль руководителя" : "Назначить руководителем",
          () => api(route, { email: member.email, leader: !member.leader }, "PUT")));
      }
      if (state.admin || !member.leader) {
        row.append(teamAction(state, team, "Исключить",
          () => api(`${route}/${member.id}`, undefined, "DELETE")));
      }
      if(profileDetails.available()){const open=document.createElement("button");open.type="button";open.className="button-quiet";open.textContent="Рабочий профиль";open.addEventListener("click",()=>{if(teamView===state&&request===state.rosterRequest&&!teamRoster.hidden)void profileDetails.openMember(member.id,member.email);});row.append(open);}
      teamMembers.append(row);
    }
    teamRoster.hidden = false;
  } catch (error) {
    if (teamView === state && request === state.rosterRequest) showError(error, "Не удалось загрузить участников.");
  }
}

function teamAction(state: TeamView, team: Team, label: string, save: () => Promise<unknown>) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = label;
  button.addEventListener("click", async () => {
    message.textContent = "";
    button.disabled = true;
    try {
      await save();
      if (teamView !== state || Number(teamSelect.value) !== team.id) return;
      message.textContent = "Состав команды обновлён.";
      await loadTeamRoster(state);
    } catch (error) {
      if (teamView === state) showError(error, "Не удалось изменить состав команды.");
    } finally {
      button.disabled = false;
    }
  });
  return button;
}

teamSelect.addEventListener("change", () => {
  addTeamMember.reset();
  if (teamView) void loadTeamRoster(teamView);
});

onSubmit(createTeam, async (data) => {
  const state = teamView;
  const team = await api<Team>("teams", { name: String(data.get("name")) });
  if (!state || teamView !== state) return;
  message.textContent = "Команда создана.";
  await loadTeams(state, team.id);
}, "Не удалось создать команду.");

onSubmit(addTeamMember, async (data) => {
  const state = teamView;
  const team = teamSelect.value;
  await api(`teams/${team}/members`, { email: String(data.get("email")) }, "PUT");
  if (!state || teamView !== state || teamSelect.value !== team) return;
  message.textContent = "Участник добавлен.";
  addTeamMember.reset();
  await loadTeamRoster(state);
}, "Не удалось добавить участника.", false);

async function loadSessionSettings() {
  const submit = sessionSettings.querySelector<HTMLButtonElement>("button[type=submit]")!;
  submit.disabled = true;
  try {
    const result = await api<{ rememberDays: number }>("admin/session-settings");
    rememberDays.value = String(result.rememberDays);settingsPages.consoleMetric("rememberDays",result.rememberDays);
    submit.disabled = false;
  } catch (error) {
    showError(error, "Не удалось загрузить настройки входа.");
  }
}

function updatePasswordPolicyWarning() {
  passwordPolicyWarning.hidden = !validPasswordMinimum(passwordMinimum.valueAsNumber) || passwordMinimum.valueAsNumber >= 15;
}
passwordMinimum.addEventListener("input", updatePasswordPolicyWarning);

function setPasswordPolicyForm(result: {minimumLength:number; configurable:boolean}) {
  if (!validPasswordMinimum(result.minimumLength)) throw new Error("password-policy");
  passwordMinimum.value = String(result.minimumLength);
  passwordMinimum.disabled = passwordPolicySubmit.disabled = !result.configurable;
  passwordPolicyStatus.textContent = result.configurable ? "" : "Настройка пока недоступна: требуется обновление сервера.";
  updatePasswordPolicyWarning();
}

async function loadPasswordPolicySettings() {
  passwordMinimum.disabled = passwordPolicySubmit.disabled = true;
  passwordMinimum.value = "";
  passwordPolicyStatus.textContent = "";
  updatePasswordPolicyWarning();
  try {
    setPasswordPolicyForm(await api<{minimumLength:number;configurable:boolean}>("admin/password-policy"));
  } catch {
    passwordPolicyStatus.textContent = "Не удалось загрузить требования к паролю.";
  }
}

passwordPolicySettings.addEventListener("submit", async event => {
  event.preventDefault();
  if (passwordPolicySubmit.disabled || passwordMinimum.disabled || !verifiedAdmin) return;
  const epoch = sessionEpoch, minimumLength = passwordMinimum.valueAsNumber;
  if (!validPasswordMinimum(minimumLength)) return;
  passwordPolicySubmit.disabled = passwordMinimum.disabled = true;
  try {
    setPasswordPolicyForm(await api<{minimumLength:number;configurable:boolean}>("admin/password-policy", {minimumLength}, "PUT"));
    passwordPolicyStatus.textContent = "Требования к паролю сохранены.";
  } catch (error) {
    if (epoch !== sessionEpoch) return;
    if (error instanceof APIError && [401,403,409].includes(error.status)) {
      passwordPolicyStatus.textContent = "Изменение требований к паролю недоступно.";
      return;
    }
    passwordPolicyStatus.textContent = "Не удалось сохранить требования к паролю.";
    passwordPolicySubmit.disabled = passwordMinimum.disabled = false;
  }
});

async function loadDomains() {
  const submit = domains.querySelector<HTMLButtonElement>("button[type=submit]")!;
  submit.disabled = true;
  try {
    const result = await api<{ domains: string[] }>("admin/registration-domains");
    domainsInput.value = result.domains.join("\n");settingsPages.consoleMetric("domains",result.domains.length);
    submit.disabled = false;
  } catch (error) {
    showError(error, "Не удалось загрузить список доменов.");
  }
}

async function showLogin() {
  show(login);
  try {
    const result = await api<{ enabled: boolean }>("registration");
    openRegistration.hidden = !result.enabled;
  } catch {
    openRegistration.hidden = true;
  }
}

onSubmit(sessionSettings, async (data) => {
  const result = await api<{ rememberDays: number }>("admin/session-settings", { rememberDays: Number(data.get("rememberDays")) }, "PUT");
  rememberDays.value = String(result.rememberDays);settingsPages.consoleMetric("rememberDays",result.rememberDays);
  message.textContent = "Срок сохранения входа обновлён.";
}, "Не удалось сохранить настройки входа.", false);

onSubmit(domains, async (data) => {
  const values = String(data.get("domains")).split(/\r?\n/).map(value => value.trim()).filter(Boolean);
  const result = await api<{ domains: string[] }>("admin/registration-domains", { domains: values }, "PUT");
  domainsInput.value = result.domains.join("\n");settingsPages.consoleMetric("domains",result.domains.length);
  message.textContent = "Домены регистрации сохранены.";
}, "Не удалось сохранить домены.", false);

onSubmit(invite, async (data) => {
  await api("admin/invite", { email: String(data.get("email")) });
  message.textContent = "Приглашение отправлено.";
}, "Не удалось отправить приглашение.");

onSubmit(registration, async (data) => {
  await api("register", { email: String(data.get("email")) });
  message.textContent = "Если для этого адреса доступна регистрация, на почту придёт ссылка подтверждения.";
  await showLogin();
}, "Не удалось отправить запрос на регистрацию.");

onSubmit(resetRequest, async (data) => {
  await api("password-reset", { email: String(data.get("email")) });
  message.textContent = "Если адрес подтверждён, на почту придёт ссылка для смены пароля.";
  await showLogin();
}, "Не удалось отправить запрос на сброс пароля.");

onSubmit(passwordRecovery, async (data) => {
  const token = recoveryToken;
  await api("password-reset/complete", {
    token, password: String(data.get("password")), confirmation: String(data.get("confirmation")),
  });
  if (recoveryToken !== token) return;
  clearRecovery();
  message.textContent = "Пароль изменён. Войдите с новым паролем.";
  await showLogin();
}, "Не удалось сохранить новый пароль.", false);

onSubmit(totpRecovery, async (data) => {
  const token = recoveryToken;
  const password = String(data.get("password"));
  if (recoveryEnrollment.hidden) {
    const details = await api<{ secret: string }>("totp-recovery/prepare", { token, password });
    if (recoveryToken !== token) return;
    recoverySecret.textContent = details.secret;
    recoveryPassword.readOnly = true;
    recoveryEnrollment.hidden = false;
    recoveryCode.required = true;
    recoverySubmit.textContent = "Сохранить новый TOTP";
    recoveryCode.focus();
  } else {
    await api("totp-recovery/complete", { token, password, code: String(data.get("code")) });
    if (recoveryToken !== token) return;
    clearRecovery();
    message.textContent = "Второй фактор обновлён. Войдите с паролем и новым кодом.";
    await showLogin();
  }
}, "Действующий пароль не принят или сеанс восстановления истёк.", false);

document.querySelector("#open-password-reset")!.addEventListener("click", () => {
  clearRecovery();
  message.textContent = "";
  show(resetRequest);
});

document.querySelectorAll("[data-back-from-recovery]").forEach((button) => {
  button.addEventListener("click", () => {
    clearRecovery();
    message.textContent = "";
    void showLogin();
  });
});

openRegistration.addEventListener("click", () => {
  message.textContent = "";
  show(registration);
});
document.querySelector("#registration-back")!.addEventListener("click", () => void showLogin());

onSubmit(login, async (data) => {
  cancelSessionChecks();
  const result = await api<{ totpRequired: boolean; totpEnrollmentRequired?: boolean }>("login",
    { email: String(data.get("email")), password: String(data.get("password")), rememberMe: data.has("rememberMe") });
  if (result.totpEnrollmentRequired) {
    message.textContent = "Для входа настройте TOTP по ссылке от администратора.";
    return;
  }
  if (result.totpRequired) show(totp);
  else await loadAccount();
}, "Вход не выполнен. Проверьте данные или повторите попытку позже.");

onSubmit(totp, async (data) => {
  await api("totp", { code: String(data.get("code")) });
  await loadAccount();
}, "Код не принят. Дождитесь нового кода. Если сеанс проверки истёк, вернитесь к паролю.");

onSubmit(activation, async (data) => {
  await api("activate", { token: activationToken, password: String(data.get("password")), code: String(data.get("code") ?? "") });
  activationToken = "";
  document.querySelector<HTMLElement>("#secret")!.textContent = "";
  message.textContent = activationRequiresTOTP ? "Аккаунт активирован. Войдите с паролем и новым кодом из приложения." :
    "Адрес подтверждён. Войдите с выбранным паролем.";
  await showLogin();
}, "Не удалось активировать аккаунт.");

document.querySelector<HTMLButtonElement>("#back")!.addEventListener("click", () => {
  totp.reset();
  message.textContent = "";
  show(login);
});

async function endAccount(switching: boolean) {
  if (logout.disabled || switchAccount.disabled) return;
  cancelSessionChecks();
  logout.disabled = switchAccount.disabled = true;
  try {
    if (!await finishAccountSession({canLeave:()=>nativeShell.available?prepareCurrentTab():library.canLeave(),prepareSessionEnd:()=>nativeShell.prepareSessionEnd(),logout:()=>api("logout",{}),sessionEnded:()=>nativeShell.sessionEnded(),onDenied:()=>{message.textContent="Не удалось сохранить все вкладки этого сервера. Завершите редактирование и повторите выход.";}})) return;
    // Never retain another account's password or session when returning to login.
    login.reset();
    totp.reset();
    forgetWorkspace();
    message.textContent = switching ? "Войдите под другим аккаунтом." : "";
    await showLogin();
    if (switching) login.querySelector<HTMLInputElement>("input[name=email]")!.focus();
  } catch (error) {
    showError(error, "Не удалось завершить сеанс.");
  } finally {
    logout.disabled = switchAccount.disabled = false;
  }
}
logout.addEventListener("click", () => void endAccount(false));
switchAccount.addEventListener("click", () => void endAccount(true));

function beginRecovery(kind: "password-recovery" | "totp-recovery", token: string) {
  clearRecovery();
  activationToken = "";
  recoveryToken = token;
  message.textContent = "";
  show(kind === "password-recovery" ? passwordRecovery : totpRecovery);
  if (kind === "password-recovery") void refreshPasswordPolicyHint();
}

nativeAccountLink.addEventListener("submit", event => {
  event.preventDefault();
  if (!nativeShell.available || login.hidden) return;
  const link = accountLink(String(new FormData(nativeAccountLink).get("link") ?? ""), location.origin);
  nativeAccountLink.reset();
  if (!link) { message.textContent = "Введите действующую ссылку из письма для выбранного сервера."; return; }
  if (link.kind === "activate") {
    clearRecovery();
    activationToken = link.token;
    void start();
  } else beginRecovery(link.kind, link.token);
});

function openRecoveryLink(): boolean {
  const fields = new URLSearchParams(location.hash.slice(1));
  const passwordToken = fields.get("password-recovery");
  const totpToken = fields.get("totp-recovery");
  if (!passwordToken && !totpToken) return false;
  history.replaceState(null, "", location.pathname + location.search);
  beginRecovery(passwordToken ? "password-recovery" : "totp-recovery", passwordToken ?? totpToken ?? "");
  return true;
}

async function start() {
  if (openRecoveryLink()) return;
  if (activationToken) {
    const token = activationToken;
    history.replaceState(null, "", location.pathname + location.search);
    try {
      const details = await api<{ email: string; secret?: string; totpRequired: boolean }>("activation", { token });
      if (token !== activationToken) return;
      activationRequiresTOTP = details.totpRequired;
      document.querySelector<HTMLElement>("#activation-title")!.textContent = activationRequiresTOTP ?
        "Активация администратора" : "Подтверждение адреса";
      document.querySelector<HTMLElement>("#activation-email")!.textContent = details.email;
      document.querySelector<HTMLElement>("#secret")!.textContent = details.secret ?? "";
      document.querySelector<HTMLElement>("#activation-totp")!.hidden = !activationRequiresTOTP;
      activation.querySelector<HTMLInputElement>("input[name=code]")!.required = activationRequiresTOTP;
      show(activation);
      void refreshPasswordPolicyHint();
    } catch (error) {
      if (token !== activationToken) return;
      activationToken = "";
      await showLogin();
      showError(error, "Не удалось открыть активацию.");
    }
    return;
  }
  if (booting || bootShell.hidden) return;
  booting = true;
  window.clearTimeout(bootRetryTimer);
  try {
    const offline = offlineCalendar.shown();
    await loadAccount();
    if (offline && !account.hidden) workspace.open("calendar");
  } catch (error) {
    if (recoveryToken || activationToken) return;
    if (error instanceof APIError && [401,403].includes(error.status)) {
      if (Number.isSafeInteger(history.state?.pharaWorkspaceAccount) || (nativeShell.available && sessionCache.previousAccount())) clearPrivateRoute();
      sessionCache.clear();
      await showLogin();
    } else {
      // Do not turn a temporary connection failure into a logout.
      bootRetry.hidden = false;
      bootRetryTimer = window.setTimeout(() => void start(), 5000);
      if (!bootShell.hidden) void offlineCalendar.open();
    }
  } finally { booting = false; }
}

window.addEventListener("hashchange", () => {
  if (openRecoveryLink()) return;
  const token = new URLSearchParams(location.hash.slice(1)).get("activate");
  if (token) {
    clearRecovery();
    activationToken = token;
    void start();
  }
});

void start();

if (!nativeShell.available && "serviceWorker" in navigator) void navigator.serviceWorker.register("/workspace-shell-worker.js", { updateViaCache: "none" }).catch(() => { /* Online startup remains available. */ });
