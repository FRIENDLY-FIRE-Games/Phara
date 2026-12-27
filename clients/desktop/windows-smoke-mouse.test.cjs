"use strict";
const {test}=require("node:test"),assert=require("node:assert/strict"),path=require("node:path");
const {verifyFixtureLineage}=require("./windows-smoke-mouse.cjs");
test("hosted fixture accepts exact process/direct Playwright wrapper only",()=>{
 const profile=path.resolve("fixture/profile"),exe=path.resolve("fixture/electron.exe"),info={pid:2724,ppid:3036,profile,executable:exe};
 verifyFixtureLineage(info,profile,exe,2724);
 verifyFixtureLineage(info,profile,exe,3036);
 for(const invalid of [{...info,ppid:9999},{...info,ppid:undefined},{...info,pid:0},{...info,profile:path.resolve("other/profile")},{...info,executable:path.resolve("other/electron.exe")}])assert.throws(()=>verifyFixtureLineage(invalid,profile,exe,3036));
 assert.throws(()=>verifyFixtureLineage(info,profile,exe,0));
});
