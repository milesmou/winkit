let stackEl: HTMLDivElement | null = null;

function ensureStack(): HTMLDivElement {
  if (stackEl && document.body.contains(stackEl)) return stackEl;
  stackEl = document.createElement("div");
  stackEl.className = "toast-stack";
  document.body.appendChild(stackEl);
  return stackEl;
}

export function showToast(message: string, kind: "info" | "success" | "error" = "info", durationMs = 3200) {
  const stack = ensureStack();
  const el = document.createElement("div");
  el.className = `toast toast-${kind}`;
  el.setAttribute("role", kind === "error" ? "alert" : "status");
  el.textContent = message.replace(/^(?:Error: |CallError: )+/,"");
  while (stack.childElementCount >= 3) stack.firstElementChild?.remove();
  stack.appendChild(el);
  window.setTimeout(() => {
    el.style.opacity = "0";
    el.style.transition = "opacity 0.16s ease";
    window.setTimeout(() => el.remove(), 180);
  }, durationMs);
}
