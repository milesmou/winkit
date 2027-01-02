import { icons } from "../components/icons";
import { keycaps, selectField } from "../components/ui";
import { eventCodeToKeyName } from "./keymap";

const modifiers = ["Ctrl", "Alt", "Shift", "Win"];
const keys = [
  ..."ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789",
  ...Array.from({ length: 12 }, (_, i) => `F${i + 1}`),
  "PrintScreen",
  "Space",
  "Enter",
  "Backspace",
  "Insert",
  "Delete",
  "Home",
  "End",
  "PageUp",
  "PageDown",
  "Up",
  "Down",
  "Left",
  "Right",
];

// The manual controls also work for combinations intercepted by another app
// before a keydown event can reach the WebView.
export function editCaptureShortcut(
  current: string,
  signal: AbortSignal,
  save: (shortcut: string) => Promise<void>,
  title = "截图快捷键", preset = "Ctrl+Alt+A",
) {
  const dialog = document.createElement("dialog");
  dialog.className = "modal-card capture-hotkey-dialog";
  dialog.setAttribute("aria-labelledby", "cap-key-title");
  dialog.innerHTML = `
    <div class="modal-header">
      <h2 class="modal-title" id="cap-key-title">${title}</h2>
      <button class="btn btn-subtle btn-icon" aria-label="关闭">${icons.x}</button>
    </div>
    <form id="cap-key-form" class="modal-body form-grid">
      <div class="key-group hotkey-preview" role="status"></div>
      <p>直接按下新的快捷键，或在下方选择按键。</p>
      <div class="hotkey-options">
        ${modifiers.map((key) => `<button type="button" class="btn" data-mod="${key}">${key}</button>`).join("")}
        <span>+</span>
        ${selectField("cap-key-main", "主键", keys.map((key) => `<option>${key}</option>`).join(""))}
      </div>
      <p class="form-error" role="alert" hidden></p>
    </form>
    <div class="modal-footer">
      <button class="btn btn-subtle" id="cap-key-default">恢复默认</button>
      <button class="btn" id="cap-key-cancel">取消</button>
      <button class="btn btn-primary" form="cap-key-form" id="cap-key-save">保存</button>
    </div>`;
  const mainKey = dialog.querySelector("select")!;
  const mods = [...dialog.querySelectorAll<HTMLButtonElement>("[data-mod]")];
  const preview = dialog.querySelector<HTMLElement>(".hotkey-preview")!;
  const error = dialog.querySelector<HTMLElement>(".form-error")!;
  const submit = dialog.querySelector<HTMLButtonElement>("#cap-key-save")!;
  let pending = false;
  let shortcut = "";
  function refresh() {
    const selected = mods
      .filter((btn) => btn.getAttribute("aria-pressed") === "true")
      .map((btn) => btn.dataset.mod!);
    shortcut = [...selected, mainKey.value].join("+");
    preview.innerHTML = keycaps(shortcut);
    const valid = selected.length > 0 || /^(F\d+|PrintScreen)$/.test(mainKey.value);
    submit.disabled = !valid;
    error.hidden = valid;
    error.textContent = valid ? "" : "请至少选择一个修饰键，或单独使用功能键、PrintScreen。";
  }
  function choose(parts: string[]) {
    mainKey.value = parts.at(-1)!;
    mods.forEach((btn) => btn.setAttribute("aria-pressed", String(parts.includes(btn.dataset.mod!))));
    refresh();
  }
  choose(current.split("+"));
  for (const btn of mods)
    btn.onclick = () => {
      btn.setAttribute("aria-pressed", String(btn.getAttribute("aria-pressed") !== "true"));
      refresh();
    };
  mainKey.onchange = refresh;
  dialog.onkeydown = (e) => {
    if (pending || e.key === "Escape" || e.key === "Tab") return;
    const key = eventCodeToKeyName(e);
    if (!key || !keys.includes(key)) return;
    const flags = [e.ctrlKey, e.altKey, e.shiftKey, e.metaKey];
    if (!flags.some(Boolean) && !/^(F\d+|PrintScreen)$/.test(key)) return;
    e.preventDefault();
    if (!e.repeat) choose([...modifiers.filter((_, i) => flags[i]), key]);
  };
  dialog.querySelector<HTMLButtonElement>("#cap-key-default")!.onclick = () => choose(preset.split("+"));
  dialog.querySelector("form")!.onsubmit = async (e) => {
    e.preventDefault();
    if (pending || submit.disabled) return;
    pending = true;
    dialog.inert = true;
    try {
      await save(shortcut);
      dialog.close();
    } catch (err) {
      error.textContent = String(err).replace(/^.*?CallError:\s*/, "");
      error.hidden = false;
    } finally {
      pending = false;
      dialog.inert = false;
    }
  };
  const close = () => dialog.close();
  dialog.querySelector<HTMLButtonElement>(".btn-icon")!.onclick = close;
  dialog.querySelector<HTMLButtonElement>("#cap-key-cancel")!.onclick = close;
  signal.addEventListener("abort", close, { once: true });
  dialog.onclose = () => {
    signal.removeEventListener("abort", close);
    dialog.remove();
  };
  document.body.append(dialog);
  dialog.showModal();
}
