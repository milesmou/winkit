import { escHtml, keycaps, pageHeading, toggle } from "../components/ui";
import {
  KeymapService,
  events,
  type Status,
  type KeyOption,
  type KeyRemap,
  type KeymapState,
  type ShortcutRemap,
} from "../mygo";
import { icons } from "../components/icons";
import { showToast } from "../components/toast";

export function eventCodeToKeyName(e: KeyboardEvent): string | null {
  const code = e.code;
  const map: Record<string, string> = {
    CapsLock: "CapsLock",
    Escape: "Esc",
    ControlLeft: "LCtrl",
    ControlRight: "RCtrl",
    AltLeft: "LAlt",
    AltRight: "RAlt",
    ShiftLeft: "LShift",
    ShiftRight: "RShift",
    MetaLeft: "LWin",
    MetaRight: "RWin",
    ContextMenu: "Apps",
    Tab: "Tab",
    Space: "Space",
    Enter: "Enter",
    Backspace: "Backspace",
    Delete: "Delete",
    Insert: "Insert",
    PrintScreen: "PrintScreen",
    Pause: "Pause",
    AudioVolumeUp: "VolumeUp",
    AudioVolumeDown: "VolumeDown",
    AudioVolumeMute: "VolumeMute",
    MediaPlayPause: "MediaPlayPause",
    MediaTrackNext: "MediaNext",
    MediaTrackPrevious: "MediaPrev",
    MediaStop: "MediaStop",
    ArrowUp: "Up",
    ArrowDown: "Down",
    ArrowLeft: "Left",
    ArrowRight: "Right",
    Home: "Home",
    End: "End",
    PageUp: "PageUp",
    PageDown: "PageDown",
    Backquote: "`",
    Minus: "-",
    Equal: "=",
    BracketLeft: "[",
    BracketRight: "]",
    Backslash: "\\",
    Semicolon: ";",
    Quote: "'",
    Comma: ",",
    Period: ".",
    Slash: "/",
  };
  if (map[code]) return map[code];
  if (/^Key([A-Z])$/.test(code)) return code.slice(3);
  if (/^Digit([0-9])$/.test(code)) return code.slice(5);
  if (/^F([1-9]|1[0-2])$/.test(code)) return code;
  return null;
}

function eventToCombo(e: KeyboardEvent): string | null {
  const key = eventCodeToKeyName(e);
  if (!key) return null;
  if (["LCtrl", "RCtrl", "LAlt", "RAlt", "LShift", "RShift", "LWin", "RWin"].includes(key)) {
    return null; // wait for non-modifier trigger key
  }
  const mods: string[] = [];
  if (e.ctrlKey) mods.push("Ctrl");
  if (e.altKey) mods.push("Alt");
  if (e.shiftKey) mods.push("Shift");
  if (e.metaKey) mods.push("Win");
  if (mods.length === 0) return null;
  return [...mods, key].join("+");
}

type Rule = KeyRemap | ShortcutRemap;
type RuleTab = "keys" | "shortcuts";

const actionIcons: Record<string, string> = {
  ScreenCapture: icons.capture,
  VolumeUp: icons.volumeUp, VolumeDown: icons.volumeDown, VolumeMute: icons.volumeMute,
  MediaPlayPause: icons.playPause, MediaPrev: icons.previous, MediaNext: icons.next, MediaStop: icons.stop,
};

function actionLabel(action: KeyOption) {
  return `${actionIcons[action.name] ?? icons.monitor}${escHtml(action.label)}`;
}

function keyOptions(keys: KeyOption[]) {
  const actions = keys.filter(key => key.systemAction);
  return {
    source: groupOptions(keys.filter(key => key.name !== "ScreenCapture")),
    target: groupOptions(keys.filter(key => !key.systemAction)),
    actions,
    actionFor: (value: string) => actions.find(key => key.name.toLowerCase() === value.trim().toLowerCase()),
  };
}

type Options = ReturnType<typeof keyOptions>;

function groupOptions(options: KeyOption[]) {
  const groups = new Map<string, KeyOption[]>();
  for (const option of options) {
    if (!groups.has(option.group)) groups.set(option.group, []);
    groups.get(option.group)!.push(option);
  }
  return Array.from(groups, ([name, keys]) => `<optgroup label="${escHtml(name)}">
    ${keys.map(key => `<option value="${escHtml(key.name)}">${escHtml(key.label)}</option>`).join("")}
  </optgroup>`).join("");
}

