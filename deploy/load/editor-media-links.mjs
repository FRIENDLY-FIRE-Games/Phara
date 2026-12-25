import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { randomUUID, randomBytes, createHash } from "node:crypto";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") throw Error("Editor media acceptance requires an isolated CI release");
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editors = fixture.users.filter(user => user.role === "editor" && user.space === 1).slice(0, 2);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.equal(editors.length, 2);assert.ok(reader);
const browser = await chromium.launch({executablePath: process.env.PHARA_LOAD_BROWSER, headless: true});
const body = "#document-editor .tiptap";
const tools = "#document-editor .editor-media-tools";
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==", "base64");
const video = "https://youtu.be/fixture-media?x=1&y=2";
const external = "https://example.test/" + "long-address-".repeat(15) + "?secret=private-demo";
const image = "https://example.test/photo.png";
const requests = [];
async function session(user) {
  const context = await browser.newContext({viewport:{width:1280,height:850}});
  await context.addCookies([{url:origin,name:"phara_session",value:user.token,httpOnly:true,sameSite:"Strict"}]);
  // All third-party navigation is intercepted locally, so the test cannot
  // contact a real site even after the explicit external-open action.
  await context.route("**/*", async route => {
    if (new URL(route.request().url()).origin === origin) return route.continue();
    requests.push({actor:user.email,url:route.request().url(),headers:await route.request().allHeaders()});await route.fulfill({contentType:"text/html",body:"<!doctype html><title>Isolated media destination</title>"});
  });
  const page=await context.newPage();page.setDefaultTimeout(20000);
  return {context,page};
}
async function json(responsePromise) {
  const response=await responsePromise;assert.ok(response.ok(),`${response.status()} ${await response.text()}`);return response.json();
}
async function open(page,id,writable) {
  await page.goto(`${origin}/?space=1&document=${id}`);await page.locator(`${body}[contenteditable="${writable}"]`).waitFor();
}
async function end(page){await page.locator(body).press("Control+End");await page.keyboard.press("Enter");}
async function paste(page,text){
  await page.locator(body).evaluate((element,value)=>{const data=new DataTransfer();data.setData("text/plain",value);element.dispatchEvent(new ClipboardEvent("paste",{clipboardData:data,bubbles:true,cancelable:true}));},text);
}
async function saved(page, label="Черновик сохранён."){await page.locator("#document-status").filter({hasText:label}).waitFor();}
async function selectKind(page,href,kind) {
  const link=page.locator(`${body} a[data-external-link]`).filter({hasText:href});
  await link.click();await page.locator(`${tools} [data-media-kind="${kind}"]`).click();
  assert.equal(await link.getAttribute("data-media-preview"),kind === "link" ? null : kind);
}
function marks(node){return [...(node.marks ?? []),...(node.content ?? []).flatMap(marks)];}
const a=await session(editors[0]),b=await session(editors[1]),r=await session(reader);
const headers={Origin:origin};
try {
  const created=await json(a.page.request.post(origin+"/api/spaces/1/documents",{headers,data:{title:"CI Media "+randomUUID().slice(0,8),mode:"manual"}}));
  const path=origin+`/api/spaces/1/documents/${created.id}`;
  await open(a.page,created.id,true);await a.page.locator(body).click();await paste(a.page,video);
  const videoLink=a.page.locator(`${body} a[data-external-link]`).filter({hasText:video});await videoLink.waitFor();
  assert.equal(await videoLink.getAttribute("data-media-preview"),null,"paste initially inserts only an inert link");
  await selectKind(a.page,video,"video");await selectKind(a.page,video,"link");await selectKind(a.page,video,"video");
  assert.equal(await videoLink.textContent(),video,"preview/revert must preserve original text");
  await end(a.page);
  const searchRequests=[];a.page.on("request",req=>{if(req.url().includes("document-link-targets"))searchRequests.push(req.url());});
  await a.page.locator('#document-toolbar [data-format="link"]').click();
  await a.page.locator("#document-link-query").fill(external);
  await a.page.locator("#document-link-results button").filter({hasText:"example.test"}).click();
  assert.ok(searchRequests.every(url=>!decodeURIComponent(url).includes("private-demo")),"URL input must not be used for metadata search");
  await selectKind(a.page,external,"page");
  await end(a.page);await paste(a.page,image);await selectKind(a.page,image,"image");
  await end(a.page);await paste(a.page,"javascript:alert(1)");assert.equal(await a.page.locator(`${body} a[href^="javascript:"]`).count(),0);
  await a.page.locator(body).evaluate(element=>{const data=new DataTransfer();data.setData("text/plain","Unsafe media");data.setData("text/html",`<a href="javascript:alert(1)" data-media-preview="video">Unsafe media</a><img src="https://example.test/track.png"><iframe src="https://example.test/embed"></iframe>`);element.dispatchEvent(new ClipboardEvent("paste",{clipboardData:data,bubbles:true,cancelable:true}));});
  assert.equal(await a.page.locator(`${body} a[href^="javascript:"], ${body} img[src^="https:"], ${body} iframe`).count(),0);
  await end(a.page);await a.page.locator("#document-image-file").setInputFiles({name:"fixture.png",mimeType:"image/png",buffer:png});
  const realImg=a.page.locator(`${body} img`).first();await realImg.waitFor();assert.ok(await realImg.evaluate(el=>el.complete&&el.naturalWidth===1));
  const src=await realImg.getAttribute("src");assert.match(src,/^\/api\/spaces\/1\/documents\/\d+\/images\/[A-Za-z0-9_-]{43}$/);
  await end(a.page);await a.page.locator(body).evaluate((element,bytes)=>{const data=new DataTransfer();data.items.add(new File([new Uint8Array(bytes)],"clipboard.png",{type:"image/png"}));element.dispatchEvent(new ClipboardEvent("paste",{clipboardData:data,bubbles:true,cancelable:true}));},[...png]);
  await a.page.locator(`${body} img`).nth(1).waitFor();
  const targets=await json(a.page.request.get(origin+"/api/document-link-targets?q="+encodeURIComponent("Документ нагрузки 00005")));
  const legacy=targets.find(target=>target.spaceId===1);assert.ok(legacy);
  await end(a.page);await a.page.locator('#document-toolbar [data-format="link"]').click();await a.page.locator("#document-link-query").fill(legacy.title);
  await a.page.locator("#document-link-results button").filter({hasText:legacy.title}).first().click();
  await a.page.locator(`${body} a[href="/?space=${legacy.spaceId}&document=${legacy.documentId}"]`).waitFor();
  await saved(a.page);const draft=await json(a.page.request.get(path));
  assert.deepEqual(marks(draft.draft.body).filter(mark=>mark.type==="link"&&mark.attrs.href.startsWith("https://")).map(mark=>mark.attrs.preview),["video","page","image"]);
  assert.equal(requests.length,0,"rendering and editing media previews must not contact external sites");
  const stalePayload={title:draft.draft.title,body:{type:"doc",content:[{type:"paragraph"}]},generation:draft.generation,baseVersion:draft.draft.baseVersion,revision:draft.draft.revision};
  const staleSave=await a.page.request.put(path+"/draft",{headers,data:stalePayload});
  assert.equal(staleSave.status(),409);assert.equal((await staleSave.json()).error,"document-media-client-update");
  const stalePublish=await a.page.request.post(path+"/publish",{headers,data:{generation:draft.generation,baseVersion:draft.draft.baseVersion,revision:draft.draft.revision}});
  assert.equal(stalePublish.status(),409);assert.equal((await stalePublish.json()).error,"document-media-client-update");
  await a.page.setViewportSize({width:390,height:844});
  assert.ok(await a.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  await a.page.locator("#publish-document:not([disabled])").click();await saved(a.page,"Документ опубликован.");
  await open(r.page,created.id,false);await r.page.locator(`${body} a[data-media-preview="video"]`).waitFor();
  assert.equal(await r.page.locator(tools).isVisible(),false,"reader cannot alter link preview");
  assert.equal(await r.page.locator(`${body} a[data-media-preview]`).count(),3);
  assert.ok(await r.page.locator(`${body} img`).evaluateAll(images=>images.length===2&&images.every(el=>el.complete&&el.naturalWidth===1)));
  assert.equal(requests.length,0,"reader renders local artwork and inert external cards without tracking");
  const denied=await r.page.request.post(path+"/images",{headers,data:png});assert.equal(denied.status(),403);
  const [popup]=await Promise.all([r.context.waitForEvent("page"),r.page.locator(`${body} a[data-media-preview="video"]`).click()]);
  await popup.waitForLoadState();assert.equal(new URL(popup.url()).href,new URL(video).href);assert.equal(await popup.evaluate(()=>window.opener),null);
  assert.ok(requests.some(req=>req.url===new URL(video).href));
  assert.ok(requests.every(req=>new URL(req.url).origin===new URL(video).origin&&!req.headers.referer&&!req.headers.cookie),"explicit external open must not send referrer or session cookie");
  await popup.close();
  // In the native client the same trusted click must delegate to the narrow
  // opener bridge, rather than navigate the sandboxed guest or call window.open.
  await r.page.evaluate(()=>{window.__mediaOpened=[];window.pharaShell={openExternal: async url=>{window.__mediaOpened.push(url);return true;}};});
  await r.page.locator(`${body} a[data-media-preview="image"]`).click();
  assert.deepEqual(await r.page.evaluate(()=>window.__mediaOpened),[image]);
  assert.equal(new URL(r.page.url()).origin,origin);
  console.log("PASS link/page/video/image cards, reversible preview, safe URL picker, attachment upload, no third-party fetch, reader, mobile and explicit external open");
  // Use the real authorized CLI PKCE exchange and Markdown endpoints, not a
  // fabricated bearer or direct database write. No system keyring is needed.
  const verifier=randomBytes(32).toString("base64url"),state=randomBytes(32).toString("base64url");
  const redirectURI="http://127.0.0.1:18200/callback";
  const approved=await json(a.page.request.post(origin+"/api/auth/cli/authorize",{headers,data:{redirectURI,state,challenge:createHash("sha256").update(verifier).digest("base64url")}}));
  const redirect=new URL(approved.redirect);assert.equal(redirect.searchParams.get("state"),state);
  const credential=await json(a.page.request.post(origin+"/api/v1/auth/token",{data:{redirectURI,verifier,code:redirect.searchParams.get("code")}}));
  const cliHeaders={Authorization:"Bearer "+credential.token};
  try {
    const published=await json(a.page.request.get(origin+`/api/v1/documents/${created.id}/markdown`,{headers:cliHeaders}));
    // Existing document export may use the lossless structured fence for
    // exact empty paragraphs, image dimensions or other rich-only attributes.
    assert.ok(published.markdown.includes("phara-preview:video")||published.markdown.includes('"preview":"video"'));
    assert.ok(published.markdown.replaceAll("\\u0026","&").includes(`/?space=${legacy.spaceId}&document=${legacy.documentId}`));
    const cliDocument=await json(a.page.request.post(origin+"/api/spaces/1/documents",{headers,data:{title:"CI Markdown Media "+randomUUID().slice(0,8),mode:"manual"}}));
    const cli=origin+`/api/v1/documents/${cliDocument.id}/draft/markdown`;
    const get=async()=>{const response=await a.page.request.get(cli,{headers:cliHeaders});assert.ok(response.ok());return {etag:response.headers().etag,markdown:(await response.json()).markdown};};
    const first=await get();
    const nested=`## Кириллица\n\n[Видео](<${video}> "phara-preview:video") и [Документ](/?space=${legacy.spaceId}&document=${legacy.documentId}).\n\n- **Список**\n  - вложенный пункт\n\n| Поле | Значение |\n| --- | --- |\n| Текст | код |\n\n\`\`\`text\nhttps://literal.example/  [[не ссылка]]\n\`\`\`\n`;
    const put=async(etag,markdown)=>a.page.request.put(cli,{headers:{...cliHeaders,"If-Match":etag,"Content-Type":"text/markdown"},data:markdown});
    assert.ok((await put(first.etag,nested)).ok());const second=await get();
    assert.match(second.markdown,/Кириллица/);assert.match(second.markdown,/literal\.example/);assert.match(second.markdown,/phara-preview:video/);assert.match(second.markdown,/вложенный пункт/);
    // Repeated same-content save is a no-op, and reverting the preview leaves
    // the same target and linked text as an ordinary Markdown link.
    assert.ok((await put(second.etag,second.markdown)).ok());assert.equal((await get()).etag,second.etag);
    assert.ok((await put(second.etag,second.markdown.replace(' "phara-preview:video"',''))).ok());const reverted=await get();
    assert.ok(!reverted.markdown.includes("phara-preview:video")&&reverted.markdown.includes(video));
    await open(a.page,cliDocument.id,true);await a.page.locator(`${body} a[data-external-link]:not([data-media-preview])`).filter({hasText:"Видео"}).waitFor();
    assert.ok(await a.page.locator(`${body} table`).isVisible());assert.match(await a.page.locator(`${body} pre`).innerText(),/literal\.example/);
  } finally { assert.ok((await a.page.request.post(origin+"/api/v1/auth/revoke",{headers:cliHeaders})).ok()); }
  console.log("PASS real CLI Markdown read/write, no-op repeat, nested table and Cyrillic, legacy link retention, preview reversion and stale client write gates");
  const shared=await json(a.page.request.post(origin+"/api/spaces/1/documents",{headers,data:{title:"CI Shared Media "+randomUUID().slice(0,8),mode:"collaborative"}}));
  await open(a.page,shared.id,true);await open(b.page,shared.id,true);
  await a.page.locator(body).click();await paste(a.page,video);await selectKind(a.page,video,"video");
  await b.page.locator(`${body} a[data-media-preview="video"]`).waitFor();
  const staleSync=await b.page.request.post(origin+`/api/spaces/1/documents/${shared.id}/sync?client=${randomUUID()}&generation=${shared.generation}`,{headers:{...headers,"Content-Type":"application/octet-stream"},data:Buffer.from([0])});
  assert.equal(staleSync.status(),409);assert.equal((await staleSync.json()).error,"document-media-client-update");
  await selectKind(b.page,video,"link");await a.page.locator(`${body} a[data-external-link]:not([data-media-preview])`).waitFor();
  assert.ok(requests.every(req=>req.actor===reader.email&&new URL(req.url).origin===new URL(video).origin),"only the explicitly opened reader popup may request that synthetic origin");
  console.log("PASS collaborative preview and reversible link synchronized between real editors");
}finally{await browser.close();}