import { icons } from "./icons";

export function escHtml(value: string): string {
  return value.replaceAll("&", "&amp;").replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;").replaceAll('"', "&quot;");
}

export function keycaps(shortcut: string) {
  return shortcut.split("+").map(key => `<kbd class="kbd">${escHtml(key)}</kbd>`).join('<span class="key-plus">+</span>');
}

export function toggle(id: string, label: string, checked: boolean) {
  return `<label class="switch">
    <input type="checkbox" role="switch" id="${id}" aria-label="${label}" ${checked ? "checked" : ""}>
    <span class="switch-track"></span>
  </label>`;
}

export function pageHeading(title: string, actions = "", description = "") {
  return `<header class="page-header">
    <div>
      <h1 class="page-title">${title}</h1>
      ${description ? `<p class="page-subtitle">${description}</p>` : ""}
    </div>
    <div class="page-actions">${actions}</div>
  </header>`;
}

export function selectField(id: string, label: string, options: string) {
  return `<span class="select-field">
    <select class="select" id="${id}" aria-label="${label}">${options}</select>
    ${icons.chevronDown}
  </span>`;
}
