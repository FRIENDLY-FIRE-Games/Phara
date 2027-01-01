import assert from "node:assert/strict";
/** Exercise the real, visible header add menu; do not bypass hidden controls. */
export async function refreshMessengerUI(page){
 const add=page.locator("#messenger-channel-add"),menu=page.locator("#messenger-channel-add-menu"),refresh=menu.locator("#messenger-refresh");
 await add.waitFor({state:"visible"});
 assert.equal(await add.getAttribute("aria-expanded"),"false");
 assert.equal(await refresh.isVisible(),false);
 await add.click();
 await menu.waitFor({state:"visible"});
 assert.equal(await add.getAttribute("aria-expanded"),"true");
 await refresh.click();
 await menu.waitFor({state:"hidden"});
 assert.equal(await add.getAttribute("aria-expanded"),"false");
}
