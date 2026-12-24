document.getElementById("print").addEventListener("click", () => window.print());

const profile = document.querySelector(".resume");
profile.addEventListener("click", async e => {
  const button = e.target.closest("button[data-copy]");
  if (!button) return;
  const idle = button.dataset.idle ??= button.textContent;
  try {
    await navigator.clipboard.writeText(document.getElementById(button.dataset.copy).textContent.trim());
    button.textContent = profile.dataset.done;
  } catch {
    button.textContent = profile.dataset.error;
  }
  clearTimeout(button._timer);
  button._timer = setTimeout(() => button.textContent = idle, 1600);
});