function ruleRow(rule: Rule, options: Options) {
  const from = "fromKey" in rule ? rule.fromKey : rule.fromCombo;
  const to = "toKey" in rule ? rule.toKey : rule.toCombo;
  const action = options.actionFor(to);
  const name = escHtml(from + " → " + (action?.label ?? to));
  return `<tr data-id="${escHtml(rule.id)}">
    <td>${toggle("rule-" + escHtml(rule.id), "启用 " + name, rule.enabled)}</td>
    <td><div class="key-group">${keycaps(from)}</div></td>
    <td>${icons.arrowRight}</td>
    <td>${action ? `<span class="action-badge">${actionLabel(action)}</span>` : `<div class="key-group">${keycaps(to)}</div>`}</td>
    <td>${escHtml(rule.targetApp || "全部应用")}</td>
    <td>${escHtml(rule.note || "—")}</td>
    <td><div class="row-actions">
      <button class="btn btn-subtle btn-icon" data-edit title="编辑 ${name}">${icons.edit}</button>
      <button class="btn btn-subtle btn-icon" data-delete title="删除 ${name}">${icons.trash}</button>
    </div></td>
  </tr>`;
}

function editRule(tab: RuleTab, options: Options, signal: AbortSignal, saved: (result: KeymapState) => void, rule?: Rule) {
  const single = tab === "keys";
  const type = single ? "单键" : "组合键";
  const dialog = document.createElement("dialog");
  dialog.className = "modal-card rule-dialog";
  function field(id: string, label: string, example: string) {
    const input = single
      ? `<select id="f-${id}" class="select" required>${id === "from" ? options.source : options.target}</select>`
      : `<input id="f-${id}" class="input" placeholder="${example}" required>`;
    return `<div>
      ${id === "from" ? `<label for="f-from" class="field-label">${label}</label>` : `
        <div class="target-header">
          <span class="field-label" id="target-label">${label}</span>
          <div class="segmented" role="group" aria-labelledby="target-label">
            <button type="button" class="seg-btn" id="target-key">${icons.keyboard}${type}</button>
            <button type="button" class="seg-btn" id="target-system">${icons.volumeUp}系统功能</button>
          </div>
        </div>`}
      <div class="recorder-box">
        ${input}
        <button type="button" class="btn recorder-btn" id="rec-${id}">${icons.keyboard}录制</button>
      </div>
      ${id === "to" ? `<div class="system-actions" role="radiogroup" aria-label="系统功能" hidden>
        ${options.actions.map(action => `
          <label class="action-choice">
            <input type="radio" name="action" value="${escHtml(action.name)}">
            <span>${actionLabel(action)}</span>
          </label>`).join("")}
      </div>` : ""}
    </div>`;
  }
  dialog.setAttribute("aria-labelledby", "rule-title");
  dialog.innerHTML = `
    <div class="modal-header">
      <h2 id="rule-title" class="modal-title">${rule ? "编辑" : "添加"}${type}映射</h2>
      <button class="btn btn-subtle btn-icon" id="m-close" aria-label="关闭">${icons.x}</button>
    </div>
    <form id="rule-form" class="form-grid modal-body">
      ${field("from", "按下的键", "例如 Ctrl+Alt+C")}
      ${field("to", "映射为", "例如 Win+Shift+S")}
      <div>
        <label class="field-label" for="f-app">限定应用（可选）</label>
        <input id="f-app" class="input" placeholder="输入进程名，如 code.exe。留空对所有应用生效" value="${escHtml(rule?.targetApp || "")}">
      </div>
      <div>
        <label class="field-label" for="f-note">备注（可选）</label>
        <input id="f-note" class="input" placeholder="说明这条规则的用途" value="${escHtml(rule?.note || "")}">
      </div>
      <p class="form-error" role="alert" hidden></p>
    </form>
    <div class="modal-footer">
      <button class="btn" id="m-cancel">取消</button>
      <button class="btn btn-primary" form="rule-form" id="m-save">保存规则</button>
    </div>`;

  const from = dialog.querySelector<HTMLInputElement | HTMLSelectElement>("#f-from")!;
  const to = dialog.querySelector<HTMLInputElement | HTMLSelectElement>("#f-to")!;
  from.value = rule ? ("fromKey" in rule ? rule.fromKey : rule.fromCombo) : single ? "CapsLock" : "";
  const originalTarget = rule ? ("toKey" in rule ? rule.toKey : rule.toCombo) : "";
  const originalAction = options.actionFor(originalTarget);
  to.value = rule && !originalAction ? originalTarget : single ? "Esc" : "";
  to.setAttribute("aria-labelledby", "target-label");
  const error = dialog.querySelector<HTMLElement>(".form-error")!;
  function showError(message: string) {
    error.textContent = message;
    error.hidden = !message;
  }

  const keyButton = dialog.querySelector<HTMLButtonElement>("#target-key")!;
  const systemButton = dialog.querySelector<HTMLButtonElement>("#target-system")!;
  const actions = dialog.querySelector<HTMLElement>(".system-actions")!;
  const choices = actions.querySelectorAll<HTMLInputElement>("input");
  const recorder = to.closest<HTMLElement>(".recorder-box")!;
  function chooseTarget(system: boolean) {
    to.disabled = recorder.hidden = system;
    actions.hidden = !system;
    for (const button of [keyButton, systemButton]) {
      const active = system === (button === systemButton);
      button.classList.toggle("active", active);
      button.setAttribute("aria-pressed", String(active));
    }
    showError("");
  }
  choices.forEach((input, index) => {
    input.checked = originalAction ? input.value === originalAction.name : index === 0;
  });
  systemButton.disabled = !choices.length;
  keyButton.onclick = () => chooseTarget(false);
  systemButton.onclick = () => chooseTarget(true);
  chooseTarget(!!originalAction);

  for (const button of dialog.querySelectorAll<HTMLButtonElement>(".recorder-btn")) {
    const target = button.id === "rec-from" ? from : to;
    const stop = () => {
      button.classList.remove("recording");
      button.innerHTML = `${icons.keyboard}录制`;
      button.onkeydown = null;
    };
    button.onblur = stop;
    button.onclick = () => {
      if (button.classList.contains("recording")) return stop();
      button.focus();
      button.classList.add("recording");
      button.textContent = single ? "请按键…" : "请按组合键…";
      showError("");
      button.onkeydown = event => {
        event.preventDefault();
        if (event.repeat) return;
        if (!single && event.key === "Escape") return stop();
        const key = single ? eventCodeToKeyName(event) : eventToCombo(event);
        if (!key && !single && ["Control", "Alt", "Shift", "Meta"].includes(event.key)) return;
        const action = key && target === to && options.actionFor(key);
        if (action) {
          choices.forEach(input => { input.checked = input.value === action.name; });
          chooseTarget(true);
        } else if (!key || (target instanceof HTMLSelectElement && !target.querySelector(`option[value="${CSS.escape(key)}"]`))) {
          showError(single ? "暂不支持该按键，请从列表选择。" : "请同时按住 Ctrl、Alt、Shift 或 Win 和另一个按键。");
        } else {
          target.value = key;
        }
        stop();
      };
    };
  }

  const close = () => dialog.close();
  signal.addEventListener("abort", close, { once: true });
  dialog.onclose = () => {
    signal.removeEventListener("abort", close);
    dialog.remove();
  };
  dialog.querySelector("#m-close")!.addEventListener("click", close);
  dialog.querySelector("#m-cancel")!.addEventListener("click", close);
  dialog.onclick = e => {
    const rect = dialog.getBoundingClientRect();
    if (e.target === dialog && (e.clientX < rect.left || e.clientX > rect.right || e.clientY < rect.top || e.clientY > rect.bottom)) close();
  };
  const save = dialog.querySelector<HTMLButtonElement>("#m-save")!;
  dialog.querySelector("form")!.onsubmit = async e => {
    e.preventDefault();
    if (save.disabled) return;
    const common = {
      id: rule?.id || "",
      enabled: rule?.enabled ?? true,
      targetApp: dialog.querySelector<HTMLInputElement>("#f-app")!.value.trim(),
      note: dialog.querySelector<HTMLInputElement>("#f-note")!.value.trim(),
    };
    save.disabled = true;
    const target = actions.hidden ? to.value.trim() : actions.querySelector<HTMLInputElement>("input:checked")!.value;
    try {
      const updated = single
        ? await KeymapService.saveKeyRemap({ ...common, fromKey: from.value, toKey: target })
        : await KeymapService.saveShortcutRemap({ ...common, fromCombo: from.value.trim(), toCombo: target });
      close();
      saved(updated);
      showToast(`已保存映射 ${from.value} → ${options.actionFor(target)?.label ?? target}${updated.status.enabled ? "" : "，请开启键盘映射"}`, "success");
    } catch (err) {
      showError(String(err));
      error.scrollIntoView({ block: "nearest" });
      save.disabled = false;
    }
  };
  document.body.appendChild(dialog);
  dialog.showModal();
}

