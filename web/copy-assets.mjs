import { copyFile } from "node:fs/promises";

await Promise.all([
  copyFile(new URL("./src/index.html", import.meta.url), new URL("./dist/index.html", import.meta.url)),
  copyFile(new URL("./src/app.css", import.meta.url), new URL("./dist/app.css", import.meta.url)),
  copyFile(new URL("./src/phara-icon.svg", import.meta.url), new URL("./dist/phara-icon.svg", import.meta.url)),
]);
