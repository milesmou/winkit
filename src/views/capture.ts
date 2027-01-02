import { CaptureService as api, type Region } from "../mygo";
import { icons } from "../components/icons";
import "../styles/capture.css";
import { mountTranslation } from "./captureTranslation";
import { mountControls } from "./captureControls";

type Point = { x: number; y: number };
type Tool = "box" | "arrow" | "pen" | "mosaic" | "text";
type Mark = { tool: Tool; color: string; points: Point[]; text?: string };
const clamp = (n: number, max: number) => Math.min(Math.max(n, 0), Math.max(max, 0));
const inside = (r: Region, p: Point) => p.x >= r.x && p.y >= r.y && p.x < r.x + r.w && p.y < r.y + r.h;
// Only snap to visible edges. The frozen windows are in front-to-back order.
function snap(p: Point, windows: Region[], radius: number): Point {
  const next = { ...p };
  let dx = radius, dy = radius;
  for (let i = 0; i < windows.length; i++) {
    const r = windows[i]!;
    const covered = (x: number, y: number) => windows.some((w, j) => j < i && inside(w, { x, y }));
    const x = clamp(p.x - r.x, r.w - 1) + r.x;
    const y = clamp(p.y - r.y, r.h - 1) + r.y;
    if (Math.abs(p.y - y) <= radius) {
      for (const edge of [r.x, r.x + r.w]) {
        const d = Math.abs(edge - p.x);
        if (d < dx && !covered(edge === r.x ? edge : edge - 1, y)) {
          dx = d;
          next.x = edge;
        }
      }
    }
    if (Math.abs(p.x - x) <= radius) {
      for (const edge of [r.y, r.y + r.h]) {
        const d = Math.abs(edge - p.y);
        if (d < dy && !covered(x, edge === r.y ? edge : edge - 1)) {
          dy = d;
          next.y = edge;
        }
      }
    }
  }
  return next;
}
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
    <div class="cap-tips">${icons.capture} 单击选窗口 · 拖动框选 · 按住 Shift 关闭吸附 · Esc 退出</div>
    <div class="cap-bar" role="toolbar" aria-label="截图工具" hidden>
      ${drawTools.map(([id, label, path]) => button(id, label, svg(path))).join("")}
      <button id="cap-color" title="切换标注颜色" aria-label="切换标注颜色"><i></i></button>
      ${button("undo", "撤销 (Ctrl+Z)", svg("M9 5 3 11l6 6M3 11h11q7 0 7 8"))}
      <b></b>
      ${button("scroll", "向下滚动截图", svg("M6 8V3h12v5M6 16v5h12v-5M12 7v10m-4-4 4 4 4-4"), "长截图")}
      ${button("ocr", "提取文字 (Ctrl+T)", svg("M3 8V3h5m8 0h5v5M3 16v5h5m8 0h5v-5M8 8h8m-4 0v9"), "提取")}
      ${button("translate", "识别英文并翻译", icons.globe, "翻译")}
      ${button("record", "录制 MP4 视频或 GIF 动图", svg("M3 6h12v12H3zM15 10l6-4v12l-6-4"), "录屏")}
      <b></b>
      ${button("pin", "贴图 (Ctrl+P)", svg("M8 3h8m-7 0v6l-4 5h14l-4-5V3m-3 11v7"), "贴图")}
      ${button("save", "保存 PNG (Ctrl+S)", svg("M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4"))}
      ${button("exit", "取消 (Esc)", icons.x)}
      ${button("copy", "复制 (Enter)", svg("m5 12 4 4 10-10"), "复制")}
    </div>
    <div class="cap-alert" role="alert" hidden></div>
    <input class="cap-text" aria-label="输入标注" placeholder="输入文字后按 Enter" hidden>
    <dialog class="cap-translation">
      <div><strong>英文 → 简体中文</strong>${button("back", "返回截图", icons.x)}</div>
      <label>英文原文<textarea rows="4" maxlength="4000" aria-label="英文原文"></textarea></label>
      <div class="cap-result" role="status"></div>
      <progress hidden aria-label="离线翻译资源下载进度"></progress>
      <small>首次翻译自动下载引擎和模型，共约 131 MB。截图和文字仅在本机处理。</small>
      <div>${button("copy-original", "复制原文", "", "复制原文")}${button("copy-result", "复制译文", "", "复制译文")}${button("submit", "离线翻译", "", "离线翻译")}</div>
    </dialog>`;
  const ocr = document.createElement("dialog");
  ocr.className = "cap-translation cap-ocr";
  ocr.innerHTML = `<div><strong>提取文字</strong><select aria-label="识别语言"><option value="auto">系统语言</option><option value="zh">中文</option><option value="en">英语</option></select></div>
    <textarea rows="9" aria-label="识别结果" spellcheck="false"></textarea><small role="status"></small>
    <div><button id="ocr-cancel">返回截图</button><button id="ocr-retry">重新识别</button><button id="ocr-copy">复制文字</button></div>`;
  root.append(ocr);
  const el = <T extends HTMLElement = HTMLElement>(selector: string) => root.querySelector<T>(selector)!;
  const btn = (id: string) => el<HTMLButtonElement>("#cap-" + id);
  const canvas = el<HTMLCanvasElement>("canvas"),
    ctx = canvas.getContext("2d", { alpha: false })!;
  const view = el(".cap-view"),
    box = el(".cap-region"),
    bar = el(".cap-bar"),
    tips = el(".cap-tips");
  const input = el<HTMLInputElement>(".cap-text"),
    alert = el(".cap-alert");
  const dialog = el<HTMLDialogElement>("dialog");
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
    errorTimer = 0;
  let color = 0;
  const colors = ["#ff414f", "#ffbc21", "#11c685", "#3686ff", "#ffffff", "#141821"];
  let scale = devicePixelRatio;
  const full = () => ({ x: 0, y: 0, w: canvas.width, h: canvas.height });
  let last: Point | undefined;
  const pick = (p: Point) => windows.find(r => inside(r, p)) ?? monitors.find(m => inside(m, p)) ?? full();
  function preview(p: Point, bypass: boolean) {
    last = p;
    current = monitors.find(m => inside(m, p)) ?? current;
    hover = bypass ? null : pick(p);
    layout();
  }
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
    if (controls.active) return;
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
    for (const panel of root.querySelectorAll<HTMLDialogElement>("dialog")) {
      panel.style.maxWidth = Math.max(100,right-left-28)+"px";
      panel.style.maxHeight = Math.max(100,bottom-topEdge-28)+"px";
      panel.style.left = (left + right) / 2 + "px";
      panel.style.top = (topEdge + bottom) / 2 + "px";
    }
    bar.style.maxWidth = Math.max(100, right - left - 20) + "px";
    if (!r) return;
    const x = r.x * sx,
      y = r.y * sy,
      w = r.w * sx,
      h = r.h * sy;
    box.classList.toggle("preview", !selection);
    Object.assign(box.style, { left: x + "px", top: y + "px", width: w + "px", height: h + "px" });
    const label = el(".cap-region span");
    const size = `${r.w} × ${r.h}`;
    if (label.textContent !== size) label.textContent = size;
    label.style.top = (y < topEdge + 32 ? topEdge + 8 - Math.min(y,topEdge) : -30) + "px";
    label.style.left = (left + clamp(x-left, right-left-label.offsetWidth-4) - x) + "px";
    if (bar.hidden) return;
    const pad = 10;
    const positionY = y + h + bar.offsetHeight + pad * 2 < bottom
      ? y + h + pad
      : Math.min(y, bottom) - bar.offsetHeight - pad;
    const barTop = positionY >= topEdge + pad ? positionY : bottom - bar.offsetHeight - pad;
    bar.style.top = (long ? pad : Math.max(barTop, topEdge + pad)) + "px";
    bar.style.left =
      (long
        ? (innerWidth - bar.offsetWidth) / 2
        : left +
          pad +
          clamp(x + w - bar.offsetWidth - left - pad, right - left - bar.offsetWidth - pad * 2)) + "px";
    for (const id of ["scroll", "record"]) {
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
      controls.active ||
      busy ||
      e.button !== 0 ||
      (e.target as Element).closest("button,.cap-bar,dialog,input") ||
      dialog.open || ocr.open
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
    if (controls.active || busy || dialog.open || ocr.open || !input.hidden) return;
    let p = pointer(e);
    last = p;
    if (!long && (drag || !selection)) current = monitors.find((m) => inside(m, p)) ?? current;
    if (active) {
      if (active.tool === "pen") active.points.push(p);
      else active.points[1] = p;
      draw();
    } else if (drag) {
      const { initial: r, dir, start } = drag;
      const align = (pt: Point) => e.shiftKey || long ? pt : snap(pt, windows, 6 * scale);
      if (!r) {
        selection = Math.hypot(start.x - p.x, start.y - p.y) < 4 * scale ? null : rect(align(start), align(p));
        if (selection && (selection.w < 2 || selection.h < 2)) selection = rect(start, p);
      } else if (dir === "move") {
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
      } else {
        p = align(p);
        selection = rect(
          { x: dir.includes("w") ? p.x : r.x, y: dir.includes("n") ? p.y : r.y },
          { x: dir.includes("e") ? p.x : r.x + r.w, y: dir.includes("s") ? p.y : r.y + r.h },
        );
      }
      layout();
    } else if (!selection) {
      preview(p, e.shiftKey);
    }
  };
  root.onpointerup = (e) => {
    if (e.button !== 0 || controls.active || !input.hidden) return;
    if (active) {
      if (active.points.length > 1) marks.push(active);
      active = null;
      draw();
    }
    if (drag && (!selection || selection.w < 2 || selection.h < 2)) {
      selection = drag.initial ?? (e.shiftKey ? null : pick(drag.start));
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
    if (dialog.open || ocr.open || busy || controls.active) return;
    if (selection && !long) { select(null); preview(pointer(e), e.shiftKey); }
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
  btn("pin").onclick = () => void task(async () => {
    if (!selection) return;
    await api.pin(crop());
    await api.close();
  });
  btn("save").onclick = () => output(true);
  btn("exit").onclick = () => void api.close();
  root.ondblclick = (e) => {
    if (
      !controls.active &&
      !tool &&
      !long &&
      !dialog.open && !ocr.open &&
      !(e.target as Element).closest("button,input,.cap-bar")
    )
      output(false);
  };

  mountTranslation(dialog, btn, () => crop(true));
  const language = ocr.querySelector("select")!;
  const text = ocr.querySelector("textarea")!;
  const note = ocr.querySelector("small")!;
  const copyText = el<HTMLButtonElement>("#ocr-copy");
  let generation = 0;
  async function extract() {
    const job = ++generation;
    copyText.disabled = text.readOnly = true;
    text.value = "";
    note.textContent = "正在本机识别…";
    try {
      const value = await api.extractText(crop(true), language.value);
      if (job !== generation) return;
      text.value = value;
      note.textContent = "可直接修改识别结果，或切换语言重新识别。";
      text.readOnly = copyText.disabled = false;
      text.focus();
    } catch (e) {
      if (job === generation) note.textContent = String(e).replace(/^CallError: /, "");
    }
  }
  btn("ocr").onclick = () => { ocr.showModal(); void extract(); };
  ocr.onclose = () => { generation++; text.value = ""; };
  el("#ocr-cancel").onclick = () => ocr.close();
  el("#ocr-retry").onclick = language.onchange = () => void extract();
  text.oninput = () => copyText.disabled = !text.value.trim();
  copyText.onclick = async () => {
    try { await api.copyText(text.value); ocr.close(); message("已复制文字"); }
    catch (err) { note.textContent = String(err); }
  };

  const controls = mountControls(root, {
    selection: () => selection,
    restore: layout,
    error: message,
    async editLong(png) {
      await load(png);
      long = true;
      root.classList.add("cap-long");
      canvas.style.width = `${Math.min(innerWidth - 48, canvas.width / scale)}px`;
      select(full());
    },
  });
  window.onresize = () => { scale = devicePixelRatio; layout(); };
  window.onkeydown = (e) => {
    if (dialog.open || ocr.open || busy) return;
    if (!input.hidden) {
      if (e.key === "Enter" || e.key === "Escape") {
        e.preventDefault();
        commitText(e.key === "Escape");
      }
      return;
    }
    if (controls.active) {
      controls.key(e);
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
    if (selection && e.key === "p") btn("pin").click();
    if (selection && e.key === "t") btn("ocr").click();
    if (e.key === "s") output(true);
    if (e.key === "a" && !long) select(full());
    if (e.key === "z") btn("undo").click();
  };
  const shiftPreview = (e: KeyboardEvent) => {
    if (e.key === "Shift" && last && !selection && !drag && !long && !busy && !controls.active) preview(last, e.shiftKey);
  };
  window.addEventListener("keydown", shiftPreview);
  window.addEventListener("keyup", shiftPreview);
  try {
    const frame = await api.frame();
    windows = frame.windows;
    monitors = frame.monitors ?? [];
    current = monitors[0];
    await load(frame.png);
    if (frame.pointer && inside(full(), frame.pointer)) preview(frame.pointer, false);
    else layout();
    await api.show();
  } catch (e) {
    await api.show();
    message(e);
    setTimeout(() => void api.close(), 3000);
  }
}
