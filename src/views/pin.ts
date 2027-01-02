import { CaptureService as api } from "../mygo";
import { icons } from "../components/icons";
import "../styles/pin.css";

export async function mountPin(root: HTMLElement) {
  root.className = "pin-window";
  root.innerHTML = `<img alt="贴图" draggable="false"><div class="pin-tools">
    <button data-pin="copy" title="复制原图 (Ctrl+C)">${icons.capture}</button>
    <button data-pin="zoom" title="原始大小 (Ctrl+0)">1:1</button>
    <button data-pin="close" title="关闭 (Esc)">${icons.x}</button>
  </div><output hidden></output>`;
  const img = root.querySelector("img")!;
  const output = root.querySelector("output")!;
  let opacity = 100, timer = 0;
  function tip(text: string) {
    output.textContent = text;
    output.hidden = false;
    clearTimeout(timer);
    timer = window.setTimeout(() => output.hidden = true, 1500);
  }
  async function act(action: string, value = 100) {
    try {
      await api.pinAction(action, value);
      if (action === "copy") tip("已复制");
    } catch (e) { tip(String(e).replace(/^CallError: /, "")); }
  }
  root.onclick = e => {
    const action = (e.target as Element).closest<HTMLElement>("[data-pin]")?.dataset.pin;
    if (action) void act(action);
  };
  window.onkeydown = e => {
    const action = e.key === "Escape" ? "close" : e.ctrlKey ? ({c:"copy",s:"save","0":"zoom"} as Record<string,string>)[e.key.toLowerCase()] : "";
    if (action) { e.preventDefault(); void act(action); }
  };
  window.addEventListener("wheel", e => {
    e.preventDefault();
    if (e.ctrlKey) {
      opacity = Math.max(20, Math.min(100, opacity + (e.deltaY > 0 ? -10 : 10)));
      void act("opacity", opacity);
      tip("不透明度 " + opacity + "%");
    } else {
      const current = Math.min(innerWidth/img.naturalWidth, innerHeight/img.naturalHeight) * devicePixelRatio;
      void act("zoom", Math.round(current * (e.deltaY > 0 ? 85 : 118)));
    }
  }, { passive: false });
  try {
    img.src = "data:image/png;base64," + await api.pinImage();
    await img.decode();
    await act("show");
    if (innerWidth > 245 && innerHeight > 84) tip("滚轮缩放 · Ctrl + 滚轮调透明度");
  } catch { await act("close"); }
}