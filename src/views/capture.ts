import { CaptureService as api, type Region } from "../mygo";
import { icons } from "../components/icons";
import "../styles/capture.css";

type Point = { x: number; y: number };
type Tool = "box" | "arrow" | "pen" | "mosaic" | "text";
type Mark = { tool: Tool; color: string; points: Point[]; text?: string };
const clamp = (n: number, max: number) => Math.min(Math.max(n, 0), Math.max(max, 0));
const inside = (r: Region, p: Point) => p.x >= r.x && p.y >= r.y && p.x < r.x + r.w && p.y < r.y + r.h;
const rect = (a: Point, b: Point) => ({
  x: Math.min(a.x, b.x),
  y: Math.min(a.y, b.y),
  w: Math.abs(a.x - b.x),
  h: Math.abs(a.y - b.y),
});
const svg = (d: string) =>
  `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true"><path d="${d}"/></svg>`;
const drawTools = [
  ["box", "矩形", "M4 5h16v14H4z"],
  ["arrow", "箭头", "M4 20 20 4M9 4h11v11"],
  ["pen", "画笔", "M3 17Q7 6 9 9t-1 8 6-2 7 0M14 10l6-7"],
  ["text", "文字", "M5 7V4h14v3M12 4v16m-4 0h8"],
  ["mosaic", "马赛克", "M4 4h16v16H4zM9 4v16m6-16v16M4 9h16M4 15h16"],
] as const;
const button = (id: string, name: string, icon: string, text = "") =>
  `<button id="cap-${id}" title="${name}" aria-label="${name}">${icon}${text}</button>`;

function paint(ctx: CanvasRenderingContext2D, mark: Mark, scale: number) {
  const a = mark.points[0]!,
    b = mark.points.at(-1)!;
  const r = rect(a, b);
  ctx.save();
  ctx.lineWidth = 3 * scale;
  ctx.lineCap = ctx.lineJoin = "round";
  ctx.strokeStyle = ctx.fillStyle = mark.color;
  ctx.beginPath();
  switch (mark.tool) {
    case "box":
      ctx.strokeRect(r.x, r.y, r.w, r.h);
      break;
    case "arrow": {
      const angle = Math.atan2(b.y - a.y, b.x - a.x);
      const size = Math.min(Math.hypot(r.w, r.h) * 0.45, 16 * scale);
      ctx.moveTo(a.x, a.y);
      ctx.lineTo(b.x, b.y);
      for (const offset of [-0.45, 0.45]) {
        ctx.moveTo(b.x, b.y);
        ctx.lineTo(b.x - size * Math.cos(angle + offset), b.y - size * Math.sin(angle + offset));
      }
      ctx.stroke();
      break;
    }
    case "pen":
      for (const p of mark.points) ctx.lineTo(p.x, p.y);
      ctx.stroke();
      break;
    case "text":
      ctx.font = `600 ${22 * scale}px "Segoe UI", "Microsoft YaHei UI", sans-serif`;
      ctx.textBaseline = "top";
      ctx.fillText(mark.text ?? "", a.x, a.y);
      break;
    case "mosaic": {
      if (!r.w || !r.h) break;
      const tile = document.createElement("canvas");
      tile.width = Math.max(1, Math.floor(r.w / (13 * scale)));
      tile.height = Math.max(1, Math.floor(r.h / (13 * scale)));
      tile.getContext("2d")!.drawImage(ctx.canvas, r.x, r.y, r.w, r.h, 0, 0, tile.width, tile.height);
      ctx.imageSmoothingEnabled = false;
      ctx.drawImage(tile, r.x, r.y, r.w, r.h);
    }
  }
  ctx.restore();
}

