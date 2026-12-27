import {camera,interaction,panCamera,pointerStart,pointerMove,pointerEnd,worldToScreen,screenToWorld,viewportBounds,zoomCamera,wheelZoom,fitCamera,buildOverview,type Overview,SceneIndex,type WorldObject,type Camera,type Interaction,type Viewport,type Point} from "./geometry.js";
import type {StructuralBoardClient,Change,View as ClientView} from "./structural-client.js";
import type {LiveBoardClient} from "./live-client.js";
import type {BoardTextClient} from "./collaborative-text.js";
import type {LinkedReferenceGate} from "./linked-reference.js";
import type {CommentClient} from "./comment-client.js";
import {mountBoardComments} from "./comment-panel.js";
import {mountBoardTextEditor} from "./collaborative-text-editor.js";
import {ToolBoardClient,nearestAnchor,anchorPosition,type ToolKind} from "./tool-client.js";
import {drawLine,palette as toolColors,type PresentationScene,type Color,type Endpoint} from "./presentation.js";
import {BoardNavigation,NAV_PAGE,minimapCamera,focusBounds} from "./navigation.js";

// Standalone prototype: only synthetic callers mount this file. No API,
// credential, network, persistent storage or document HTML. A scoped injected
// synthetic client is optional; the ordinary prototype remains view-only.
export type CanvasPrototypeOptions={initialCamera?:Camera;labels?:ReadonlyMap<string,string>;client?:StructuralBoardClient;live?:LiveBoardClient;text?:BoardTextClient;tools?:ToolBoardClient;comments?:CommentClient;presentation?:PresentationScene;linked?:LinkedReferenceGate};
const MINI_WIDTH=164,MINI_HEIGHT=100,COLS=32,ROWS=20;
const MAX_PIXELS=8e6;
const clamp=(n:number,min:number,max:number)=>Math.max(min,Math.min(max,n));
function textLabel(value:unknown,fallback:string):string{return typeof value==="string"?(Array.from(value.slice(0,240)).slice(0,120).join("").replace(/[\u0000-\u001f\u007f]/g," ").trim()||fallback):fallback;}

function element<K extends keyof HTMLElementTagNameMap>(tag:K,className?:string):HTMLElementTagNameMap[K]{const node=document.createElement(tag);if(className)node.className=className;return node;}
function button(label:string,visible:string):HTMLButtonElement{const b=element("button");b.type="button";b.setAttribute("aria-label",label);b.textContent=visible;return b;}
function setBacking(canvas:HTMLCanvasElement,v:Viewport){
  const ratio=Math.min(2,Math.max(1,window.devicePixelRatio||1),Math.sqrt(MAX_PIXELS/(v.width*v.height)));
  const w=Math.max(1,Math.floor(v.width*ratio)),h=Math.max(1,Math.floor(v.height*ratio));
  if(canvas.width!==w)canvas.width=w;if(canvas.height!==h)canvas.height=h;
  return {x:w/v.width,y:h/v.height};
}

type Palette={background:string;surface:string;raised:string;edge:string;ink:string;muted:string;accent:string;soft:string};
function palette(root:HTMLElement):Palette{
  const style=getComputedStyle(root),color=(key:string,fallback:string)=>style.getPropertyValue(key).trim()||fallback;
  return {background:color("--canvas","#17191d"),surface:color("--surface","#202328"),raised:color("--raised","#2a2e35"),edge:color("--edge","#3a3e45"),ink:color("--ink","#f4f1ed"),muted:color("--muted","#aaa5a2"),accent:color("--accent","#ff914d"),soft:color("--accent-soft","#30221d")};
}
function drawObject(ctx:CanvasRenderingContext2D,o:WorldObject,c:Camera,v:Viewport,label:string,p:Palette,fill?:string){
  const origin=worldToScreen(c,v,o),w=o.width*c.scale,h=o.height*c.scale,frame=o.kind==="frame"||o.kind==="group";
  ctx.save();ctx.translate(origin.x,origin.y);ctx.rotate(o.angle);
  ctx.lineWidth=1;ctx.strokeStyle=p.edge;
  if(o.kind==="group")ctx.setLineDash([5,4]);
  if(o.kind!=="group"){ctx.fillStyle=fill??(o.kind==="sticky"?p.soft:frame?p.background:p.surface);ctx.fillRect(0,0,w,h);}
  ctx.strokeRect(0,0,w,h);ctx.setLineDash([]);
  // Bounded plain text only. Canvas fillText never evaluates markup/URLs.
  if(c.scale>=.18&&w>=18&&h>=12){ctx.fillStyle=fill?"#202328":frame?p.muted:p.ink;ctx.font="12px system-ui, sans-serif";ctx.textBaseline="top";ctx.save();ctx.beginPath();ctx.rect(0,0,w,h);ctx.clip();ctx.fillText(label,6,5,Math.max(1,w-12));ctx.restore();}
  ctx.restore();
}
function drawMinimap(ctx:CanvasRenderingContext2D,mini:HTMLCanvasElement,map:Overview|undefined,c:Camera,v:Viewport,p:Palette){
  const backing=setBacking(mini,{width:MINI_WIDTH,height:MINI_HEIGHT});ctx.setTransform(backing.x,0,0,backing.y,0,0);ctx.fillStyle=p.background;ctx.fillRect(0,0,MINI_WIDTH,MINI_HEIGHT);
  if(!map)return;
  const cw=MINI_WIDTH/COLS,ch=MINI_HEIGHT/ROWS;ctx.fillStyle=p.muted;
  for(let i=0;i<map.grid.length;i++)if(map.grid[i]){ctx.globalAlpha=Math.min(.85,.25+map.grid[i]/16);ctx.fillRect((i%COLS)*cw,Math.floor(i/COLS)*ch,Math.max(1,cw-1),Math.max(1,ch-1));}
  ctx.globalAlpha=1;
  const {bounds:b}=map,visible=viewportBounds(c,v),mx=(x:number)=>(x-b.minX)/(b.maxX-b.minX)*MINI_WIDTH,my=(y:number)=>(y-b.minY)/(b.maxY-b.minY)*MINI_HEIGHT;
  ctx.save();ctx.beginPath();ctx.rect(0,0,MINI_WIDTH,MINI_HEIGHT);ctx.clip();ctx.strokeStyle=p.accent;ctx.lineWidth=1.5;ctx.strokeRect(mx(visible.minX),my(visible.minY),Math.max(1,mx(visible.maxX)-mx(visible.minX)),Math.max(1,my(visible.maxY)-my(visible.minY)));ctx.restore();
  if(c.center.x<b.minX||c.center.x>b.maxX||c.center.y<b.minY||c.center.y>b.maxY){ctx.fillStyle=p.accent;ctx.beginPath();ctx.arc(clamp(mx(c.center.x),3,MINI_WIDTH-3),clamp(my(c.center.y),3,MINI_HEIGHT-3),2.5,0,Math.PI*2);ctx.fill();}
}

