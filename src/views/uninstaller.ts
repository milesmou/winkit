import { IconCache } from "../components/iconCache";
import { confirmAction } from "../components/ui";
import { escHtml, pageHeading, selectField } from "../components/ui";
import {
  AppService,
  UninstallerService,
  type AppEntry,
  type CleanResult,
  type ScanResult,
} from "../mygo";
import { icons } from "../components/icons";
import { showToast } from "../components/toast";

const iconCache = new IconCache<Promise<string>>();

function loadIcon(path: string) {
  let icon = iconCache.get(path);
  if (!icon) {
    icon = UninstallerService.getAppIcon(path).catch(() => {
      iconCache.discard(path, icon!);
      return "";
    });
    iconCache.set(path, icon);
  }
  return icon;
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "—";
  const units = ["B", "KB", "MB", "GB"];
  let v = bytes;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
}

export async function renderUninstaller(container: HTMLElement, signal: AbortSignal, initialSearch = "") {
  let kind: "win32" | "uwp" = "win32";
  let query = initialSearch;
  let sortBy: "name" | "size" | "date" = "name";
  let showSystem = false;
  let useRecycleBin = true;
  let requestId = 0;
  let loaded = false;
  let rows: { app: AppEntry; tr: HTMLTableRowElement; name: string; search: string }[] = [];
  container.innerHTML = '<div class="page-scroll"><div class="empty-state">正在读取已安装应用列表…</div></div>';
  let ctxMenuEl: HTMLDivElement | null = null;

  try {
    const ov = await AppService.getOverview();
    showSystem = ov.showSystemApps;
    useRecycleBin = ov.trashLeftovers;
  } catch {
    // use defaults
  }

  if (signal.aborted) return;

  async function savePrefs() {
    try {
      await AppService.setUninstallerPrefs(showSystem, useRecycleBin);
    } catch (err) {
      showToast("偏好设置未保存 · " + String(err), "error");
    }
  }

  function closeCtxMenu() {
    if (ctxMenuEl) {
      ctxMenuEl.remove();
      ctxMenuEl = null;
    }
  }

  window.addEventListener("click", closeCtxMenu, { signal });
  window.addEventListener("blur", closeCtxMenu, { signal });
  window.addEventListener("resize", closeCtxMenu, { signal });
  window.addEventListener("keydown", (event) => {
    if (event.key === "Escape") closeCtxMenu();
  }, { signal });
  signal.addEventListener("abort", closeCtxMenu, { once: true });

  function openLeftoverModal(scan: ScanResult, titlePrefix = "残留扫描结果") {
    if (signal.aborted) return;
    const backdrop = document.createElement("dialog");
    backdrop.className = "modal-card";
    backdrop.setAttribute("aria-labelledby", "scan-title");
    const items = (scan.items || []).map((it) => ({ ...it }));
    let cleanResult: CleanResult | null = null;
    let cleaning = false;

    function syncSelection() {
      const clean = backdrop.querySelector<HTMLButtonElement>("#m-clean");
      if (!clean) return;
      const selectedItems = items.filter((it) => it.selected);
      const selectedBytes = selectedItems.reduce((acc, it) => acc + (it.sizeBytes || 0), 0);
      const regCount = selectedItems.filter((it) => it.kind === "registry").length;
      const fsCount = selectedItems.length - regCount;

      clean.disabled = !selectedItems.length || cleaning;
      clean.textContent = cleaning ? "正在清理…" : selectedItems.length
        ? `清理选中项 (${fsCount} 文件 / ${regCount} 注册表${selectedBytes ? " · " + formatBytes(selectedBytes) : ""})`
        : "清理选中项";
    }

    function drawModal() {
      let bodyHtml = "";
      if (cleanResult) {
        bodyHtml = `
          <div class="infobar infobar-info">
            <div>
              <strong>清理完成！</strong> 已移除 <b>${cleanResult.removedCount}</b> 项残留，释放约 <b>${formatBytes(cleanResult.freedBytes)}</b>。
            </div>
            ${
              cleanResult.backupDir
                ? `<button class="btn btn-sm" id="m-open-backup">${icons.folder} 查看 .reg 备份</button>`
                : ""
            }
          </div>
          ${
            cleanResult.errors?.length > 0
              ? `<div style="margin-top:10px;font-size:12.5px;color:var(--danger);">
                  <strong>以下 ${cleanResult.errors.length} 项未能移除：</strong>
                  <ul style="margin:6px 0 0 18px;">
                    ${cleanResult.errors
                      .map((e) => `<li><code>${escHtml(e.path)}</code> — ${escHtml(e.error)}</li>`)
                      .join("")}
                  </ul>
                </div>`
              : `<div class="empty-state" style="padding:20px;">所有选中的残留项均已干净移除。</div>`
          }
        `;
      } else if (items.length === 0) {
        bodyHtml = `
          <div class="empty-state" style="padding:36px 20px;">
            <div style="font-size:15px;font-weight:600;color:var(--success);">未检测到明显残留</div>
            <div style="font-size:12.5px;">已扫描 ${scan.scannedDirs} 个常见应用目录与注册表软件配置项。</div>
          </div>
        `;
      } else {
        bodyHtml = `
          <div class="infobar infobar-info" style="margin-bottom:12px;">
            <div>
              发现 <b>${items.length}</b> 项疑似残留（约 <b>${formatBytes(scan.totalBytes)}</b>）。请核对后再清理。注册表项将先备份。清理受保护的项目时会请求管理员授权。
            </div>
            <div style="display:flex;gap:6px;">
              <button class="btn btn-sm" id="m-sel-all">全选</button>
              <button class="btn btn-sm" id="m-sel-none">全不选</button>
            </div>
          </div>
          <div>
            ${items
              .map(
                it => `
              <label class="leftover-item" style="cursor:pointer;">
                <input type="checkbox" class="lo-chk" ${it.selected ? "checked" : ""} style="margin-top:3px;" />
                <div style="flex:1;min-width:0;">
                  <div style="display:flex;align-items:center;gap:6px;margin-bottom:2px;">
                    <span class="pill ${it.kind === "registry" ? "pill-warning" : "pill-neutral"}">
                      ${it.kind === "registry" ? "注册表" : it.kind === "dir" ? "目录" : "文件"}
                    </span>
                    <span style="font-size:12px;color:var(--text-secondary);">${escHtml(it.reason)}</span>
                    ${
                      it.sizeBytes > 0
                        ? `<span class="mono-num" style="margin-left:auto;font-size:12px;">${formatBytes(it.sizeBytes)} ${it.fileCount ? `(${it.fileCount} 个文件)` : ""}</span>`
                        : ""
                    }
                  </div>
                  <div class="leftover-path">${escHtml(it.path)}</div>
                </div>
              </label>
            `,
              )
              .join("")}
          </div>
        `;
      }

      backdrop.innerHTML = `
          <div class="modal-header">
            <div class="modal-title" id="scan-title" title="${escHtml(scan.appName)}">${escHtml(titlePrefix)} · ${escHtml(scan.appName)}</div>
            <button class="btn btn-subtle btn-icon" id="m-close" aria-label="关闭">${icons.x}</button>
          </div>
          <div class="modal-body"><div class="form-error" role="alert" hidden></div>${bodyHtml}</div>
          <div class="modal-footer">
            ${
              cleanResult || items.length === 0
                ? `<div></div><button class="btn btn-primary" id="m-done">完成</button>`
                : `
                <label style="display:flex;align-items:center;gap:6px;font-size:12.5px;cursor:pointer;">
                  <input type="checkbox" id="m-recycle" ${useRecycleBin ? "checked" : ""} />
                  文件移至回收站
                </label>
                <div style="display:flex;gap:8px;">
                  <button class="btn" id="m-cancel">稍后处理</button>
                  <button class="btn btn-danger" id="m-clean"></button>
                </div>
              `
            }
          </div>
      `;
      syncSelection();
      const close = () => backdrop.close();
      backdrop.querySelector("#m-close")?.addEventListener("click", close);
      backdrop.querySelector("#m-cancel")?.addEventListener("click", close);
      backdrop.querySelector("#m-done")?.addEventListener("click", close);
      backdrop.querySelector("#m-open-backup")?.addEventListener("click", () => {
        if (cleanResult?.backupDir) void UninstallerService.openBackupDir(cleanResult.backupDir);
      });
      const checks = backdrop.querySelectorAll<HTMLInputElement>(".lo-chk");
      function selectAll(checked: boolean) {
        checks.forEach((box, index) => {
          box.checked = checked;
          items[index]!.selected = checked;
        });
        syncSelection();
      }
      backdrop.querySelector("#m-sel-all")?.addEventListener("click", () => selectAll(true));
      backdrop.querySelector("#m-sel-none")?.addEventListener("click", () => selectAll(false));
      checks.forEach((box, index) => {
        box.onchange = () => {
          items[index]!.selected = box.checked;
          syncSelection();
        };
      });
      backdrop.querySelector<HTMLInputElement>("#m-recycle")?.addEventListener("change", (e) => {
        useRecycleBin = (e.target as HTMLInputElement).checked;
        void savePrefs();
      });
      backdrop.querySelector("#m-clean")?.addEventListener("click", async () => {
        if (cleaning) return;
        cleaning = true;
        const controls = backdrop.querySelectorAll<HTMLInputElement | HTMLButtonElement>("button, input");
        controls.forEach(el => el.disabled = true);
        syncSelection();
        try {
          cleanResult = await UninstallerService.cleanLeftovers(
            items.filter(item => item.selected).map(item => item.id), useRecycleBin,
          );
          drawModal();
          backdrop.querySelector<HTMLButtonElement>("#m-done")?.focus();
        } catch (err) {
          const error = backdrop.querySelector<HTMLElement>(".form-error")!;
          error.hidden = false;
          error.textContent = String(err).replace(/^CallError: /, "");
          error.scrollIntoView({ block: "nearest" });
          controls.forEach(el => el.disabled = false);
        } finally {
          cleaning = false;
          syncSelection();
        }
      });
    }

    const dismiss = () => backdrop.close();
    signal.addEventListener("abort", dismiss, { once: true });
    backdrop.oncancel = event => { if (cleaning) event.preventDefault(); };
    backdrop.onclose = () => {
      signal.removeEventListener("abort", dismiss);
      backdrop.remove();
      if (cleanResult) void loadApps();
    };
    drawModal();
    document.body.appendChild(backdrop);
    backdrop.showModal();
  }

  async function doUninstall(app: AppEntry, quiet: boolean) {
    showToast(`正在启动 ${app.name} 的卸载程序…`, "info");
    const guard = document.createElement("span");
    guard.hidden = true;
    guard.dataset.keepWindow = "";
    document.body.append(guard);
    try {
      const scan = await UninstallerService.uninstall(app, quiet);
      await loadApps();
      openLeftoverModal(scan, "卸载完成 · 深度残留扫描");
    } catch (err) {
      showToast(String(err), "error", 4500);
    } finally {
      guard.remove();
    }
  }

  async function doForceRemove(app: AppEntry) {
    const ok = await confirmAction(signal,`强制移除“${app.name}”的卸载条目？`,
      "此操作只会备份并移除注册表中的卸载条目，不会卸载程序或删除应用文件。","确认移除",true);
    if (!ok) return;
    try {
      await UninstallerService.forceRemove(app);
      await loadApps();
      showToast("已备份并移除卸载条目", "success");
    } catch (err) {
      showToast(String(err), "error", 4500);
    }
  }

  function openContextMenu(e: MouseEvent, app: AppEntry) {
    e.preventDefault();
    e.stopPropagation();
    closeCtxMenu();

    const menu = document.createElement("div");
    menu.className = "ctx-menu";
    menu.innerHTML = `
      <button class="ctx-item" data-act="uninstall">${icons.trash} 标准卸载</button>
      ${
        app.quietUninstallString
          ? `<button class="ctx-item" data-act="quiet">${icons.zap} 静默卸载</button>`
          : ""
      }
      <div class="ctx-sep"></div>
      ${
        app.installLocation
          ? `<button class="ctx-item" data-act="dir">${icons.folder} 打开安装目录</button>`
          : ""
      }
      ${
        app.registryPath
          ? `<button class="ctx-item" data-act="reg">${icons.database} 在注册表中定位</button>`
          : ""
      }
      ${
        app.kind === "win32"
          ? `<div class="ctx-sep"></div><button class="ctx-item danger" data-act="force">${icons.shield} 强制移除损坏条目</button>`
          : ""
      }
    `;

    menu.addEventListener("click", (ev) => {
      const btn = (ev.target as HTMLElement).closest<HTMLButtonElement>(".ctx-item");
      if (!btn) return;
      closeCtxMenu();
      const act = btn.dataset.act;
      if (act === "uninstall") void doUninstall(app, false);
      else if (act === "quiet") void doUninstall(app, true);
      else if (act === "force") void doForceRemove(app);
      else if (act === "dir") void UninstallerService.openInstallDir(app.installLocation).catch((err) => showToast(String(err), "error"));
      else if (act === "reg") void UninstallerService.openRegistryKey(app.registryPath).catch((err) => showToast(String(err), "error"));
    });

    document.body.appendChild(menu);
    ctxMenuEl = menu;
    // Align the overflow menu to its button, or open at the right-click position.
    const anchor = e.type === "click"
      ? (e.target as Element).closest(".act-more")?.getBoundingClientRect()
      : undefined;
    const { width, height } = menu.getBoundingClientRect();
    const gap = 8;
    const left = anchor ? anchor.right - width : e.clientX;
    const below = anchor ? anchor.bottom + 4 : e.clientY;
    const above = (anchor ? anchor.top - 4 : e.clientY) - height;
    const maxTop = window.innerHeight - gap - height;
    const top = below > maxTop && above >= gap ? above : below;
    menu.style.left = `${Math.max(gap, Math.min(left, window.innerWidth - gap - width))}px`;
    menu.style.top = `${Math.max(gap, Math.min(top, maxTop))}px`;
  }

  container.innerHTML = `
    <div class="page-scroll uninstaller-page">
      ${pageHeading("深度卸载器", `
        <span id="app-count" role="status"></span>
        <button class="btn" id="btn-refresh">${icons.refresh} 刷新</button>`,
        "卸载后自动扫描文件和注册表残留，右键可查看更多操作。")}

      <div class="toolbar">
        <div class="segmented">
          <button class="seg-btn" id="tab-win32" title="Win32">桌面应用</button>
          <button class="seg-btn" id="tab-uwp" title="UWP">商店应用</button>
        </div>

        <div class="search-box">
          ${icons.search}
          <input id="uninst-search" type="search" class="input" aria-label="搜索应用" placeholder="搜索名称、发布商或路径…" value="${escHtml(query)}" />
        </div>

        ${selectField("sel-sort", "排序方式", `
          <option value="name">按名称排序</option>
          <option value="size">按大小排序</option>
          <option value="date">按日期排序</option>
        `)}

        <label style="display:flex;align-items:center;gap:6px;font-size:12.5px;color:var(--text-secondary);cursor:pointer;">
          <input type="checkbox" id="chk-sys" ${showSystem ? "checked" : ""} />
          显示系统组件
        </label>
      </div>

      <div class="table-wrap">
        <div class="empty-state" id="list-status"></div>
        <table class="data-table app-table" hidden>
          <thead>
            <tr>
              <th>应用名称</th>
              <th class="app-publisher">发布商</th>
              <th class="app-size">占用大小<span class="compact-date"> / 日期</span></th>
              <th class="app-date">安装日期</th>
              <th class="app-actions">操作</th>
            </tr>
          </thead>
          <tbody></tbody>
        </table>
      </div>
    </div>
  `;

  const viewport = container.querySelector<HTMLElement>(".table-wrap")!;
  viewport.addEventListener("scroll", closeCtxMenu, { signal });
  const table = container.querySelector<HTMLTableElement>(".data-table")!;
  const tbody = table.tBodies[0]!;
  const status = container.querySelector<HTMLElement>("#list-status")!;
  const count = container.querySelector<HTMLElement>("#app-count")!;
  function fillIcon(slot: HTMLElement) {
    const path = slot.dataset.appIcon;
    if (!path || !slot.isConnected) return;
    iconsInView.unobserve(slot);
    delete slot.dataset.appIcon;
    void loadIcon(path).then(uri => {
      if (!uri || !slot.isConnected) return;
      const img = new Image();
      img.alt = "";
      img.src = uri;
      slot.replaceChildren(img);
    });
  }

  const iconsInView = new IntersectionObserver(entries => {
    for (const { target, isIntersecting } of entries) {
      if (isIntersecting) fillIcon(target as HTMLElement);
    }
  }, { root: viewport, rootMargin: "200px 0px" });
  signal.addEventListener("abort", () => iconsInView.disconnect(), { once: true });

  function filterRows() {
    if (!loaded) return;
    viewport.scrollTop = 0;
    const term = query.trim().toLowerCase();
    let visible = 0;
    let bytes = 0;
    for (const row of rows) {
      const hidden = term !== "" && !row.search.includes(term);
      if (row.tr.hidden !== hidden) row.tr.hidden = hidden;
      if (!hidden) {
        visible++;
        bytes += row.app.sizeBytes || 0;
      }
    }
    count.textContent = `${visible} 个应用${bytes > 0 ? ` · 约 ${formatBytes(bytes)}` : ""}`;
    table.hidden = visible === 0;
    // Short filtered lists can paint immediately without waiting for a scroll frame.
    if (term && visible > 0 && visible <= 8) {
      tbody.querySelectorAll<HTMLElement>("tr:not([hidden]) [data-app-icon]").forEach(fillIcon);
    }
    status.hidden = visible > 0;
    status.textContent = "没有匹配的已安装应用";
  }

  function sortRows() {
    // Sort a copy so equal values always retain their original listing order.
    viewport.scrollTop = 0;
    const sorted = [...rows].sort((a, b) => {
      if (sortBy === "size") return b.app.sizeBytes - a.app.sizeBytes;
      if (sortBy === "date") return b.app.installDate.localeCompare(a.app.installDate);
      return a.name.localeCompare(b.name);
    });
    tbody.replaceChildren(...sorted.map((row) => row.tr));
  }

  function populate(apps: AppEntry[]) {
    tbody.innerHTML = apps
      .map((a, index) => {
        const initial = escHtml((a.name || "?").slice(0, 1).toUpperCase());
        return `
          <tr data-index="${index}">
            <td>
              <div class="app-cell">
                <div class="app-icon-box" ${a.displayIcon ? `data-app-icon="${escHtml(a.displayIcon)}"` : ""}>${initial}</div>
                <div style="min-width:0;">
                  <div class="app-name" title="${escHtml(a.name)}">${escHtml(a.name)}</div>
                  <div class="app-ver" title="${escHtml(a.version || "—")}">${escHtml(a.version || "—")}</div>
                </div>
              </div>
            </td>
            <td class="app-publisher" title="${escHtml(a.publisher)}">${escHtml(a.publisher || "—")}</td>
            <td class="mono-num">${formatBytes(a.sizeBytes)}<div class="compact-date app-ver">${escHtml(a.installDate || "—")}</div></td>
            <td class="mono-num app-date">${escHtml(a.installDate || "—")}</td>
            <td>
              <div class="row-actions">
                <button class="btn btn-sm btn-danger act-uninstall">卸载</button>
                <button class="btn btn-subtle btn-icon act-more" title="更多操作" aria-label="更多操作">${icons.more}</button>
              </div>
            </td>
          </tr>
        `;
      })
      .join("");

    rows = apps.map((app, index) => ({
      app,
      tr: tbody.rows[index]!,
      name: app.name.toLowerCase(),
      search: [app.name, app.publisher, app.installLocation].join("\n").toLowerCase(),
    }));
    sortRows();
    filterRows();
    for (const slot of tbody.querySelectorAll("[data-app-icon]")) iconsInView.observe(slot);
  }

  async function loadApps() {
    if (signal.aborted) return;
    const id = ++requestId;
    closeCtxMenu();
    iconsInView.disconnect();
    loaded = false;
    rows = [];
    tbody.replaceChildren();
    table.hidden = true;
    status.hidden = false;
    status.textContent = "正在读取已安装应用列表…";
    count.textContent = "读取中…";
    for (const type of ["win32", "uwp"]) {
      const tab = container.querySelector("#tab-" + type)!;
      tab.classList.toggle("active", kind === type);
      tab.setAttribute("aria-pressed", String(kind === type));
    }
    try {
      const apps = kind === "win32"
        ? await UninstallerService.listWin32(showSystem)
        : await UninstallerService.listUWP(showSystem);
      if (signal.aborted || id !== requestId) return;
      loaded = true;
      populate(apps || []);
    } catch (err) {
      if (signal.aborted || id !== requestId) return;
      count.textContent = "读取失败";
      const message = err instanceof Error ? err.message : String(err);
      const title = document.createElement("strong");
      title.textContent = kind === "uwp" ? "无法读取商店应用" : "无法读取桌面应用";
      const detail = document.createElement("span");
      detail.textContent = message || "请稍后刷新重试";
      status.replaceChildren(title, detail);
    }
  }

  const searchInput = container.querySelector<HTMLInputElement>("#uninst-search")!;
  window.addEventListener("keydown", event => {
    if (event.ctrlKey && event.key.toLowerCase() === "f" && !document.querySelector("dialog[open]")) {
      event.preventDefault();
      searchInput.select();
    }
  }, { signal });
  searchInput.addEventListener("input", () => {
    query = searchInput.value;
    filterRows();
  });

  container.querySelector("#tab-win32")?.addEventListener("click", () => {
    if (kind !== "win32") {
      kind = "win32";
      void loadApps();
    }
  });
  container.querySelector("#tab-uwp")?.addEventListener("click", () => {
    if (kind !== "uwp") {
      kind = "uwp";
      void loadApps();
    }
  });
  container.querySelector("#btn-refresh")?.addEventListener("click", () => {
    void loadApps();
  });
  container.querySelector<HTMLSelectElement>("#sel-sort")?.addEventListener("change", (e) => {
    sortBy = (e.target as HTMLSelectElement).value as "name" | "size" | "date";
    sortRows();
  });
  container.querySelector<HTMLInputElement>("#chk-sys")?.addEventListener("change", (e) => {
    showSystem = (e.target as HTMLInputElement).checked;
    void savePrefs();
    void loadApps();
  });

  function handleRowAction(e: MouseEvent) {
    const target = e.target as Element;
    const tr = target.closest<HTMLTableRowElement>("tr[data-index]");
    if (!tr) return;
    const app = rows[Number(tr.dataset.index)]?.app;
    if (!app) return;
    if (e.type === "contextmenu" || target.closest(".act-more")) openContextMenu(e, app);
    else if (target.closest(".act-uninstall")) void doUninstall(app, false);
  }
  tbody.addEventListener("contextmenu", handleRowAction);
  tbody.addEventListener("click", handleRowAction);

  await loadApps();
}
