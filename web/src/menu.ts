// Compact menus are <details class="menu">: the summary opens them, a choice, Escape or a click outside closes them.
const openMenus = () => document.querySelectorAll<HTMLDetailsElement>("details.menu[open]");

export function setupMenus() {
  document.addEventListener("pointerdown", event => {
    for (const menu of openMenus()) if (!menu.contains(event.target as Node)) menu.open = false;
  }, true);
  document.addEventListener("click", event => {
    const menu = (event.target as Element).closest?.("button")?.closest<HTMLDetailsElement>("details.menu[open]");
    if (menu && !menu.hasAttribute("data-menu-stays")) menu.open = false;
  });
  document.addEventListener("keydown", event => {
    const menu = [...openMenus()].at(-1);
    if (!menu) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      menu.open = false;
      menu.querySelector("summary")?.focus();
    } else if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      const items = [...menu.querySelectorAll<HTMLElement>("button:not(:disabled, [hidden])")];
      const at = items.indexOf(document.activeElement as HTMLElement);
      if (!items.length || at < 0 && document.activeElement !== menu.querySelector("summary")) return;
      event.preventDefault();
      items[(at + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length].focus();
    }
  }, true);
}
