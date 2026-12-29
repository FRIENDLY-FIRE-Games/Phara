const fs=require("node:fs/promises");
const path=require("node:path");
const {randomUUID}=require("node:crypto");
const {OFFICIAL_ORIGIN,canonicalOrigin,cleanText}=require("./server-url.cjs");
const Dock=require("./dock-layout.cjs");
const SCHEMA=1, MAX_SERVERS=20, MAX_TABS=24, MAX_LIVE=8;
const uuid=value=>typeof value==="string" && /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(value);
const safeSpace=value=>Number.isSafeInteger(value)&&value>0;
function makeRegistry(){return {schemaVersion:SCHEMA,activeServerId:null,servers:[],retiredProfiles:[]};}
function makeTab(launcher=false){return {id:randomUUID(),title:launcher?"Приложения":"Новое пространство",emoji:"",spaceId:null,...(launcher?{service:"launcher"}:{})};}
function partition(server){
  if (server.profileId==="legacy") {
    if (server.origin!==OFFICIAL_ORIGIN) throw new Error("invalid-legacy-profile");
    return "persist:phara";
  }
  if(!uuid(server.profileId)) throw new Error("invalid-profile");
  return `persist:phara-server-${server.profileId}`;
}
function sanitizeState(value){
  if(!value||value.schemaVersion!==SCHEMA||!Array.isArray(value.servers)||value.servers.length>MAX_SERVERS) throw new Error("invalid-registry");
  const state=makeRegistry(), ids=new Set(), origins=new Set(), profiles=new Set(), tabs=new Set();
  for(const record of value.servers){
    if(!record||!uuid(record.id)||ids.has(record.id))throw new Error("invalid-registry");
    const origin=canonicalOrigin(record.origin);
    if(origin!==record.origin||origins.has(origin)||profiles.has(record.profileId)||!Array.isArray(record.tabs)||record.tabs.length>MAX_TABS)throw new Error("invalid-registry");
    partition(record);
    ids.add(record.id); origins.add(origin); profiles.add(record.profileId);
    const server={id:record.id,origin,profileId:record.profileId,label:cleanText(record.label,100)||new URL(origin).hostname,lastUsed:Number.isSafeInteger(record.lastUsed)&&record.lastUsed>=0?record.lastUsed:0,activeTabId:null,tabs:[]};
    for(const tab of record.tabs){
      if(!tab||!uuid(tab.id)||tabs.has(tab.id)||tabs.size>=MAX_SERVERS*MAX_TABS)throw new Error("invalid-registry");
      tabs.add(tab.id);
      server.tabs.push({id:tab.id,spaceId:["launcher","messenger","system-console"].includes(tab.service)?null:safeSpace(tab.spaceId)?tab.spaceId:null,title:tab.service==="system-console"?"Системная консоль":tab.service==="messenger"?"Мессенджер":tab.service==="launcher"?"Приложения":cleanText(tab.title,100)||"Новое пространство",emoji:["launcher","messenger","system-console"].includes(tab.service)?"":cleanText(tab.emoji,16),...(["launcher","messenger","system-console"].includes(tab.service)?{service:tab.service}:{})});
    }
    if(!server.tabs.length)server.tabs.push(makeTab());
    server.activeTabId=server.tabs.some(t=>t.id===record.activeTabId)?record.activeTabId:server.tabs[0].id;
    server.layout=Dock.sanitizeLayout(record.layout,server.tabs.map(tab=>tab.id),server.activeTabId);
    state.servers.push(server);
  }
  if(value.retiredProfiles!==undefined){
    if(!Array.isArray(value.retiredProfiles)||value.retiredProfiles.length>1000)throw new Error("invalid-registry");
    for(const retired of value.retiredProfiles){
      if(!retired||canonicalOrigin(retired.origin)!==retired.origin||profiles.has(retired.profileId))throw new Error("invalid-registry");
      partition(retired);profiles.add(retired.profileId);
      state.retiredProfiles.push({origin:retired.origin,profileId:retired.profileId});
    }
  }
  state.activeServerId=state.servers.some(s=>s.id===value.activeServerId)?value.activeServerId:null;
  return state;
}
class Registry{
  constructor(directory){this.directory=directory;this.file=path.join(directory,"multi-server-v1.json");this.state=makeRegistry();this.writes=Promise.resolve();this.recoveryError=false;}
  async load(){
    try{const meta=await fs.stat(this.file);if(meta.size>1024*1024)throw new Error("invalid-registry");this.state=sanitizeState(JSON.parse(await fs.readFile(this.file,"utf8")));}
    catch(error){
      if(error.code==="ENOENT"){
        const legacyDir=path.join(this.directory,"Partitions","phara");
        let legacy=false;
        try{legacy=(await fs.stat(legacyDir)).isDirectory();}catch(error){if(error.code!=="ENOENT")throw error;}
        if(legacy){const server=this.add({origin:OFFICIAL_ORIGIN,name:"Phara"},true);this.state.activeServerId=server.id;}
        await this.save();
      }else{
        // Never reinterpret a corrupt existing registry as a first install; in particular, do not resurrect deleted legacy credentials.
        this.recoveryError=true; this.state=makeRegistry();
        await this.save();
      }
    }
    return this.state;
  }
  add({origin,name},legacy=false){
    if(canonicalOrigin(origin)!==origin||legacy&&origin!==OFFICIAL_ORIGIN)throw new Error("invalid-address");
    const existing=this.state.servers.find(s=>s.origin===origin); if(existing)return existing;
    if(this.state.servers.length>=MAX_SERVERS)throw new Error("server-limit");
    const tab=makeTab();
    const server={id:randomUUID(),origin,profileId:legacy?"legacy":randomUUID(),label:cleanText(name,100)||new URL(origin).hostname,lastUsed:Date.now(),activeTabId:tab.id,tabs:[tab],layout:Dock.defaultLayout([tab.id],tab.id)};
    this.state.servers.push(server);return server;
  }
  get(id){return uuid(id)?this.state.servers.find(s=>s.id===id):undefined;}
  tab(server,id){return uuid(id)?server?.tabs.find(t=>t.id===id):undefined;}
  activate(server,tab){if(!this.get(server.id)||!this.tab(server,tab.id))throw new Error("unknown-tab");this.state.activeServerId=server.id;server.activeTabId=tab.id;Dock.setActive(server.layout,tab.id);server.lastUsed=Date.now();}
  addTab(server){if(server.tabs.length>=MAX_TABS)throw new Error("tab-limit");const tab=makeTab(true);server.tabs.push(tab);Dock.addTab(server.layout,tab.id);return tab;}
  removeTab(server,tab){
    const group=Dock.removeTab(server.layout,tab.id);server.tabs=server.tabs.filter(t=>t.id!==tab.id);
    if(!server.tabs.length){const fresh=makeTab(true);server.tabs.push(fresh);server.layout=Dock.defaultLayout([fresh.id],fresh.id);server.activeTabId=fresh.id;}
    else if(server.activeTabId===tab.id){server.activeTabId=group.activeTabId||Dock.groupById(server.layout,server.layout.primaryGroupId).activeTabId||server.tabs[0].id;Dock.setActive(server.layout,server.activeTabId);}
  }
  removeServer(server){
    this.state.servers=this.state.servers.filter(s=>s.id!==server.id);
    this.state.retiredProfiles.push({origin:server.origin,profileId:server.profileId});
    if(this.state.activeServerId===server.id)this.state.activeServerId=null;
  }
  clearServerDisplay(server){
    if(this.get(server.id)!==server)return;
    for(const tab of server.tabs){tab.title="Вход";tab.emoji="";}
  }
  cleaned(profileId){this.state.retiredProfiles=this.state.retiredProfiles.filter(s=>s.profileId!==profileId);}
  async writeSnapshot(snapshot,valid=()=>true){
    const tmp=`${this.file}.${randomUUID()}.tmp`;
    try{await fs.writeFile(tmp,snapshot,{flag:"wx",mode:0o600});if(!valid())throw Error("stale-dock");await fs.rename(tmp,this.file);}
    finally{await fs.rm(tmp,{force:true});}
  }
  save(){
    // Snapshot when this serial operation reaches the head, not while a staged
    // dock ACK is in flight. Otherwise a later context save can overwrite the
    // just-acknowledged layout with a stale pre-ACK snapshot.
    const next=this.writes.catch(()=>{}).then(()=>this.writeSnapshot(JSON.stringify(sanitizeState(this.state))));
    this.writes=next;return next;
  }
  commitDockMove(server,tab,layout,valid){
    const next=this.writes.catch(()=>{}).then(async()=>{
      const current=()=>valid()&&this.get(server.id)===server&&this.tab(server,tab.id)===tab&&this.state.activeServerId===server.id;
      if(!current())throw Error("stale-dock");
      const staged=structuredClone(this.state),target=staged.servers.find(s=>s.id===server.id),used=Date.now();
      target.layout=structuredClone(layout);target.activeTabId=tab.id;target.lastUsed=used;
      Dock.setActive(target.layout,tab.id);
      await this.writeSnapshot(JSON.stringify(sanitizeState(staged)),current);
      // A context/session invalidation can arrive after the atomic rename but
      // before its awaited acknowledgement. Reconcile from authoritative live
      // state in the same serial queue; never publish the stale candidate.
      if(!current()){
        await this.writeSnapshot(JSON.stringify(sanitizeState(this.state)));
        throw Error("stale-dock");
      }
      // Publish only acknowledged order/selection; live context/title/account
      // fields may have changed during the write and are never replaced.
      server.layout=target.layout;server.activeTabId=tab.id;server.lastUsed=used;
    });
    this.writes=next;return next;
  }
}
function restoreUrl(server,tab){if(tab.service==="system-console")return `${server.origin}/?service=system-console&nativeInstance=${tab.id}`;if(tab.service==="messenger")return `${server.origin}/messenger/?nativeInstance=${tab.id}`;return `${server.origin}/${tab.service==="launcher"?"?nativeTab=new&service=launcher":safeSpace(tab.spaceId)?`?space=${tab.spaceId}`:"?nativeTab=new"}&nativeInstance=${tab.id}`;}
module.exports={Registry,partition,restoreUrl,sanitizeState,uuid,safeSpace,MAX_LIVE};
