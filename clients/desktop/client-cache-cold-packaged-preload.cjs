"use strict";
// Included only in the independently built disposable fixture package.
const {contextBridge,ipcRenderer}=require("electron");
contextBridge.exposeInMainWorld("coldFixtureGuest",Object.freeze({restore:(...args)=>ipcRenderer.invoke("cold-fixture:restore",...args)}));
