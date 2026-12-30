import test from "node:test";
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {build} from "esbuild";
async function load(path){const b=await build({entryPoints:[path],bundle:true,format:"esm",platform:"node",write:false});return import("data:text/javascript;base64,"+Buffer.from(b.outputFiles[0].text).toString("base64"));}
const {currentBoardModuleScope,boardRequestInView}=await load("src/workspace-board-gate.ts");
const {workspaceViewMemory,rememberedSpaceView}=await load("src/workspace-session.ts");
const authority={accountId:7,origin:"https://fixture.invalid:8443",epoch:2,request:1,space:"1"};
test("Board sidebar capability requires exact current member and verified feature",()=>{
 for(const feature of [undefined,false,1,"true"])assert.equal(currentBoardModuleScope(feature,authority,"editor"),undefined);
 for(const role of ["",undefined,"manager","admin"])assert.equal(currentBoardModuleScope(true,authority,role),undefined);
 assert.equal(currentBoardModuleScope(true,undefined,"editor"),undefined);
 for(const bad of [{...authority,space:"01"},{...authority,space:"0"},{...authority,accountId:0}])assert.equal(currentBoardModuleScope(true,bad,"editor"),undefined);
 for(const role of ["reader","editor"])assert.deepEqual(currentBoardModuleScope(true,authority,role),{server:authority.origin,accountId:7,spaceId:1});
});
test("Board requests require active dedicated view and exact live-bound scope",()=>{
 const current=currentBoardModuleScope(true,authority,"editor");assert.equal(boardRequestInView(current,current,"board"),true);
 for(const view of ["overview","tasks","settings","documents",undefined])assert.equal(boardRequestInView(current,current,view),false);
 for(const s of [{...current,server:"https://else.invalid"},{...current,accountId:8},{...current,spaceId:2}])assert.equal(boardRequestInView(s,current,"board"),false);
 assert.equal(boardRequestInView(current,undefined,"board"),false);
});
test("Board never enters persisted rail rank or remembered private view",async()=>{
 assert.equal(rememberedSpaceView("board"),false);const m=workspaceViewMemory();m.save(authority,"editor",{view:"board",space:1});assert.equal(m.load(authority,"editor"),undefined);
 const html=await readFile("src/index.html","utf8"),view=await readFile("src/workspace-view.ts","utf8");const b=html.match(/<button[^>]+data-view="board"[^>]+>/);assert.ok(b);assert.match(b[0],/\bhidden\b/);assert.doesNotMatch(b[0],/data-sidebar-tab/);assert.match(html,/<section id="board-view"[^>]+\bhidden\b/);assert.match(view,/export const defaultSidebarTabs: SidebarTab\[\] = \["overview", "documents", "tasks"\]/);
});
