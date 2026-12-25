let accountID: number | undefined;
export function bindNativeAccount(id?:number) { accountID = Number.isSafeInteger(id) && id! > 0 ? id : undefined; }
export function nativeAccountID() { return accountID; }
export function nativeSessionHeaders(init?: HeadersInit, bound = accountID) {
  const headers = new Headers(init);
  headers.set("X-Phara-Document-People", "1");
  headers.set("X-Phara-Document-Tasks", "1");
  headers.set("X-Phara-Rich-Editor", "1");
  headers.set("X-Phara-Document-Media", "1");
  if (bound !== undefined) headers.set("X-Phara-Account",String(bound));
  return headers;
}
