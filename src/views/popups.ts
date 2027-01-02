import { PopupService as api, events, type PopupState } from "../mygo";
import { icons } from "../components/icons";
import { confirmAction, escHtml as esc, toggle } from "../components/ui";
import { showToast } from "../components/toast";

export function mountPopups(root: HTMLElement, signal: AbortSignal) {
  let pending = false;
  let revision = 0;
  const off = events.popupsChanged.on(state => {
    if (!signal.aborted) draw(state);
  });
  signal.addEventListener("abort", off, { once: true });

  function draw(state: PopupState) {
    revision++;
    const allow = state.allow ?? [];
    const active = state.enabled && !state.error && (state.community || state.rules.some(r => r.enabled));
    const hint = state.error || (active ? "WinKit 运行时自动关闭匹配的弹窗" :
      !state.rules.length && !state.community ? "开启社区规则或选取弹窗后自动生效" : state.enabled ? "没有已启用的规则" : "已暂停，保留所有规则");
    const status = !state.community ? (!state.enabled && state.rules.some(r => r.enabled) ? "开启后同时恢复手动拦截，每天更新规则" : "开启后自动拦截常见广告弹窗，每天更新规则") :
      !state.enabled ? "自动拦截已暂停，恢复后继续更新" :
      state.checking ? "正在检查更新，当前规则仍生效" :
      state.updateError ? `${state.updateError}，继续使用${state.checked ? "本地" : "内置"}规则` :
      state.checked ? `每天自动更新 · 上次检查 ${state.checked}` : "正在使用内置规则";
    root.innerHTML = `<section class="ex-section popup-page">
      <div class="ex-card">
        <div class="ex-row manage-row">
          <span class="opt-icon">${icons.shield}</span>
          <div class="manage-info"><label for="popup-switch">自动拦截</label>
            <p role="status" class="${state.error ? "form-error" : ""}">${esc(hint)}</p>
          </div>
          ${toggle("popup-switch", "自动拦截", state.enabled)}
        </div>
        <div class="ex-row manage-row">
          <span class="opt-icon">${icons.globe}</span>
          <div class="manage-info"><label for="popup-community">PopKiller 社区规则</label>
            <p role="status" class="${state.updateError ? "form-error" : ""}">${esc(status)}</p>
          </div>
          ${state.community && state.enabled ? `<button id="update-community" class="btn btn-sm" ${state.checking ? "disabled" : ""}>${icons.refresh}检查更新</button>` : ""}
          ${toggle("popup-community", "PopKiller 社区规则", state.community)}
        </div>
      </div>
      <h2>本地白名单<button class="btn btn-sm" id="allow-add">${icons.plus}添加程序</button></h2>
      <div class="ex-card">
        ${allow.length ? allow.map((path,i)=>`<div class="ex-row manage-row">
          <div class="manage-info"><strong>${esc(path.split(/[\/]/).pop()!)}</strong><p title="${esc(path)}">${esc(path)}</p></div>
          <button class="btn btn-sm" data-allow="${i}">移除</button></div>`).join("") :
          `<div class="ex-row"><small>始终放行指定程序，优先于手动规则和社区规则。</small></div>`}
      </div>
      <h2>手动规则<button id="pick-popup" class="btn btn-primary">${icons.plus}选取弹窗</button></h2>
      <div class="ex-card">
        ${state.rules.length ? state.rules.map((r, i) => {
          const name = esc(r.path.split(/[\\/]/).pop() ?? r.path);
          const title = esc(r.title || "无标题");
          const allowed = allow.some(p=>p.toLowerCase()===r.path.toLowerCase());
          return `<div class="ex-row manage-row" data-rule="${i}">
            <div class="manage-info"><label for="popup-${i}" title="${title}">${title}</label>
              <p title="${esc(r.path)} · ${esc(r.class)}">${allowed ? "白名单放行 · " : ""}${name} · ${r.width} × ${r.height}</p>
            </div>
            ${toggle("popup-" + i, "拦截 " + title, r.enabled)}
            <button class="btn btn-icon btn-subtle" aria-label="删除规则 ${title}" title="删除规则">${icons.trash}</button>
          </div>`;
        }).join("") : `<div class="manage-empty">${icons.monitor}
          <strong>还没有手动规则</strong>
          <span>广告弹出时，点击「选取弹窗」或使用托盘菜单，点选后确认。</span>
        </div>`}
      </div>
    </section>`;
    root.querySelector("#allow-add")!.addEventListener("click",()=>void run(()=>api.addAllowed()));
    root.querySelectorAll<HTMLButtonElement>("[data-allow]").forEach(button=>{
      const path=allow[Number(button.dataset.allow)]!;
      button.onclick=async()=>{
        if(await confirmAction(signal,"移出白名单？","移除后，手动规则和社区规则将重新匹配该程序。","移除")) void run(()=>api.removeAllowed(path));
      };
    });
    const master = root.querySelector<HTMLInputElement>("#popup-switch")!;
    master.onchange = () => {
      const enabled = master.checked;
      master.checked = state.enabled;
      void run(() => api.setEnabled(enabled));
    };
    const community = root.querySelector<HTMLInputElement>("#popup-community")!;
    community.onchange = () => {
      const enabled = community.checked;
      community.checked = state.community;
      void run(() => api.setCommunity(enabled));
    };
    root.querySelector("#update-community")?.addEventListener("click", () => void run(() => api.refreshCommunity()));
    root.querySelector("#pick-popup")!.addEventListener("click", () => void run(() => api.pick()));
    root.querySelectorAll<HTMLElement>("[data-rule]").forEach(row => {
      const rule = state.rules[Number(row.dataset.rule)]!;
      const field = row.querySelector("input")!;
      field.onchange = () => {
        const enabled = field.checked;
        field.checked = rule.enabled;
        void run(() => api.setRule(rule.id, enabled));
      };
      row.querySelector("button")!.onclick = async () => {
        if (await confirmAction(signal,"删除这条手动规则？","删除后仍会匹配已开启的社区规则。","删除",true)) void run(() => api.removeRule(rule.id));
      };
    });
  }
  async function run(job: () => Promise<PopupState | void>) {
    if (pending || signal.aborted) return;
    pending = root.inert = true;
    const before = revision;
    try {
      const state = await job();
      if (state && before === revision && !signal.aborted) draw(state);
    } catch (err) {
      if (!signal.aborted) showToast(String(err).replace(/^CallError: /, ""), "error");
    } finally {
      pending = root.inert = false;
    }
  }
  return { get busy() { return pending; }, refresh: () => run(() => api.getState()), dispose: off };
}
