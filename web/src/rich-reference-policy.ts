// A response belongs to the account/space which rendered the mention, not the
// authenticated account at the time an asynchronous response happens to arrive.
export function referenceContextCurrent(account:number|undefined,space:string|undefined,currentAccount:number|undefined,currentSpace:string|undefined){
  return account!==undefined&&space!==undefined&&account===currentAccount&&space===currentSpace;
}
export function referenceTargetMatches(attrs:{serverScope:string;spaceId:number},scope:string,spaceId:number){
  return attrs.serverScope===scope&&attrs.spaceId===spaceId;
}
