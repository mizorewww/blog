// Widget 1: Rate-based 3-lane decoding race on the 793-token Python refactoring
// turn (1-row AR vs stock Splash vs EnvDraft) + interactive master throughput
// equation explorer backed by M3 Max measured step timings.
import { el, EN, pills, slider, still, whenSeen } from "./common.js";

const TOTAL_TOKENS = 793;

// Illustrative miniature edit, with example token provenance:
// segments mark whether EnvDraft commits them via 32-row JSON-escaped copy
// ("acc"), target anchor/bonus ("tgt"), or DFlash2 neural draft + fix ("fix").
const STREAM_TOKENS = [
  ['{"path":', "tgt"], ['"rollout.py",', "acc"], ['"oldText":', "acc"],
  ['"def run(cfg):\\n', "acc"], ['    root = mkdtemp()\\n', "acc"],
  ['    write_fixture(root)\\n', "acc"], ['    env = build_env(root)\\n', "acc"],
  ['    proc = launch(env, cfg)\\n', "acc"], ['    return check(proc)",', "acc"],
  ['"newText":', "tgt"], ['"def ', "acc"], ['fixture', "fix"], ['(cfg):\\n', "acc"],
  ['    root = mkdtemp()\\n', "acc"], ['    write_fixture(root)\\n', "acc"],
  ['    return build_env(root)\\n\\n', "tgt"], ['def run(cfg):\\n', "acc"],
  ['    env = ', "acc"], ['fixture(cfg)\\n', "fix"],
  ['    proc = launch(env, cfg)\\n', "acc"], ['    return check(proc)"}', "acc"],
];

// Measured M3 Max single-lane step costs (ms) for widths 8, 16, and 32.
const WIDTH_COSTS = {
  8: { k: 7, ms: 19.54, label: EN ? "8 rows (k=7)" : "8 行 (k=7)" },
  16: { k: 15, ms: 24.86, label: EN ? "16 rows (k=15)" : "16 行 (k=15)" },
  32: { k: 31, ms: 39.11, label: EN ? "32 rows (k=31)" : "32 行 (k=31)" },
};

function expectedLen(alpha, k) {
  if (alpha >= 0.9999) return k + 1;
  return (1 - Math.pow(alpha, k + 1)) / (1 - alpha);
}

