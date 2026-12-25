// Public SPA shell only. Never intercept API calls, websocket traffic, user
// media, downloads, credentials or arbitrary URLs. A cached shell still has
// to validate /api/auth/session before it can reveal any account content.
const name = "phara-public-shell-v1";
const assets = ["/", "/app.css", "/app.js", "/phara-icon.svg"];
const request = path => new Request(new URL(path, self.location.origin), { credentials: "omit", cache: "no-cache", redirect: "error" });
self.addEventListener("install", event => {
  event.waitUntil((async () => { const cache = await caches.open(name); await cache.addAll(assets.map(request)); await self.skipWaiting(); })());
});
self.addEventListener("activate", event => {
  event.waitUntil((async () => { for (const key of await caches.keys()) if (key.startsWith("phara-public-shell-") && key !== name) await caches.delete(key); await self.clients.claim(); })());
});
self.addEventListener("fetch", event => {
  const url = new URL(event.request.url);
  if (event.request.method !== "GET" || url.origin !== self.location.origin || !assets.includes(url.pathname) || (url.pathname === "/" ? event.request.mode !== "navigate" : url.search !== "")) return;
  event.respondWith((async () => {
    const cache = await caches.open(name), key = request(url.pathname);
    try {
      const response = await fetch(key);
      if (response.status>=500) { const fallback=await cache.match(key); if(fallback)return fallback; }
      if (response.ok && !response.redirected && !/private|no-store/i.test(response.headers.get("Cache-Control") || "")) {
        try { await cache.put(key,response.clone()); } catch { /* Quota is optional. */ }
      }
      return response;
    } catch (error) {
      const fallback = await cache.match(key);
      if (fallback) return fallback;
      throw error;
    }
  })());
});
