import assert from "node:assert/strict";
import test from "node:test";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/library-list.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {validFolderContents,folderEntries,reconcileLibraryList}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const fixture={folder:{id:1,parentId:null,name:"Folder"},folders:[{id:2,parentId:1,name:"Child"}],documents:[{id:2,title:"Published",published:true},{id:3,title:"Draft",published:false}]};
test("same exact folder, finite IDs, no duplicate same-kind or wrong folder response; colliding folder/document IDs independent",()=>{
 assert.ok(validFolderContents(fixture,1));assert.deepEqual(folderEntries(fixture).map(i=>i.key),["folder:2","document:2","document:3"]);assert.equal(folderEntries(fixture).at(-1).label,"Draft · Черновик");assert.equal(folderEntries(fixture,true).at(-1).label,"Draft");
 for(const invalid of [{...fixture,folder:null},{...fixture,folder:{...fixture.folder,id:4}},{...fixture,folders:[{id:2,parentId:4,name:"Wrong"}]},{...fixture,folders:[...fixture.folders,...fixture.folders]},{...fixture,documents:[...fixture.documents,...fixture.documents]},{...fixture,documents:[{id:0,title:"Bad",published:true}]},{...fixture,documents:[{id:3,title:"Bad",published:"true"}]}])assert.equal(validFolderContents(invalid,1),false);
 assert.equal(validFolderContents({folder:null,folders:[],documents:[]},null),true);
});
// Minimal DOM-operation fixture exercises exact node identity, focus and inserts;
// real compiled browser interaction is separately in workspace-session.mjs.
function view(){
 const d={activeElement:null,body:null,documentElement:null};let created=0,updated=0,moved=0;
 class Element{
  constructor(label=""){this.label=label;this.children=[];this.parent=null;this.ownerDocument=d;this.scrollTop=137;}
  get firstElementChild(){return this.children[0]??null;} get nextElementSibling(){if(!this.parent)return null;return this.parent.children[this.parent.children.indexOf(this)+1]??null;} get isConnected(){return this===d.body||!!this.parent?.isConnected;}
  contains(node){return node===this||this.children.some(child=>child.contains(node));}
  remove(){if(!this.parent)return;if(this.contains(d.activeElement))d.activeElement=d.body;this.parent.children.splice(this.parent.children.indexOf(this),1);this.parent=null;}
  insertBefore(row,cursor){if(row===cursor)return;if(row.parent){moved++;row.remove();}row.parent=this;this.children.splice(cursor===null?this.children.length:this.children.indexOf(cursor),0,row);}
  replaceChildren(...rows){for(const node of [...this.children])node.remove();for(const row of rows)this.insertBefore(row,null);}
  focus(options){assert.equal(options.preventScroll,true);d.activeElement=this;}
 }
 d.body=new Element();d.documentElement=d.body;d.activeElement=d.body;const container=new Element();d.body.insertBefore(container,null);
 const create=item=>{created++;const row=new Element(item.label),button=new Element(item.label);row.insertBefore(button,null);return row;};
 const update=(row,item)=>{updated++;row.label=item.label;row.children[0].label=item.label;};
 const apply=(items,reuse)=>reconcileLibraryList(container,items,reuse,create,update);
 return {d,container,apply,get counts(){return {created,updated,moved};}};
}
test("unchanged warm response retains exact mounted row, focus, scroll and no create/update/move",()=>{
 const f=view(),entries=folderEntries(fixture);f.apply(entries,false);const nodes=[...f.container.children],button=nodes[1].children[0];button.focus({preventScroll:true});f.apply(folderEntries(structuredClone(fixture)),true);
 assert.deepEqual(f.container.children,nodes);assert.equal(f.d.activeElement,button);assert.equal(f.container.scrollTop,137);assert.deepEqual(f.counts,{created:3,updated:0,moved:0});
});
test("fresh authorized changed response removes obsolete rows, renames in place, reorders same ID, no focus stealing",()=>{
 const f=view(),entries=folderEntries(fixture);f.apply(entries,false);const [removed,kept,other]=f.container.children;other.children[0].focus({preventScroll:true});
 const changed={...fixture,folders:[],documents:[{id:3,title:"Published now",published:true},{id:2,title:"Renamed",published:true},{id:4,title:"New",published:true}]};f.apply(folderEntries(changed),true);
 assert.equal(removed.isConnected,false);assert.equal(f.container.children[0],other);assert.equal(f.container.children[1],kept);assert.equal(other.children[0].label,"Published now");assert.equal(kept.children[0].label,"Renamed");assert.equal(f.d.activeElement,other.children[0]);assert.equal(f.container.scrollTop,137);
 f.apply(folderEntries({...changed,documents:changed.documents.slice(1)}),true);assert.equal(other.isConnected,false);assert.equal(f.d.activeElement,f.d.body);
});
test("explicit navigation or new scope never reuses matching object IDs; malformed duplicate cannot mutate",()=>{
 const f=view(),entries=folderEntries(fixture);f.apply(entries,false);const old=f.container.children[0];old.children[0].focus({preventScroll:true});f.apply(entries,false);assert.equal(old.isConnected,false);assert.notEqual(f.container.children[0],old);assert.equal(f.d.activeElement,f.d.body);
 const current=[...f.container.children];assert.throws(()=>f.apply([entries[0],entries[0]],true));assert.deepEqual(f.container.children,current);
});
