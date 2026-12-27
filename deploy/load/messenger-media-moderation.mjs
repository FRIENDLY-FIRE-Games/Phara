// Test-only projections of the actual LiveKit 2.26.3 permission/track state.
// TrackSource proto: camera 1, microphone 2, screen share 3. Empty or
// unexpected permissions are not acknowledgement of this fixture's policy.
export function sdkMicPermission(permission){
 if(permission?.canPublish!==true||permission.canSubscribe!==true||permission.canPublishData!==false||!Array.isArray(permission.canPublishSources))return "unknown";
 const sources=permission.canPublishSources;if(![2,3].includes(sources.length)||new Set(sources).size!==sources.length||sources.some(n=>![1,2,3].includes(n))||!sources.includes(1)||!sources.includes(3))return "unknown";
 return sources.includes(2)?"allowed":"denied";
}
// LiveKit 2.26.3 LocalParticipant.publish throws this exact typed 403
// when its synchronised participant permissions disallow the source.
export function typedMicDenial(error,PublishTrackError){return error instanceof PublishTrackError&&error.code===15&&error.status===403;}
export function quietMicPair(local,remote,baseline){
 return local?.connected===true&&remote?.connected===true&&remote.present===true&&local.published===false&&remote.published===false&&Number.isSafeInteger(local.events)&&local.events>=0&&Number.isSafeInteger(remote.events)&&remote.events>=0&&local.events===baseline?.local&&remote.events===baseline?.remote;
}
