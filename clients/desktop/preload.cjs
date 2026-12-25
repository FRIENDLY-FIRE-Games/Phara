const { contextBridge, ipcRenderer } = require("electron");
if (location.origin === "https://phara.friendlyfire.games" && process.isMainFrame) {
  contextBridge.exposeInMainWorld("pharaNative", Object.freeze({
    getInfo: () => ipcRenderer.invoke("phara:info"),
    install: version => ipcRenderer.invoke("phara:install",version),
  }));
}
