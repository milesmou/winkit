import { CaptureService as api } from "../mygo";

export function mountTranslation(
  dialog: HTMLDialogElement,
  btn: (name: string) => HTMLButtonElement,
  crop: () => string,
) {
  const source = dialog.querySelector("textarea")!;
  const result = dialog.querySelector<HTMLElement>(".cap-result")!;
  const progress = dialog.querySelector("progress")!;
  const note = dialog.querySelector("small")!;
  const initialNote = note.textContent;
  const submit = btn("submit");
  const original = btn("copy-original");
  const copy = btn("copy-result");
  let generation = 0;
  let worker: Worker | undefined;
  let preparing = false;
  let idle = 0;
  function release() {
    clearTimeout(idle);
    worker?.terminate();
    worker = undefined;
  }

  function update(busy: boolean) {
    source.readOnly = busy;
    submit.disabled = busy || !source.value.trim();
    original.disabled = !source.value.trim();
    if (!busy) progress.hidden = true;
  }

  function fail(error: unknown) {
    result.textContent = String(error).replace(/^.*?CallError:\s*/, "");
    update(false);
    submit.textContent = "重试";
  }

  async function translate() {
    clearTimeout(idle);
    const request = ++generation;
    const text = source.value.trim();
    copy.disabled = true;
    update(true);
    if (!text || text.length > 4000) {
      release();
      fail("请将原文控制在 1 到 4000 个字符之间。");
      return;
    }
    try {
      if (!worker) {
        result.textContent = "正在检查翻译引擎和模型…";
        preparing = true;
        let start = true;
        while (request === generation) {
          const p = await api.translationModel(start);
          if (request !== generation) return;
          start = false;
          if (p.state === "ready") break;
          if (p.state === "error" || p.state === "idle") {
            fail(p.error || "已停止下载，请重试。");
            return;
          }
          if (p.state === "downloading") {
            progress.hidden = false;
            progress.max = p.total;
            progress.value = p.done;
            const mb = (n: number) => (n / 1e6).toFixed(1);
            result.textContent = `${p.source} · 正在下载  ${mb(p.done)} / ${mb(p.total)} MB\n${p.source.startsWith("后台下载") ? "可在设置中管理后台下载。" : "关闭可暂停下载，下次使用时继续。"}`;
          }
          await new Promise(resolve => setTimeout(resolve, 250));
        }
        if (request !== generation) return;
        preparing = false;
        progress.hidden = true;
        note.textContent = "离线翻译已就绪。截图、原文和译文均在本机处理。";
        result.textContent = "正在加载英译中模型…";
        worker = new Worker(new URL("./translate.worker.ts", import.meta.url), { type: "module" });
      } else {
        result.textContent = "正在本机翻译…";
      }
      const failed = () => {
        if (request !== generation) return;
        release();
        fail("本机翻译失败，请缩短原文或更新 WebView2 后重试。");
      };
      worker.onerror = failed;
      worker.onmessage = ({ data }) => {
        if (request !== generation) return;
        if (data.error) return failed();
        if (data.translating) {
          result.textContent = "正在本机翻译…";
          return;
        }
        idle = window.setTimeout(release, 90000);
        result.textContent = data.text;
        copy.disabled = false;
        update(false);
        submit.textContent = "重新翻译";
      };
      worker.postMessage(text);
    } catch (error) {
      if (request === generation) fail(error);
    }
  }

  btn("translate").onclick = async () => {
    const request = ++generation;
    note.textContent = initialNote;
    source.value = "";
    submit.textContent = "离线翻译";
    copy.disabled = true;
    update(true);
    result.textContent = "正在本机识别英文…";
    dialog.showModal();
    try {
      const recognized = await api.recognize(crop());
      if (request !== generation) return;
      source.value = recognized;
      await translate();
    } catch (error) {
      if (request === generation) fail(error);
    }
  };
  source.oninput = () => {
    copy.disabled = true;
    result.textContent = "修改完成后，点击「离线翻译」。";
    submit.textContent = "离线翻译";
    update(false);
  };
  submit.onclick = () => void translate();
  btn("back").onclick = () => dialog.close();
  original.onclick = () => void api.copyText(source.value).then(() => dialog.close());
  copy.onclick = () => void api.copyText(result.textContent!).then(() => dialog.close());
  dialog.onclose = () => {
    generation++;
    release();
    if (preparing) void api.cancelModel();
    preparing = false;
    progress.hidden = true;
  };
}
