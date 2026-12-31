import { OptimizationService, type ExplorerState } from "../mygo";
import { icons } from "../components/icons";
import { escHtml, selectField, toggle } from "../components/ui";
import { showToast } from "../components/toast";

type Row = [id: string, label: string, choices?: string[]];
const files: Row[] = [
  ["launch", "默认打开位置", ["此电脑", "主页", "下载"]],
  ["extensions", "显示文件扩展名"],
  ["fullPath", "标题栏显示完整路径"],
  ["hidden", "显示隐藏文件和文件夹"],
  ["recent", "显示最近使用的文件"],
  ["frequent", "显示常用文件夹"],
];
const appearance: Row[] = [
  ["menu", "右键菜单风格", ["Win11 现代菜单", "Win10 经典菜单"]],
  ["suffix", "创建快捷方式时不加“快捷方式”"],
];
const legacyIcons: Row[] = [
  ["arrow", "隐藏快捷方式箭头"],
  ["shield", "隐藏管理员盾牌标识"],
];
const taskbar: Row[] = [
  ["search", "搜索按钮", ["隐藏", "仅搜索图标", "搜索框", "图标和标签"]],
  ["align", "任务栏对齐", ["靠左", "居中"]],
  ["combine", "合并任务栏按钮", ["始终合并", "任务栏已满时", "从不合并"]],
  ["autoHide", "自动隐藏任务栏"],
  ["taskView", "任务视图"],
  ["seconds", "系统托盘时钟显示秒数"],
];

function action(id: string, name: string, icon: string) {
  return `<button class="btn btn-sm" data-ex-action="${id}">${icon}${name}</button>`;
}

export function drawExplorer(root: HTMLElement, state: ExplorerState) {
  const options = new Map(state.options.map(o => [o.id, o]));
  const legacy = legacyIcons.filter(([id]) => options.get(id)?.value === 1);
  const search = options.get("search");
  const systemSearch = search?.taskbarSettings && !search.disabled;
  function row([id, name, choices]: Row) {
    const opt = options.get(id);
    const unavailable = !opt || opt.disabled;
    const needsAdmin = opt?.admin && !state.isAdmin;
    const index = opt?.value ?? 0;
    if (id === "search" && systemSearch) {
      return `<div class="ex-row" data-ex-option="search">
        <span>搜索按钮</span>
        <span class="ex-search-value">${choices?.[index] ?? ""}</span>
        <button id="ex-search" class="btn btn-sm" data-ex-action="taskbar" aria-label="在 Windows 任务栏设置中更改搜索按钮" title="任务栏项目 → 搜索">任务栏设置 ${icons.external}</button>
      </div>`;
    }
    const control = choices
      ? selectField("ex-" + id, name, choices.map((title, i) => `<option value="${i}" ${i === index ? "selected" : ""}>${title}</option>`).join(""))
      : toggle("ex-" + id, name, index === 1);
    return `<div class="ex-row" data-ex-option="${id}">
      <label for="ex-${id}">${name}${needsAdmin ? `<span title="需要管理员权限">${icons.shield}</span>` : ""}</label>
      ${unavailable ? `<small>${escHtml(opt?.disabled || "无法读取")}</small>` : control}
    </div>`;
  }
  function section(name: string, icon: string, rows: Row[], link = "") {
    return `<section class="ex-section">
      <h2>${icon}${name}${link}</h2>
      <div class="ex-card">${rows.map(row).join("")}</div>
    </section>`;
  }
  root.innerHTML = `<div class="ex-grid">
    <div>
      ${section("文件资源管理器", icons.folder, files, action("folders", "文件夹选项", icons.external))}
      ${section("菜单与快捷方式", icons.palette, [...appearance, ...legacy])}
    </div>
    <div>
      ${section("任务栏", icons.monitor, taskbar, systemSearch ? "" : action("taskbar", "任务栏设置", icons.external))}
      <section class="ex-section">
        <h2>${icons.grid}桌面图标</h2>
        <div class="ex-card ex-actions">
          ${action("desktop", "桌面图标设置", icons.external)}
          ${action("icons", "刷新图标缓存", icons.refresh)}
        </div>
      </section>
    </div>
  </div>`;
  for (const opt of state.options) {
    const field = root.querySelector<HTMLInputElement | HTMLSelectElement>("#ex-" + opt.id);
    if (field) field.disabled = opt.admin && !state.isAdmin;
  }
}

export async function runExplorerAction(button: HTMLButtonElement) {
  const id = button.dataset.exAction!;
  button.disabled = true;
  try {
    await OptimizationService.explorerAction(id);
    if (id === "icons") showToast("已请求刷新系统图标缓存", "success");
  } catch (err) {
    showToast(String(err).replace(/^CallError: /, ""), "error");
  } finally {
    button.disabled = false;
  }
}