export function mountCanvasPrototype(host:HTMLElement,scene:SceneIndex,options:CanvasPrototypeOptions={}){
  const live=options.live,tools=options.tools;if(live&&tools)throw Error("tool creation is not supported by bound live transforms");const client=live?.board??tools?.board??options.client,emptyScene=new SceneIndex("10000000-0000-4000-8000-000000000000",[]);
  if(client)scene=client.snapshot().scene??emptyScene;
  const historical=options.presentation;if(historical){if(client||options.text||options.comments||options.linked||historical.scene!==scene)throw Error("historical preview is read-only");}
  const linked=options.linked;if(linked&&(!client||linked.board!==client||tools||live||options.text||options.comments))throw Error("linked cards require matching standalone board");
  const comments=options.comments;if(comments&&(!client||tools||live||options.text||client.scope.server!==comments.scope.server||client.scope.accountId!==comments.scope.accountId||client.scope.spaceId!==comments.scope.spaceId||client.snapshot().board?.id!==comments.board.id||client.snapshot().board?.generation!==comments.board.generation))throw Error("comments require matching admitted standalone structural board");
  const textClient=options.text;function matchingText(candidate:SceneIndex,view?:ClientView){if(!textClient)return false;const scope=textClient.scope,o=candidate.get(scope.objectId),b=view?.board;return candidate.boardId===scope.boardId&&o?.kind===scope.kind&&(!client||client.scope.server===scope.server&&client.scope.accountId===scope.accountId&&client.scope.spaceId===scope.spaceId&&b?.id===scope.boardId&&b.generation===scope.generation);}
  if(textClient&&!matchingText(scene,client?.snapshot()))throw Error("text scope does not match board object");
  const root=element("section","visual-board-prototype");if(tools)root.classList.add("has-tools");root.setAttribute("aria-label","Визуальная доска");
  const top=element("div","visual-board-toolbar"),title=element("strong");title.textContent="Доска";
  const out=element("output","visual-board-status");out.setAttribute("aria-live","polite");
  const minus=button("Уменьшить масштаб","−"),plus=button("Увеличить масштаб","+"),fit=button("Показать всю доску","По размеру");
  const handTool=button("Hand tool","H"),fitSelected=button("Fit selection","F");handTool.setAttribute("aria-pressed","false");fitSelected.disabled=true;top.append(title,out,handTool,minus,plus,fit,fitSelected);
  const creates=client&&!live&&!tools?[["frame",button("Create frame","Frame")],["sticky",button("Create sticky","Sticky")],["shape",button("Create shape","Shape")]] as const:[];
  const historyControls=!!client&&!live&&!tools,undo=button("Undo geometry edit","↶"),redo=button("Redo geometry edit","↷");if(historyControls)top.append(undo,redo);
  const exportAll=button("Export board SVG","SVG"),exportFrame=button("Export selected frame SVG","Frame SVG");const exportPNG=button("Export selected frame PNG","Frame PNG"),exportPDF=button("Export selected frame PDF","Frame PDF");let rasterPending=false;if(tools&&!textClient)top.append(exportAll,exportFrame,exportPNG,exportPDF);
  const refresh=button("Refresh board","Refresh"),retry=button("Retry board operation","Retry"),reconnect=button("Reconnect board","Reconnect");const duration=element("select"),startTimer=button("Start facilitator timer","Timer"),stopTimer=button("Stop facilitator timer","Stop timer"),toggleTimer=button("Hide facilitator timer","Hide timer"),timerOutput=element("output","visual-board-facilitator-timer");duration.setAttribute("aria-label","Facilitator timer duration");timerOutput.setAttribute("aria-label","Facilitator timer remaining");for(const seconds of [60,180,300,600]){const opt=element("option");opt.value=String(seconds);opt.textContent=String(seconds/60)+" min";duration.append(opt);}let hideTimer=false;if(live)top.append(duration,startTimer,stopTimer,toggleTimer,timerOutput);const startPresenter=button("Start presenting board","Present"),stopPresenter=button("Stop presenting board","Stop presenting"),followPresenter=button("Follow presenter","Follow"),unfollowPresenter=button("Unfollow presenter","Unfollow");let followSession:number|undefined;if(live)top.append(startPresenter,stopPresenter,followPresenter,unfollowPresenter);
  if(client){for(const [,control] of creates)top.append(control);top.append(refresh,retry);if(live)top.append(reconnect);}
  const commentButton=button("Open board comments","Comments");if(comments)top.append(commentButton);
  const stage=element("div","visual-board-stage"),surface=element("canvas","visual-board-surface");surface.tabIndex=0;surface.setAttribute("aria-label","Полотно: стрелки перемещение, плюс и минус масштаб, Escape снять выделение");
  const hint=element("p","visual-board-hint");hint.textContent="Пробел + перетаскивание или средняя кнопка — перемещение · Колесо — масштаб · Shift — выделение";
  const mini=element("canvas","visual-board-minimap");mini.setAttribute("aria-hidden","true");const miniControl=button("Navigate minimap","");miniControl.className="visual-board-minimap-control";miniControl.append(mini);
  const list=element("details","visual-board-object-panel"),summary=element("summary"),rows=element("div","visual-board-object-list"),treeTools=element("div","visual-board-tree-tools"),expandAll=button("Expand all frames","+"),collapseAll=button("Collapse all frames","−"),previousPage=button("Previous tree page","‹"),nextPage=button("Next tree page","›"),treeCount=element("output","visual-board-tree-count");summary.textContent="Объекты";rows.setAttribute("role","tree");rows.setAttribute("aria-label","Board object tree");treeCount.setAttribute("aria-live","polite");treeTools.append(expandAll,collapseAll,previousPage,nextPage,treeCount);list.append(summary,treeTools,rows);
  type Mode="select"|"hand"|"frame"|"sticky"|"text"|"shape"|"connector";
  let mode:Mode="select",connectorFrom:Endpoint|undefined,selectedLine:string|undefined,propertyKey="";
  const palettePanel=element("div","visual-board-tool-palette"),properties=element("section","visual-board-properties"),toolMessage=element("output","visual-board-tool-message");palettePanel.setAttribute("role","toolbar");palettePanel.setAttribute("aria-label","Board creation tools");properties.setAttribute("aria-label","Object properties");toolMessage.setAttribute("aria-live","polite");
  const toolButtons:readonly [Mode,HTMLButtonElement][]=[["select",button("Select objects","↖")],["hand",button("Pan board","H")],["sticky",button("Sticky tool","▧")],["text",button("Text tool","T")],["shape",button("Rectangle tool","□")],["frame",button("Frame tool","▣")],["connector",button("Connector tool","↗")]];
  const groupButton=button("Group selection","G"),duplicateButton=button("Duplicate selection","⧉"),deleteButton=button("Delete selection","⌫"),colorSelect=element("select"),widthInput=element("input"),heightInput=element("input"),rotateInput=element("input"),applyProperties=button("Apply geometry","Apply");colorSelect.setAttribute("aria-label","Object color");for(const c of Object.keys(toolColors)){const option=element("option");option.value=c;option.textContent=c;colorSelect.append(option);}
  for(const [input,name] of [[widthInput,"Object width"],[heightInput,"Object height"],[rotateInput,"Object rotation"]] as const){input.type="number";input.step="any";input.setAttribute("aria-label",name);const label=element("label");label.textContent=name;label.append(input);properties.append(label);}properties.append(colorSelect,applyProperties,toolMessage);for(const [,control] of toolButtons)palettePanel.append(control);palettePanel.append(groupButton,duplicateButton,deleteButton);const previewLayout=button("Preview frame layout copy","▣"),confirmLayout=button("Confirm frame layout duplicate","✓"),cancelLayout=button("Cancel frame layout copy","×"),layoutInfo=element("output","visual-board-layout-copy-note");layoutInfo.setAttribute("aria-live","polite");palettePanel.append(previewLayout,confirmLayout,cancelLayout);if(tools)stage.append(layoutInfo);for(const el of [previewLayout,confirmLayout,cancelLayout,layoutInfo])el.hidden=true;
  const linkedPanel=element("section","visual-board-linked-card"),linkedTitle=element("strong"),linkedDetail=element("p"),linkedRefresh=button("Refresh linked card","Refresh linked card");linkedPanel.setAttribute("aria-label","Linked reference card");const linkedEdit=button("Change linked task status","Change status"),linkedChoice=element("select"),linkedApply=button("Apply linked task status","Apply status"),linkedCancel=button("Cancel linked status change","Cancel"),linkedNotice=element("output");linkedChoice.setAttribute("aria-label","Linked task status");linkedNotice.setAttribute("aria-live","polite");linkedPanel.append(linkedTitle,linkedDetail,linkedRefresh,linkedEdit,linkedChoice,linkedApply,linkedCancel,linkedNotice);for(const control of [linkedEdit,linkedChoice,linkedApply,linkedCancel,linkedNotice])control.hidden=true;linkedPanel.hidden=true;if(linked)stage.append(linkedPanel);
  if(tools){stage.append(palettePanel,properties);}stage.append(surface,miniControl,list,hint);root.append(top,stage);host.append(root);
  const mainCtx=surface.getContext("2d"),miniCtx=mini.getContext("2d");if(!mainCtx||!miniCtx){root.remove();throw Error("Canvas2D unavailable");}
  let extent=scene.extent(),map=buildOverview(scene,{width:MINI_WIDTH,height:MINI_HEIGHT},COLS,ROWS);const labels=new Map<string,string>(),abort=new AbortController();
  if(options.labels&&extent)for(const o of scene.query(extent).items)labels.set(o.id,textLabel(options.labels.get(o.id),o.kind));
  let v:Viewport={width:1,height:1},state:Interaction=interaction(options.initialCamera??camera()),initialFit=!options.initialCamera,disposed=false,space=false,hand=false,frame=0,lastKeys="",lastSelection="";
  const navigation=new BoardNavigation(scene);
  let stats={visible:0,drawn:0,tested:0,visited:0};
  type Drag={pointerId:number;start:Point;last:Point;ids:readonly string[];dirty:boolean;preview?:SceneIndex;resize?:boolean;granted:boolean};
  let drag:Drag|undefined;
  const dragDelta=(d:Drag):Point=>({x:(d.last.x-d.start.x)/state.camera.scale,y:(d.last.y-d.start.y)/state.camera.scale});
  const moved=(d:Drag)=>Math.hypot(d.last.x-d.start.x,d.last.y-d.start.y)>=3;
  function preview(d:Drag){return d.resize?client!.previewResize(d.ids[0],dragDelta(d)):client!.previewMove(d.ids,dragDelta(d));}
  function updateDragPreview(){if(!drag||!drag.dirty)return;drag.dirty=false;drag.preview=undefined;if(client?.canEdit&&drag.granted&&(!live||live.hasLease)&&moved(drag)){try{drag.preview=preview(drag).scene;}catch{/* invalid candidate is not committed */}}}
  function resizeHandle(o:WorldObject,c=state.camera){return worldToScreen(c,v,{x:o.x+o.width*Math.cos(o.angle)-o.height*Math.sin(o.angle),y:o.y+o.width*Math.sin(o.angle)+o.height*Math.cos(o.angle)});}
  let cursor:Point|undefined;const publish=()=>live?.setPresence(cursor,state.selected);
  const textEditor=textClient?mountBoardTextEditor(stage,textClient):undefined;
  let placingComment=false;const commentPanel=comments?mountBoardComments(stage,comments,()=>{endDrag();end();placingComment=true;}):undefined;
  const unsubscribeComments=comments?.subscribe(v=>{commentButton.disabled=v.status==="revoked";if(v.status!=="ready"||!v.canComment)placingComment=false;});
  function syncTextLabel(){if(!textClient)return;const value=textClient.snapshot();if(matchingText(scene,client?.snapshot())&&value.status!=="revoked"&&value.status!=="conflict")labels.set(textClient.scope.objectId,textLabel(value.value,scene.get(textClient.scope.objectId)!.kind));else labels.delete(textClient.scope.objectId);}
  const unsubscribeText=textClient?.subscribe(v=>{syncTextLabel();if(v.status==="revoked"||v.status==="conflict"){mainCtx!.setTransform(1,0,0,1,0,0);mainCtx!.clearRect(0,0,surface.width,surface.height);}schedule();});syncTextLabel();
  function renderLinked(){if(!linked)return;const v=linked.snapshot(),o=v.objectId?scene.get(v.objectId):undefined,t=v.target;linkedPanel.hidden=!o||o.kind!=="reference"||v.status==="revoked";linkedTitle.textContent=t?.title??"Linked reference unavailable";linkedDetail.textContent=t?.task?`${t.task.number} · ${t.task.status}${t.task.archived?" · Archived":""} · version ${t.version}`:t?`Published document · version ${t.version}`:v.status==="loading"?"Checking access…":"No current access or target unavailable";linkedRefresh.disabled=v.status==="loading"||!o;const p=v.picker;linkedEdit.hidden=!linked.supportsStatus||!t?.canEditSource||t.kind!=="task"||!!p;linkedChoice.hidden=!p||p.loading||p.options.length===0;linkedApply.hidden=linkedChoice.hidden;linkedCancel.hidden=!p;const chosen=linkedChoice.value;linkedChoice.replaceChildren();if(p&&!p.loading){for(const item of p.options){const option=element("option");option.value=String(item.id);option.textContent=item.name;linkedChoice.append(option);}if(p.options.some(item=>String(item.id)===chosen))linkedChoice.value=chosen;}linkedApply.disabled=!linkedChoice.value;linkedNotice.textContent=v.notice??(p?.loading?"Checking legal transitions…":p&&!p.options.length?"No available status changes":"");linkedNotice.hidden=!linkedNotice.textContent;}
  const unsubscribeLinked=linked?.subscribe(()=>{renderLinked();mainCtx!.setTransform(1,0,0,1,0,0);mainCtx!.clearRect(0,0,surface.width,surface.height);schedule();});
  const label=(o:WorldObject)=>{const v=linked?.snapshot();if(o.kind==="reference"&&linked)return v?.objectId===o.id&&v.target?textLabel(v.target.title,"Linked reference"):"Linked reference";return labels.get(o.id)??(tools?.snapshot().presentation??historical)?.style(o.id)?.label??o.kind;};
  function updateList(focus=false){
    fitSelected.disabled=state.selected.length===0;miniControl.disabled=!map;const linkedSelection=state.selected.length===1&&scene.get(state.selected[0])?.kind==="reference"?state.selected[0]:undefined;linked?.select(linkedSelection);renderLinked();exportAll.disabled=!tools?.canEdit;exportFrame.disabled=!tools?.canEdit||state.selected.length!==1||scene.get(state.selected[0])?.kind!=="frame";exportPNG.disabled=exportPDF.disabled=rasterPending||exportFrame.disabled;updateToolControls();textEditor?.setVisible(!!textClient&&state.selected.length===1&&state.selected[0]===textClient.scope.objectId&&matchingText(scene,client?.snapshot()));
    if(!list.open)return;const primary=state.selected[0]??"";if(primary!==lastSelection){lastSelection=primary;if(primary)navigation.reveal(primary);}
    const view=navigation.snapshot(),key=JSON.stringify([view.revision,state.selected]);if(key===lastKeys&&!focus)return;lastKeys=key;
    const active=(document.activeElement as HTMLElement|null)?.dataset.boardObject,fragment=document.createDocumentFragment(),selected=new Set(state.selected);
    for(const row of view.rows){const o=scene.get(row.id);if(!o)continue;const b=button(label(o),label(o));b.dataset.boardObject=o.id;b.setAttribute("role","treeitem");b.setAttribute("aria-level",String(row.level));b.setAttribute("aria-posinset",String(row.position));b.setAttribute("aria-setsize",String(row.setSize));b.setAttribute("aria-selected",String(selected.has(o.id)));b.tabIndex=row.id===view.active?0:-1;b.style.setProperty("--tree-indent",String(row.level-1));if(row.expanded!==undefined){b.setAttribute("aria-expanded",String(row.expanded));const marker=element("span","visual-board-tree-arrow");marker.textContent=row.expanded?"▾":"▸";marker.dataset.treeToggle="1";marker.setAttribute("aria-hidden","true");b.prepend(marker);}fragment.append(b);}
    rows.replaceChildren(fragment);previousPage.disabled=view.offset===0;nextPage.disabled=view.offset+NAV_PAGE>=view.total;expandAll.disabled=view.total===0;collapseAll.disabled=view.total===0;treeCount.textContent=view.total?`${view.offset+1}–${Math.min(view.offset+NAV_PAGE,view.total)} / ${view.total}`:"0";
    if(focus||active){const buttons=Array.from(rows.querySelectorAll<HTMLButtonElement>("button")),target=buttons.find(b=>b.dataset.boardObject===(focus?view.active:active))??buttons.find(b=>b.dataset.boardObject===view.active)??summary;target.focus({preventScroll:true});
      // Scroll only the bounded object panel, never the outer workspace/canvas.
      if(target!==summary){const row=target.getBoundingClientRect(),panel=list.getBoundingClientRect(),tools=treeTools.getBoundingClientRect(),top=Math.max(panel.top,tools.bottom);if(row.top<top)list.scrollTop-=top-row.top;else if(row.bottom>panel.bottom)list.scrollTop+=row.bottom-panel.bottom;}}

  }
  function goTo(id:string){localNavigation();const o=scene.get(id);if(!o)return;endDrag();end();selectedLine=undefined;connectorFrom=undefined;navigation.focus(id);state={...state,selected:[id],camera:camera({x:(o.bounds.minX+o.bounds.maxX)/2,y:(o.bounds.minY+o.bounds.maxY)/2},state.camera.scale)};publish();schedule();}
  function paint(){
    frame=0;if(disposed)return;
    const rect=surface.getBoundingClientRect();if(rect.width<1||rect.height<1)return;
    v={width:rect.width,height:rect.height};if(initialFit){state=interaction(fitCamera(extent,v));initialFit=false;}live?.setCamera(state.camera);
    const backing=setBacking(surface,v),p=palette(root);mainCtx!.setTransform(backing.x,0,0,backing.y,0,0);mainCtx!.fillStyle=p.background;mainCtx!.fillRect(0,0,v.width,v.height);
    updateDragPreview();const culled=(drag?.preview??scene).visible(state.camera,v),selected=new Set(state.selected);
    const presentation=tools?.snapshot().presentation??historical;if(presentation)for(const l of presentation.visibleLines(viewportBounds(state.camera,v,16)))drawLine(mainCtx!,l,state.camera,v,selectedLine===l.line.id);
    for(const o of culled.items){const style=presentation?.style(o.id);drawObject(mainCtx!,o,state.camera,v,label(o),p,style?toolColors[style.color]:undefined);}
    // Overlay last so a selected frame is outlined even below its children.
    for(const o of culled.items){if(!selected.has(o.id))continue;const origin=worldToScreen(state.camera,v,o);mainCtx!.save();mainCtx!.translate(origin.x,origin.y);mainCtx!.rotate(o.angle);mainCtx!.strokeStyle=p.accent;mainCtx!.lineWidth=2;mainCtx!.strokeRect(0,0,o.width*state.camera.scale,o.height*state.camera.scale);mainCtx!.restore();}
    // Ghost geometry is never inserted into the current scene or hit index.
    const layout=tools?.frameLayoutPreview;if(layout&&state.selected.length===1&&state.selected[0]===layout.sourceId){for(const o of layout.ghosts){const origin=worldToScreen(state.camera,v,o);mainCtx!.save();mainCtx!.translate(origin.x,origin.y);mainCtx!.rotate(o.angle);mainCtx!.strokeStyle=p.accent;mainCtx!.lineWidth=2;mainCtx!.setLineDash([6,4]);mainCtx!.strokeRect(0,0,o.width*state.camera.scale,o.height*state.camera.scale);mainCtx!.restore();}}
    if(live){
      // Fixed maximum of 30 peers × 32 selected IDs. Overlay only visible peers
      // and selected objects; no DOM nodes or scene/index rebuild per cursor.
      const peerColors=["#62d9f5","#f5cb6b","#caa4ff","#87e6ab"],peers=live.snapshot().peers,byID=new Map<string,string>();
      for(const peer of peers){const color=peerColors[peer.participant%peerColors.length];for(const id of peer.selected)byID.set(id,color);if(peer.cursor){const at=worldToScreen(state.camera,v,peer.cursor);if(at.x>=0&&at.x<=v.width&&at.y>=0&&at.y<=v.height){mainCtx!.fillStyle=color;mainCtx!.beginPath();mainCtx!.moveTo(at.x,at.y);mainCtx!.lineTo(at.x+3,at.y+16);mainCtx!.lineTo(at.x+7,at.y+10);mainCtx!.lineTo(at.x+15,at.y+9);mainCtx!.closePath();mainCtx!.fill();mainCtx!.font="11px system-ui";mainCtx!.fillText(String(peer.accountId),at.x+17,at.y+12);}}}
      for(const o of culled.items){const color=byID.get(o.id);if(!color)continue;const at=worldToScreen(state.camera,v,o);mainCtx!.save();mainCtx!.translate(at.x,at.y);mainCtx!.rotate(o.angle);mainCtx!.strokeStyle=color;mainCtx!.lineWidth=2;mainCtx!.setLineDash([4,3]);mainCtx!.strokeRect(0,0,o.width*state.camera.scale,o.height*state.camera.scale);mainCtx!.restore();}
      if(state.selected.length===1){const o=(drag?.preview??scene).get(state.selected[0]);if(o&&["frame","group","sticky","text","shape"].includes(o.kind)){const h=resizeHandle(o);mainCtx!.fillStyle=p.accent;mainCtx!.fillRect(h.x-4,h.y-4,8,8);}}
    }
    if(tools&&connectorFrom?.anchor&&cursor){const o=scene.get(connectorFrom.anchor.objectId),from=o?anchorPosition(o,connectorFrom):undefined;if(from){const a=worldToScreen(state.camera,v,from),b=worldToScreen(state.camera,v,cursor);mainCtx!.save();mainCtx!.strokeStyle=toolColors.sky;mainCtx!.lineWidth=2;mainCtx!.setLineDash([6,4]);mainCtx!.beginPath();mainCtx!.moveTo(a.x,a.y);mainCtx!.lineTo(b.x,b.y);mainCtx!.stroke();mainCtx!.restore();}}
    if(tools&&state.selected.length===1){const o=(drag?.preview??scene).get(state.selected[0]);if(o&&["frame","group","sticky","text","shape"].includes(o.kind)){const h=resizeHandle(o);mainCtx!.fillStyle=p.accent;mainCtx!.fillRect(h.x-4,h.y-4,8,8);}}
    stats={visible:culled.items.length,drawn:culled.items.length,tested:culled.testedObjects,visited:culled.visitedNodes};
    drawMinimap(miniCtx!,mini,map,state.camera,v,p);
    const status=`${Math.round(state.camera.scale*100)}% · Выбрано: ${state.selected.length}`;const display=tools?`${status} · ${tools.snapshot().status}${tools.snapshot().message?" · "+tools.snapshot().message:""}`:live?`${status} · ${client!.snapshot().status} · ${live.snapshot().status} · ${live.snapshot().lease}`:client?`${status} · ${client.snapshot().status}`:status;if(out.textContent!==display)out.textContent=display;
    surface.classList.toggle("is-panning",Boolean(state.pan||drag));surface.classList.toggle("is-hand",hand||space);updateList();
  }
  function schedule(){if(!disposed&&!frame)frame=requestAnimationFrame(paint);}
  function inputFrame(event:MouseEvent):{point:Point;viewport:Viewport}|undefined{
    const rect=surface.getBoundingClientRect();if(rect.width<1||rect.height<1)return;
    // Use one geometry sample for pointer coordinates AND viewport center;
    // ResizeObserver/rAF may not have painted the latest layout yet.
    return {point:{x:event.clientX-rect.left,y:event.clientY-rect.top},viewport:{width:rect.width,height:rect.height}};
  }
  function release(pointerId:number){try{if(surface.hasPointerCapture(pointerId))surface.releasePointerCapture(pointerId);}catch{/* pointer already released */}}
  function end(pointerId=state.pan?.pointerId){if(pointerId===undefined||state.pan?.pointerId!==pointerId)return;state=pointerEnd(state,pointerId);release(pointerId);schedule();}
  function endDrag(pointerId=drag?.pointerId,commit=false,last?:Point){
    if(pointerId===undefined||drag?.pointerId!==pointerId)return;const finished=drag;drag=undefined;if(last)finished.last=last;release(pointerId);schedule();
    if(commit&&client?.canEdit&&finished.granted&&(!live||live.hasLease)&&moved(finished)){let changes:readonly Change[];try{changes=preview(finished).changes;}catch{live?.cancelTransform();return;}if(live)void live.commit(changes);else if(tools)void tools.structural(changes);else void client.apply(changes);}else live?.cancelTransform();
  }
  // Interactive controls reflect authorization and operation state immediately;
  // canvas paint can be delayed by a busy or background renderer.
  function localNavigation(){if(followSession!==undefined){followSession=undefined;updateControls();}}
  function syncPresenter(){const p=live?.snapshot().presenter;if(p&&followSession===p.session&&p.ownerParticipant!==live?.snapshot().participant&&client?.snapshot().status==="ready"&&!drag&&!state.pan){state={...state,camera:camera({x:p.camera.x,y:p.camera.y},p.camera.scale)};schedule();}}
  function updateControls(){
    if(client){exportAll.disabled=!tools?.canEdit;exportFrame.disabled=!tools?.canEdit||state.selected.length!==1||scene.get(state.selected[0])?.kind!=="frame";exportPNG.disabled=exportPDF.disabled=rasterPending||exportFrame.disabled;undo.disabled=!client.canUndo;redo.disabled=!client.canRedo;for(const [,control] of creates)control.disabled=!client.canEdit;refresh.disabled=tools?!tools.canRefresh:!client.canRefresh;retry.disabled=tools?!tools.canRetry:!client.canRetry||!!live&&live.snapshot().status!=="connected";if(live)reconnect.disabled=!["idle","offline"].includes(live.snapshot().status);if(live){const state=live.snapshot(),timer=state.timer,connected=state.status==="connected",host=timer?.ownerParticipant===state.participant;duration.hidden=startTimer.hidden=!connected||!client.canEdit||!!timer;duration.disabled=startTimer.disabled=state.timerBusy;stopTimer.hidden=!timer||!host||!connected||!client.canEdit;stopTimer.disabled=state.timerBusy;toggleTimer.hidden=!timer||!connected;toggleTimer.textContent=hideTimer?"Show timer":"Hide timer";toggleTimer.setAttribute("aria-label",hideTimer?"Show facilitator timer":"Hide facilitator timer");const secs=Math.ceil((timer?.remainingMs??0)/1000);timerOutput.hidden=!timer||hideTimer;timerOutput.textContent=timer&&!hideTimer?`${Math.floor(secs/60)}:${String(secs%60).padStart(2,"0")}`:"";const presenter=state.presenter,own=presenter?.ownerParticipant===state.participant,boardReady=client.snapshot().status==="ready";if(!presenter||presenter.session!==followSession||own||!connected||!boardReady)followSession=undefined;startPresenter.hidden=!connected||!boardReady||!client.canEdit||!!presenter;stopPresenter.hidden=!connected||!boardReady||!presenter||!own||!client.canEdit;startPresenter.disabled=stopPresenter.disabled=state.presenterBusy;followPresenter.hidden=!connected||!boardReady||!presenter||own||followSession===presenter.session;unfollowPresenter.hidden=!connected||!boardReady||!presenter||own||followSession!==presenter.session;}}
  }
  function clientChanged(next:ClientView){
    updateControls();
    // Clear captures and any previous scope pixels immediately on revoke/load.
    if(!next.scene){endDrag();end();state=interaction(state.camera);labels.clear();rows.replaceChildren();treeCount.textContent="0";lastKeys="";lastSelection="";for(const [ctx,canvas] of [[mainCtx!,surface],[miniCtx!,mini]] as const){ctx.setTransform(1,0,0,1,0,0);ctx.clearRect(0,0,canvas.width,canvas.height);} }
    if(comments&&(!next.scene||next.board?.id!==comments.board.id||next.board?.generation!==comments.board.generation))comments.revoke();
    if(textClient&&(next.status==="revoked"||next.status==="denied"||next.scene&&!matchingText(next.scene,next)))textClient.revoke();
    const newScene=next.scene??emptyScene;
    if(newScene!==scene){endDrag();scene=newScene;navigation.replace(scene,!next.scene);lastKeys="";extent=scene.extent();map=buildOverview(scene,{width:MINI_WIDTH,height:MINI_HEIGHT},COLS,ROWS);state={...state,selected:state.selected.filter(id=>scene.get(id)!==undefined)};syncTextLabel();}
    schedule();
  }
  function setMode(next:Mode){endDrag();end();mode=next;hand=next==="hand";handTool.setAttribute("aria-pressed",String(hand));connectorFrom=undefined;updateToolControls();schedule();}
  function toolTarget(){return selectedLine??(state.selected.length===1?state.selected[0]:undefined);}
  function textBusy(id:string|undefined){return !!textClient&&id===textClient.scope.objectId&&textClient.snapshot().status!=="revoked";}
  function updateToolControls(){if(!tools)return;const view=tools.snapshot(),editable=tools.canEdit,id=toolTarget(),o=id?scene.get(id):undefined,line=id?view.page?.lines.find(l=>l.id===id):undefined,style=id?view.presentation?.style(id):undefined,protectedText=textBusy(id),structuralEditable=!!o&&["frame","group","sticky","text","shape"].includes(o.kind),canColor=!!line||!!o&&["frame","sticky","text","shape"].includes(o.kind);
    for(const [name,control] of toolButtons){control.disabled=!editable&&name!=="select"&&name!=="hand";control.setAttribute("aria-pressed",String(mode===name));}groupButton.disabled=!editable||state.selected.length<2;let layout=tools.frameLayoutPreview;if(layout&&id!==layout.sourceId){tools.cancelFrameLayout();layout=undefined;}previewLayout.hidden=!editable||o?.kind!=="frame"||!!layout||!!textClient;confirmLayout.hidden=cancelLayout.hidden=layoutInfo.hidden=!layout;layoutInfo.textContent=layout?`${layout.changes.length} plain objects → right side; no labels or connectors. Confirm to duplicate.`:"";duplicateButton.disabled=!editable||!structuralEditable||protectedText;deleteButton.disabled=!editable||(!line&&!structuralEditable)||protectedText;properties.hidden=!id||protectedText;const g=id?client?.snapshot().objects.find(x=>x.id===id)?.geometry:undefined,key=JSON.stringify([id,g?.width,g?.height,g?.rotation,line?.revision,style?.color]);if(key!==propertyKey){propertyKey=key;widthInput.value=g?String(g.width):"";heightInput.value=g?String(g.height):"";rotateInput.value=g?String(g.rotation):"";colorSelect.value=line?.color??style?.color??"slate";}
    for(const input of [widthInput,heightInput,rotateInput])input.disabled=!editable||!structuralEditable;applyProperties.disabled=!editable||!structuralEditable;colorSelect.disabled=!editable||!canColor||protectedText;toolMessage.textContent=view.message??(mode==="connector"?connectorFrom?"Select second anchor":"Select first anchor":"Rectangle geometry; no other shape variants yet");}
  function selectToolResult(id:string|undefined){if(!id)return;selectedLine=undefined;state={...state,selected:[id]};publish();schedule();}
  function duplicateTool(){const id=toolTarget();if(!tools||!id||textBusy(id))return;void tools.duplicate(id).then(selectToolResult);}
  function deleteTool(){const id=toolTarget();if(!tools||!id||textBusy(id))return;void tools.remove(id).then(ok=>{if(ok){selectedLine=undefined;state={...state,selected:[]};publish();schedule();}});}
  function groupTool(){if(tools)void tools.group(state.selected).then(selectToolResult);}
  function toolPointer(e:PointerEvent,input:{point:Point;viewport:Viewport}):boolean{if(!tools||e.button!==0||space||hand||e.shiftKey)return false;const world=screenToWorld(state.camera,input.viewport,input.point);cursor=world;
    if(mode==="connector"){if(!tools.canEdit)return true;const o=scene.hit(state.camera,input.viewport,input.point);if(!o||!["frame","sticky","text","shape"].includes(o.kind))return true;const anchor=nearestAnchor(o,world);if(!connectorFrom){connectorFrom=anchor;state={...state,selected:[o.id]};selectedLine=undefined;publish();schedule();}else if(connectorFrom.anchor?.objectId!==o.id){const from=connectorFrom;connectorFrom=undefined;void tools.connector(from,anchor,"sky").then(id=>{if(id){selectedLine=id;state={...state,selected:[]};publish();setMode("select");}});}return true;}
    if(["frame","sticky","text","shape"].includes(mode)){if(!tools.canEdit)return true;const selected=state.selected.length===1?scene.get(state.selected[0]):undefined,parent=selected&&(selected.kind==="frame"||selected.kind==="group")?selected.id:undefined;void tools.create(mode as ToolKind,world,parent).then(id=>{if(id){selectToolResult(id);setMode("select");}});return true;}
    const hit=tools.snapshot().presentation?.hit(state.camera,input.viewport,input.point);if(hit&&!scene.get(hit)){selectedLine=hit;state={...state,selected:[]};publish();schedule();return true;}selectedLine=undefined;return false;
  }
  const listener={signal:abort.signal};
  startPresenter.addEventListener("click",()=>void live?.startPresenter(state.camera),listener);stopPresenter.addEventListener("click",()=>void live?.stopPresenter(),listener);followPresenter.addEventListener("click",()=>{const p=live?.snapshot().presenter;if(p&&p.ownerParticipant!==live?.snapshot().participant){endDrag();end();followSession=p.session;syncPresenter();updateControls();}},listener);unfollowPresenter.addEventListener("click",localNavigation,listener);startTimer.addEventListener("click",()=>void live?.startTimer(Number(duration.value)),listener);stopTimer.addEventListener("click",()=>void live?.stopTimer(),listener);toggleTimer.addEventListener("click",()=>{hideTimer=!hideTimer;updateControls();},listener);commentButton.addEventListener("click",()=>{placingComment=false;commentPanel?.show();},listener);linkedRefresh.addEventListener("click",()=>void linked?.refresh(),listener);linkedEdit.addEventListener("click",()=>void linked?.openStatus(),listener);linkedCancel.addEventListener("click",()=>linked?.cancelStatus(),listener);linkedApply.addEventListener("click",()=>void linked?.commitStatus(Number(linkedChoice.value)),listener);
  for(const [name,control] of toolButtons)control.addEventListener("click",()=>setMode(name),listener);groupButton.addEventListener("click",groupTool,listener);duplicateButton.addEventListener("click",duplicateTool,listener);previewLayout.addEventListener("click",()=>{const id=toolTarget();if(tools&&id&&!textClient&&tools.previewFrameLayout(id)){const plan=tools.frameLayoutPreview,o=scene.get(id);if(plan&&o){const bounds=plan.ghosts.reduce((b,g)=>({minX:Math.min(b.minX,g.bounds.minX),minY:Math.min(b.minY,g.bounds.minY),maxX:Math.max(b.maxX,g.bounds.maxX),maxY:Math.max(b.maxY,g.bounds.maxY)}),o.bounds);state={...state,camera:fitCamera(bounds,v)};schedule();}}},listener);confirmLayout.addEventListener("click",()=>{const id=toolTarget();if(tools&&id&&!textClient)void tools.duplicateFrameLayout(id).then(selectToolResult);},listener);cancelLayout.addEventListener("click",()=>tools?.cancelFrameLayout(),listener);deleteButton.addEventListener("click",deleteTool,listener);colorSelect.addEventListener("change",()=>{const id=toolTarget();if(tools&&id&&!textBusy(id))void tools.color(id,colorSelect.value as Color);},listener);applyProperties.addEventListener("click",()=>{const id=toolTarget();if(tools&&id)void tools.properties(id,widthInput.valueAsNumber,heightInput.valueAsNumber,rotateInput.valueAsNumber);},listener);

  surface.addEventListener("pointerdown",e=>{localNavigation();
    if(drag)return;const input=inputFrame(e);if(!input)return;v=input.viewport;
    if(placingComment&&commentPanel?.visible&&comments?.canWrite&&e.button===0&&!space&&!hand){placingComment=false;const object=scene.hit(state.camera,v,input.point),world=screenToWorld(state.camera,v,input.point);if(object&&!["frame","group","sticky","text","shape"].includes(object.kind)){return;}commentPanel.setAnchor(object?{objectId:object.id}:{point:world});e.preventDefault();return;}
    if(toolPointer(e,input)){e.preventDefault();surface.focus({preventScroll:true});return;}
    const previous=state,editable=client?.canEdit&&(!tools||tools.canEdit)&&(!live||live.canStart)&&e.button===0&&!space&&!hand&&!e.shiftKey;
    const selectedObject=(live||tools)&&editable&&previous.selected.length===1?scene.get(previous.selected[0]):undefined,handle=selectedObject?resizeHandle(selectedObject):undefined,resize=!!handle&&Math.hypot(input.point.x-handle.x,input.point.y-handle.y)<=10;
    const hit=editable?(resize?selectedObject:scene.hit(state.camera,v,input.point)):undefined;
    state=pointerStart(state,scene,v,{pointerId:e.pointerId,button:e.button,point:input.point,space:space||hand,shift:e.shiftKey});if(state===previous&&!resize)return;
    if(hit&&!state.pan){if(previous.selected.includes(hit.id))state={...state,selected:previous.selected};const gesture:Drag={pointerId:e.pointerId,start:{x:e.clientX,y:e.clientY},last:{x:e.clientX,y:e.clientY},ids:[...state.selected],dirty:false,resize,granted:!live};drag=gesture;if(live)void live.beginTransform(gesture.ids).then(ok=>{if(drag!==gesture)return;if(!ok){endDrag(gesture.pointerId);return;}gesture.granted=true;gesture.dirty=true;schedule();});}
    cursor=screenToWorld(state.camera,v,input.point);publish();
    e.preventDefault();surface.focus({preventScroll:true});
    if(state.pan||drag){try{surface.setPointerCapture(e.pointerId);}catch{endDrag(e.pointerId);end(e.pointerId);}}
    schedule();
  },listener);
  surface.addEventListener("pointermove",e=>{if(live||tools&&mode==="connector"){const input=inputFrame(e);if(input){cursor=screenToWorld(state.camera,input.viewport,input.point);publish();if(tools&&connectorFrom)schedule();}}if(drag?.pointerId===e.pointerId){if(e.buttons===0){endDrag(e.pointerId);return;}drag.last={x:e.clientX,y:e.clientY};drag.dirty=true;schedule();return;}if(state.pan?.pointerId!==e.pointerId)return;if(e.buttons===0){end(e.pointerId);return;}const input=inputFrame(e);if(!input)return;v=input.viewport;state=pointerMove(state,e.pointerId,input.point);schedule();},listener);
  surface.addEventListener("pointerleave",()=>{cursor=undefined;publish();if(tools&&connectorFrom)schedule();},listener);
  surface.addEventListener("pointerup",e=>{endDrag(e.pointerId,true,{x:e.clientX,y:e.clientY});end(e.pointerId);},listener);
  for(const event of ["pointercancel","lostpointercapture"] as const)surface.addEventListener(event,e=>{endDrag(e.pointerId);end(e.pointerId);},listener);
  surface.addEventListener("auxclick",e=>{if(e.button===1)e.preventDefault();},listener);
  surface.addEventListener("wheel",e=>{localNavigation();endDrag();const input=inputFrame(e);if(!input)return;e.preventDefault();v=input.viewport;state={...state,camera:wheelZoom(state.camera,v,input.point,e.deltaY,e.deltaMode as 0|1|2)};schedule();},{signal:abort.signal,passive:false});
  function zoom(factor:number){localNavigation();endDrag();state={...state,camera:zoomCamera(state.camera,v,{x:v.width/2,y:v.height/2},state.camera.scale*factor)};schedule();}
  function fitAll(){localNavigation();endDrag();end();state={...state,camera:fitCamera(extent,v)};schedule();}
  function fitCurrentSelection(){localNavigation();const bounds=focusBounds(scene,state.selected);if(!bounds)return;endDrag();end();state={...state,camera:fitCamera(bounds,v)};schedule();}
  function setHand(value:boolean){if(tools){setMode(value?"hand":"select");return;}endDrag();end();hand=value;handTool.setAttribute("aria-pressed",String(hand));schedule();}
  function navigateMini(event:MouseEvent){if(!map)return;localNavigation();endDrag();end();const rect=mini.getBoundingClientRect();if(rect.width<1||rect.height<1)return;const relative=event.detail===0?{x:.5,y:.5}:{x:(event.clientX-rect.left)/rect.width,y:(event.clientY-rect.top)/rect.height};state={...state,camera:minimapCamera(state.camera,map,relative)};schedule();}
  miniControl.addEventListener("click",navigateMini,listener);miniControl.addEventListener("keydown",e=>{if(!map||!["ArrowLeft","ArrowRight","ArrowUp","ArrowDown"].includes(e.key))return;localNavigation();e.preventDefault();endDrag();end();state={...state,camera:panCamera(state.camera,{x:e.key==="ArrowLeft"?60:e.key==="ArrowRight"?-60:0,y:e.key==="ArrowUp"?60:e.key==="ArrowDown"?-60:0})};schedule();},listener);
  function applyHistory(action:"undo"|"redo"){if(!historyControls)return;endDrag();end();if(action==="undo")void client?.undo();else void client?.redo();}
  undo.addEventListener("click",()=>applyHistory("undo"),listener);redo.addEventListener("click",()=>applyHistory("redo"),listener);
  surface.addEventListener("keydown",e=>{
    const key=e.key.toLowerCase();if(historyControls&&!e.altKey&&(e.ctrlKey||e.metaKey)&&(key==="z"||key==="y")){e.preventDefault();applyHistory(key==="y"||e.shiftKey?"redo":"undo");return;}
    if(tools&&!e.altKey&&(e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==="d"){e.preventDefault();duplicateTool();return;}if(tools&&!e.altKey&&(e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==="g"){e.preventDefault();groupTool();return;}if(e.altKey||e.ctrlKey||e.metaKey)return;
    const step=e.shiftKey?160:60;
    if(e.code==="Space"){endDrag();space=true;schedule();e.preventDefault();return;}
    if(e.key==="+"||e.key==="=")zoom(1.25);
    else if(e.key==="-")zoom(1/1.25);
    else if(e.key==="0")fitAll();
    else if(e.key.toLowerCase()==="f")fitCurrentSelection();
    else if(e.key.toLowerCase()==="h")setHand(true);
    else if(e.key.toLowerCase()==="v")setHand(false);
    else if(e.key==="Delete"&&tools)deleteTool();else if(e.key==="Escape"){localNavigation();endDrag();end();selectedLine=undefined;connectorFrom=undefined;state={...state,selected:[]};publish();schedule();}
    else if(["ArrowLeft","ArrowRight","ArrowUp","ArrowDown"].includes(e.key)){
      localNavigation();endDrag();state={...state,camera:panCamera(state.camera,{x:e.key==="ArrowLeft"?step:e.key==="ArrowRight"?-step:0,y:e.key==="ArrowUp"?step:e.key==="ArrowDown"?-step:0})};schedule();
    }else return;
    e.preventDefault();
  },listener);
  surface.addEventListener("keyup",e=>{if(e.code==="Space"){space=false;schedule();e.preventDefault();}},listener);
  surface.addEventListener("blur",()=>{space=false;endDrag();end();schedule();},listener);
  minus.addEventListener("click",()=>zoom(1/1.25),listener);plus.addEventListener("click",()=>zoom(1.25),listener);fit.addEventListener("click",fitAll,listener);fitSelected.addEventListener("click",fitCurrentSelection,listener);handTool.addEventListener("click",()=>setHand(!hand),listener);
  list.addEventListener("toggle",()=>{lastKeys="";schedule();},listener);
  rows.addEventListener("click",e=>{const target=e.target as HTMLElement,b=target.closest<HTMLButtonElement>("button[data-board-object]"),id=b?.dataset.boardObject;if(!id||!scene.get(id))return;if(target.dataset.treeToggle){navigation.toggle(id);updateList(true);}else{goTo(id);updateList(true);}},listener);
  rows.addEventListener("keydown",e=>{const id=(e.target as HTMLElement).dataset.boardObject;if(!id)return;navigation.focus(id);switch(e.key){case "ArrowUp":navigation.step(-1);break;case "ArrowDown":navigation.step(1);break;case "Home":navigation.first();break;case "End":navigation.last();break;case "ArrowRight":navigation.right();break;case "ArrowLeft":navigation.left();break;case "Enter":case " ":goTo(id);break;default:return;}e.preventDefault();updateList(true);},listener);
  expandAll.addEventListener("click",()=>{navigation.expandAll();updateList();},listener);collapseAll.addEventListener("click",()=>{navigation.collapseAll();updateList();},listener);previousPage.addEventListener("click",()=>{navigation.page(-1);updateList(true);},listener);nextPage.addEventListener("click",()=>{navigation.page(1);updateList(true);},listener);
  const unsubscribe=client?.subscribe(clientChanged),unsubscribeTools=tools?.subscribe(v=>{if(v.status==="revoked"){selectedLine=undefined;connectorFrom=undefined;}else if(v.status==="ready"&&selectedLine&&!v.page?.lines.some(l=>l.id===selectedLine))selectedLine=undefined;updateControls();updateToolControls();schedule();}),unsubscribeLive=live?.subscribe(next=>{if(drag&&(next.status!=="connected"||drag.granted&&next.lease!=="held"))endDrag();updateControls();syncPresenter();schedule();});updateControls();
  for(const [kind,control] of creates)control.addEventListener("click",()=>{if(!client?.canEdit)return;endDrag();const selected=state.selected.length===1?scene.get(state.selected[0]):undefined,parent=selected&&(selected.kind==="frame"||selected.kind==="group")?selected.id:undefined;try{const change=client.createAt(kind,state.camera.center,parent);const pending=client.apply([change]);if(client.snapshot().scene?.get(change.id))state={...state,selected:[change.id]};schedule();void pending;}catch{/* invalid candidate */}},listener);
  function downloadSVG(frameId?:string){if(!tools||textClient)return;try{const data=tools.exportSVG(frameId),url=URL.createObjectURL(new Blob([data],{type:"image/svg+xml;charset=utf-8"}));try{const a=element("a");a.href=url;a.download=frameId?"board-frame.svg":"board.svg";root.append(a);a.click();a.remove();}finally{setTimeout(()=>URL.revokeObjectURL(url),1000);}}catch{toolMessage.textContent="SVG export unavailable. Refresh board or choose a supported frame.";}}
  async function downloadRaster(format:"png"|"pdf"){if(!tools||textClient||rasterPending||state.selected.length!==1)return;const frameId=state.selected[0],page=tools.snapshot().page;if(!page||scene.get(frameId)?.kind!=="frame")return;rasterPending=true;exportPNG.disabled=exportPDF.disabled=true;try{const data=await tools.exportRasterFrame(frameId,format);if(disposed||!tools.canEdit||tools.snapshot().page!==page||state.selected.length!==1||state.selected[0]!==frameId)return;const url=URL.createObjectURL(data);try{const a=element("a");a.href=url;a.download="board-frame."+format;root.append(a);a.click();a.remove();}finally{setTimeout(()=>URL.revokeObjectURL(url),1000);}}catch{if(!disposed)toolMessage.textContent="Frame export unavailable. Refresh board or choose a supported frame.";}finally{rasterPending=false;if(!disposed){exportPNG.disabled=exportPDF.disabled=!tools.canEdit||state.selected.length!==1||scene.get(state.selected[0])?.kind!=="frame";}}}
  exportPNG.addEventListener("click",()=>void downloadRaster("png"),listener);exportPDF.addEventListener("click",()=>void downloadRaster("pdf"),listener);
  exportAll.addEventListener("click",()=>downloadSVG(),listener);exportFrame.addEventListener("click",()=>{if(state.selected.length===1)downloadSVG(state.selected[0]);},listener);
  refresh.addEventListener("click",()=>{endDrag();if(tools)void tools.refresh();else void client?.load();},listener);retry.addEventListener("click",()=>{if(live)void live.retry();else if(tools)void tools.retry();else void client?.retry();},listener);reconnect.addEventListener("click",()=>{if(live)void live.connect();},listener);
  const observer=new ResizeObserver(schedule);observer.observe(stage);schedule();
  return {
    snapshot:()=>({camera:structuredClone(state.camera),selected:[...state.selected],pan:state.pan?.pointerId,drag:drag?.pointerId,clientStatus:client?.snapshot().status,live:live?.snapshot(),tools:tools?.snapshot().status,selectedLine,mode,hand,tree:navigation.snapshot(),viewport:{...v},stats:{...stats}}),
    dispose(){if(disposed)return;endDrag();end();disposed=true;unsubscribe?.();unsubscribeTools?.();unsubscribeLive?.();unsubscribeText?.();unsubscribeComments?.();unsubscribeLinked?.();linked?.close();linkedTitle.textContent="";linkedDetail.textContent="";commentPanel?.dispose();textEditor?.dispose();textClient?.close();if(live)live.revoke();else if(tools)tools.revoke();else client?.revoke();abort.abort();observer.disconnect();if(frame)cancelAnimationFrame(frame);frame=0;root.remove();}
  };
}
