import test from "node:test";
import assert from "node:assert/strict";
import {sdkMicPermission,typedMicDenial,quietMicPair} from "./messenger-media-moderation.mjs";
const permissions=sources=>({canPublish:true,canSubscribe:true,canPublishData:false,canPublishSources:sources});
test("explicit actual source set only; stale denial cannot count as release",()=>{
 assert.equal(sdkMicPermission(permissions([1,3])),"denied");assert.equal(sdkMicPermission(permissions([3,2,1])),"allowed");
 for(const value of [undefined,permissions([]),permissions([1,2]),permissions([1,1,3]),permissions([1,2,3,4]),permissions(["1",2,3]),{...permissions([1,2,3]),canPublish:false},{...permissions([1,2,3]),canSubscribe:false},{...permissions([1,2,3]),canPublishData:true}])assert.equal(sdkMicPermission(value),"unknown");
});
test("only SDK typed permission denial, not another publish or network failure",()=>{
 class PublishTrackError extends Error{constructor(status){super("fixture");this.code=15;this.status=status;}}
 assert.equal(typedMicDenial(new PublishTrackError(403),PublishTrackError),true);
 for(const error of [new PublishTrackError(408),Object.assign(new Error(),{status:403,code:15}),Object.assign(new PublishTrackError(403),{code:14}),null])assert.equal(typedMicDenial(error,PublishTrackError),false);
});
test("absence and unchanged local/remote publication counters required during release",()=>{
 const local={connected:true,published:false,events:1},remote={connected:true,present:true,published:false,events:2},base={local:1,remote:2};assert.equal(quietMicPair(local,remote,base),true);
 for(const changed of [{...local,published:true},{...local,events:2},{...local,connected:false},{...local,events:undefined}])assert.equal(quietMicPair(changed,remote,base),false);
 for(const changed of [{...remote,published:true},{...remote,events:3},{...remote,present:false},{...remote,connected:false}])assert.equal(quietMicPair(local,changed,base),false);
});
