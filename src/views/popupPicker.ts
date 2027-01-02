import { CaptureService as capture, PopupService, type Region } from "../mygo";
import { icons } from "../components/icons";
import "../styles/capture.css";

// Only the index of the topmost window in the frozen desktop goes to Go.
export async function mountPicker(root: HTMLElement) {
  root.className = "capture-ui";
  root.innerHTML = `<div class="cap-view"><canvas></canvas></div>
    <div class="cap-region preview" hidden><span>点击选取弹窗</span></div>
    <div class="cap-tips">${icons.shield}单击要拦截的弹窗 · 右键或 Esc 取消</div>
    <div class="cap-alert" role="alert" hidden></div>`;
  const canvas = root.querySelector("canvas")!;
  const box = root.querySelector<HTMLElement>(".cap-region")!;
  const tips = root.querySelector<HTMLElement>(".cap-tips")!;
  const alert = root.querySelector<HTMLElement>(".cap-alert")!;
  let busy = false;
  let timer = 0;
  function message(err: unknown) {
    alert.textContent = String(err).replace(/^CallError: /, "");
    alert.hidden = false;
    clearTimeout(timer);
    timer = window.setTimeout(() => alert.hidden = true, 3300);
  }
  const cancel = () => { if (!busy) void capture.close(); };
  window.onkeydown = e => { if (e.key === "Escape") cancel(); };
  root.oncontextmenu = e => { e.preventDefault(); cancel(); };
  try {
    const frame = await capture.frame();
    const img = new Image();
    img.src = "data:image/png;base64," + frame.png;
    await img.decode();
    canvas.width = img.naturalWidth;
    canvas.height = img.naturalHeight;
    canvas.getContext("2d")!.drawImage(img, 0, 0);
    function highlight(x: number, y: number) {
      const sx = innerWidth / canvas.width, sy = innerHeight / canvas.height;
      const hit = (r: Region) => x >= r.x && y >= r.y && x < r.x + r.w && y < r.y + r.h;
      const screen = frame.monitors.find(hit) ?? frame.monitors[0];
      if (screen) {
        tips.style.left = alert.style.left = (screen.x + screen.w / 2) * sx + "px";
        tips.style.top = screen.y * sy + 24 + "px";
        alert.style.bottom = innerHeight - (screen.y + screen.h * .85) * sy + "px";
      }
      const index = frame.windows.findIndex(hit);
      const r = frame.windows[index];
      box.hidden = !r;
      if (r) {
        Object.assign(box.style, { left: r.x * sx + "px", top: r.y * sy + "px", width: r.w * sx + "px", height: r.h * sy + "px" });
        box.querySelector("span")!.style.top = r.y * sy < 34 ? "8px" : "-30px";
      }
      return index;
    }
    const pick = (e: MouseEvent) => highlight(e.clientX * canvas.width / innerWidth, e.clientY * canvas.height / innerHeight);
    root.onpointermove = e => { if (!busy) pick(e); };
    root.onclick = async e => {
      if (busy) return;
      const index = pick(e);
      if (index < 0) return message("这里没有可选的窗口");
      busy = true;
      alert.hidden = true;
      try {
        if (await PopupService.select(index)) await capture.close();
      } catch (err) { message(err); } finally { busy = false; }
    };
    highlight(frame.pointer.x, frame.pointer.y);
    await capture.show();
  } catch (err) {
    await capture.show();
    message(err);
    setTimeout(cancel, 3000);
  }
}
