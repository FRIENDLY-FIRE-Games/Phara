import { copyFile, mkdir } from "node:fs/promises";

await mkdir(new URL("./dist/messenger/", import.meta.url), { recursive: true });
await Promise.all([
  copyFile(new URL("./src/messenger/voice-social.css", import.meta.url), new URL("./dist/messenger/voice-social.css", import.meta.url)),
  copyFile(new URL("./src/messenger/voice-panel.css", import.meta.url), new URL("./dist/messenger/voice-panel.css", import.meta.url)),
  copyFile(new URL("./src/messenger/message-actions.css", import.meta.url), new URL("./dist/messenger/message-actions.css", import.meta.url)),
  copyFile(new URL("./src/messenger/index.html", import.meta.url), new URL("./dist/messenger/index.html", import.meta.url)),
  copyFile(new URL("./src/messenger/messenger.css", import.meta.url), new URL("./dist/messenger/messenger.css", import.meta.url)),
  copyFile(new URL("./src/index.html", import.meta.url), new URL("./dist/index.html", import.meta.url)),
  copyFile(new URL("./src/app.css", import.meta.url), new URL("./dist/app.css", import.meta.url)),
  copyFile(new URL("./src/workspace-shell-worker.js", import.meta.url), new URL("./dist/workspace-shell-worker.js", import.meta.url)),
  copyFile(new URL("./src/phara-icon.svg", import.meta.url), new URL("./dist/phara-icon.svg", import.meta.url)),
]);

await import("./build-emoji-catalog.mjs");
