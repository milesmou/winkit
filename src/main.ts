import { CaptureService, AppService, events, type OverviewState } from "./mygo";
import { icons } from "./components/icons";
import { showToast } from "./components/toast";
import { mountPalette } from "./views/palette";
import { renderOverview } from "./views/overview";

const appEl = document.querySelector<HTMLDivElement>("#app")!;
const mode = new URLSearchParams(location.search).get("mode");
if (mode === "pin") {
  void import("./views/pin").then(m => m.mountPin(appEl));
} else if (mode === "popup-picker") {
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
          <span>WinKit</span>
          <button id="fold-nav" aria-label="折叠侧栏" title="折叠侧栏">${icons.rail}</button>
        </div>
        <nav aria-label="主导航">
          <button class="nav-item" data-tab="overview">${icons.grid}概览</button>
          <p class="nav-label">常用工具</p>
          <button class="nav-item" id="tb-open-palette">${icons.search}快速启动${icons.external}</button>
          <button class="nav-item" id="tb-capture">${icons.capture}截图与录屏${icons.external}</button>
          <button class="nav-item" data-tab="keymap">${icons.keyboard}键盘管理器<span id="nav-km-badge" class="status-dot" title="键盘映射已开启" hidden></span></button>
          <p class="nav-label">系统工具</p>
          <button class="nav-item" data-tab="uninstaller">${icons.package}深度卸载器</button>
          <button class="nav-item" data-tab="management">${icons.monitor}系统管理</button>
          <button class="nav-item" data-tab="optimization">${icons.sliders}优化设置</button>
        </nav>
        <button class="nav-item" data-tab="settings">${icons.settings}设置</button>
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
  const shell = root.querySelector(".shell")!;
  const fold = root.querySelector<HTMLButtonElement>("#fold-nav")!;
  const setRail = (compact: boolean) => {
    shell.classList.toggle("compact",compact);
    fold.title = compact ? "展开侧栏" : "折叠侧栏";
    fold.setAttribute("aria-label",fold.title);
    fold.setAttribute("aria-expanded",String(!compact));
  };
  setRail(localStorage.getItem("compactRail") === "1");
  fold.onclick = () => {
    const compact = !shell.classList.contains("compact");
    setRail(compact);
    localStorage.setItem("compactRail",compact ? "1" : "0");
  };
  root.querySelectorAll<HTMLButtonElement>(".nav-item").forEach(b => b.title = b.textContent!.trim());
  const launcher = root.querySelector<HTMLButtonElement>("#tb-open-palette")!;
  const version = root.querySelector<HTMLButtonElement>("#version")!;
  let page = new AbortController();

  function syncUpdateBadge({ available }: OverviewState["updates"]) {
    version.title = available ? `查看 WinKit v${available} 更新` : "检查更新";
    version.classList.toggle("has-update", Boolean(available));
  }

  let noticeShown = false;
  function syncChrome(state: OverviewState) {
    if (state.configNotice && !noticeShown) {
      noticeShown = true;
      showToast(state.configNotice, "info", 9000);
    }
    root.querySelector<HTMLButtonElement>("#tb-capture")!.title = state.captureShortcutActive
      ? "截图与录屏 · " + state.captureShortcut : "请在设置中更换截图快捷键";
    launcher.title = "快速启动 · " + (state.activeShortcut || "快捷键未注册");
    version.textContent = state.version ? "v" + state.version : "开发版";
    syncUpdateBadge(state.updates);
    kmBadge.hidden = !state.keymapStatus.enabled;
  }

  function switchTab(tab: string, search = "") {
    const active = tab === "settings" || tab === "keymap" || tab === "uninstaller" || tab === "management" || tab === "optimization" ? tab : "overview";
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
    if (active === "overview") return void renderOverview(content, page.signal, switchTab, syncChrome);
    const { signal } = page;
    next.innerHTML = '<div class="empty-state" role="status">正在加载…</div>';
    async function load() {
      if (active === "settings") {
        const m=await import("./views/settings");
        if (!signal.aborted) await m.renderSettings(next,signal,syncChrome,switchTab);
      } else if (active === "keymap") {
        const m=await import("./views/keymap");
        if (!signal.aborted) await m.renderKeymap(next,signal);
      } else if (active === "management") {
        const m=await import("./views/management");
        if (!signal.aborted) m.renderManagement(next,signal,search);
      } else if (active === "optimization") {
        const m=await import("./views/optimization");
        if (!signal.aborted) await m.renderOptimization(next,signal);
      } else {
        const m=await import("./views/uninstaller");
        if (!signal.aborted) await m.renderUninstaller(next,signal,search);
      }
    }
    void load().catch(err=>{
      if (!signal.aborted) {
        next.innerHTML = '<div class="empty-state"><button class="btn">加载失败，点击重试</button></div>';
        next.querySelector("button")!.onclick = () => switchTab(active,search);
        showToast(String(err),"error");
      }
    });
  }

  navItems.forEach(btn => btn.addEventListener("click", () => switchTab(btn.dataset.tab!)));
  root.querySelector<HTMLButtonElement>("#tb-capture")!.onclick = () => void CaptureService.start().catch(err => showToast(String(err), "error"));
  launcher.onclick = () => void AppService.openPalette().catch(err => showToast(String(err), "error"));
  version.onclick = () => void AppService.checkForUpdates().catch(err => showToast(String(err), "error"));
  events.updatesChanged.on(syncUpdateBadge);
  events.navTab.on(({ tab, search }) => switchTab(tab, search));
  events.keymapChanged.on(status => { kmBadge.hidden = !status.enabled; });
  const params = new URLSearchParams(location.search);
  const initial = params.get("tab");
  if (initial && initial !== "overview") {
    switchTab(initial, params.get("search") ?? "");
    // Settings already updates the shell from its own overview request.
    if (initial !== "settings") {
      void AppService.getOverview().then(syncChrome).catch(err => showToast(String(err), "error"));
    }
  } else {
    switchTab("overview");
  }
}
