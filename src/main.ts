import { CaptureService, AppService, events, type OverviewState } from "./mygo";
import { icons } from "./components/icons";
import { showToast } from "./components/toast";
import { mountPalette } from "./views/palette";
import { renderOverview } from "./views/overview";
import { renderKeymap } from "./views/keymap";
import { renderManagement } from "./views/management";
import { renderOptimization } from "./views/optimization";
import { renderUninstaller } from "./views/uninstaller";

const appEl = document.querySelector<HTMLDivElement>("#app")!;
const mode = new URLSearchParams(location.search).get("mode");
if (mode === "popup-picker") {
  void import("./views/popupPicker").then(m => m.mountPicker(appEl));
} else if (mode === "capture") {
  void import("./views/capture").then(m => m.mountCapture(appEl));
} else if (mode === "palette") {
  mountPalette(appEl);
} else {
  mountMainShell(appEl);
}

function mountMainShell(root: HTMLElement) {
  root.innerHTML = `
    <div class="shell">
      <div class="titlebar"></div>
      <aside class="nav-rail">
        <div class="brand">
          <svg viewBox="0 0 32 32" aria-hidden="true"><path d="M7 10l4.5 13 4.5-8 4.5 8L25 10" stroke="white" stroke-width="3.4" stroke-linecap="round" stroke-linejoin="round" fill="none"/></svg>
          WinKit
        </div>
        <nav aria-label="主导航">
          <button class="nav-item" data-tab="overview">${icons.grid}概览</button>
          <p class="nav-label">工具</p>
          <button class="nav-item" id="tb-open-palette">${icons.terminalBox}命令面板${icons.external}</button>
          <button class="nav-item" id="tb-capture">${icons.capture}截图与录屏${icons.external}</button>
          <button class="nav-item" data-tab="keymap">${icons.keyboard}键盘管理器<span id="nav-km-badge" class="status-dot" title="键盘映射已开启" hidden></span></button>
          <button class="nav-item" data-tab="uninstaller">${icons.package}深度卸载器</button>
          <button class="nav-item" data-tab="management">${icons.settings}系统管理</button>
          <button class="nav-item" data-tab="optimization">${icons.sliders}优化设置</button>
        </nav>
        <button class="nav-item" id="btn-open-datadir">${icons.folder}配置与备份</button>
        <footer class="nav-footer">
          <span class="status-dot"></span>托盘运行中
          <button id="version" title="检查更新" aria-label="检查 WinKit 更新"></button>
        </footer>
      </aside>
      <main class="content-pane"></main>
    </div>`;

  let content = root.querySelector("main")!;
  const navItems = root.querySelectorAll<HTMLButtonElement>("[data-tab]");
  const kmBadge = root.querySelector<HTMLElement>("#nav-km-badge")!;
  const folder = root.querySelector<HTMLButtonElement>("#btn-open-datadir")!;
  const launcher = root.querySelector<HTMLButtonElement>("#tb-open-palette")!;
  const version = root.querySelector<HTMLButtonElement>("#version")!;
  let page = new AbortController();

  function syncUpdateBadge({ available }: OverviewState["updates"]) {
    version.title = available ? `查看 WinKit v${available} 更新` : "检查更新";
    version.classList.toggle("has-update", Boolean(available));
  }

  function syncChrome(state: OverviewState) {
    root.querySelector<HTMLButtonElement>("#tb-capture")!.title = state.captureShortcutActive
      ? state.captureShortcut : "可在概览中设置截图快捷键";
    launcher.title = state.activeShortcut || "快捷键未注册";
    folder.title = "打开配置与注册表备份目录\n" + state.dataDir;
    version.textContent = state.version ? "v" + state.version : "开发版";
    syncUpdateBadge(state.updates);
    kmBadge.hidden = !state.keymapStatus.enabled;
  }

  function switchTab(tab: string, search = "") {
    const active = tab === "keymap" || tab === "uninstaller" || tab === "management" || tab === "optimization" ? tab : "overview";
    navItems.forEach(btn => {
      if (btn.dataset.tab === active) btn.setAttribute("aria-current", "page");
      else btn.removeAttribute("aria-current");
    });
    page.abort();
    page = new AbortController();
    // Isolate late service responses from the next page.
    const next = document.createElement("main");
    next.className = "content-pane";
    content.replaceWith(next);
    content = next;
    if (active === "overview") void renderOverview(content, page.signal, switchTab, syncChrome);
    if (active === "keymap") void renderKeymap(content, page.signal);
    if (active === "management") renderManagement(content, page.signal, search);
    if (active === "optimization") void renderOptimization(content, page.signal);
    if (active === "uninstaller") void renderUninstaller(content, page.signal, search);
  }

  navItems.forEach(btn => btn.addEventListener("click", () => switchTab(btn.dataset.tab!)));
  root.querySelector<HTMLButtonElement>("#tb-capture")!.onclick = () => void CaptureService.start().catch(err => showToast(String(err), "error"));
  launcher.onclick = () => void AppService.openPalette().catch(err => showToast(String(err), "error"));
  folder.onclick = () => void AppService.openDataDir().catch(err => showToast(String(err), "error"));
  version.onclick = () => void AppService.checkForUpdates().catch(err => showToast(String(err), "error"));
  events.updatesChanged.on(syncUpdateBadge);
  events.navTab.on(({ tab, search }) => switchTab(tab, search));
  events.keymapChanged.on(status => { kmBadge.hidden = !status.enabled; });
  const params = new URLSearchParams(location.search);
  const initial = params.get("tab");
  if (initial && initial !== "overview") {
    switchTab(initial, params.get("search") ?? "");
    void AppService.getOverview().then(syncChrome).catch(err => showToast(String(err), "error"));
  } else {
    switchTab("overview");
  }
}
