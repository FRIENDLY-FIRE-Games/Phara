// Line icons are CSS masks from design.css and inherit the text color.
export type UIIcon = "plus" | "refresh" | "close" | "gear" | "more" | "swap" | "expand-all" | "collapse-all" | "file" | "send"
  | "today" | "tray" | "mic-off" | "sound-off" | "undo" | "pencil" | "trash" | "back" | "forward" | "up" | "down"
  | "chevron-left" | "chevron-right" | "chevron-down" | "list" | "board" | "timeline" | "links" | "task-filter"
  | "calendar" | "history" | "comment" | "unlink" | "eye" | "user" | "users" | "lock" | "key" | "download" | "upload"
  | "archive" | "folder" | "copy" | "check" | "palette" | "keyboard" | "globe" | "shield" | "pulse" | "mic"
  | "layout" | "app-chat" | "spaces";

export function uiIcon(name: UIIcon) {
  const icon = document.createElement("span");
  icon.className = "icon icon-" + name;
  icon.setAttribute("aria-hidden", "true");
  return icon;
}

/** Puts an icon before the button text, or replaces the content when text is empty. The button must keep an accessible name. */
export function withIcon<T extends HTMLElement>(button: T, name: UIIcon, text = "") {
  button.replaceChildren(uiIcon(name), ...(text ? [document.createTextNode(text)] : []));
  return button;
}
