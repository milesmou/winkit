import { IconCache } from "../components/iconCache";
import { escHtml } from "../components/ui";
import { AppService, PaletteService, events, type ResultItem, type SearchResult } from "../mygo";
import { iconByName, icons } from "../components/icons";

const iconCache = new IconCache<string>();

export function mountPalette(root: HTMLElement) {
  let results: ResultItem[] = [];
  let selected = 0;
  let pendingSearch: Promise<SearchResult> | null = null;
  let executeWhenReady = false;
  let launching = false;
  let loading = false;
  let failure = "";

  root.innerHTML = `
    <div class="palette-shell">
      <div class="palette-search-bar">
        ${icons.search}
        <input id="pal-input" class="palette-input" type="text" role="combobox" aria-label="搜索应用" aria-expanded="true" aria-controls="pal-list" placeholder="搜索应用，支持全拼和首字母" autocomplete="off" spellcheck="false" />
        <button class="kbd" id="pal-escape" title="清空搜索或关闭面板">Esc</button>
      </div>
      <div class="palette-caption">
        <span id="pal-heading">常用应用</span><span id="pal-hint" role="status"></span><button id="pal-retry" class="btn btn-subtle" title="刷新应用列表 (F5)" hidden>重新加载</button>
      </div>
      <div id="pal-list" class="palette-list" role="listbox" aria-label="搜索结果"></div>
      <div class="palette-footer">
        <span class="palette-keys"><kbd class="kbd">Shift</kbd>+<kbd class="kbd">F10</kbd>更多操作</span>
        <span class="palette-keys"><kbd class="kbd">↑</kbd><kbd class="kbd">↓</kbd>选择<kbd class="kbd">Enter</kbd>打开</span>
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

  const retry = root.querySelector<HTMLButtonElement>("#pal-retry")!;
  const pendingIcons = new Set<string>();
  function hydrateIcons(items: ResultItem[]) {
    for (const {iconKey:key} of items) {
      if (!key || iconCache.get(key) || pendingIcons.has(key)) continue;
      pendingIcons.add(key);
      void PaletteService.getIcon(key).then(uri => {
        if (!uri) return;
        iconCache.set(key,uri);
        for (const slot of listEl.querySelectorAll<HTMLElement>(`[data-icon-key="${CSS.escape(key)}"]`)) {
          const img = new Image();
          img.src = uri;
          img.alt = "";
          slot.replaceChildren(img);
        }
      }).catch(() => {}).finally(() => pendingIcons.delete(key));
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
      showHint(icons.search, failure || (loading ? "正在加载应用列表…" :
        input.value.trim() ? "未找到匹配的应用" : "暂无可用应用，按 F5 刷新"));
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
        return `
          <div title="${escHtml(item.subtitle)}" class="palette-row ${i === selected ? "selected" : ""}" data-idx="${i}" id="result-${i}" role="option" aria-selected="${i === selected}">
            <div class="palette-icon" ${item.iconKey ? `data-icon-key="${escHtml(item.iconKey)}"` : ""}>
              ${iconMarkup}
            </div>
            <div class="palette-text">
              <div class="palette-title">${escHtml(item.title)}</div>
            </div>
            ${item.pinned ? `<span class="pal-tag">${icons.pin}已固定</span>` : item.recent ? `<span class="pal-tag">最近</span>` : ""}
            <span class="palette-action" aria-hidden="true">打开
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
    heading.textContent = q.trim() ? "搜索结果" : "常用应用";
    hint.textContent = hint.title = "";
    retry.hidden = true;
    const request = PaletteService.search(q);
    pendingSearch = request;
    try {
      const response = await request;
      if (pendingSearch !== request) return;
      results = (response.items || []).filter(item => item.kind === "app");
      loading = response.loading;
      failure = response.failed ? "应用列表加载失败" : "";
    } catch {
      if (pendingSearch !== request) return;
      results = [];
      loading = false;
      failure = "搜索失败，请重新加载";
    }
    if (results.length) hint.textContent = failure ? "刷新失败，显示上次结果" : loading ? "正在刷新…" : "右键查看更多操作";
    retry.hidden = !failure && (loading || !!results.length || !!q.trim());
    pendingSearch = null;
    selected = 0;
    renderList();
    if (executeWhenReady) void runSelected();
  }

  async function refresh() {
    input.focus();
    retry.hidden = true;
    try {
      await PaletteService.refresh();
      await runSearch(input.value);
    } catch {
      hint.textContent = "刷新失败，请重试";
      retry.hidden = false;
    }
  }
  retry.onclick = () => void refresh();

  async function runSelected() {
    const item = results[selected];
    if (!item || launching || pendingSearch) return;
    launching = true;
    try {
      await PaletteService.execute(item);
    } catch(e) {
      if (results[selected] !== item) return;
      hint.textContent = hint.title = String(e).replace(/^CallError: /,"");
      retry.hidden = false;
    } finally {
      launching = false;
    }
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
        } catch(e) {hint.textContent = hint.title = String(e).replace(/^CallError: /,"");}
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
  window.addEventListener("resize", () => {
    closeMenu();
    listEl.children[selected]?.scrollIntoView({ block: "nearest" });
  });
  events.paletteIndexed.on(async ()=>{
    await pendingSearch?.catch(()=>{});
    if (!pendingSearch && menu.hidden) void runSearch(input.value);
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
    if (e.key === "F5") { e.preventDefault(); if (!e.repeat) void refresh(); return; }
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