export async function mountCapture(root: HTMLElement) {
  root.className = "capture-ui";
  root.innerHTML = `
    <div class="cap-view"><canvas></canvas></div>
    <div class="cap-region" hidden><span></span>${["nw", "n", "ne", "e", "se", "s", "sw", "w"].map((dir) => `<i data-dir="${dir}"></i>`).join("")}</div>
    <div class="cap-tips">${icons.capture} 拖动框选 · 单击选窗口 · Ctrl+A 全屏 · Esc 退出</div>
    <div class="cap-bar" role="toolbar" aria-label="截图工具" hidden>
      ${drawTools.map(([id, label, path]) => button(id, label, svg(path))).join("")}
      <button id="cap-color" title="切换标注颜色" aria-label="切换标注颜色"><i></i></button>
      ${button("undo", "撤销 (Ctrl+Z)", svg("M9 5 3 11l6 6M3 11h11q7 0 7 8"))}
      <b></b>
      ${button("scroll", "向下滚动截图", svg("M6 8V3h12v5M6 16v5h12v-5M12 7v10m-4-4 4 4 4-4"), "长截图")}
      ${button("translate", "识别英文并翻译", icons.globe, "翻译")}
      ${button("mp4", "录制无声 MP4 视频", svg("M3 6h12v12H3zM15 10l6-4v12l-6-4"), "MP4")}
      ${button("gif", "录制 GIF 动图", "", "GIF")}
      <b></b>
      ${button("save", "保存 PNG (Ctrl+S)", svg("M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4"))}
      ${button("exit", "取消 (Esc)", icons.x)}
      ${button("copy", "复制 (Enter)", svg("m5 12 4 4 10-10"), "复制")}
    </div>
    <div class="cap-mini" hidden><i></i><div><strong></strong><small></small></div>
      ${button("finish", "完成", "", "完成")}${button("discard", "放弃并关闭", icons.x)}</div>
    <div class="cap-alert" role="alert" hidden></div>
    <input class="cap-text" aria-label="输入标注" placeholder="输入文字后按 Enter" hidden>
    <dialog class="cap-translation">
      <div><strong>英文翻译</strong>${button("back", "返回截图", icons.x)}</div>
      <label>英文原文<textarea rows="4" aria-label="英文原文"></textarea></label>
      <div class="cap-result" role="status"></div>
      <small>点击「联网翻译」将上方文字发送至 MyMemory。图片仅在本机识别，请先移除敏感信息。</small>
      <div>${button("copy-original", "复制原文", "", "复制原文")}${button("copy-result", "复制译文", "", "复制译文")}${button("submit", "联网翻译", "", "联网翻译")}</div>
    </dialog>`;
  const el = <T extends HTMLElement = HTMLElement>(selector: string) => root.querySelector<T>(selector)!;
  const btn = (id: string) => el<HTMLButtonElement>("#cap-" + id);
  const canvas = el<HTMLCanvasElement>("canvas"),
    ctx = canvas.getContext("2d", { alpha: false })!;
  const view = el(".cap-view"),
    box = el(".cap-region"),
    bar = el(".cap-bar"),
    tips = el(".cap-tips");
  const input = el<HTMLInputElement>(".cap-text"),
    mini = el(".cap-mini"),
    alert = el(".cap-alert");
  const dialog = el<HTMLDialogElement>("dialog"),
    source = el<HTMLTextAreaElement>("textarea"),
    result = el(".cap-result");
  let photo = new Image(),
    windows: Region[] = [],
    monitors: Region[] = [];
  let current: Region | undefined;
  let selection: Region | null = null,
    hover: Region | null = null;
  let tool: Tool | null = null,
    active: Mark | null = null;
  const marks: Mark[] = [];
  let drag: { start: Point; initial: Region | null; dir: string } | null = null;
  let busy = false,
    long = false,
    mode = "",
    statusTimer = 0,
    errorTimer = 0;
  let color = 0;
  const colors = ["#ff414f", "#ffbc21", "#11c685", "#3686ff", "#ffffff", "#141821"];
  const scale = devicePixelRatio;
  const full = () => ({ x: 0, y: 0, w: canvas.width, h: canvas.height });
  function message(error: unknown) {
    clearTimeout(errorTimer);
    alert.textContent = String(error).replace(/^.*?CallError:\s*/, "");
    alert.hidden = false;
    errorTimer = window.setTimeout(() => (alert.hidden = true), 3500);
  }
  async function task(fn: () => Promise<void>) {
    if (busy) return;
    busy = true;
    try {
      await fn();
    } catch (err) {
      message(err);
    } finally {
      busy = false;
    }
  }
  async function load(data: string) {
    const img = new Image();
    img.src = "data:image/png;base64," + data;
    await img.decode();
    photo = img;
    canvas.width = img.naturalWidth;
    canvas.height = img.naturalHeight;
    draw();
  }
  function draw() {
    ctx.drawImage(photo, 0, 0);
    for (const mark of marks) paint(ctx, mark, scale);
    if (active) paint(ctx, active, scale);
    btn("undo").disabled = !marks.length;
  }
  function pointer(e: MouseEvent): Point {
    const b = canvas.getBoundingClientRect();
    return {
      x: clamp(Math.round(((e.clientX - b.left) * canvas.width) / b.width), canvas.width),
      y: clamp(Math.round(((e.clientY - b.top) * canvas.height) / b.height), canvas.height),
    };
  }
  function setTool(next: Tool | null) {
    tool = next;
    for (const [id] of drawTools) btn(id).setAttribute("aria-pressed", String(tool === id));
    box.style.cursor = tool ? "crosshair" : "move";
  }
  function layout() {
    if (mode) return;
    const r = selection ?? hover;
    box.hidden = !r || long;
    bar.hidden = !selection || !!drag || !!active || !input.hidden;
    tips.hidden = !!selection || !!drag;
    const sx = innerWidth / canvas.width,
      sy = innerHeight / canvas.height;
    const monitor = (!long && current) || full();
    const left = monitor.x * sx,
      topEdge = monitor.y * sy,
      right = left + monitor.w * sx,
      bottom = topEdge + monitor.h * sy;
    tips.style.left = alert.style.left = (left + right) / 2 + "px";
    tips.style.top = topEdge + 24 + "px";
    alert.style.bottom = innerHeight - bottom + monitor.h * sy * 0.16 + "px";
    dialog.style.left = (left + right) / 2 + "px";
    dialog.style.top = (topEdge + bottom) / 2 + "px";
    bar.style.maxWidth = Math.max(100, right - left - 20) + "px";
    if (!r) return;
    const x = r.x * sx,
      y = r.y * sy,
      w = r.w * sx,
      h = r.h * sy;
    box.classList.toggle("preview", !selection);
    Object.assign(box.style, { left: x + "px", top: y + "px", width: w + "px", height: h + "px" });
    el(".cap-region span").textContent = `${r.w} × ${r.h}`;
    el(".cap-region span").style.top = y < topEdge + 32 ? "8px" : "-30px";
    if (bar.hidden) return;
    const pad = 10;
    const positionY =
      y + h + bar.offsetHeight + pad * 2 < bottom
        ? y + h + pad
        : y > topEdge + bar.offsetHeight + pad * 2
          ? y - bar.offsetHeight - pad
          : bottom - bar.offsetHeight - pad;
    bar.style.top = (long ? pad : Math.max(positionY, topEdge + pad)) + "px";
    bar.style.left =
      (long
        ? (innerWidth - bar.offsetWidth) / 2
        : left +
          pad +
          clamp(x + w - bar.offsetWidth - left - pad, right - left - bar.offsetWidth - pad * 2)) + "px";
    for (const id of ["scroll", "mp4", "gif"]) {
      const button = btn(id);
      button.disabled = long || marks.length > 0;
      button.title = marks.length ? "请先撤销标注或重新框选" : button.getAttribute("aria-label")!;
    }
  }
  function select(r: Region | null) {
    selection = r;
    hover = null;
    active = null;
    drag = null;
    marks.length = 0;
    setTool(null);
    draw();
    layout();
  }
  function commitText(cancel = false) {
    if (input.hidden) return;
    if (!cancel && active && input.value.trim()) marks.push({ ...active, text: input.value });
    active = null;
    input.hidden = true;
    draw();
    layout();
  }
  input.onblur = () => commitText();
  root.onpointerdown = (e) => {
    if (
      mode ||
      busy ||
      e.button !== 0 ||
      (e.target as Element).closest("button,.cap-bar,dialog,input") ||
      dialog.open
    )
      return;
    if (!input.hidden) {
      commitText();
      return;
    }
    if (long && e.target !== canvas) return;
    const start = pointer(e);
    if (!long) current = monitors.find((m) => inside(m, start)) ?? current;
    const dir = (e.target as HTMLElement).dataset.dir;
    if (!dir && selection && inside(selection, start) && tool) {
      active = { tool, color: colors[color]!, points: [start] };
      if (tool === "text") {
        input.value = "";
        input.hidden = false;
        Object.assign(input.style, {
          left: clamp(e.clientX, innerWidth - input.offsetWidth) + "px",
          top: clamp(e.clientY, innerHeight - 46) + "px",
          color: colors[color],
        });
        input.focus();
        layout();
        return;
      }
    } else {
      if (long) return;
      const moving = selection && inside(selection, start);
      if (!dir && !moving) select(null);
      drag = { start, initial: selection, dir: dir ?? (moving ? "move" : "new") };
    }
    root.setPointerCapture(e.pointerId);
    layout();
  };
  root.onpointermove = (e) => {
    if (mode || busy || dialog.open || !input.hidden) return;
    const p = pointer(e);
    if (!long && (drag || !selection)) current = monitors.find((m) => inside(m, p)) ?? current;
    if (active) {
      if (active.tool === "pen") active.points.push(p);
      else active.points[1] = p;
      draw();
    } else if (drag) {
      const { initial: r, dir, start } = drag;
      if (!r) selection = rect(start, p);
      else if (dir === "move") {
        const next = {
          ...r,
          x: clamp(r.x + p.x - start.x, canvas.width - r.w),
          y: clamp(r.y + p.y - start.y, canvas.height - r.h),
        };
        if (selection)
          for (const m of marks)
            for (const pt of m.points) {
              pt.x += next.x - selection.x;
              pt.y += next.y - selection.y;
            }
        selection = next;
        if (marks.length) draw();
      } else
        selection = rect(
          { x: dir.includes("w") ? p.x : r.x, y: dir.includes("n") ? p.y : r.y },
          { x: dir.includes("e") ? p.x : r.x + r.w, y: dir.includes("s") ? p.y : r.y + r.h },
        );
      layout();
    } else if (!selection) {
      hover = windows.find((r) => inside(r, p)) ?? null;
      layout();
    }
  };
  root.onpointerup = (e) => {
    if (e.button !== 0 || mode || !input.hidden) return;
    if (active) {
      if (active.points.length > 1) marks.push(active);
      active = null;
      draw();
    }
    if (drag && (!selection || selection.w < 2 || selection.h < 2)) {
      selection = drag.initial ?? windows.find((r) => inside(r, drag!.start)) ?? full();
    }
    drag = null;
    layout();
  };
  root.onpointercancel = () => {
    drag = null;
    active = null;
    draw();
    layout();
  };
  root.oncontextmenu = (e) => {
    e.preventDefault();
    if (dialog.open || busy || mode) return;
    if (selection && !long) select(null);
    else void api.close();
  };
  for (const [id] of drawTools) btn(id).onclick = () => setTool(tool === id ? null : id);
  btn("color").onclick = () => {
    color = (color + 1) % colors.length;
    el("#cap-color i").style.background = colors[color]!;
  };
  btn("undo").onclick = () => {
    marks.pop();
    draw();
    layout();
  };
  function crop(ocr = false) {
    const r = selection!;
    const out = document.createElement("canvas");
    const factor = ocr ? Math.min(2, 4000 / Math.max(r.w, r.h)) : 1;
    out.width = Math.round(r.w * factor);
    out.height = Math.round(r.h * factor);
    out.getContext("2d")!.drawImage(canvas, r.x, r.y, r.w, r.h, 0, 0, out.width, out.height);
    return out.toDataURL("image/png").split(",")[1]!;
  }
  function output(save: boolean) {
    if (selection)
      void task(async () => {
        if (await api.export(crop(), save)) await api.close();
      });
  }
  btn("copy").onclick = () => output(false);
  btn("save").onclick = () => output(true);
  btn("exit").onclick = () => void api.close();
  root.ondblclick = (e) => {
    if (!mode && !tool && !long && !dialog.open && !(e.target as Element).closest("button,input,.cap-bar"))
      output(false);
  };

  let translationRequest = 0;
  dialog.onclose = () => translationRequest++;
  btn("translate").onclick = async () => {
    source.value = "";
    source.disabled = true;
    btn("submit").disabled = true;
    btn("copy-result").disabled = true;
    result.textContent = "正在本机识别英文…";
    dialog.showModal();
    const request = ++translationRequest;
    try {
      const recognized = await api.recognize(crop(true));
      if (request !== translationRequest) return;
      source.value = recognized;
      result.textContent = "请核对原文后再翻译。";
    } catch (e) {
      if (request === translationRequest) result.textContent = String(e);
    } finally {
      if (request === translationRequest) source.disabled = false;
      if (request === translationRequest) btn("submit").disabled = false;
    }
  };
  btn("back").onclick = () => dialog.close();
  btn("submit").onclick = async () => {
    const request = ++translationRequest;
    btn("submit").disabled = true;
    btn("copy-result").disabled = true;
    result.textContent = "正在翻译…";
    try {
      const translated = await api.translate(source.value);
      if (request !== translationRequest) return;
      result.textContent = translated;
      btn("copy-result").disabled = false;
    } catch (e) {
      if (request === translationRequest) result.textContent = String(e);
    } finally {
      if (request === translationRequest) btn("submit").disabled = false;
    }
  };
  btn("copy-original").onclick = () => void api.copyText(source.value).then(() => dialog.close());
  btn("copy-result").onclick = () => void api.copyText(result.textContent!).then(() => dialog.close());

  const title = el(".cap-mini strong"),
    hint = el(".cap-mini small");
  function controller(on: boolean) {
    root.classList.toggle("controlling", on);
    mini.hidden = !on;
    alert.hidden = true;
  }
  async function begin(kind: string) {
    if (!selection) return;
    const scroll = kind === "scroll";
    mode = kind;
    title.textContent = scroll ? "向下滚动选区内容" : "正在准备录制…";
    hint.textContent = scroll ? "保留部分重叠画面" : "仅录制画面";
    btn("finish").textContent = scroll ? "完成" : "停止并保存";
    btn("finish").disabled = true;
    controller(true);
    try {
      await api.begin(selection, kind);
    } catch (e) {
      mode = "";
      controller(false);
      layout();
      throw e;
    }
    btn("finish").disabled = false;
    const start = Date.now();
    async function tick() {
      try {
        const state = await api.tick();
        if (mode !== kind) return;
        const seconds = Math.floor((Date.now() - start) / 1000);
        const time = [Math.floor(seconds / 60), seconds % 60]
          .map((n) => String(n).padStart(2, "0"))
          .join(":");
        title.textContent = scroll
          ? `长截图 · ${selection!.w} × ${state.height}`
          : `${kind.toUpperCase()} 录制中 · ${time}`;
        hint.textContent = state.hint || (scroll ? "请在原窗口缓慢向下滚动" : "仅录制画面");
        statusTimer = window.setTimeout(tick, scroll ? 95 : 400);
      } catch (e) {
        title.textContent = scroll ? "长截图已暂停" : "录制中止";
        hint.textContent = String(e);
      }
    }
    void tick();
  }
  for (const id of ["scroll", "mp4", "gif"]) btn(id).onclick = () => void task(() => begin(id));
  btn("finish").onclick = () =>
    void task(async () => {
      clearTimeout(statusTimer);
      const scroll = mode === "scroll";
      mode = "done";
      title.textContent = scroll ? "正在拼接…" : "录制已停止";
      hint.textContent = scroll ? "请稍候" : "请选择保存位置";
      try {
        if (!scroll) {
          btn("finish").textContent = "另存为";
          if (await api.saveRecording()) await api.close();
          return;
        }
        const data = await api.finishScroll();
        await load(data);
        mode = "";
        long = true;
        controller(false);
        root.classList.add("cap-long");
        canvas.style.width = `${Math.min(innerWidth - 48, canvas.width / scale)}px`;
        select(full());
      } catch (e) {
        hint.textContent = String(e);
        if (scroll) mode = "scroll";
      }
    });
  let confirmDiscard = false;
  btn("discard").onclick = () => {
    if (mode === "scroll" || confirmDiscard) {
      void api.close();
      return;
    }
    confirmDiscard = true;
    btn("discard").textContent = "确认放弃";
    window.setTimeout(() => {
      confirmDiscard = false;
      btn("discard").innerHTML = icons.x;
    }, 3000);
  };
  window.onresize = layout;
  window.onkeydown = (e) => {
    if (dialog.open || busy) return;
    if (!input.hidden) {
      if (e.key === "Enter" || e.key === "Escape") {
        e.preventDefault();
        commitText(e.key === "Escape");
      }
      return;
    }
    if (mode) {
      if (e.key === "Enter") btn("finish").click();
      if (e.key === "Escape" && mode === "scroll") void api.close();
      return;
    }
    if (e.key === "Escape") {
      void api.close();
      return;
    }
    if (e.key === "Enter" || (e.ctrlKey && e.key === "c")) {
      e.preventDefault();
      output(false);
    }
    if (!e.ctrlKey) return;
    e.preventDefault();
    if (e.key === "s") output(true);
    if (e.key === "a" && !long) select(full());
    if (e.key === "z") btn("undo").click();
  };
  try {
    const frame = await api.frame();
    windows = frame.windows;
    monitors = frame.monitors ?? [];
    current = monitors[0];
    await load(frame.png);
    layout();
    await api.show();
  } catch (e) {
    await api.show();
    message(e);
    setTimeout(() => void api.close(), 3000);
  }
}
