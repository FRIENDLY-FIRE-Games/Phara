import type {WorkspaceAuthority} from "./workspace-refresh.js";
import type {Scope} from "./visual-board/structural-client.js";

// This is UI admission only; every actual server request still rechecks the
// current cookie/account/workspace/policy. Never infer from saved UI settings.
export function currentBoardModuleScope(enabled:unknown,authority:WorkspaceAuthority|undefined,role:unknown):Scope|undefined{
 if(enabled!==true||!authority||(role!=="reader"&&role!=="editor"))return;
 const spaceId=Number(authority.space);
 if(!Number.isSafeInteger(authority.accountId)||authority.accountId<=0||!Number.isSafeInteger(spaceId)||spaceId<=0||String(spaceId)!==authority.space)return;
 return {server:authority.origin,accountId:authority.accountId,spaceId};
}
export function boardRequestInView(scope:Scope,current:Scope|undefined,view:unknown):boolean{
 return view==="board"&&!!current&&scope.server===current.server&&scope.accountId===current.accountId&&scope.spaceId===current.spaceId;
}
