import { PaletteService, ManagementService as api, type Entry, type Owner } from "../mygo";
import { icons } from "../components/icons";
import { escHtml as esc, pageHeading, selectField, toggle } from "../components/ui";
import { mountPopups } from "./popups";
import { runExplorerAction } from "./explorer";
import { showToast } from "../components/toast";

const sections = {
  menu: { name: "右键菜单", icon: icons.more, hint: "按位置显示或隐藏经典右键菜单选项。同一扩展在该位置提供的命令会一起切换。" },
  startup: { name: "开机启动项", icon: icons.power, hint: "管理登录时自动运行的程序。带盾牌的更改会影响所有用户。" },
  popups: { name: "弹窗拦截", icon: icons.shield, hint: "白名单优先，其次是手动规则。所有窗口信息仅在本机匹配。" },
  locks: { name: "文件占用", icon: icons.lock, hint: "查看占用文件的应用。请求关闭前，请先保存工作。" },
};
type Section = keyof typeof sections;

export function renderManagement(container: HTMLElement, signal: AbortSignal, target: string) {
  const file = /^[a-z]:[\\/]/i.test(target) ? target : "";
  const initial = file || target === "locks" ? "locks" : target === "startup" ? "startup" : target === "popups" ? "popups" : "menu";
  container.innerHTML = `<div class="page-scroll optimization-page management-page">
    ${pageHeading("系统管理", `<button class="btn" id="manage-refresh">${icons.refresh}刷新</button>`, sections[initial].hint)}
    <div class="opt-tabs">
      <div class="segmented" role="group" aria-label="管理工具">
        ${Object.entries(sections).map(([id, tab]) =>
          `<button class="seg-btn" data-manage="${id}">${tab.icon}${tab.name}</button>`).join("")}
      </div>
      <button class="btn btn-sm" data-ex-action="restart" hidden>${icons.refresh}重启资源管理器</button>
    </div>
    <div id="manage-content"></div>
  </div>`;
  const root = container.querySelector<HTMLElement>("#manage-content")!;
  const refresh = container.querySelector<HTMLButtonElement>("#manage-refresh")!;
  const restart = container.querySelector<HTMLButtonElement>("[data-ex-action]")!;
  const buttons = container.querySelectorAll<HTMLButtonElement>("[data-manage]");
  let view: ReturnType<typeof mountManagement>;
  function open(section: Section, path = "") {
    if (view?.busy || restart.disabled) return;
    container.querySelector(".page-subtitle")!.textContent = sections[section].hint;
    container.querySelector(".page-scroll")!.scrollTop = 0;
    for (const button of buttons) {
      const active = button.dataset.manage === section;
      button.classList.toggle("active", active);
      button.setAttribute("aria-pressed", String(active));
    }
    restart.hidden = section !== "menu";
    view?.dispose();
    root.replaceChildren();
    view = section === "popups" ? mountPopups(root, signal) : mountManagement(root, section, signal, path);
    void view.refresh();
  }
  for (const button of buttons) button.onclick = () => {
    if (!button.classList.contains("active")) open(button.dataset.manage as Section);
  };
  restart.onclick = () => { if (!view.busy) void runExplorerAction(restart); };
  refresh.onclick = () => void view.refresh();
  open(initial, file);
}

