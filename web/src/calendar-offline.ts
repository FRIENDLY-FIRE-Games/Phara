// Private Calendar content must never be shown before a verified current session.
// The proposed seven-day offline grant is not enabled. Keep the existing boot
// call sites inert; no native store read, overlay or queued edit is opened here.
export function setupOfflineCalendar(_reconnect: () => void) {
  return { shown: () => false, async open() {}, close() {} };
}