export async function renderKeymap(container: HTMLElement, signal: AbortSignal) {
  container.innerHTML = `<div class="empty-state">正在读取键盘映射…</div>`;
  let state: KeymapState;
  let keys: KeyOption[];
  try {
    [state, keys] = await Promise.all([KeymapService.getState(), KeymapService.getKeyOptions()]);
  } catch (err) {
    container.innerHTML = `<div class="empty-state">读取失败 · ${escHtml(String(err))}</div>`;
    return;
  }
  if (signal.aborted) return;
  const options = keyOptions(keys);
  let tab: RuleTab = "keys";

  container.innerHTML = `
    <div class="page-scroll keymap-page">
      ${pageHeading("键盘管理器", `<span id="km-status"></span>${toggle("km-master-toggle", "启用键盘映射", state.status.enabled)}`,
        "将单键或组合键映射到其他按键、截图录屏、音量调节或播放控制。")}
      <div class="infobar infobar-warning" id="km-error" role="alert" hidden></div>
      <div class="toolbar">
        <div class="segmented" role="group" aria-label="映射类型">
          <button class="seg-btn" id="tab-keys"></button>
          <button class="seg-btn" id="tab-shortcuts"></button>
        </div>
        <button class="btn btn-primary" id="btn-add-rule"></button>
      </div>
      <div class="table-wrap" id="rules"></div>
      <h2 class="section-title">常用预设</h2>
      <div class="preset-list">
        <button class="btn preset-btn" data-preset="caps-to-esc">CapsLock ${icons.arrowRight} Esc ${icons.plus}</button>
        <button class="btn preset-btn" data-preset="caps-to-ctrl">CapsLock ${icons.arrowRight} Ctrl ${icons.plus}</button>
        <button class="btn preset-btn" data-preset="prtsc-to-snip">Alt + A ${icons.arrowRight} 截图 ${icons.plus}</button>
      </div>
    </div>`;

  const master = container.querySelector<HTMLInputElement>("#km-master-toggle")!;
  const rules = container.querySelector<HTMLElement>("#rules")!;
  const add = container.querySelector<HTMLButtonElement>("#btn-add-rule")!;
  const tabs = container.querySelectorAll<HTMLButtonElement>(".seg-btn");

  function syncStatus(status: Status) {
    state.status = status;
    master.checked = status.enabled;
    const error = container.querySelector<HTMLElement>("#km-error")!;
    error.hidden = !status.lastError;
    error.textContent = status.lastError || "";
    container.querySelector("#km-status")!.textContent = status.hookActive
      ? "映射已开启" : status.enabled ? "已开启 · 等待规则" : "映射已暂停";
  }
  signal.addEventListener("abort", events.keymapChanged.on(syncStatus), { once: true });

  function draw(next = state) {
    state = next;
    syncStatus(state.status);
    const single = tab === "keys";
    const type = single ? "单键" : "组合键";
    const rows = (single ? state.keyRemaps : state.shortcutRemaps) || [];
    tabs.forEach(button => {
      const isKey = button.id === "tab-keys";
      button.textContent = isKey ? `单键映射 (${state.keyRemaps?.length || 0})` : `组合键映射 (${state.shortcutRemaps?.length || 0})`;
      button.classList.toggle("active", isKey === single);
      button.setAttribute("aria-pressed", String(isKey === single));
    });
    add.innerHTML = `${icons.plus}添加${type}映射`;
    rules.innerHTML = rows.length
      ? `<table class="data-table rule-table">
          <thead><tr><th>启用</th><th>原按键</th><th></th><th>映射为</th><th>作用范围</th><th>备注</th><th>操作</th></tr></thead>
          <tbody>${rows.map(rule => ruleRow(rule, options)).join("")}</tbody>
        </table>`
      : `<div class="empty-state">
          <span class="tool-icon">${icons.keyboard}</span><strong>暂无${type}映射</strong>
          <p>添加自定义规则，或从下方预设中选择。</p>
        </div>`;
  }

  async function update(request: Promise<KeymapState>, message = "", nextTab?: RuleTab) {
    try {
      const result = await request;
      if (nextTab) tab = nextTab;
      draw(result);
      if (message) showToast(message, "success");
    } catch (err) {
      showToast(String(err), "error");
      draw(await KeymapService.getState().catch(() => state));
    }
  }

  master.onchange = () => update(KeymapService.setEnabled(master.checked));
  tabs.forEach(btn => btn.onclick = () => {
    tab = btn.id === "tab-keys" ? "keys" : "shortcuts";
    draw();
  });
  add.onclick = () => editRule(tab, options, signal, draw);
  container.querySelectorAll<HTMLButtonElement>(".preset-btn").forEach(btn => {
    const preset = btn.dataset.preset!;
    btn.onclick = () => update(KeymapService.addPreset(preset), "已添加预设规则", preset === "prtsc-to-snip" ? "shortcuts" : "keys");
  });
  rules.onchange = e => {
    const input = e.target as HTMLInputElement;
    const id = input.closest("tr")!.dataset.id!;
    void update(tab === "keys" ? KeymapService.toggleKeyRemap(id, input.checked) : KeymapService.toggleShortcutRemap(id, input.checked));
  };
  rules.onclick = e => {
    const button = (e.target as Element).closest("button");
    if (!button) return;
    const id = button.closest("tr")!.dataset.id!;
    const rule = (tab === "keys" ? state.keyRemaps : state.shortcutRemaps).find(r => r.id === id);
    if (!rule) return;
    if (button.hasAttribute("data-edit")) editRule(tab, options, signal, draw, rule);
    else void update(tab === "keys" ? KeymapService.deleteKeyRemap(id) : KeymapService.deleteShortcutRemap(id), "已删除规则");
  };
  draw();
}
