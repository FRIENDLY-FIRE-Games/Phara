import { test } from "node:test";
import assert from "node:assert/strict";
import { nativeWorkspaceLink } from "./src/native-workspace-link.ts";
const origin="https://example.test:8443", tab="00000000-0000-4000-8000-000000000001", channel="00000000-0000-4000-8000-000000000002";
test("copied document and messenger links preserve only allowed routes and the current native tab",()=>{
  assert.equal(nativeWorkspaceLink(origin+"/?space=3&document=7&mention=8&version=2&revision=1",origin,tab),`/?space=3&document=7&mention=8&version=2&revision=1&nativeInstance=${tab}`);
  assert.equal(nativeWorkspaceLink(origin+"/messenger/?channel="+channel,origin,tab),`/messenger/?channel=${channel}&nativeInstance=${tab}`);
  assert.equal(nativeWorkspaceLink(origin+"/messenger/?channel="+channel+"&message="+tab,origin,tab),`/messenger/?channel=${channel}&message=${tab}&nativeInstance=${tab}`);
  assert.equal(nativeWorkspaceLink(origin+"/messenger/?message="+tab,origin,tab),undefined);
  assert.equal(nativeWorkspaceLink(origin+"/messenger/?channel="+channel+"&message=invalid",origin,tab),undefined);
  assert.equal(nativeWorkspaceLink(origin+"/?space=3",origin,null),"/?space=3");
  for(const raw of ["https://example.test/?space=3",origin+"/api/auth/session",origin+"/?space=3&space=4",origin+"/?space=3&nativeInstance="+tab,origin+"/?space=3#activate=secret",origin+"/?cli=1",origin+"/?space=3&document=0",origin+"/?space=3&mention=2",origin+"/messenger/?channel=invalid",origin+"/?space=3&next=https://evil.test"])assert.equal(nativeWorkspaceLink(raw,origin,tab),undefined,raw);
});
