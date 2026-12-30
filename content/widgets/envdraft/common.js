// Shared DOM, SVG, and control helpers for the EnvDraft post's widgets.
// All colours use CSS custom properties (--token), so light and dark themes
// switch automatically without redrawing.
export const SVG = "http://www.w3.org/2000/svg";
export const EN = document.documentElement.lang.startsWith("en");
export const still = matchMedia("(prefers-reduced-motion: reduce)");

const SVG_TAGS = new Set([
  "svg", "g", "rect", "path", "line", "circle", "text", "polyline",
  "polygon", "defs", "clipPath", "pattern", "tspan"
]);

export function el(tag, props = {}, ...children) {
  const [name, ...classes] = tag.split(".");
  const node = SVG_TAGS.has(name)
    ? document.createElementNS(SVG, name)
    : document.createElement(name);
  if (classes.length) node.setAttribute("class", classes.join(" "));
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k === "on") {
      for (const [ev, fn] of Object.entries(v)) node.addEventListener(ev, fn);
    } else if (k === "text") {
      node.textContent = v;
    } else {
      node.setAttribute(k, v === true ? "" : v);
    }
  }
  for (const c of children.flat()) {
    if (c != null && c !== false) node.append(c);
  }
  return node;
}

export function pills(items, current, onpick, cls = "") {
  const wrap = el("div.ed-pills" + (cls ? "." + cls : ""), { role: "group" });
  const buttons = items.map(([id, text]) =>
    el("button", {
      type: "button",
      "aria-pressed": String(id === current),
      "data-id": id,
      text,
      on: { click: () => pick(id) },
    })
  );
  const pick = id => {
    buttons.forEach(b =>
      b.setAttribute("aria-pressed", String(b.dataset.id === String(id)))
    );
    onpick(id);
  };
  wrap.append(...buttons);
  wrap.pick = pick;
  return wrap;
}

export function slider({
  label,
  min = 0,
  max = 1,
  step = 0.01,
  value = 0.5,
  format = v => v.toFixed(2),
  oninput,
}) {
  const out = el("output.ed-slider-val", { text: format(value) });
  const input = el("input", {
    type: "range",
    min,
    max,
    step,
    value,
    "aria-label": label,
  });
  const sync = () => {
    const pct = ((+input.value - min) / (max - min)) * 100;
    input.style.setProperty("--at", Math.max(0, Math.min(100, pct)) + "%");
  };
  input.addEventListener("input", () => {
    const v = +input.value;
    out.textContent = format(v);
    sync();
    oninput(v);
  });
  sync();
  const node = el(
    "label.ed-slider",
    {},
    el("span.ed-slider-lbl", { text: label }),
    input,
    out
  );
  node.set = v => {
    input.value = v;
    out.textContent = format(+v);
    sync();
  };
  return node;
}

export function whenSeen(node, fn) {
  if (still.matches || !("IntersectionObserver" in window)) return;
  const io = new IntersectionObserver(
    entries => {
      if (entries.some(e => e.isIntersecting)) {
        io.disconnect();
        fn();
      }
    },
    { threshold: 0.35 }
  );
  io.observe(node);
}
