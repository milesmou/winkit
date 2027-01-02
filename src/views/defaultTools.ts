import { OptimizationService, type DefaultTool } from "../mygo";
import { icons } from "../components/icons";
import { confirmAction, escHtml } from "../components/ui";
import { showToast } from "../components/toast";

function toolCard(tool: DefaultTool) {
  const editor = tool.id === "notepad3";
  const action = (id:string, label:string, primary = false) =>
    `<button class="btn btn-sm${primary ? " btn-primary" : ""}" data-tool-action="${id}">${label}</button>`;
  const switchRow = (on:boolean, name:string, label:string) =>
    `<button role="switch" aria-checked="${on}" class="tool-switch" data-tool-action="${name}" aria-label="${label}"><span class="switch-track"></span></button>`;
  const count = tool.files.filter(f => f.isDefault).length;
  const path = tool.packaged ? "Microsoft Store 应用" : tool.path || (tool.registered ? "原程序已移动，请重新选择" : "未检测到安装，可下载或选择本地程序");
  const setup = tool.registered || tool.packaged;
  return `<section class="default-tool" data-tool="${tool.id}">
    <header>
      <span class="opt-icon">${editor ? icons.edit : icons.package}</span>
      <div class="tool-identity">
        <h2>${tool.name} <small>${tool.version ? escHtml(tool.version)+" · " : ""}${editor ? "文本编辑器" : "压缩工具"}</small></h2>
        <p title="${escHtml(tool.path)}">${escHtml(path)}</p>
      </div>
      <div class="tool-actions">
        ${!tool.packaged ? action("pick", tool.registered ? "更换程序" : "选择程序") : ""}
        ${tool.installed ? action(setup ? "settings" : "register", setup ? "设置默认应用" : "添加并设置", true)
          : action("download", (editor ? "官网下载" : "微软商店") + icons.external,true)}
      </div>
    </header>
    <div class="file-summary"><strong>当前打开方式</strong><span>${count} / ${tool.files.length} 项使用 ${tool.name}</span></div>
    <div class="file-handlers">${tool.files.map(f => `
      <div class="file-handler${f.isDefault ? " matched" : ""}" title="${escHtml(f.handler || "未识别")}">
        <b>${escHtml(f.extension)}</b><span>${escHtml(f.handler || "未识别")}</span>
      </div>`).join("")}</div>
    ${editor && (tool.installed || tool.quick) ? `<div class="tool-option">
      <span>快速启动中的「记事本」使用 Notepad3</span>
      ${action("guide","系统替换说明"+icons.external)}
      ${switchRow(tool.quick,tool.quick ? "quickOff" : "quickOn","在快速启动中使用 Notepad3 替代记事本")}
    </div>` : ""}
    ${tool.packaged ? '<div class="tool-option">右键压缩和解压菜单由 NanaZip 管理</div>' :
      tool.installed || tool.menu ? `<div class="tool-option">
        <span>${tool.externalMenu && !tool.menu ? tool.name+" 右键菜单" : `文件右键菜单显示「用 ${tool.name} ${editor ? "编辑" : "打开"}」`}</span>
        ${tool.externalMenu && !tool.menu ? '<small>已有软件自带入口</small>' :
          switchRow(tool.menu,tool.menu ? "removeMenu" : "addMenu","显示 "+tool.name+" 右键菜单")}
      </div>` : ""}
    ${tool.registered ? `<div class="tool-option"><span>${tool.inUse ? "移除前，请先在 Windows 中改用其他默认应用。" : "已添加 "+tool.name+" (WinKit) 到默认应用列表"}</span>${action("unregister","移除注册")}</div>` : ""}
  </section>`;
}

export function drawTools(content: HTMLElement, tools: DefaultTool[]) {
  content.innerHTML = `<div class="tools-header">
    <span>在 Windows 中按扩展名选择或还原默认应用，返回后自动刷新。</span>
    <button class="btn btn-sm" data-tool-action="settings">默认应用 ${icons.external}</button>
  </div>${tools.map(toolCard).join("")}`;
}

export async function toolAction(button: HTMLButtonElement, signal: AbortSignal) {
  const card = button.closest<HTMLElement>("[data-tool]");
  const id = card?.dataset.tool ?? "system";
  const name = id === "notepad3" ? "Notepad3" : "NanaZip";
  const action = button.dataset.toolAction!;
  const run = (key:string) => OptimizationService.toolAction(id,key);
  if (action === "register" || action === "pick") {
    const path = card?.querySelector("p")?.title;
    const info = action === "pick" ? `请选择受信任的 ${name}.exe，将使用所选程序添加或更新当前用户的打开方式。` : `将为当前用户添加 ${name} (WinKit)，使用 ${path} 打开文件。`;
    if (!await confirmAction(signal, "添加到 Windows 默认应用？", info+" 默认打开方式需在 Windows 设置中确认。", action === "pick" ? "选择程序" : "添加并设置")) return;
  }
  if (action === "unregister" && !await confirmAction(signal, "移除 "+name+" 的注册？", "仅移除 WinKit 添加的默认应用候选项，保留程序和原有右键菜单。", "移除注册")) return;
  if (signal.aborted) return;
  await run(action);
  if (signal.aborted) return;
  if (action === "register") {
    showToast("已添加 "+name+" (WinKit)，请在 Windows 中选择文件类型。","success");
    await run("settings");
  } else if (action === "unregister") showToast("已移除 WinKit 添加的候选项","success");
}
