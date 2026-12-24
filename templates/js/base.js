// Every page: late fonts, the theme toggle and code copy buttons.
const root = document.documentElement;
// The page's "Late" font subsets (src/fonts.go) switch on at the first scroll,
// or soon after load; phones wait so the first paint keeps the network.
// They download first and switch on together, and the text in the middle of
// the screen is held in place: they reflow what fallback fonts laid out, and
// a page that changes height would otherwise jump, most of all at its end.
let fetching;
const late = () => fetching ??= Promise.all([...document.fonts].filter(f => f.family.includes("Late")).map(f => f.load().catch(() => {}))).then(() => {
  const anchor = scrollY > 0 && document.elementFromPoint(innerWidth / 2, innerHeight / 2), top = anchor && anchor.getBoundingClientRect().top;
  root.classList.add("late");
  if (anchor) scrollBy({ top: anchor.getBoundingClientRect().top - top, behavior: "instant" });
});
addEventListener("scroll", late, { once: true, passive: true });
addEventListener("load", () => setTimeout(late, matchMedia("(min-width:901px)").matches ? 0 : 1500));
const dark = () => (root.dataset.theme || (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light")) == "dark";
document.addEventListener("click", async e => {
  const button = e.target.closest("button");
  if (button?.matches(".theme")) {
    root.dataset.theme = dark() ? "light" : "dark";
    try { localStorage.setItem("theme", root.dataset.theme) } catch {}
  } else if (button?.matches(".copy")) {
    const idle = button.dataset.idle ??= button.textContent;
    const pre = button.closest(".code").querySelector("pre").cloneNode(true);
    pre.querySelectorAll(".ln").forEach(n => n.remove());
    try {
      await navigator.clipboard.writeText(pre.textContent);
      button.textContent = "{{copied}}";
    } catch {
      button.textContent = "{{failed}}";
    }
    clearTimeout(button._t);
    button._t = setTimeout(() => button.textContent = idle, 1600);
  }
});
