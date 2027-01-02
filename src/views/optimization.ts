import { OptimizationService, type Setting, type State, type ExplorerState } from "../mygo";
import { drawTools, toolAction } from "./defaultTools";
import { drawExplorer, runExplorerAction } from "./explorer";
import { icons } from "../components/icons";
import { confirmAction, escHtml, pageHeading, toggle } from "../components/ui";
import { showToast } from "../components/toast";

const groups = [
  { title: "桌面与隐私", rows: [
    { id: "highlights", icon: icons.search, name: "搜索热点", description: "允许 Windows 搜索框显示热点内容和每日推荐。" },
    { id: "widgets", icon: icons.grid, name: "小组件", description: "允许从任务栏或通过 Win + W 打开小组件面板。" },
    { id: "ceip", icon: icons.activity, name: "微软客户体验改善计划", description: "参与 CEIP，向微软发送使用情况数据。" },
  ] },
  { title: "更新与安全", rows: [
    { id: "updates", icon: icons.refresh, name: "Windows 自动更新", description: "关闭后尝试暂停更新至 2042 年 1 月 1 日，开启后恢复。" },
    { id: "smart", icon: icons.shield, name: "智能应用控制", description: "在 Windows 安全中心的“应用和浏览器控制”中切换。" },
    { id: "uac", icon: icons.lock, name: "UAC 提权弹窗", description: "控制管理员提权时是否弹出提示，保留 UAC 功能。" },
  ] },
];

const labels: Record<string, string> = { on: "已开启", off: "已关闭", evaluation: "评估中", unknown: "未知", unsupported: "不支持", unavailable: "不可用", missing: "未安装", restricted: "策略限制" };

function confirmChange(id: string, name: string, enabled: boolean, signal: AbortSignal) {
  let message = "";
  if (id === "updates" && !enabled) message = "将尝试暂停更新至 2042 年 1 月 1 日，期间可能错过安全补丁。该日期超出 Windows 常规暂停期限，系统可能提前恢复更新。";
  if (id === "ceip" && enabled) message = "参与后，支持该计划的微软产品可以向微软发送使用情况数据。";
  if (id === "uac" && !enabled) message = "关闭后，本机管理员账户下的应用可直接获得提升的权限，无需确认。这会降低安全性。标准用户的提示不变。";
  if (!message) return true;

  const verb = id === "updates" && !enabled ? "暂停" : enabled ? "开启" : "关闭";
  return confirmAction(signal,`确定${verb}${name}？`,message,"确认"+verb,!enabled);
}

