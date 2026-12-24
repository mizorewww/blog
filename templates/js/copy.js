// Code blocks and citations share one copy action.
document.addEventListener("click", async e => {
  const button = e.target.closest("button.copy");
  if (!button) return;
  const idle = button.dataset.idle ??= button.textContent;
  const pre = button.closest(".code").querySelector("pre").cloneNode(true);
  pre.querySelectorAll(".ln").forEach(n => n.remove());
  try {
    await navigator.clipboard.writeText(pre.textContent);
    button.textContent = button.dataset.done || "{{copied}}";
  } catch {
    button.textContent = button.dataset.error || "{{failed}}";
  }
  clearTimeout(button._t);
  button._t = setTimeout(() => button.textContent = idle, 1600);
});
