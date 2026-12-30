export type CLIApproval = { redirectURI: string; challenge: string; state: string };
const secret = /^[A-Za-z0-9_-]{43}$/;
function count(fields: URLSearchParams) { let n = 0; fields.forEach(() => n++); return n; }
function exactLoopback(value: string): boolean {
  const match = /^http:\/\/127\.0\.0\.1:([1-9][0-9]{0,4})\/callback$/.exec(value);
  return !!match && Number(match[1]) <= 65535;
}
/** Explicit browser link fields; additional same-origin application context
 * may exist, but required approval fields must occur exactly once. */
export function browserCLIApproval(search:string):CLIApproval|undefined {
  if(search.length>4096)return;
  const fields=new URLSearchParams(search);
  if(fields.get("cli")!=="1"||!["cli","redirect_uri","challenge","state"].every(key=>fields.getAll(key).length===1))return;
  const redirectURI=fields.get("redirect_uri")!,challenge=fields.get("challenge")!,state=fields.get("state")!;
  if(exactLoopback(redirectURI)&&secret.test(challenge)&&secret.test(state))return {redirectURI,challenge,state};
}
export function localCLIApproval(text: string, origin: string): CLIApproval | undefined {
  const raw = text.trim();
  if (raw.length > 2048) return;
  try {
    const url = new URL(raw);
    if (url.protocol !== "https:" || url.origin !== origin || raw !== origin + "/" + url.search) return;
    const fields = url.searchParams;
    if (count(fields) !== 4) return;
    return browserCLIApproval(url.search);
  } catch { /* Invalid pasted text has no side effect. */ }
}
export function validCLICallback(value: string, request: CLIApproval): boolean {
  if (value.length > 1024) return false;
  try {
    const url = new URL(value), fields = url.searchParams;
    return value === request.redirectURI + url.search && count(fields) === 2 &&
      fields.getAll("code").length === 1 && fields.getAll("state").length === 1 &&
      secret.test(fields.get("code") ?? "") && fields.get("state") === request.state;
  } catch { return false; }
}
