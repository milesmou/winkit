import { PopupService, type PopupState, AppService, KeymapService, events, type OverviewState, type Status } from "../mygo";
import { editCaptureShortcut } from "./captureShortcut";
import { icons } from "../components/icons";
import { showToast } from "../components/toast";
import { escHtml, pageHeading, selectField, toggle } from "../components/ui";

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

export async function renderSettings(
  container: HTMLElement,
  signal: AbortSignal,
  syncChrome: (state: OverviewState) => void,
  navigate: (tab:string,search?:string) => void,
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
  const shortcutSelect = `<button id="edit-palette-key" class="btn" aria-label="修改快速启动快捷键" title="修改快速启动快捷键"><span></span>${icons.edit}</button>`;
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
      ${pageHeading("设置",permission)}
      <h2 class="section-title">常规</h2>
      <div class="setting-list">
        ${setting(icons.palette, "外观主题", "选择 WinKit 的显示模式", appearance)}
        ${setting(icons.power, "开机自启动", '<span id="login-description"></span>', `
          <label class="silent-login" hidden><input id="chk-silent-login" type="checkbox">静默启动</label>
          ${toggle("chk-login", "开机自启动", false)}`)}
        ${setting(icons.keyboard, "全局键盘映射", "应用已启用的单键和组合键规则", toggle("chk-keymap", "全局键盘映射", false))}
      </div>
      <h2 class="section-title">快捷键</h2>
      <div class="setting-list">
        ${setting(icons.command, "快速启动快捷键", "在任意窗口按下快捷键即可搜索应用", shortcutSelect)}
        <div class="infobar infobar-warning" id="hotkey-warning" role="status" hidden></div>
        ${setting(icons.capture, "截图快捷键", '<span id="capture-key-state" role="status"></span>', captureControl)}
      </div>
      <h2 class="section-title">配置与备份</h2>
      ${state.configNotice ? `<div role="status" class="infobar infobar-warning">${escHtml(state.configNotice)}</div>` : ""}
      <div class="setting-list">
        ${setting(icons.folder,"配置与注册表备份","打开本机数据目录",`<button class="btn" id="btn-open-datadir">打开目录 ${icons.external}</button>`)}
        ${setting(icons.search,"最近使用的应用","清除「快速启动」中的最近记录，保留固定应用",`<button class="btn" id="clear-recent">清除记录</button>`)}
      </div>
      <h2 class="section-title">关于与更新</h2>
      <div class="setting-list">
        ${setting(icons.refresh, "WinKit 更新", '<span id="update-status" role="status"></span>', updateControl)}
        ${setting(icons.shield, "弹窗社区规则", '<span id="feed-status" role="status"></span>', '<button id="feed-settings" class="btn">管理规则</button>')}
        ${setting(icons.globe, "离线翻译引擎和模型", '<span id="model-status" role="status"></span>', '<button id="model-action" class="btn" disabled>正在检查</button>')}
      </div>
    </div>`;

  const find = <T extends HTMLElement = HTMLElement>(selector: string) => container.querySelector<T>(selector)!;
  function feedStatus(s:PopupState) {
    find("#feed-status").textContent = !s.community ? "未启用" : !s.enabled ? "已暂停" : s.checking ? "正在检查更新" :
      s.updateError || (s.checked ? "上次检查 " + s.checked : "使用内置规则");
  }
  find("#feed-settings").onclick = () => navigate("management","popups");
  void PopupService.getState().then(feedStatus).catch(()=>find("#feed-status").textContent="暂时无法读取");
  signal.addEventListener("abort",events.popupsChanged.on(feedStatus),{once:true});

  const model = find<HTMLButtonElement>("#model-action");
  let timer = 0;
  let request = 0;
  async function syncModel(action="status") {
    clearTimeout(timer);
    const job = ++request;
    if (action!=="status") model.disabled=true;
    try {
      const p=await AppService.modelDownload(action);
      if(signal.aborted || job!==request) return;
      const active = p.state==="checking" || p.state==="downloading";
      const cached = p.state==="cached";
      const amount = Math.round(p.done/1e6)+" / "+Math.round(p.total/1e6)+" MB";
      const detail = cached ? "已缓存 · 使用时校验" : p.error || (p.state==="checking" ? "正在校验…" : p.state==="idle" ?
        "约 "+Math.round(p.total/1e6)+" MB · 首次翻译时自动下载" : (p.source || "已暂停")+" · "+amount);
      find("#model-status").textContent = detail;
      model.textContent=cached ? "已缓存" : active ? "暂停" : p.error ? "重试" : p.state==="partial" ? "继续下载" : "提前下载";
      model.disabled=cached;
      model.onclick = () => void syncModel(active ? "pause" : "start");
      if(active && !document.hidden) timer=window.setTimeout(()=>void syncModel(),800);
    } catch {
      model.disabled=false;
      model.textContent="重试";
      model.onclick=()=>void syncModel();
      find("#model-status").textContent="无法读取下载状态";
    }
  }
  void syncModel();
  signal.addEventListener("abort",()=>clearTimeout(timer),{once:true});
  document.addEventListener("visibilitychange",()=>{
    if (document.hidden) clearTimeout(timer);
    else void syncModel();
  },{signal});
  const shortcut = find<HTMLButtonElement>("#edit-palette-key");
  const login = find<HTMLInputElement>("#chk-login");
  const silent = find<HTMLInputElement>("#chk-silent-login");
  const keymap = find<HTMLInputElement>("#chk-keymap");
  const mode = find<HTMLSelectElement>("#update-mode");
  const check = find<HTMLButtonElement>("#check-updates");
  const themeButtons = container.querySelectorAll<HTMLButtonElement>("[data-theme]");

  function syncKeymap(status: Status) {
    state.keymapStatus = status;
    keymap.checked = status.enabled;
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
    shortcut.querySelector("span")!.textContent = state.paletteShortcut;
    const captureKey = state.captureShortcut;
    find("#edit-capture-key span").textContent = captureKey;
    find("#retry-capture-key").hidden = state.captureShortcutActive;
    const status = find("#capture-key-state");
    status.textContent = state.captureShortcutActive ? "在任意窗口开始截图或录屏" : "快捷键被占用或不可用，请修改或释放后重试";
    status.classList.toggle("form-error", !state.captureShortcutActive);
    const warning = find("#hotkey-warning");
    warning.hidden = !state.shortcutError;
    warning.textContent = state.shortcutError ?? "";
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
    const settings = find(".overview");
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
  shortcut.onclick = () => editCaptureShortcut(state.paletteShortcut,signal,async key => {
    state = await AppService.updatePaletteShortcut(key);
    if (!signal.aborted) { syncSettings(); showToast("快速启动快捷键已更新","success"); }
  }, "快速启动快捷键","Alt+Space");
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
  find("#btn-open-datadir").onclick = () => void AppService.openDataDir().catch(err => showToast(String(err),"error"));
  find("#clear-recent").onclick = () => void AppService.clearRecentApps().then(() => showToast("已清除最近使用记录","success")).catch(err => showToast(String(err),"error"));
}