export async function renderOptimization(container: HTMLElement, signal: AbortSignal) {
  container.innerHTML = `<div class="page-scroll optimization-page">
    ${pageHeading("优化设置", `
      <button class="btn" id="opt-refresh">${icons.refresh}刷新</button>`, "正在读取系统设置…")}
    <div class="opt-tabs">
      <div class="segmented" role="group" aria-label="设置分类">
        <button class="seg-btn active" data-opt-page="system" aria-pressed="true">${icons.sliders}系统设置</button>
        <button class="seg-btn" data-opt-page="explorer" aria-pressed="false">${icons.folder}Explorer 设置</button>
        <button class="seg-btn" data-opt-page="tools" aria-pressed="false">${icons.app}默认工具</button>
      </div>
      <button class="btn btn-sm" data-ex-action="restart" hidden>${icons.refresh}重启资源管理器</button>
    </div>
    <div id="opt-groups"></div>
  </div>`;
  const refresh = container.querySelector<HTMLButtonElement>("#opt-refresh")!;
  const description = container.querySelector(".page-subtitle")!;
  const content = container.querySelector<HTMLElement>("#opt-groups")!;
  const tabs = container.querySelectorAll<HTMLButtonElement>("[data-opt-page]");
  const restart = container.querySelector<HTMLButtonElement>('[data-ex-action="restart"]')!;
  let page = "system";
  let explorerState: ExplorerState | undefined;
  let busy = false;
  let widgetDenied = false;

  function draw(state: State) {
    description.textContent = state.isAdmin
      ? "更改对本机所有用户生效，部分设置需重新登录后生效。"
      : "更改系统设置时会请求管理员授权，无需重启 WinKit。";
    const byId = new Map(state.items.map(item => [item.id, item]));
    content.innerHTML = groups.map(group => `
      <h2 class="section-title">${group.title}</h2>
      <div class="setting-list">${group.rows.map(row => {
        const item: Setting = byId.get(row.id) ?? { id: row.id, mode: "unknown" };
        const available = item.mode === "on" || item.mode === "off";
        const control = row.id === "smart" && item.mode !== "unsupported"
          ? `<button id="opt-smart" class="btn btn-sm">去设置 ${icons.external}</button>`
          : available ? toggle("opt-" + row.id, row.name, item.mode === "on") : "";
        return `<div class="setting-row" data-setting="${row.id}">
          <span class="opt-icon">${row.icon}</span>
          <div class="setting-label"><strong>${row.name}</strong><p>${escHtml(item.detail || row.description)}</p></div>
          ${row.id === "widgets" && item.mode === "missing" ? `<button id="opt-store" class="btn btn-sm">去安装 ${icons.external}</button>` : ""}
          ${row.id === "widgets" && (widgetDenied || item.policyBlocked || item.mode === "restricted") ? `<button id="opt-policy" class="btn btn-sm">组策略 ${icons.external}</button>` : ""}
          ${row.id === "updates" ? `<button id="opt-windowsupdate" class="btn btn-sm">查看更新 ${icons.external}</button>` : ""}
          <span class="opt-status" data-mode="${item.mode}">${labels[item.mode] ?? "未知"}</span>
          ${item.canRestore && available ? `<button class="btn btn-sm restore-original" data-restore="${row.id}" title="还原首次修改前的值">还原</button>` : ""}
          ${control}
        </div>`;
      }).join("")}</div>`).join("");
    content.querySelectorAll<HTMLInputElement>("input").forEach(input => {
      input.onchange = async () => {
        const id = input.id.slice(4);
        const enabled = input.checked;
        input.checked = !enabled;
        if (busy) return;
        const name = input.getAttribute("aria-label")!;
        busy = true;
        try {
          if (!await confirmChange(id, name, enabled, signal) || signal.aborted) return;
          content.inert = true;
          const status = input.closest(".setting-row")!.querySelector<HTMLElement>(".opt-status")!;
          const previous = status.textContent;
          status.textContent = state.isAdmin ? "正在应用…" : "等待授权…";
          const next = await OptimizationService.setEnabled(id, enabled).finally(() => { status.textContent = previous; });
          if (signal.aborted) return;
          if (id === "widgets") widgetDenied = false;
          draw(next);
          const actual = next.items.find(item => item.id === id);
          if (actual?.mode !== (enabled ? "on" : "off")) {
            showToast(actual?.detail || "设置未生效，请刷新后检查", "error");
          } else {
            const message = id === "updates" ? (enabled ? "已清除更新暂停日期" : "已保存暂停日期，请在 Windows 更新中核对") : name + (enabled ? "已开启" : "已关闭");
            showToast(message, "success");
          }
        } catch (err) {
          if (signal.aborted) return;
          if (id === "widgets" && String(err).includes("组策略")) {
            widgetDenied = true;
            draw(state);
          }
          showToast(String(err).replace(/^CallError: /, ""), "error");
        } finally {
          busy = false;
          content.inert = false;
          content.querySelector<HTMLInputElement>("#opt-" + id)?.focus({ preventScroll: true });
        }
      };
    });
    content.querySelector("#opt-store")?.addEventListener("click", () => void OptimizationService.openWidgetStore().catch(err => showToast(String(err), "error")));
    content.querySelector("#opt-policy")?.addEventListener("click", () => {
      showToast("计算机配置 → 管理模板 → Windows 组件 → 小组件。检查“允许小组件”是否已启用，以及“禁用小组件板”是否已禁用。", "info", 8500);
      void OptimizationService.openWidgetPolicy().catch(err => showToast(String(err), "error"));
    });
    content.querySelector("#opt-windowsupdate")?.addEventListener("click", () => void OptimizationService.openUpdates().catch(err => showToast(String(err), "error")));
    const smart = content.querySelector<HTMLButtonElement>("#opt-smart");
    if (smart) smart.onclick = () => void OptimizationService.openSmartAppControl().catch(err => showToast(String(err), "error"));
  }

  function renderDesktop(state: ExplorerState) {
    explorerState = state;
    const needsAdmin = !state.isAdmin && state.options.some(o => o.admin && !o.disabled);
    description.textContent = needsAdmin
      ? "恢复带盾牌的旧版图标设置时会请求管理员授权。"
      : "更改自动保存，部分设置需重启资源管理器后生效。";
    drawExplorer(content, state);
  }

  content.addEventListener("change", async event => {
    const field = event.target;
    if (!(field instanceof HTMLInputElement || field instanceof HTMLSelectElement) || !field.id.startsWith("ex-")) return;
    const id = field.id.slice(3);
    const current = explorerState?.options.find(opt => opt.id === id);
    if (!current) return;
    const next = field instanceof HTMLInputElement ? Number(field.checked) : Number(field.value);
    if (field instanceof HTMLInputElement) field.checked = current.value === 1;
    else field.value = String(current.value);
    if (busy || next === current.value) return;
    busy = true;
    try {
      content.inert = true;
      const state = await OptimizationService.setExplorer(id, next);
      if (signal.aborted) return;
      renderDesktop(state);
      const actual = state.options.find(o => o.id === id);
      if (!actual && current.admin && (id === "arrow" || id === "shield")) {
        showToast("已恢复默认图标标识，重启资源管理器后生效。", "success");
      } else if (actual?.taskbarSettings) {
        showToast("请在“任务栏项目 → 搜索”中选择显示方式，返回后自动刷新。", "info", 5000);
      } else if (actual?.value !== next) {
        showToast("设置未生效，请检查系统策略", "error");
      }
    } catch (err) {
      if (!signal.aborted) showToast(String(err).replace(/^CallError: /, ""), "error");
    } finally {
      busy = false;
      content.inert = false;
      content.querySelector<HTMLElement>("#ex-" + id)?.focus({ preventScroll: true });
    }
  });
  container.addEventListener("click", async event => {
    const tool = (event.target as HTMLElement).closest<HTMLButtonElement>("[data-tool-action]");
    if (tool && page === "tools" && !busy) {
      busy = refresh.disabled = content.inert = true;
      try {
        await toolAction(tool, signal);
      } catch (err) {
        if (!signal.aborted) showToast(String(err).replace(/^CallError: /,""), "error");
      } finally {
        busy = refresh.disabled = content.inert = false;
      }
      if (!signal.aborted && !["download", "guide", "settings"].includes(tool.dataset.toolAction!)) await load();
      return;
    }
    const undo = (event.target as HTMLElement).closest<HTMLButtonElement>("[data-restore]");
    if (undo && !busy) {
      const name = undo.closest(".setting-row,.ex-row")?.querySelector("label,strong")?.textContent || "设置";
      const id = undo.dataset.restore!;
      const warning = id === "uac" ? "原值可能允许管理员应用静默提权。" : id === "updates" ? "原值可能包含暂停更新日期。" : "";
      busy = true;
      try {
        if (!await confirmAction(signal,`还原“${name}”？`,warning+"将恢复首次修改前的值，覆盖此后在其他位置做的更改。","确认还原",!!warning)) return;
        content.inert = true;
        await OptimizationService.restore(id);
        if (!signal.aborted) showToast(page==="explorer" ? "已还原，部分设置需重启资源管理器" : "已还原原始设置","success");
      } catch(e) { if (!signal.aborted) showToast(String(e),"error"); }
      finally { content.inert = busy = false; }
      if (!signal.aborted) await load();
      return;
    }
    const button = (event.target as HTMLElement).closest<HTMLButtonElement>("[data-ex-action]");
    if (button && !busy && !button.disabled) void runExplorerAction(button);
  });
  tabs.forEach(btn => btn.onclick = () => {
    if (busy || page === btn.dataset.optPage) return;
    page = btn.dataset.optPage!;
    restart.hidden = page !== "explorer";
    container.querySelector(".page-scroll")!.scrollTop = 0;
    tabs.forEach(tab => {
      tab.classList.toggle("active", tab === btn);
      tab.setAttribute("aria-pressed", String(tab === btn));
    });
    content.replaceChildren();
    void load();
  });

  async function load() {
    if (busy) return;
    busy = refresh.disabled = true;
    try {
      if (page === "tools") {
        description.textContent = "设置文本文件与压缩包的打开方式，管理右键菜单和快速启动。";
        if (!content.childElementCount) content.innerHTML = '<div class="empty-state" role="status">正在检测默认工具…</div>';
        const tools = await OptimizationService.defaultTools();
        if (!signal.aborted) drawTools(content, tools);
      } else if (page === "explorer") {
        const state = await OptimizationService.getExplorer();
        if (!signal.aborted) renderDesktop(state);
      } else {
        const state = await OptimizationService.getState();
        if (!signal.aborted) draw(state);
      }
    } catch (err) {
      if (signal.aborted) return;
      description.textContent = "读取系统设置失败，请刷新重试。";
      content.replaceChildren();
      showToast(String(err), "error");
    } finally {
      busy = refresh.disabled = false;
    }
  }

  refresh.onclick = load;
  window.addEventListener("focus", load, { signal });
  if (new URLSearchParams(location.search).get("section") === "explorer") {
    tabs[1]!.click();
  } else {
    await load();
  }
}
