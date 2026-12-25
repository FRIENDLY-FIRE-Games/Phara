const { app, BrowserWindow, Menu, dialog, ipcMain } = require("electron");
const fs = require("node:fs/promises");
const path = require("node:path");
const { spawn } = require("node:child_process");
const { ORIGIN, validateRelease, jsonResponse, downloadVerified } = require("./release.cjs");

app.setAppUserModelId("games.friendlyfire.phara");
app.enableSandbox();
const currentVersion = app.getVersion();
const currentBuild = Number(currentVersion.split(".").at(-1));
let window, installing = false;

function allowed(url) {
  try { return new URL(url).origin === ORIGIN; } catch { return false; }
}
function verifySender(event) {
  const sender = window?.webContents;
  const frame = event.senderFrame;
  if (!sender || event.sender !== sender || !frame ||
      frame.processId !== sender.mainFrame.processId || frame.routingId !== sender.mainFrame.routingId || !allowed(frame.url)) {
    throw new Error("untrusted-frame");
  }
  return sender.session;
}
function createWindow() {
  window = new BrowserWindow({
    width: 1280, height: 850, minWidth: 430, minHeight: 540,
    backgroundColor: "#111317", title: "Phara",
    webPreferences: {
      preload: path.join(__dirname,"preload.cjs"),
      contextIsolation: true, sandbox: true, nodeIntegration: false,
      nodeIntegrationInSubFrames: false, webSecurity: true,
      allowRunningInsecureContent: false, webviewTag: false,
      partition: "persist:phara"
    },
  });
  Menu.setApplicationMenu(null);
  const contents = window.webContents;
  contents.session.setPermissionRequestHandler((_contents,_permission,callback) => callback(false));
  contents.session.setPermissionCheckHandler(() => false);
  contents.setWindowOpenHandler(() => ({action:"deny"}));
  contents.on("will-frame-navigate", details => { if (!allowed(details.url)) details.preventDefault(); });
  contents.on("will-redirect", details => { if (!allowed(details.url)) details.preventDefault(); });
  contents.on("will-attach-webview", event => event.preventDefault());
  window.loadURL(ORIGIN + "/").catch(() => {
    if (!window?.isDestroyed()) dialog.showErrorBox("Phara","Не удалось подключиться к Phara. Проверьте интернет и запустите приложение снова.");
  });
}
ipcMain.handle("phara:info", event => {
  verifySender(event);
  return { platform:"windows", version:currentVersion, build:currentBuild };
});
ipcMain.handle("phara:install", async (event, version, requestId) => {
  const session = verifySender(event);
  if (installing || typeof version !== "string" || !/^1\.0\.[1-9]\d{0,9}$/.test(version)) throw new Error("invalid-version");
  if (requestId !== undefined && (typeof requestId !== "string" || !/^[0-9a-f-]{36}$/.test(requestId))) throw new Error("invalid-request");
  installing = true;
  let lastReport = 0;
  const report = progress => {
    if (!requestId) return;
    const now = Date.now();
    if (progress.stage === "downloading" && progress.received !== 0 && progress.received !== progress.total && now - lastReport < 100) return;
    lastReport = now;
    try { verifySender(event); event.senderFrame.send("phara:install-progress",requestId,progress); }
    catch { /* The original frame may have navigated; never interrupt verification. */ }
  };
  let directory;
  let launched = false;
  const fetcher = async url => {
    if (!allowed(url)) throw new Error("untrusted-release-origin");
    const cookies = await session.cookies.get({url:ORIGIN,name:"__Host-phara_session"});
    const cookie = cookies.find(item => item.secure && item.httpOnly && /^[A-Za-z0-9_-]{43}$/.test(item.value));
    if (!cookie) throw new Error("session-expired");
    // Only the first-party session is sent to the fixed HTTPS origin. It never crosses IPC.
    const response = await fetch(url,{headers:{Cookie:`__Host-phara_session=${cookie.value}`},
      redirect:"error",cache:"no-store",signal:AbortSignal.timeout(600000)});
    if (response.status === 401 || response.status === 403) throw new Error("session-expired");
    return response;
  };
  try {
    report({stage:"checking"});
    const keyPath = app.isPackaged ? path.join(process.resourcesPath,"release-key.spki") : path.join(__dirname,"build","release-key.spki");
    const release = validateRelease(await jsonResponse(await fetcher(ORIGIN+"/api/client-releases/windows")),version,currentBuild,await fs.readFile(keyPath));
    report({stage:"confirming"});
    const choice = await dialog.showMessageBox(window, {
      type:"question", title:"Обновление Phara", message:`Установить Phara ${release.version}?`,
      detail:`Текущая версия: ${currentVersion}. Приложение перезапустится после установки.`,
      buttons:["Установить","Позже"], defaultId:1, cancelId:1,
    });
    if (choice.response !== 0) return {status:"cancelled"};
    directory = await fs.mkdtemp(path.join(app.getPath("temp"),"phara-update-"));
    const installer = await downloadVerified(fetcher,release,directory,report);
    // Recheck authentication after the potentially long download, before execution.
    verifySender(event);
    const auth = await fetcher(ORIGIN+"/api/auth/session");
    if (!auth.ok) throw new Error("session-expired");
    await session.cookies.flushStore();
    report({stage:"ready"});
    report({stage:"installing"});
    const child = spawn(installer,[],{detached:true,stdio:"ignore"});
    await new Promise((resolve,reject) => { child.once("spawn",resolve); child.once("error",reject); });
    child.unref();
    launched = true;
    setTimeout(() => app.quit(),300);
    return {status:"started"};
  } finally {
    installing = false;
    if (directory && !launched) await fs.rm(directory,{recursive:true,force:true});
  }
});
if (!app.requestSingleInstanceLock()) app.quit();
else {
  app.on("second-instance", () => { if(window?.isMinimized()) window.restore(); window?.focus(); });
  app.whenReady().then(createWindow);
  app.on("window-all-closed", () => app.quit());
}
