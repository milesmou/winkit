import { escHtml } from "../components/ui";
import { AppService, PaletteService, events, type ResultItem } from "../mygo";
import { iconByName, icons } from "../components/icons";

const iconCache = new Map<string, string>();

export function mountPalette(root: HTMLElement) {
  let results: ResultItem[] = [];
  let selected = 0;
  let pendingSearch: Promise<ResultItem[]> | null = null;
  let executeWhenReady = false;

  root.innerHTML = `
    <div class="palette-shell">
      <div class="palette-search-bar">
        ${icons.search}
        <input id="pal-input" class="palette-input" type="text" role="combobox" aria-label="搜索应用或命令" aria-expanded="true" aria-controls="pal-list" placeholder="搜索应用、命令或计算…" autocomplete="off" spellcheck="false" />
        <button class="kbd" id="pal-escape" title="清空搜索或关闭面板">Esc</button>
      </div>
      <div class="palette-caption">
        <span id="pal-heading">快速启动</span><span id="pal-hint">支持全拼和首字母</span>
      </div>
      <div id="pal-list" class="palette-list" role="listbox" aria-label="搜索结果"></div>
      <div class="palette-footer">
        <div class="palette-tools">
          <button data-prefix=">">${icons.terminalBox}系统命令</button>
          <button data-prefix="卸载 ">${icons.package}卸载搜索</button>
          <button data-prefix="=">${icons.calculator}计算器</button>
        </div>
        <span class="palette-keys"><kbd class="kbd">↑</kbd><kbd class="kbd">↓</kbd>选择<kbd class="kbd">Enter</kbd>执行</span>
      </div>
    </div>
  `;

  const input = root.querySelector<HTMLInputElement>("#pal-input")!;
  const listEl = root.querySelector<HTMLDivElement>("#pal-list")!;

  const menu = document.createElement("div");
  menu.className = "palette-menu";
  menu.hidden = true;
  menu.setAttribute("role","menu");
  root.append(menu);
  let menuRevision = 0;
  const closeMenu = () => {menu.hidden = true; menuRevision++;};
  const heading = root.querySelector<HTMLElement>("#pal-heading")!;
  const hint = root.querySelector<HTMLElement>("#pal-hint")!;
  const tools = root.querySelectorAll<HTMLButtonElement>("[data-prefix]");

  function hydrateIcons(items: ResultItem[]) {
    for (const item of items) {
      if (!item.iconKey) continue;
      const key = item.iconKey;
      if (iconCache.has(key)) continue;
      if (iconCache.size >= 256) iconCache.clear();
      iconCache.set(key, ""); // mark in-flight
      PaletteService.getIcon(key)
        .then((uri) => {
          iconCache.set(key, uri || "");
          if (!uri) return;
          const imgSlot = listEl.querySelector<HTMLElement>(`[data-icon-key="${CSS.escape(key)}"]`);
          if (imgSlot) {
            imgSlot.innerHTML = `<img src="${uri}" alt="" />`;
          }
        })
        .catch(() => iconCache.delete(key));
    }
  }

  function showHint(icon: string, message: string) {
    input.removeAttribute("aria-activedescendant");
    listEl.innerHTML = `<div class="empty-state">
      <span class="tool-icon">${icon}</span>
      <p>${message}</p>
    </div>`;
  }

  function renderList() {
    listEl.scrollTop = 0;
    if (results.length === 0) {
      if (input.value.startsWith("=")) showHint(icons.calculator, "输入算式，例如 = 24 * 7，按 Enter 复制结果");
      else showHint(icons.search, "未找到匹配的应用或命令");
      return;
    }
    if (selected >= results.length) selected = results.length - 1;
    if (selected < 0) selected = 0;

    listEl.innerHTML = results
      .map((item, i) => {
        const cached = item.iconKey ? iconCache.get(item.iconKey) : "";
        const iconMarkup = cached
          ? `<img src="${cached}" alt="" />`
          : iconByName(item.iconName);
        const titleHtml =
          item.kind === "calc"
            ? `<div class="palette-calc-val">= ${escHtml(item.title)}</div>`
            : `<div class="palette-title">${escHtml(item.title)}</div>`;
        const action = item.kind === "calc" ? "复制" : (item.kind === "system" || item.payload?.startsWith("action:")) ? "执行" : "打开";
        // Keep technical launch paths available on hover without displaying shell IDs.
        const subtitle = item.kind === "app" ? "" : item.subtitle;
        return `
          <div title="${escHtml(item.subtitle)}" class="palette-row ${i === selected ? "selected" : ""}" data-idx="${i}" id="result-${i}" role="option" aria-selected="${i === selected}">
            <div class="palette-icon" ${item.iconKey ? `data-icon-key="${escHtml(item.iconKey)}"` : ""}>
              ${iconMarkup}
            </div>
            <div class="palette-text">
              ${titleHtml}
              ${subtitle ? `<div class="palette-sub">${escHtml(subtitle)}</div>` : ""}
            </div>
            ${item.pinned ? `<span class="pal-tag">${icons.pin}已固定</span>` : item.recent ? `<span class="pal-tag">最近</span>` : ""}
            <span class="palette-action" aria-hidden="true">${action}
              <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M16 4v8H4m4-4-4 4 4 4"/></svg>
            </span>
          </div>
        `;
      })
      .join("");

    const activeRow = listEl.querySelector<HTMLElement>(".palette-row.selected");
    if (activeRow) input.setAttribute("aria-activedescendant", activeRow.id);
    activeRow?.scrollIntoView({ block: "nearest" });

    hydrateIcons(results);
  }

  function selectRow(index: number, scroll = false) {
    if (index === selected || !results[index]) return;
    listEl.children[selected]?.classList.remove("selected");
    listEl.children[selected]?.setAttribute("aria-selected", "false");
    selected = index;
    const row = listEl.children[selected];
    row?.classList.add("selected");
    row?.setAttribute("aria-selected", "true");
    if (row) input.setAttribute("aria-activedescendant", row.id);
    if (scroll) row?.scrollIntoView({ block: "nearest" });
  }

  async function runSearch(q: string) {
    closeMenu();
    executeWhenReady = false;
    const tool = Array.from(tools).find(btn => q.startsWith(btn.dataset.prefix!));
    tools.forEach(btn => btn.setAttribute("aria-pressed", String(btn === tool)));
    heading.textContent = tool?.textContent || (q.trim() ? "搜索结果" : "快速启动");
    hint.textContent = tool ? "" : "支持全拼和首字母";
    if (q === "卸载 " || q === "=") {
      pendingSearch = null;
      results = [];
      if (q === "卸载 ") showHint(icons.package, "继续输入应用名称，按 Enter 在深度卸载器中搜索");
      else renderList();
      return;
    }
    const request = PaletteService.search(q);
    pendingSearch = request;
    try {
      const items = await request;
      if (pendingSearch !== request) return;
      results = items || [];
      if (!q.trim() && results.some(i=>i.pinned || i.recent)) heading.textContent = "固定与最近使用";
      if (results.some(i=>i.kind==="app")) hint.textContent = "右键查看更多操作";
    } catch {
      if (pendingSearch !== request) return;
      results = [];
    }
    pendingSearch = null;
    selected = 0;
    renderList();
    if (executeWhenReady) void runSelected();
  }

  async function runSelected() {
    const item = results[selected];
    if (!item) return;
    try {
      await PaletteService.execute(item);
    } catch(e) { hint.textContent=String(e).replace(/^CallError: /,""); }
  }

  async function appMenu(i:number,x:number,y:number) {
    const item = results[i];
    if (pendingSearch || item?.kind !== "app") return;
    selectRow(i);
    const actions = [[item.pinned?"unpin":"pin",item.pinned?"取消固定":"固定到顶部"]];
    closeMenu();
    const revision = menuRevision;
    const target = await PaletteService.localTarget(item.payload).catch(()=>"");
    if (revision !== menuRevision || item!==results[i]) return;
    if (target) {
      actions.push(["reveal","打开文件所在位置"],["copy","复制路径"]);
      if (/\.exe$/i.test(target)) actions.push(["admin","以管理员身份运行"]);
    }
    if (item.recent) actions.push(["forget","移出最近使用"]);
    menu.replaceChildren();
    for (const [action,title] of actions) {
      const b = document.createElement("button");
      b.textContent = title!;
      b.setAttribute("role","menuitem");
      b.onclick = async () => {
        closeMenu();
        input.focus();
        try {
          await PaletteService.appAction(item.payload,action!);
          if (action === "copy") hint.textContent = "已复制路径";
          else if (action !== "admin" && action !== "reveal") await runSearch(input.value);
        } catch(e) {hint.textContent=String(e).replace(/^CallError: /,"");}
      };
      menu.append(b);
    }
    menu.hidden = false;
    menu.style.left = Math.min(x,innerWidth-menu.offsetWidth-10)+"px";
    menu.style.top = Math.min(y,innerHeight-menu.offsetHeight-10)+"px";
    menu.querySelector("button")?.focus();
  }
  listEl.oncontextmenu = e => {
    e.preventDefault();
    const row = (e.target as HTMLElement).closest<HTMLElement>(".palette-row");
    if (row) appMenu(Number(row.dataset.idx),e.clientX,e.clientY);
  };
  window.addEventListener("pointerdown",e=>{if(!menu.contains(e.target as Node)) closeMenu();});
  listEl.addEventListener("scroll",closeMenu);
  window.addEventListener("blur",closeMenu);
  events.paletteIndexed.on(async ()=>{
    await pendingSearch?.catch(()=>{});
    if (!pendingSearch && menu.hidden && document.hasFocus()) void runSearch(input.value);
  });
  input.addEventListener("input", () => {
    void runSearch(input.value);
  });

  window.addEventListener("blur", () => {
    executeWhenReady = false;
  });

  listEl.addEventListener("click", (e) => {
    const row = (e.target as HTMLElement).closest<HTMLElement>(".palette-row");
    if (!row || pendingSearch) return;
    selectRow(Number(row.dataset.idx));
    void runSelected();
  });

  listEl.addEventListener("mousemove", (e) => {
    const row = (e.target as HTMLElement).closest<HTMLElement>(".palette-row");
    if (!row || !menu.hidden) return;
    selectRow(Number(row.dataset.idx));
  });

  window.addEventListener("keydown", (e) => {
    if (!menu.hidden) {
      if (e.key==="Escape") { e.preventDefault();closeMenu();input.focus(); }
      if (e.key==="ArrowDown" || e.key==="ArrowUp") {
        e.preventDefault();
        const buttons = Array.from(menu.querySelectorAll("button"));
        buttons[(buttons.indexOf(document.activeElement as HTMLButtonElement)+(e.key==="ArrowDown"?1:-1)+buttons.length)%buttons.length]?.focus();
      }
      return;
    }
    if (e.key==="ContextMenu" || (e.shiftKey && e.key==="F10")) {
      e.preventDefault();
      appMenu(selected,innerWidth/2,listEl.children[selected]?.getBoundingClientRect().top ?? 90);
      return;
    }
    if (e.isComposing || e.keyCode === 229 || (e.target instanceof HTMLButtonElement && e.key !== "Escape")) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (results.length > 0) {
        const step = e.key === "ArrowDown" ? 1 : -1;
        selectRow((selected + step + results.length) % results.length, true);
      }
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (e.repeat) return;
      if (pendingSearch) executeWhenReady = true;
      else void runSelected();
    } else if (e.key === "Escape") {
      e.preventDefault();
      dismiss();
    }
  });

  function dismiss() {
    if (input.value) {
      input.value = "";
      input.focus();
      void runSearch("");
    } else {
      executeWhenReady = false;
      void AppService.hidePalette();
    }
  }

  root.querySelector("#pal-escape")!.addEventListener("click", dismiss);
  tools.forEach(btn => {
    btn.onclick = () => {
      input.value = btn.dataset.prefix!;
      input.focus();
      void runSearch(input.value);
    };
  });

  events.paletteOpened.on(() => {
    input.value = "";
    selected = 0;
    void runSearch("");
    requestAnimationFrame(() => {
      input.focus();
      input.select();
    });
  });

  void runSearch("");
  input.focus();
}
