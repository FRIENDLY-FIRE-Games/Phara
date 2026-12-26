export type AccountLink = { kind: "activate" | "password-recovery" | "totp-recovery"; token: string };

// Accept only the exact HTTPS fragment issued by the selected server. Never
// navigate to the pasted URL or retain it in history, storage or telemetry.
export function accountLink(input: string, origin: string): AccountLink | undefined {
  const value = input.trim();
  if (value.length > 1024) return;
  try {
    const url = new URL(value);
    if (url.protocol !== "https:" || url.origin !== origin || value !== origin + "/" + url.hash) return;
    const match = /^#(activate|password-recovery|totp-recovery)=([A-Za-z0-9_-]{43})$/.exec(url.hash);
    if (match) return {kind: match[1] as AccountLink["kind"], token: match[2]};
  } catch { /* Invalid pasted text has no side effect. */ }
}
