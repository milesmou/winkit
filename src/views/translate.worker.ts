import { env, pipeline, type TranslationPipeline } from "@huggingface/transformers";
import mjs from "../../node_modules/onnxruntime-web/dist/ort-wasm-simd-threaded.mjs?url";
import wasm from "../../node_modules/onnxruntime-web/dist/ort-wasm-simd-threaded.wasm?url";

// WinKit's private WebView protocol serves only the verified model files.
env.localModelPath = "http://winkitmodel.localhost/";
env.allowRemoteModels = false;
env.allowLocalModels = true;
env.useBrowserCache = false;
env.backends.onnx.wasm!.numThreads = 1;
env.backends.onnx.wasm!.wasmPaths = {
  wasm: new URL(wasm, self.location.href).href,
  mjs: new URL(mjs, self.location.href).href,
};

let translator: TranslationPipeline | undefined;

// Keep each encoder input below Marian's 512-token limit, preferring
// complete sentences. OCR often produces a single line for several paragraphs.
function* segments(line: string) {
  let rest = line.trim();
  while (rest.length > 350) {
    const head = rest.slice(0, 350);
    const end = Math.max(head.lastIndexOf(". "), head.lastIndexOf("? "), head.lastIndexOf("! "));
    const space = head.lastIndexOf(" ");
    const split = end > 0 ? end + 1 : space > 0 ? space : head.length;
    yield rest.slice(0, split);
    rest = rest.slice(split).trimStart();
  }
  if (rest) yield rest;
}

self.onmessage = async ({ data }: MessageEvent<string>) => {
  try {
    translator ??= await pipeline<"translation">("translation", "opus-mt-en-zh", {
      device: "wasm", dtype: "q8", local_files_only: true,
    });
    const lines: string[] = [];
    for (const line of data.split(/\r?\n/)) {
      let translated = "";
      for (const chunk of segments(line)) {
        self.postMessage({ translating: true });
        const result = await translator(chunk, {
          num_beams: 1,
          max_new_tokens: 480,
          do_sample: false,
        } as Parameters<TranslationPipeline>[1]);
        const first = result[0];
        if (!first || Array.isArray(first) || !first.translation_text.trim()) throw Error("empty translation");
        translated += first.translation_text.trim();
      }
      lines.push(translated.replace(/ +([，。？！、：；）])/g, "$1").replace(/([。！？]) +(?=\p{Script=Han})/gu, "$1"));
    }
    self.postMessage({ text: lines.join("\n") });
  } catch {
    self.postMessage({ error: true });
  }
};