export default async function verify(stage) {
  // --- Part A: 3-lane decoding race (793 tokens)
  // AR: 84.91 tok/s -> 9.339 s, 793 passes
  // Splash (v1.0.0 replay): 215.23 tok/s -> 3.684 s, 149 passes
  // EnvDraft (v1.0.0 replay): 378.17 tok/s -> 2.097 s, 68 passes
  const LANES = [
    {
      id: "ar",
      cls: "ar",
      name: EN ? "1-row Autoregressive" : "单行自回归解码",
      sub: EN ? "Projected at the Terminal-Bench AR rate" : "按 Terminal-Bench 单行实测速度估算",
      tps: 84.91,
      totalS: 793 / 84.91,
      passes: 793,
    },
    {
      id: "splash",
      cls: "splash",
      name: EN ? "Stock Splash" : "原版 Splash",
      sub: EN ? "DFlash2 + raw lookup (≤16 rows)" : "DFlash2 + 原生查找 (≤16 行)",
      tps: 215.23,
      totalS: 3.684,
      passes: 149,
    },
    {
      id: "envdraft",
      cls: "envdraft highlight",
      name: "EnvDraft",
      sub: EN ? "JSON/AST bank + DFlash2 + 32-row Metal" : "环境候选 + DFlash2 + 32 行验证",
      tps: 378.17,
      totalS: 2.097,
      passes: 68,
    },
  ];

  // Default state shows t = 2.10 s (the exact moment EnvDraft finishes all 793 tokens!)
  // so the initial static render and screenshot immediately convey the 1.76x contrast.
  let elapsed = 2.097;
  let raf = 0;
  let lastTs = 0;

  const playBtn = el("button.ed-btn.primary", {
    type: "button",
    text: EN ? "▶ Replay Race" : "▶ 重播实时竞速",
  });
  const stepBtn = el("button.ed-btn", {
    type: "button",
    text: EN ? "+0.35 s Step" : "+0.35 秒单步",
  });
  const clockOut = el("span.ed-mono", {
    style: "font-size:12.5px;color:var(--muted)",
  });

  const laneRefs = LANES.map(l => {
    const stats = el("span.ed-lane-stats");
    const fill = el("div.ed-fill");
    const row = el(
      "div.ed-lane." + l.cls,
      {},
      el(
        "div.ed-lane-head",
        {},
        el(
          "span.ed-lane-title",
          {},
          l.name,
          el("span.ed-lane-tag", { text: l.sub })
        ),
        stats
      ),
      el("div.ed-track", {}, fill)
    );
    return { ...l, stats, fill, row };
  });

  const tokNodes = STREAM_TOKENS.map(([txt, kind]) =>
    el("span.ed-tok", { "data-kind": kind, text: txt })
  );

  const tapeBox = el(
    "div.ed-tape-box",
    {},
    el(
      "div.ed-tape-head",
      {},
      el("span", {
        text: EN
          ? "Illustrative edit and token sources"
          : "编辑参数和 token 来源示意",
      }),
      el(
        "span.ed-legend-dots",
        {},
        el(
          "span.ed-dot-item",
          {},
          el("i", { style: "background:var(--teal)" }),
          EN ? "Draft accepted" : "草稿命中"
        ),
        el(
          "span.ed-dot-item",
          {},
          el("i", { style: "background:var(--blue)" }),
          EN ? "Target anchor" : "目标锚点"
        ),
        el(
          "span.ed-dot-item",
          {},
          el("i", { style: "background:var(--clay)" }),
          EN ? "Target correction" : "分歧纠正"
        )
      )
    ),
    el("div.ed-stream", {}, ...tokNodes)
  );

  function renderRace() {
    const maxS = LANES[0].totalS;
    clockOut.textContent = EN
      ? `Wall clock: ${elapsed.toFixed(2)} s`
      : `解码墙钟：${elapsed.toFixed(2)} s`;
    for (const l of laneRefs) {
      const frac = Math.min(1, elapsed / l.totalS);
      const toks = Math.round(frac * TOTAL_TOKENS);
      const curPasses = Math.round(frac * l.passes);
      l.fill.style.width = (frac * 100).toFixed(1) + "%";
      l.stats.replaceChildren(
        el("b", { text: `${toks}/${TOTAL_TOKENS}` }),
        ` tok · ${curPasses} `,
        EN ? "passes · " : "步 · ",
        el("b", { text: `${l.tps.toFixed(0)} tok/s` })
      );
    }
    const envFrac = Math.min(1, elapsed / LANES[2].totalS);
    const litCount = Math.round(envFrac * tokNodes.length);
    tokNodes.forEach((node, idx) => {
      node.className =
        idx < litCount ? `ed-tok ${node.dataset.kind}` : "ed-tok";
    });
    if (elapsed >= maxS && raf) {
      cancelAnimationFrame(raf);
      raf = 0;
      playBtn.textContent = EN ? "▶ Replay Race" : "▶ 重播实时竞速";
    }
  }

  function tick(ts) {
    if (!lastTs) lastTs = ts;
    const dt = Math.min(0.1, (ts - lastTs) / 1000);
    lastTs = ts;
    elapsed = Math.min(LANES[0].totalS, elapsed + dt);
    renderRace();
    if (elapsed < LANES[0].totalS) {
      raf = requestAnimationFrame(tick);
    }
  }

  playBtn.addEventListener("click", () => {
    if (raf) {
      cancelAnimationFrame(raf);
      raf = 0;
      playBtn.textContent = EN ? "▶ Resume" : "▶ 继续";
      return;
    }
    if (elapsed >= LANES[0].totalS - 0.05 || Math.abs(elapsed - 2.097) < 0.02) {
      elapsed = 0;
    }
    lastTs = 0;
    playBtn.textContent = EN ? "⏸ Pause" : "⏸ 暂停";
    raf = requestAnimationFrame(tick);
  });

  stepBtn.addEventListener("click", () => {
    if (raf) {
      cancelAnimationFrame(raf);
      raf = 0;
      playBtn.textContent = EN ? "▶ Resume" : "▶ 继续";
    }
    elapsed = elapsed >= LANES[0].totalS - 0.05 ? 0.35 : Math.min(LANES[0].totalS, elapsed + 0.35);
    renderRace();
  });

  // --- Part B: Master Equation Explorer
  let widthM = 32;
  let alpha = 0.94;

  const widthPills = pills(
    [
      [8, WIDTH_COSTS[8].label],
      [16, WIDTH_COSTS[16].label],
      [32, WIDTH_COSTS[32].label],
    ],
    widthM,
    id => {
      widthM = +id;
      renderFormula();
    }
  );

  const alphaSlider = slider({
    label: EN ? "Conditional hit rate α" : "单位置条件命中率 α",
    min: 0.5,
    max: 0.99,
    step: 0.01,
    value: alpha,
    format: v => Math.round(v * 100) + "%",
    oninput: v => {
      alpha = v;
      renderFormula();
    },
  });

  const formulaSvg = el("svg.ed-svg", {
    role: "img",
    "aria-label": EN
      ? "Throughput curves across conditional hit rates for 8, 16, and 32 verification rows"
      : "8、16、32 行验证宽度在不同条件命中率下的吞吐曲线",
  });
  const kpiRow = el("div.ed-kpis");

  function renderFormula() {
    const W = 668, H = 176;
    const padL = 44, padR = 20, padT = 18, padB = 30;
    const pw = W - padL - padR, ph = H - padT - padB;
    formulaSvg.setAttribute("viewBox", `0 0 ${W} ${H}`);

    const xOf = a => padL + ((a - 0.5) / 0.5) * pw;
    const maxY = 850;
    const yOf = tps => padT + ph - Math.min(1, tps / maxY) * ph;

    const kids = [];
    for (const yv of [0, 200, 400, 600, 800]) {
      const yy = yOf(yv);
      kids.push(
        el("line", {
          x1: padL, x2: W - padR, y1: yy, y2: yy,
          stroke: "var(--grid)", "stroke-dasharray": yv ? "3 3" : null,
        }),
        el("text.mono", { x: padL - 6, y: yy + 3.5, "text-anchor": "end", text: String(yv) })
      );
    }
    for (const av of [0.5, 0.6, 0.7, 0.8, 0.9, 1.0]) {
      const xx = xOf(av);
      kids.push(
        el("text.mono", {
          x: xx, y: H - 8, "text-anchor": "middle",
          text: Math.round(av * 100) + "%",
        })
      );
    }
    kids.push(
      el("text", {
        x: padL, y: 11,
        text: EN ? "Predicted M3 Max tok/s = E[L] / T_cycle" : "理论吞吐 tok/s = E[L] / 单步耗时",
      })
    );

    const palette = { 8: "var(--stone)", 16: "var(--blue)", 32: "var(--teal)" };
    for (const m of [8, 16, 32]) {
      const cfg = WIDTH_COSTS[m];
      const pts = [];
      for (let i = 0; i <= 50; i++) {
        const a = 0.5 + (i / 50) * 0.499;
        const tps = (expectedLen(a, cfg.k) * 1000) / cfg.ms;
        pts.push(`${i === 0 ? "M" : "L"}${xOf(a).toFixed(1)} ${yOf(tps).toFixed(1)}`);
      }
      const active = m === widthM;
      kids.push(
        el("path", {
          d: pts.join(" "),
          fill: "none",
          stroke: active ? "var(--clay)" : palette[m],
          "stroke-width": active ? 2.6 : 1.5,
          opacity: active ? 1 : 0.55,
        })
      );
    }

    const cur = WIDTH_COSTS[widthM];
    const eL = expectedLen(alpha, cur.k);
    const curTps = (eL * 1000) / cur.ms;
    const cx = xOf(alpha), cy = yOf(curTps);
    kids.push(
      el("line", {
        x1: cx, x2: cx, y1: cy, y2: padT + ph,
        stroke: "var(--clay)", "stroke-dasharray": "3 3",
      }),
      el("circle", { cx, cy, r: 5, fill: "var(--clay)" }),
      el("text.mono.ink", {
        x: Math.min(W - padR - 42, Math.max(padL + 36, cx)),
        y: Math.max(padT + 12, cy - 9),
        "text-anchor": "middle",
        text: `${curTps.toFixed(0)} tok/s`,
      })
    );
    formulaSvg.replaceChildren(...kids);

    const kpi = (val, desc, cls = "") =>
      el("div.ed-kpi" + (cls ? "." + cls : ""), {}, el("b", { text: val }), el("span", { text: desc }));

    kpiRow.replaceChildren(
      kpi(
        `${eL.toFixed(2)} tok`,
        EN ? `Expected progress E[L] (max ${widthM})` : `单步期望推进 E[L]（上限 ${widthM}）`
      ),
      kpi(
        `${cur.ms.toFixed(2)} ms`,
        EN ? `Measured M3 Max ${widthM}-row cycle` : `M3 Max ${widthM} 行实测单步耗时`
      ),
      kpi(
        `${curTps.toFixed(1)} tok/s`,
        EN ? "Implied steady-state throughput" : "对应稳态解码吞吐",
        "good"
      )
    );
  }

  const card = el(
    "div.ed-card",
    {},
    el(
      "div.ed-top",
      {},
      el("div.ed-actions", {}, playBtn, stepBtn),
      clockOut
    ),
    el("div.ed-lanes", {}, ...laneRefs.map(l => l.row)),
    tapeBox,
    el("hr.ed-divider"),
    el("div.ed-controls-row", {}, widthPills, alphaSlider),
    formulaSvg,
    kpiRow
  );

  stage.append(card);
  renderRace();
  renderFormula();

  whenSeen(card, () => {
    // Autoplay once when scrolled into view unless user prefers reduced motion
    elapsed = 0;
    lastTs = 0;
    playBtn.textContent = EN ? "⏸ Pause" : "⏸ 暂停";
    raf = requestAnimationFrame(tick);
  });
}
