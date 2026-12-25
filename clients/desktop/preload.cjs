const { contextBridge, ipcRenderer } = require("electron");
if (location.origin === "https://phara.friendlyfire.games" && process.isMainFrame) {
  contextBridge.exposeInMainWorld("pharaNative", Object.freeze({
    getInfo: () => ipcRenderer.invoke("phara:info"),
    install: async (version,onProgress) => {
      if (typeof onProgress !== "function") return ipcRenderer.invoke("phara:install",version);
      const requestId = crypto.randomUUID();
      const listener = (_event,id,progress) => {
        if (id === requestId) onProgress(progress);
      };
      ipcRenderer.on("phara:install-progress",listener);
      try { return await ipcRenderer.invoke("phara:install",version,requestId); }
      finally { ipcRenderer.removeListener("phara:install-progress",listener); }
    },
  }));
}
