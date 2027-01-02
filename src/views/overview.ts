import { AppService, CaptureService, PopupService, events, type OverviewState, type PopupState, type Status } from "../mygo";
import { icons } from "../components/icons";
import { keycaps, pageHeading } from "../components/ui";
import { showToast } from "../components/toast";

export async function renderOverview(container: HTMLElement, signal: AbortSignal,
  navigate: (tab: string, search?: string) => void, syncChrome: (state: OverviewState) => void) {
  const link = (id:string, icon:string, title:string, detail:string, action = false) =>
    `<button class="tool-link" id="card-${id}"><span class="tool-icon">${icon}</span>
      <span><strong>${title}${action ? '<span class="key-group"></span>' : ""}</strong><span>${detail}</span></span>${action ? icons.external : icons.chevron}</button>`;
  const row = (id:string, icon:string, title:string) =>
    `<button class="home-status" id="status-${id}">${icon}${title}<span>正在读取…</span>${icons.chevron}</button>`;
  container.innerHTML = `<div class="page-scroll overview dashboard">
    ${pageHeading("概览",`<button class="btn" id="home-settings">${icons.settings}设置</button>`)}
    <h2 class="section-title">常用工具</h2>
    <div class="tool-links">
      ${link("palette",icons.search,"快速启动","快速查找并打开应用",true)}
      ${link("capture",icons.capture,"截图与录屏","框选、贴图与文字提取",true)}
      ${link("uninstaller",icons.package,"深度卸载器","卸载应用并检查残留")}
      ${link("locks",icons.lock,"文件占用","查找正在使用文件的程序")}
    </div>
    <h2 class="section-title">运行状态</h2>
    <section class="setting-list">
      ${row("keymap",icons.keyboard,"键盘映射")}
      ${row("popups",icons.shield,"弹窗拦截")}
      ${row("startup",icons.power,"开机自启动")}
      ${row("updates",icons.refresh,"应用更新")}
    </section>
  </div>`;
  const el = (q:string) => container.querySelector<HTMLElement>(q)!;
  const error = (e:unknown) => {if (!signal.aborted) showToast(String(e).replace(/^CallError: /,""),"error");};
  el("#card-palette").onclick = () => void AppService.openPalette().catch(error);
  el("#card-capture").onclick = () => void CaptureService.start().catch(error);
  el("#card-uninstaller").onclick = () => navigate("uninstaller");
  el("#card-locks").onclick = () => navigate("management","locks");
  el("#status-keymap").onclick = () => navigate("keymap");
  el("#status-popups").onclick = () => navigate("management","popups");
  el("#status-startup").onclick = el("#home-settings").onclick = () => navigate("settings");
  el("#status-updates").onclick = () => void AppService.checkForUpdates().catch(error);
  const status = (id:string,label:string,active=false) => {
    const node = el("#status-"+id+" span");
    node.textContent = label;
    node.classList.toggle("live",active);
  };
  const keymap = (s:Status) => status("keymap",s.lastError ? "请检查规则" : s.hookActive ? "运行中" : s.enabled ? "等待启用规则" : "已暂停",s.hookActive);
  const popups = (s:PopupState) => {
    const active = s.enabled && !s.error && (s.community || s.rules.some(r=>r.enabled));
    status("popups",s.error ? "监听异常" : active ? s.community ? "社区规则已启用" : "手动规则已启用" : "未启用",active);
  };
  const updates = (u:OverviewState["updates"]) => status("updates",u.available ? "可更新至 v"+u.available : "检查更新",!!u.available);
  let silent = false;
  const login = (on:boolean) => status("startup",on ? silent ? "静默启动" : "已开启" : "未开启",on);
  const off = [events.keymapChanged.on(keymap),events.popupsChanged.on(popups),events.loginChanged.on(login),events.updatesChanged.on(updates)];
  signal.addEventListener("abort",()=>off.forEach(unsubscribe=>unsubscribe()),{once:true});
  void PopupService.getState().then(popups).catch(()=>status("popups","读取失败"));
  try {
    const state = await AppService.getOverview();
    if (signal.aborted) return;
    syncChrome(state);
    silent = state.silentAtLogin;
    keymap(state.keymapStatus); login(state.openAtLogin); updates(state.updates);
    for (const [id,key] of [["palette",state.activeShortcut],["capture",state.captureShortcutActive ? state.captureShortcut : ""]] as const) {
      if (key) el(`#card-${id} .key-group`).innerHTML = keycaps(key);
      else el(`#card-${id} strong + span`).textContent = "快捷键不可用，请前往设置";
    }
  } catch(e) {
    for (const id of ["keymap","startup","updates"]) status(id,"读取失败");
    error(e);
  }
}