function mountManagement(root: HTMLElement, page: Section, signal: AbortSignal, file: string) {
  const locks = page === "locks";
  const menu = page === "menu";
  const hint = locks ? "输入文件完整路径…" : menu ? "搜索菜单选项…" : "搜索名称、位置或路径…";
  root.innerHTML = `<form class="manage-tools">
    <div class="search-box">${icons.search}
      <input class="input" type="search" aria-label="${hint}" placeholder="${hint}" autocomplete="off" spellcheck="false">
    </div>
    ${locks ? `<button class="btn" type="button" id="pick-file">${icons.folder}选择文件</button>
      <button class="btn btn-primary" type="submit">检查占用</button>`
      : menu ? selectField("menu-location", "右键位置", '<option value="">全部位置</option>') : `<button class="btn" type="button" id="system-startup">系统启动设置 ${icons.external}</button>`}
  </form>
  <div class="ex-card manage-items" aria-live="polite"></div>
  ${locks ? `<div class="unlock-menu" hidden>
    <label for="unlock-menu">在文件右键菜单显示「WinKit 解除占用」</label>
    ${toggle("unlock-menu", "文件右键菜单显示 WinKit 解除占用", false)}
  </div>` : ""}`;
  const input = root.querySelector("input")!;
  if (locks) input.value = file;
  const rows = root.querySelector<HTMLElement>(".manage-items")!;
  const unlockRow = root.querySelector<HTMLElement>(".unlock-menu");
  const unlock = root.querySelector<HTMLInputElement>("#unlock-menu");
  const location = root.querySelector<HTMLSelectElement>("#menu-location");
  // Resolve only visible local files. Do not ask Explorer to open network
  // locations found in startup command lines.
  const iconsInView = new IntersectionObserver(entries=>{
    for(const {target,isIntersecting} of entries){
      if(!isIntersecting) continue;
      iconsInView.unobserve(target);
      const path = (target as HTMLElement).dataset.iconPath!;
      void PaletteService.getIcon(path).then(uri=>{
        if(!target.isConnected || !uri?.startsWith("data:image/")) return;
        const image = new Image();
        image.alt = "";
        image.src = uri;
        target.replaceChildren(image);
      }).catch(()=>{});
    }
  });
  const appIcon = (command:string,fallback=icons.app) => {
    const path = command.trim().match(/^"?([a-z]:[\\/].*?\.(?:exe|lnk|dll|ico))(?=["\s,]|$)/i)?.[1];
    return `<span class="manage-icon" ${path ? `data-icon-path="${esc(path)}"` : ""}>${fallback}</span>`;
  };
  function watchIcons(){
    iconsInView.disconnect();
    rows.querySelectorAll("[data-icon-path]").forEach(slot=>iconsInView.observe(slot));
  }
  signal.addEventListener("abort",()=>iconsInView.disconnect(),{once:true});
  let items: Entry[] = [];
  let path = "";
  let pending = false;

  function empty(message: string) {
    rows.innerHTML = `<div class="manage-empty">${locks ? icons.lock : icons.search}${esc(message)}</div>`;
  }
  function drawMenu(query: string) {
    if (!location) return;
    const areas = ["文件", "文件夹", "文件夹空白处", "桌面", "驱动器", "文件和文件夹", "所有文件夹",
      "快捷方式", "应用程序", "图片", "音频", "视频", "全部位置"];
    const selected = location.value;
    const available = new Set(items.map(i => i.scope));
    const order = [...new Set([...areas, ...available])].filter(area => available.has(area));
    const legacy = "全部位置";
    location.innerHTML = '<option value="">全部位置</option>' + order.filter(area => area !== legacy)
      .map(area => `<option>${esc(area)}</option>`).join("");
    if (available.has(selected)) location.value = selected;
    const priority = (i: Entry) => i.menuType === "WinKit" ? -1 : i.menuType === "系统选项" ? 0 : i.menuType === "应用命令" ? 1 : 2;
    const shared: Record<string, string[]> = {
      "文件": ["文件和文件夹"],
      "文件夹": ["文件和文件夹", "所有文件夹"],
      "桌面": ["文件夹空白处"],
    };
    const groups = order.map(area => {
      if (location.value && area !== location.value && !shared[location.value]?.includes(area)) return "";
      const list = items.filter(i => i.scope === area &&
        [i.name, i.detail, i.scope, i.menuType ?? ""].some(s => s.toLowerCase().includes(query)))
        .sort((a, b) => priority(a) - priority(b));
      if (!list.length) return "";
      const title = area === legacy ? "旧版隐藏项" : area;
      return `<section class="ex-section menu-section">
        <h2>${area === "桌面" ? icons.monitor : area.includes("文件夹") ? icons.folder : icons.more}${esc(title)}${location.value && area !== location.value ? "<small>共享选项</small>" : ""}</h2>
        <div class="ex-card">${list.map(i => `
          <div class="ex-row manage-row menu-option">
            ${appIcon(i.detail,i.menuType==="系统选项"?icons.settings:icons.app)}
            <div class="manage-info">
              <label for="item-${i.id}" title="${esc(i.detail)}">${esc(i.name)}</label>
            </div>
            <span class="manage-scope" title="${esc(i.detail)}">${esc(i.menuType ?? "应用命令")}</span>
            ${i.machine ? `<span class="manage-admin" title="更改将影响所有用户，需要管理员权限">${icons.shield}</span>` : ""}
            ${toggle("item-" + i.id, esc(title + " · " + i.name), i.enabled)}
          </div>`).join("")}</div>
        </section>`;
    });
    rows.innerHTML = groups.join("");
    watchIcons();
    if (!rows.childElementCount) empty(query ? "没有匹配的菜单选项" : "未发现可管理的菜单选项");
  }
  if (location) {
    rows.classList.remove("ex-card");
    rows.classList.add("menu-list");
    location.onchange = () => draw();
  }
  function draw() {
    const query = input.value.toLowerCase().trim();
    if (menu) return drawMenu(query);
    rows.innerHTML = items.filter(i => [i.name, i.detail, i.scope].some(s => s.toLowerCase().includes(query)))
      .map(i => `<div class="ex-row manage-row">
        ${appIcon(i.detail)}
        <div class="manage-info"><label for="item-${i.id}" title="${esc(i.name)}">${esc(i.name)}</label>
          <p title="${esc(i.detail)}">${esc(i.detail)}</p></div>
        <span class="manage-scope" title="${esc(i.scope)}">${esc(i.scope)}</span>
        <span class="manage-admin">${i.machine ? `<span title="更改将影响所有用户，需要管理员权限">${icons.shield}</span>` : ""}</span>
        ${toggle("item-" + i.id, esc(i.name), i.enabled)}
      </div>`).join("");
    watchIcons();
    if (!rows.childElementCount) empty(query ? "没有匹配的项目" : "未发现可管理的启动项");
  }
  function drawOwners(list: Owner[]) {
    rows.innerHTML = list.map(o => `<div class="ex-row manage-row">
      ${appIcon(o.image)}
      <div class="manage-info"><strong>${esc(o.name)} · PID ${o.pid}</strong>
        <p title="${esc(o.image)}">${esc(o.image)}</p></div>
      ${o.reason ? `<small>${esc(o.reason)}</small>` :
        `<button class="btn btn-sm" data-owner="${o.id}">请求关闭</button>`}
    </div>`).join("");
    watchIcons();
    if (!list.length) empty("未检测到占用此文件的应用");
  }
  const initial = "选择文件或粘贴路径，查看哪些应用正在使用它";
  async function check() {
    path = "";
    const file = input.value.trim();
    if (!file) { empty(initial); return; }
    empty("正在检查占用…");
    const list = await api.fileOwners(file);
    if (signal.aborted) return;
    path = file;
    drawOwners(list);
    return list;
  }
  async function run(job: () => Promise<void>) {
    if (pending || signal.aborted) return;
    pending = true;
    root.inert = true;
    try {
      await job();
    } catch (e) {
      if (signal.aborted) return;
      const message = String(e).replace(/^(?:CallError|Error): /, "");
      if (locks ? !path : !items.length) empty(message);
      else showToast(message, "error");
    } finally {
      pending = false;
      root.inert = false;
    }
  }
  async function syncUnlock() {
    if (!unlock || !unlockRow) return;
    try {
      const entry = await api.unlockMenu();
      if (signal.aborted) return;
      unlock.checked = entry.enabled;
      unlockRow.hidden = false;
      unlock.onchange = () => {
        const enabled = unlock.checked;
        unlock.checked = !enabled;
        void run(async () => {
          try {
            const next = await api.setItem("menu", entry.id, enabled);
            if (!signal.aborted && next.find(i => i.id === entry.id)?.enabled !== enabled) {
              throw new Error("右键菜单更改未生效");
            }
          } catch (e) {
            if (!signal.aborted) showToast(String(e).replace(/^(?:CallError|Error): /, ""), "error");
          } finally {
            if (!signal.aborted) await syncUnlock();
          }
        });
      };
    } catch {
      unlockRow.hidden = true;
    }
  }
  input.oninput = () => {
    if (!locks) draw();
    else { path = ""; empty(initial); }
  };
  root.querySelector("form")!.onsubmit = e => {
    e.preventDefault();
    if (locks) void run(async () => { await check(); });
  };
  root.querySelector("#system-startup")?.addEventListener("click", () => void run(() => api.openStartupSettings()));
  root.querySelector("#pick-file")?.addEventListener("click", () => void run(async () => {
    const chosen = await api.pickFile();
    if (chosen && !signal.aborted) {
      input.value = chosen;
      await check();
    }
  }));
  rows.onchange = e => {
    const field = e.target as HTMLInputElement;
    const enabled = field.checked;
    field.checked = !enabled;
    void run(async () => {
      const id = field.id.slice(5);
      const restoreLegacy = items.find(item => item.id === id)?.menuType === "恢复旧版隐藏项";
      const next = await api.setItem(page, id, enabled);
      if (signal.aborted) return;
      items = next;
      draw();
      if (restoreLegacy && enabled && !next.some(item => item.id === id)) {
        showToast("已恢复该扩展，可按位置分别管理", "success");
      } else if (next.find(item => item.id === id)?.enabled !== enabled) {
        showToast("更改未生效，请刷新后检查", "error");
      } else {
        showToast(menu ? "已保存，部分菜单需重启资源管理器后生效" : "已保存，下次登录生效", "success");
      }
    });
  };
  rows.onclick = e => {
    const id = (e.target as HTMLElement).closest<HTMLButtonElement>("[data-owner]")?.dataset.owner;
    if (!id || !path) return;
    void run(async () => {
      if (!await api.closeOwner(path, id) || signal.aborted) return;
      const list = await check();
      if (list) showToast(list.some(o => o.id === id) ? "已请求关闭，请处理应用的保存提示后刷新" : "该进程已解除占用", "info");
    });
  };

  return {
    dispose() { iconsInView.disconnect(); },
    get busy() { return pending; },
    refresh: () => run(async () => {
      if (locks) { await Promise.all([syncUnlock(), check()]); return; }
      if (!items.length) empty("正在读取…");
      items = await api.listItems(page);
      if (!signal.aborted) draw();
    }),
  };
}
