import { OptimizationService, type ExplorerState } from "../mygo";
import { icons } from "../components/icons";
import { escHtml, selectField, toggle } from "../components/ui";
import { showToast } from "../components/toast";

type Row = [id: string, label: string, choices?: string[]];
const files: Row[] = [
  ["launch", "打开资源管理器时显示", ["此电脑", "主页", "下载"]],
  ["extensions", "显示文件扩展名"],
  ["fullPath", "在标题栏显示完整路径"],
  ["hidden", "显示隐藏的文件、文件夹和驱动器"],
  ["protect", "隐藏受保护的系统文件（推荐）"],
  ["iconsOnly", "只显示图标，不显示缩略图"],
  ["emptyDrives", "显示空驱动器"],
  ["recent", "显示最近使用的文件"],
  ["frequent", "显示常用文件夹"],
  ["cloud", "显示来自 Office.com 的文件"],
];
const appearance: Row[] = [
  ["menu", "右键菜单风格", ["Win11 现代菜单", "Win10 经典菜单"]],
  ["arrow", "移除快捷方式小箭头"],
  ["suffix", "创建快捷方式时不加“快捷方式”"],
  ["shield", "移除程序图标上的盾牌标识"],
  ["oneDrive", "禁止使用 OneDrive"],
];
const taskbar: Row[] = [
  ["search", "搜索按钮", ["隐藏", "仅搜索图标", "搜索框", "图标和标签"]],
  ["align", "任务栏对齐", ["靠左", "居中"]],
  ["combine", "合并任务栏按钮", ["始终合并", "任务栏已满时", "从不合并"]],
  ["autoHide", "自动隐藏任务栏"],
  ["taskView", "任务视图"],
  ["seconds", "系统托盘时钟显示秒数"],
];

type Shortcut = [string, string, string];
const shortcuts: Shortcut[] = [
  ["settings", "系统设置", icons.settings], ["control", "控制面板", icons.sliders],
  ["programs", "程序和功能", icons.package], ["computer", "计算机管理", icons.monitor],
  ["network", "网络连接", icons.globe], ["power", "电源选项", icons.power],
  ["devices", "设备管理器", icons.app], ["osk", "屏幕键盘", icons.keyboard],
  ["disks", "磁盘管理", icons.database], ["allTasks", "上帝模式", icons.grid],
];
const tools: Shortcut[] = [
  ["performance", "性能选项", icons.activity], ["desktop", "桌面图标设置", icons.monitor],
  ["icons", "刷新图标缓存", icons.refresh], ["empty", "清空回收站", icons.trash],
];

function action(id: string, name: string, icon: string) {
  return `<button class="btn btn-sm" data-ex-action="${id}">${icon}${name}</button>`;
}

export function drawExplorer(root: HTMLElement, state: ExplorerState) {
  const options = new Map(state.options.map(o => [o.id, o]));
  function row([id, name, choices]: Row) {
    const opt = options.get(id);
    const unavailable = !opt || opt.disabled;
    const needsAdmin = opt?.admin && !state.isAdmin;
    const index = opt?.value ?? 0;
    if (opt?.taskbarSettings && !unavailable) {
      return `<div class="ex-row" data-ex-option="search">
        <span>搜索按钮</span>
        <span class="ex-search-value">${choices?.[index] ?? ""}</span>
        <button id="ex-search" class="btn btn-sm" data-ex-action="taskbar" aria-label="在 Windows 任务栏设置中更改搜索按钮" title="任务栏项目 → 搜索">去设置 ${icons.external}</button>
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
  function buttons(title: string, icon: string, actions: Shortcut[]) {
    return `<section class="ex-section">
      <h2>${icon}${title}</h2>
      <div class="ex-links">${actions.map(item => action(...item)).join("")}</div>
    </section>`;
  }
  root.innerHTML = `<div class="ex-grid">
    <div>
      ${section("文件资源管理器", icons.folder, files, action("folders", "文件夹选项", icons.external))}
      ${section("外观与快捷方式", icons.palette, appearance)}
    </div>
    <div>
      ${section("任务栏", icons.monitor, taskbar, action("taskbar", "任务栏设置", icons.external))}
      ${buttons("快速打开", icons.zap, shortcuts)}
      ${buttons("常用操作", icons.command, tools)}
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

export function explorerWarning(id: string, index: number) {
  if (id === "protect" && !index) return "受保护的系统文件将可见，移动或删除这些文件可能导致 Windows 无法正常运行。";
  if (id === "oneDrive" && index) return "此设置影响本机所有账户。请先确认云端文件已完成同步，禁用后可能无法访问仅联机的文件。";
  if (id === "shield" && index) return "隐藏盾牌会让需要管理员权限的程序更难辨认。此选项只改变图标，提权提示保持不变。";
  return "";
}
