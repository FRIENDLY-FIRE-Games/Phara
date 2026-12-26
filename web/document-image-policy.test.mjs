import test from "node:test";
import assert from "node:assert/strict";
import {documentImageAttributes} from "./src/document-image-policy.ts";
const path="/api/spaces/1/documents/2",src=path+"/images/"+"a".repeat(43);
test("only exact document attachment URLs survive JSON/Yjs image rendering",()=>{
 assert.deepEqual(documentImageAttributes(path,{src,alt:"<script>",width:800,height:400,onerror:"evil",style:"url(https://evil.invalid)"}),{src,alt:"<script>",width:800,height:400});
 for(const bad of ["https://evil.invalid/leak", "//evil.invalid/a", "data:image/svg+xml,<svg>","javascript:alert(1)","/api/spaces/1/documents/3/images/"+"a".repeat(43),src+"?secret=x",src+"/../x",src+"\n"])assert.equal(documentImageAttributes(path,{src:bad}),undefined);
 assert.equal(documentImageAttributes("https://evil.invalid/api/spaces/1/documents/2",{src}),undefined);
 assert.deepEqual(documentImageAttributes(path,{src,width:99999,height:"50",alt:"\u0000unsafe"}),{src});
});

import {referenceContextCurrent,referenceTargetMatches} from "./src/rich-reference-policy.ts";
test("late mention response stays bound to original account and each atom scope",()=>{
 assert.equal(referenceContextCurrent(7,"1",7,"1"),true);
 for(const mismatch of [[7,"1",8,"1"],[7,"1",7,"2"],[undefined,"1",undefined,"1"],[7,"1",undefined,"1"]])assert.equal(referenceContextCurrent(...mismatch),false);
 const scope="a";assert.equal(referenceTargetMatches({serverScope:scope,spaceId:1},scope,1),true);
 assert.equal(referenceTargetMatches({serverScope:"b",spaceId:1},scope,1),false);
 assert.equal(referenceTargetMatches({serverScope:scope,spaceId:2},scope,1),false);
});
