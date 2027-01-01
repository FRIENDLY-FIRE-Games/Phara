import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted")throw Error("saved-version review requires isolated hosted fixture");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const reader=fixture.users.find(x=>x.role==="reader"&&x.space===1),id=fixture.documentId;
assert.ok(reader&&Number.isSafeInteger(id)&&id>0);
const url=origin+"/api/spaces/1/documents/"+id,header="x-phara-document-version-cache";
assert.match(fixture.readerTag,/^"phara-document-version-v1-[0-9a-f]{64}"$/);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER||undefined,headless:true});
try{
 const context=await browser.newContext();
 await context.addCookies([{url:origin,name:"phara_session",value:reader.token,httpOnly:true,sameSite:"Strict"}]);
 const page=await context.newPage();page.setDefaultTimeout(20000);
 await page.goto(origin+"/?space=1&document="+id);
 await page.locator('#document-editor .tiptap[contenteditable="false"]').filter({hasText:"SavedVersionTwoMarker"}).waitFor();
 if(!await page.locator("#document-actions-menu").evaluate(node=>node.open))await page.locator("#document-actions-menu > summary").click();
 await page.locator("#document-history-open").click();
 const preview=page.locator("#document-history-preview"),title=page.locator("#document-history-title"),body=page.locator("#document-history-editor .tiptap");
 const pick=async(version,expected,prior,titleText)=>{
   const responsePromise=page.waitForResponse(r=>r.url()===url+"/versions/"+version&&r.request().method()==="GET"&&r.request().headers()[header]==="1");
   await page.locator("#document-history-list button").filter({hasText:new RegExp("^Версия "+version+" ·")}).click();
   const response=await responsePromise;
   assert.equal(response.status(),expected);assert.equal(response.headers()["cache-control"],"no-store");
   assert.equal(response.request().headers()["if-none-match"],prior);
   const tag=response.headers().etag;assert.match(tag,/^"phara-document-version-v1-[0-9a-f]{64}"$/);
   await preview.waitFor();
   await title.filter({hasText:titleText}).waitFor();
   return tag;
 };
 const first=await pick(1,200,undefined,"Saved version one");
 assert.equal(first,fixture.readerTag);
 assert.ok(!(await body.innerText()).includes("SavedVersionTwoMarker"));
 assert.equal(await pick(1,304,first,"Saved version one"),first);
 const second=await pick(2,200,undefined,"Saved version two");
 assert.notEqual(second,first);
 await body.filter({hasText:"SavedVersionTwoMarker"}).waitFor();
 assert.equal(await pick(2,304,second,"Saved version two"),second);
 assert.equal(await pick(1,304,first,"Saved version one"),first);
 assert.ok(!(await body.innerText()).includes("SavedVersionTwoMarker"));
 console.log("PASS actual compiled saved-version 200/304 preview and exact version separation");
 // Logout the very same browser session while an admitted cached preview is
 // mounted. The old server-side session will later be rechecked by Go.
 const logout=await page.request.post(origin+"/api/auth/logout",{headers:{Origin:origin},data:{}});
 assert.equal(logout.status(),200);
 const denied=await page.request.get(url+"/versions/1",{headers:{[header]:"1","If-None-Match":first}});
 assert.equal(denied.status(),401);assert.equal(denied.headers().etag,undefined);
 await page.evaluate(()=>window.dispatchEvent(new Event("focus")));
 await page.locator("#account").waitFor({state:"hidden"});
 await preview.waitFor({state:"hidden"});
 assert.equal(await page.locator("#document-history-editor .tiptap").count(),0);
 console.log("PASS actual saved-version preview clears after same-browser session end");
 await context.close();
}finally{await browser.close();}
