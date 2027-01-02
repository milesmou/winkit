import "../styles/captureControls.css";
import { CaptureService as api, type Region } from "../mygo";
import { icons } from "../components/icons";

const video = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M3 6h12v12H3zM15 10l6-4v12l-6-4"/></svg>`;
const pauseIcon = `<svg viewBox="0 0 24 24" stroke="currentColor" stroke-width="3"><path d="M8 5v14m8-14v14"/></svg>`;
const playIcon = `<svg viewBox="0 0 24 24" fill="currentColor"><path d="m6 4 14 8-14 8Z"/></svg>`;
const stopIcon = `<svg viewBox="0 0 24 24" fill="currentColor"><rect x="5" y="5" width="14" height="14" rx="2"/></svg>`;
const checkIcon = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="m5 12 4 4 10-10"/></svg>`;
const closeButton = `<button class="cap-abort" title="返回选区" aria-label="返回选区">${icons.x}</button>`;

type Stage = "editor" | "setup" | "scroll" | "countdown" | "record" | "review";
type Format = "mp4" | "gif";
type Editor = {
  selection: () => Region | null;
  restore: () => void;
  editLong: (png: string) => Promise<void>;
  error: (error: unknown) => void;
};
const duration = (elapsed: number) => {
  const t = Math.floor(elapsed / 1000);
  const parts = [Math.floor(t / 60) % 60, t % 60];
  if (t >= 3600) parts.unshift(Math.floor(t / 3600));
  return parts.map((n) => String(n).padStart(2, "0")).join(":");
};
const errorText = (e: unknown) => String(e).replace(/^.*?CallError:\s*/, "");

export function mountControls(root: HTMLElement, editor: Editor) {
  root.insertAdjacentHTML(
    "beforeend",
    `
  <dialog class="cap-setup">
    <header><strong>${video} 录屏</strong><span></span>${closeButton}</header>
    <div class="cap-options">
      <div><span>录制格式</span><div class="cap-formats" role="group" aria-label="录制格式">
        <button id="cap-mp4" aria-pressed="true">MP4 视频</button>
        <button id="cap-gif" aria-pressed="false">GIF 动图</button>
      </div></div>
      <label>帧率<select id="cap-fps" aria-label="帧率"></select></label>
      <label>开始倒计时<select id="cap-delay" aria-label="开始倒计时">
        <option value="0">立即开始</option><option value="3" selected>3 秒</option><option value="5">5 秒</option>
      </select></label>
      <label>显示鼠标指针<input type="checkbox" id="cap-pointer" checked></label>
    </div>
    <footer><small>仅录制选区画面，不含声音</small><button id="cap-start"><i></i>开始录制</button></footer>
  </dialog>
  <section class="cap-mini cap-stitch" hidden>
    <header><strong>${icons.capture} 长截图</strong>${closeButton}</header>
    <div class="cap-proof"><div><img alt="拼接预览"><i></i></div></div>
    <div class="cap-size"></div>
    <div class="cap-note" role="status"></div>
    <button id="cap-auto" aria-pressed="false"></button>
    <footer><button id="cap-finish" title="编辑长图 (Enter)">编辑</button>
    <button id="cap-save-long" title="保存 PNG (Ctrl+S)">保存</button>
    <button id="cap-copy-long" title="复制 (Ctrl+C)">${checkIcon} 复制</button></footer>
  </section>
  <section class="cap-mini cap-live" hidden>
    <div class="cap-runtime"><i></i><div><strong></strong><small></small></div></div>
    <button id="cap-pause"></button>
    <button id="cap-stop">${stopIcon} 停止</button>
    ${closeButton}
  </section>
  <section class="cap-mini cap-review" hidden>
    <header><strong>${video} 录制预览</strong><span></span>${closeButton}</header>
    <div class="cap-player"></div>
    <footer><span role="status"></span><button id="cap-redo">${icons.refresh} 重新录制</button><button id="cap-export"></button></footer>
  </section>`,
  );
  const el = <T extends HTMLElement = HTMLElement>(selector: string) => root.querySelector<T>(selector)!;
  const btn = (name: string) => el<HTMLButtonElement>("#cap-" + name);
  const setup = el<HTMLDialogElement>(".cap-setup"),
    stitch = el(".cap-stitch"),
    live = el(".cap-live"),
    review = el(".cap-review");
  const player = el(".cap-player"),
    note = el(".cap-note"),
    clock = el(".cap-runtime strong"),
    caption = el(".cap-runtime small");
  const fps = el<HTMLSelectElement>("#cap-fps"),
    delay = el<HTMLSelectElement>("#cap-delay"),
    cursor = el<HTMLInputElement>("#cap-pointer");
  let stage: Stage = "editor",
    format: Format = "mp4";
  let auto = false,
    paused = false,
    busy = false;
  let generation = 0,
    timer = 0,
    confirmTimer = 0;
  let elapsed = 0,
    lastHeight = 0,
    feedback = "";
  const cancelTimer = () => {
    generation++;
    clearTimeout(timer);
  };
  function status(text: string, warn = false) {
    note.textContent = text;
    note.classList.toggle("warning", warn);
  }
  function restoreClose() {
    clearTimeout(confirmTimer);
    btn("redo").innerHTML = icons.refresh + " 重新录制";
    btn("redo").classList.remove("confirm");
    for (const b of root.querySelectorAll(".cap-abort")) {
      b.innerHTML = icons.x;
      b.classList.remove("confirm");
    }
  }
  function change(next: Stage) {
    cancelTimer();
    restoreClose();
    root.classList.remove("can-move");
    stage = next;
    root.classList.toggle("controlling", next !== "editor" && next !== "setup");
    stitch.hidden = next !== "scroll";
    live.hidden = next !== "record" && next !== "countdown";
    review.hidden = next !== "review";
    el(".cap-alert").hidden = true;
  }
  function fail(e: unknown) {
    const msg = errorText(e);
    if (stage === "scroll") status(msg, true);
    else if (stage === "review") el(".cap-review footer span").textContent = msg;
    else if (stage === "record" || stage === "countdown") {
      clock.textContent = "录制异常";
      caption.textContent = msg;
      caption.title = msg;
    } else editor.error(e);
  }
  async function task(fn: () => Promise<void>) {
    if (busy) return;
    busy = true;
    try {
      await fn();
    } catch (e) {
      fail(e);
    } finally {
      busy = false;
    }
  }
  function selectFormat(next: Format) {
    format = next;
    for (const f of ["mp4", "gif"]) btn(f).setAttribute("aria-pressed", String(f === next));
    const rates = next === "gif" ? [10, 15] : [10, 15, 20, 30];
    fps.innerHTML = rates.map((n) => `<option value="${n}">${n} FPS</option>`).join("");
    fps.value = next === "gif" ? "10" : "20";
    updateSize();
  }
  function updateSize() {
    const r = editor.selection();
    if (!r) return;
    const even = (size: number) => (format === "mp4" ? size - (size % 2) : size);
    el(".cap-setup header span").textContent = `${even(r.w)} × ${even(r.h)}`;
  }
  function configure() {
    if (!editor.selection() || busy) return;
    updateSize();
    change("setup");
    setup.showModal();
  }
  selectFormat(format);
  btn("mp4").onclick = () => selectFormat("mp4");
  btn("gif").onclick = () => selectFormat("gif");
  btn("record").onclick = configure;
  setup.onclose = () => {
    if (stage === "setup") {
      change("editor");
      editor.restore();
    }
  };
  function setAuto(on: boolean) {
    auto = on;
    btn("auto").setAttribute("aria-pressed", String(on));
    btn("auto").innerHTML = on ? pauseIcon + "停止自动滚动" : playIcon + "自动滚动";
  }
  btn("auto").onclick = () => {
    feedback = "";
    setAuto(!auto);
    status(auto ? "将鼠标移入选区开始滚动" : "请在选区内向下滚动");
  };
  function updatePause(on: boolean) {
    paused = on;
    live.classList.toggle("paused", paused);
    btn("pause").innerHTML = on ? playIcon + "继续" : pauseIcon + "暂停";
    caption.textContent = on ? "已暂停" : `${format.toUpperCase()} · ${fps.value} FPS`;
  }
  async function tick(id: number) {
    const requested = auto;
    try {
      const p = await api.tick(requested);
      if (id !== generation) return;
      root.classList.toggle("can-move", p.movable);
      if (stage === "scroll") {
        const r = editor.selection()!;
        if (p.preview) {
          el(".cap-proof > div").style.setProperty("--ratio", String(r.w / p.height));
          el<HTMLImageElement>(".cap-proof img").src = "data:image/png;base64," + p.preview;
          el(".cap-proof i").style.height = Math.min(100, (100 * r.h) / p.height) + "%";
          el(".cap-size").textContent = `${r.w} × ${p.height} px`;
        }
        if (p.height !== lastHeight) feedback = "";
        lastHeight = p.height;
        if (requested === auto) {
          if (p.stopAuto && auto) {
            setAuto(false);
            feedback = p.hint;
          }
          const warn = p.stopAuto || !!feedback;
          el(".cap-proof i").hidden = !!p.stopAuto;
          status(p.hint || feedback || (auto ? "自动滚动中，移出选区暂停" : "请在选区内向下滚动"), warn);
        }
      } else {
        elapsed = p.elapsed;
        clock.textContent = duration(elapsed);
        if (paused !== p.paused && !busy) updatePause(p.paused);
      }
      timer = window.setTimeout(() => void tick(id), stage === "scroll" ? 90 : 250);
    } catch (e) {
      if (id !== generation) return;
      if (stage === "scroll") {
        setAuto(false);
        feedback = errorText(e);
        timer = window.setTimeout(() => void tick(id), 800);
      } else btn("pause").disabled = true;
      fail(e);
    }
  }
  async function reset() {
    cancelTimer();
    player.replaceChildren();
    await api.reset();
    change("editor");
    editor.restore();
  }
  async function startRecording() {
    cancelTimer();
    clock.textContent = "准备中";
    btn("stop").disabled = true;
    try {
      await api.startRecording(Number(fps.value), cursor.checked);
    } catch (e) {
      await reset();
      throw e;
    }
    change("record");
    elapsed = 0;
    updatePause(false);
    clock.textContent = "00:00";
    btn("pause").hidden = false;
    btn("pause").disabled = false;
    btn("stop").disabled = false;
    btn("stop").innerHTML = stopIcon + "停止";
    void tick(generation);
  }
  function countdown(seconds: number) {
    if (seconds === 0) {
      void task(startRecording);
      return;
    }
    clock.textContent = `${seconds} 秒后开始`;
    caption.textContent = `${format.toUpperCase()} · ${fps.value} FPS`;
    timer = window.setTimeout(() => countdown(seconds - 1), 1000);
  }
  async function begin(scroll: boolean) {
    const r = editor.selection();
    if (!r) return;
    if (setup.open) setup.close();
    change(scroll ? "scroll" : "countdown");
    setAuto(false);
    lastHeight = 0;
    feedback = "";
    elapsed = 0;
    if (scroll) {
      el(".cap-size").textContent = "正在获取画面…";
      el(".cap-proof img").removeAttribute("src");
      status("请在选区内向下滚动");
    } else {
      live.classList.remove("paused");
      clock.textContent = "准备中";
      caption.textContent = "";
      btn("pause").hidden = true;
      btn("stop").disabled = true;
      btn("stop").textContent = "立即开始";
    }
    try {
      await api.begin(r, scroll ? "scroll" : format);
    } catch (e) {
      change("editor");
      editor.restore();
      throw e;
    }
    if (scroll) {
      void tick(generation);
      return;
    }
    btn("stop").disabled = false;
    if (Number(delay.value)) countdown(Number(delay.value));
    else await startRecording();
  }
  btn("scroll").onclick = () => void task(() => begin(true));
  btn("start").onclick = () => void task(() => begin(false));
  btn("pause").onclick = () =>
    void task(async () => {
      await api.pauseRecording(!paused);
      updatePause(!paused);
    });
  async function finishLong(action: "copy" | "edit" | "save") {
    cancelTimer();
    setAuto(false);
    status("正在生成长图…");
    let png: string;
    try {
      if (action !== "edit") {
        if (await api.exportScroll(action === "save")) await api.close();
        else void tick(generation);
        return;
      }
      png = await api.finishScroll();
    } catch (e) {
      void tick(generation);
      throw e;
    }
    change("editor");
    await editor.editLong(png);
  }
  btn("finish").onclick = () => void task(() => finishLong("edit"));
  btn("save-long").onclick = () => void task(() => finishLong("save"));
  btn("copy-long").onclick = () => void task(() => finishLong("copy"));
  btn("stop").onclick = () =>
    void task(async () => {
      if (stage === "countdown") {
        await startRecording();
        return;
      }
      cancelTimer();
      clock.textContent = "正在生成预览…";
      btn("pause").disabled = true;
      const bytes = await api.finishRecording();
      change("review");
      const size = bytes >= 1048576 ? (bytes / 1048576).toFixed(1) + " MB" : Math.ceil(bytes / 1024) + " KB";
      el(".cap-review header span").textContent = `${format.toUpperCase()} · ${duration(elapsed)} · ${size}`;
      const message = el(".cap-review footer span");
      message.textContent = "";
      btn("export").textContent = "保存 " + format.toUpperCase();
      const media = document.createElement(format === "mp4" ? "video" : "img");
      if (media instanceof HTMLVideoElement) {
        media.controls = true;
        media.autoplay = true;
        media.muted = true;
        media.loop = true;
      }
      media.onerror = () => {
        if (stage === "review") message.textContent = "无法回放，可先保存到本机";
      };
      media.src = `http://winkitclip.localhost/preview.${format}?v=${Date.now()}`;
      player.replaceChildren(media);
    });
  btn("export").onclick = () =>
    void task(async () => {
      if (await api.saveRecording()) await api.close();
    });
  btn("redo").onclick = () =>
    void task(async () => {
      if (!confirmAction(btn("redo"), "确认重录")) return;
      await reset();
      await begin(false);
    });
  function confirmAction(b: HTMLButtonElement, text: string) {
    if (b.classList.contains("confirm")) return true;
    restoreClose();

    b.classList.add("confirm");
    b.textContent = text;
    confirmTimer = window.setTimeout(restoreClose, 3000);
    return false;
  }
  for (const b of root.querySelectorAll<HTMLButtonElement>(".cap-abort"))
    b.onclick = () => {
      if (stage === "setup") {
        setup.close();
        return;
      }
      if (
        stage === "record" ||
        stage === "review" ||
        (stage === "scroll" && lastHeight > (editor.selection()?.h ?? 0))
      ) {
        if (!confirmAction(b, "确认放弃")) return;
      }
      void task(reset);
    };
  return {
    get active() {
      return stage !== "editor";
    },
    key(e: KeyboardEvent) {
      if (stage === "setup" || busy || e.repeat) return;
      if (e.key === "Escape") {
        const area = stage === "review" ? review : stage === "scroll" ? stitch : live;
        area.querySelector<HTMLButtonElement>(".cap-abort")!.click();
      }
      if (e.target instanceof HTMLButtonElement && (e.key === "Enter" || e.key === " ")) return;
      if (stage === "scroll") {
        if (e.key === "Enter") btn("finish").click();
        if (e.key === "a" && !e.ctrlKey) btn("auto").click();
        if (e.ctrlKey && (e.key === "c" || e.key === "s")) {
          e.preventDefault();
          btn(e.key === "c" ? "copy-long" : "save-long").click();
        }
      }
      if (stage === "record" && e.key === " ") btn("pause").click();
      if ((stage === "countdown" || stage === "record") && e.key === "Enter") btn("stop").click();
      if (stage === "review" && e.ctrlKey && e.key === "s") {
        e.preventDefault();
        btn("export").click();
      }
    },
  };
}
