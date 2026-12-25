let accountID: number | undefined;
export function bindNativeAccount(id?:number) { accountID = Number.isSafeInteger(id) && id! > 0 ? id : undefined; }
export function nativeAccountID() { return accountID; }
export function nativeSessionHeaders(init?: HeadersInit, bound = accountID) {
  const headers = new Headers(init);
  if (bound !== undefined) headers.set("X-Phara-Account",String(bound));
  return headers;
}
