// Every page: late fonts and the theme toggle.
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
  // A zero-distance scroll would cancel an in-progress jump to an anchor.
  const shift = anchor && anchor.getBoundingClientRect().top - top;
  if (shift) scrollBy({ top: shift, behavior: "instant" });
});
addEventListener("scroll", late, { once: true, passive: true });
addEventListener("load", () => setTimeout(late, matchMedia("(min-width:901px)").matches ? 0 : 1500));
const dark = () => (root.dataset.theme || (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light")) == "dark";
document.querySelector(".theme").addEventListener("click", () => {
  root.dataset.theme = dark() ? "light" : "dark";
  try { localStorage.setItem("theme", root.dataset.theme) } catch {}
});

// Keep each page's text in place while it fades. Cross-fade translations.
const main = document.querySelector("main");
addEventListener("pageswap", e => {
  if (e.viewTransition) main.style.viewTransitionName = "main-old";
});
addEventListener("pagereveal", e => {
  main.style.viewTransitionName = "";
  if (!e.viewTransition) return;
  const from = window.navigation?.activation?.from?.url;
  const other = document.querySelector("a[hreflang]");
  if (from && other && new URL(from).pathname == other.pathname) e.viewTransition.types?.add("swap");
});
