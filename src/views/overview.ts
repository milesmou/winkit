import { AppService, KeymapService, events, type OverviewState, type Status } from "../mygo";
import { editCaptureShortcut } from "./captureShortcut";
import { icons } from "../components/icons";
import { showToast } from "../components/toast";
import { escHtml, keycaps, pageHeading, selectField, toggle } from "../components/ui";

const themes = [
  ["system", icons.monitor, "跟随系统"],
  ["light", icons.sun, "浅色"],
  ["dark", icons.moon, "深色"],
] as const;

function setting(icon: string, name: string, description: string, control: string) {
  return `<div class="setting-row">
    ${icon}
    <div class="setting-label"><strong>${name}</strong><p>${description}</p></div>
    ${control}
  </div>`;
}

export async function renderOverview(
  container: HTMLElement,
  signal: AbortSignal,
  navigate: (tab: string) => void,
  syncChrome: (state: OverviewState) => void,
) {
  container.innerHTML = `<div class="empty-state">正在加载状态…</div>`;
  let state: OverviewState;
  try {
    state = await AppService.getOverview();
  } catch (err) {
    container.innerHTML = `<div class="empty-state">无法读取设置 · ${escHtml(String(err))}</div>`;
    return;
  }
  if (signal.aborted) return;

  const permission = state.isAdmin
    ? `<span class="permission">${icons.shield}管理员权限</span>`
    : "";
  const shortcuts = new Set(["Alt+Space", "Alt+Shift+Space", "Ctrl+Alt+Space", "Alt+Q", "Ctrl+Shift+P", state.paletteShortcut]);
  const shortcutSelect = selectField("sel-hotkey-preset", "命令面板快捷键",
    [...shortcuts].map(key => `<option>${escHtml(key)}</option>`).join(""));
  const captureControl = `<div class="capture-control">
    <button id="retry-capture-key" class="btn btn-subtle" hidden>重试</button>
    <button id="edit-capture-key" class="btn" aria-label="修改截图快捷键" title="修改截图快捷键">
      <span></span>${icons.edit}
    </button>
  </div>`;
  const appearance = `<div class="segmented" id="theme-seg" role="group" aria-label="外观主题">
    ${themes.map(([id, icon, title]) => `<button class="seg-btn" data-theme="${id}">${icon}${title}</button>`).join("")}
  </div>`;
  const updateControl = `<div class="update-control">
    <button id="check-updates" class="btn btn-subtle">检查更新</button>
    ${selectField("update-mode", "应用更新方式", `
      <option value="manual">仅手动检查</option>
      <option value="check">自动检查</option>
      <option value="install">自动下载并安装</option>`)}
  </div>`;

  container.innerHTML = `
    <div class="page-scroll overview">
      ${pageHeading("概览", permission)}
      <section class="hero" aria-label="命令面板">
        <h2>命令面板</h2>
        <p>已索引 <span id="app-total"></span> 个应用 · 支持系统命令和计算</p>
        <div class="launch-row">
          <button id="btn-launch-palette" class="btn btn-primary">${icons.search}打开面板</button>
          <span id="active-shortcut" class="key-group"></span>
        </div>
      </section>
      <div class="tool-links">
        <button id="card-keymap" class="tool-link">
          <span class="tool-icon">${icons.keyboard}</span>
          <span><strong>键盘管理器</strong><span id="mapping-info"></span></span>
          ${icons.chevron}
        </button>
        <button id="card-uninstaller" class="tool-link">
          <span class="tool-icon">${icons.package}</span>
          <span><strong>深度卸载器</strong><span>卸载应用，清理文件和注册表残留</span></span>
          ${icons.chevron}
        </button>
      </div>
      <h2 class="section-title">常用设置</h2>
      <div class="setting-list">
        ${setting(icons.command, "命令面板快捷键", "在任意窗口呼出命令面板", shortcutSelect)}
        <div class="infobar infobar-warning" id="hotkey-warning" role="status" hidden></div>
        ${setting(icons.capture, "截图快捷键", '<span id="capture-key-state" role="status"></span>', captureControl)}
        ${setting(icons.keyboard, "全局键盘映射", "应用已启用的单键和组合键规则", toggle("chk-keymap", "全局键盘映射", false))}
        ${setting(icons.palette, "外观主题", "选择 WinKit 的显示模式", appearance)}
        ${setting(icons.power, "开机自启动", '<span id="login-description"></span>', `
          <label class="silent-login" hidden>
            <input id="chk-silent-login" type="checkbox">静默启动
          </label>
          ${toggle("chk-login", "开机自启动", false)}`)}
        ${setting(icons.refresh, "应用更新", '<span id="update-status" role="status"></span>', updateControl)}
      </div>
    </div>`;

  const find = <T extends HTMLElement = HTMLElement>(selector: string) => container.querySelector<T>(selector)!;
  const shortcut = find<HTMLSelectElement>("#sel-hotkey-preset");
  const login = find<HTMLInputElement>("#chk-login");
  const silent = find<HTMLInputElement>("#chk-silent-login");
  const keymap = find<HTMLInputElement>("#chk-keymap");
  const mode = find<HTMLSelectElement>("#update-mode");
  const check = find<HTMLButtonElement>("#check-updates");
  const themeButtons = container.querySelectorAll<HTMLButtonElement>("[data-theme]");

  function syncKeymap(status: Status) {
    state.keymapStatus = status;
    keymap.checked = status.enabled;
    const count = status.activeKeyRules + status.activeShortcutRules;
    const info = status.lastError ? "映射异常，请检查规则" : status.hookActive
      ? `${count} 条规则生效`
      : status.enabled ? "已开启 · 等待启用规则" : "已暂停 · 管理单键和组合键映射";
    find("#mapping-info").textContent = info;
  }

  function syncUpdates(prefs: OverviewState["updates"]) {
    state.updates = prefs;
    mode.value = prefs.mode;
    const current = state.version ? "当前版本 v" + state.version : "开发版";
    const last = prefs.lastCheck ? " · 上次检查 " + prefs.lastCheck : "";
    find("#update-status").textContent = prefs.available
      ? `${current} · 新版本 v${prefs.available} 可用`
      : current + last;
    check.textContent = prefs.available ? "查看更新" : "检查更新";
    check.classList.toggle("btn-primary", Boolean(prefs.available));
    check.classList.toggle("btn-subtle", !prefs.available);
  }

  function syncLogin(enabled: boolean) {
    state.openAtLogin = enabled;
    login.checked = enabled;
    silent.checked = state.silentAtLogin;
    find(".silent-login").hidden = !enabled;
    find("#login-description").textContent = enabled && state.silentAtLogin
      ? "登录后仅驻留托盘，仍可使用快捷键"
      : "登录 Windows 后自动打开 WinKit";
  }

  function syncSettings() {
    syncChrome(state);
    syncUpdates(state.updates);
    syncKeymap(state.keymapStatus);
    syncLogin(state.openAtLogin);
    shortcut.value = state.paletteShortcut;
    const captureKey = state.captureShortcut;
    find("#edit-capture-key span").textContent = captureKey;
    find("#retry-capture-key").hidden = state.captureShortcutActive;
    const status = find("#capture-key-state");
    status.textContent = state.captureShortcutActive ? "在任意窗口开始截图或录屏" : "快捷键被占用或不可用，请修改或释放后重试";
    status.classList.toggle("form-error", !state.captureShortcutActive);
    const warning = find("#hotkey-warning");
    warning.hidden = !state.shortcutError;
    warning.textContent = state.shortcutError ?? "";
    find("#app-total").textContent = String(state.indexedApps);
    find("#active-shortcut").innerHTML = state.activeShortcut ? keycaps(state.activeShortcut) : "快捷键未注册";
    themeButtons.forEach(btn => {
      const selected = btn.dataset.theme === state.theme;
      btn.classList.toggle("active", selected);
      btn.setAttribute("aria-pressed", String(selected));
    });
  }

  signal.addEventListener("abort", events.loginChanged.on(syncLogin), { once: true });
  const off = events.keymapChanged.on(syncKeymap);
  signal.addEventListener("abort", off, { once: true });
  signal.addEventListener("abort", events.updatesChanged.on(syncUpdates), { once: true });
  syncSettings();

  // Keep controls mounted so a settings change preserves scroll and keyboard focus.
  async function save(update: () => Promise<OverviewState>) {
    const settings = find(".setting-list");
    const focused = document.activeElement;
    settings.inert = true;
    try {
      state = await update();
    } catch (err) {
      showToast(String(err), "error");
      state = await AppService.getOverview().catch(() => state);
    } finally {
      settings.inert = false;
      if (!signal.aborted) {
        syncSettings();
        if (document.activeElement === document.body && focused instanceof HTMLElement) focused.focus({ preventScroll: true });
      }
    }
  }

  find("#edit-capture-key").onclick = () => editCaptureShortcut(state.captureShortcut, signal, async key => {
    state = await AppService.updateCaptureShortcut(key);
    if (signal.aborted) return;
    syncSettings();
    showToast("截图快捷键已设为 " + state.captureShortcut, "success");
  });
  find("#retry-capture-key").onclick = () => save(() => AppService.updateCaptureShortcut(state.captureShortcut));
  shortcut.onchange = () => save(() => AppService.updatePaletteShortcut(shortcut.value));
  silent.onchange = () => save(() => AppService.setSilentAtLogin(silent.checked));
  login.onchange = () => save(() => AppService.setOpenAtLogin(login.checked));
  check.onclick = () => void AppService.checkForUpdates().catch(err => showToast(String(err), "error"));
  mode.onchange = () => save(async () => {
    const updates = await AppService.setUpdateMode(mode.value);
    return { ...state, updates };
  });
  keymap.onchange = () => save(async () => {
    const { status } = await KeymapService.setEnabled(keymap.checked);
    return { ...state, keymapStatus: status };
  });
  themeButtons.forEach(btn => {
    btn.onclick = () => save(() => AppService.setTheme(btn.dataset.theme!));
  });
  find("#card-keymap").onclick = () => navigate("keymap");
  find("#card-uninstaller").onclick = () => navigate("uninstaller");
  find("#btn-launch-palette").onclick = () => void AppService.openPalette().catch(err => showToast(String(err), "error"));
}
