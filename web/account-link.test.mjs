import { test } from "node:test";
import assert from "node:assert/strict";
import { accountLink } from "./src/account-link.ts";

test("only exact selected HTTPS origin and one activation/recovery fragment are accepted", () => {
  const origin = "https://server.example.test:8443";
  const token = "A".repeat(43);
  for (const kind of ["activate", "password-recovery", "totp-recovery"]) {
    assert.deepEqual(accountLink(origin + "/#" + kind + "=" + token, origin), {kind,token});
  }
  for (const value of [
    "https://other.example.test:8443/#activate="+token,
    "https://server.example.test/#activate="+token,
    "http://server.example.test:8443/#activate="+token,
    origin+"/path/#activate="+token, origin+"/?a=1#activate="+token,
    origin+"/#activate="+token+"&totp-recovery="+token,
    origin+"/#activate="+token.slice(1), origin+"/#activate="+token+"%00",
    "javascript:alert(1)", origin+"/#activate="+token+"\nother",
    origin+"//"+"#activate="+token,
  ]) assert.equal(accountLink(value, origin), undefined, value);
});
