// Widget 2: Two-tab interactive explorer for 32-row physical Metal verification.
// Tab 1: Animated playback of the real 24-step, 518-token reply (turn19.csv),
//        showing 8 -> 16 -> 32 row escalation, 13x32 burst (641.5 tok/s), and
//        step 18 diff miss (2/32 tokens, 42.4 tok/s).
// Tab 2: Controlled fault-injection explorer (width.csv) across first-error
//        positions 1..31 + all-match, and the 56.6% break-even line.
import { el, EN, pills, slider } from "./common.js";

// Exact measurements from release/evidence/turn19.csv (v105 single turn 19, 518 tokens)
const TURN19 = [
  [1, 8, 8, 1, 21.096],
  [2, 16, 16, 0, 27.254],
  [3, 16, 16, 0, 27.704],
  [4, 16, 16, 0, 28.431],
  [5, 32, 32, 0, 48.743],
  [6, 32, 32, 0, 49.052],
  [7, 32, 32, 0, 50.478],
  [8, 32, 32, 0, 49.910],
  [9, 32, 32, 0, 51.821],
  [10, 32, 32, 0, 51.106],
  [11, 32, 32, 0, 49.780],
  [12, 32, 32, 0, 50.308],
  [13, 32, 32, 0, 50.909],
  [14, 32, 32, 0, 50.160],
  [15, 32, 32, 0, 49.901],
  [16, 32, 32, 0, 50.018],
  [17, 32, 32, 0, 46.276],
  [18, 32, 2, 0, 47.164],
  [19, 8, 8, 1, 19.098],
  [20, 16, 2, 0, 29.258],
  [21, 8, 6, 1, 21.470],
  [22, 8, 6, 1, 21.587],
  [23, 8, 8, 1, 21.285],
  [24, 14, 14, 0, 27.501],
];

// Exact 2-restart means from release/evidence/width.csv (controlled '!' injection)
const FAULT_CASES = [
  { pos: 1, retained: 1, splitMs: 24.69, wideMs: 38.87, blocks: "16" },
  { pos: 4, retained: 4, splitMs: 25.55, wideMs: 39.77, blocks: "16" },
  { pos: 8, retained: 8, splitMs: 25.87, wideMs: 39.32, blocks: "16" },
  { pos: 12, retained: 12, splitMs: 25.19, wideMs: 38.91, blocks: "16" },
  { pos: 16, retained: 16, splitMs: 23.90, wideMs: 39.96, blocks: "16" },
  { pos: 24, retained: 24, splitMs: 49.34, wideMs: 39.92, blocks: "16+16" },
  { pos: 31, retained: 31, splitMs: 49.25, wideMs: 38.68, blocks: "16+16" },
  { pos: 0, retained: 32, splitMs: 50.65, wideMs: 37.48, blocks: "16+16" },
];

export default async function burst(stage) {
  let tab = "trace";
  let curStep = 17; // 0-indexed -> Step 18 (the dramatic 2/32 boundary!) as rich default highlight
  let timer = 0;
  let faultIdx = 4; // pos 16 (anchor check boundary!) or let's use idx 5 (pos 24) / idx 4 (pos 16)
  let probP = 0.72;

  const tabPills = pills(
    [
      ["trace", EN ? "24-Step Reply Playback" : "真实回复 24 步解码回放"],
      ["fault", EN ? "16 vs 32 Fault Injection & 56.6% Rule" : "16 vs 32 行故障注入与盈亏边界"],
    ],
    tab,
    id => {
      stopPlay();
      tab = id;
      render();
    }
  );

  const body = el("div");
  const card = el("div.ed-card", {}, el("div.ed-top", {}, tabPills), body);
  stage.append(card);

  function stopPlay() {
    if (timer) {
      clearInterval(timer);
      timer = 0;
    }
  }

  function renderTrace() {
    const playBtn = el("button.ed-btn.primary", {
      type: "button",
      text: timer
        ? EN ? "⏸ Pause" : "⏸ 暂停"
        : EN ? "▶ Play All 24 Steps" : "▶ 逐步播放 24 步",
      on: {
        click: () => {
          if (timer) {
            stopPlay();
            render();
            return;
          }
          curStep = 0;
          timer = setInterval(() => {
            if (curStep < TURN19.length - 1) {
              curStep++;
              render();
            } else {
              stopPlay();
              render();
            }
          }, 380);
          render();
        },
      },
    });

    const W = 668, H = 198;
    const padL = 36, padR = 14, padT = 22, padB = 28;
    const pw = W - padL - padR, ph = H - padT - padB;
    const svg = el("svg.ed-svg", {
      viewBox: `0 0 ${W} ${H}`,
      role: "img",
      "aria-label": EN
        ? "Verified rows vs committed tokens across 24 decoding steps"
        : "24 个验证步的物理验证行数与实际提交 token 数",
    });

    const yOf = r => padT + ph - (r / 32) * ph;
    const kids = [];
    for (const rv of [0, 8, 16, 24, 32]) {
      const yy = yOf(rv);
      kids.push(
        el("line", {
          x1: padL, x2: W - padR, y1: yy, y2: yy,
          stroke: "var(--grid)", "stroke-dasharray": rv ? "3 3" : null,
        }),
        el("text.mono", { x: padL - 6, y: yy + 3.5, "text-anchor": "end", text: String(rv) })
      );
    }

    // Bracket over steps 5..17 (indices 4..16)
    const gap = 4;
    const bw = (pw - gap * (TURN19.length - 1)) / TURN19.length;
    const x5 = padL + 4 * (bw + gap);
    const x17 = padL + 16 * (bw + gap) + bw;
    kids.push(
      el("path", {
        d: `M${x5} ${yOf(32) - 4}V${yOf(32) - 10}H${x17}V${yOf(32) - 4}`,
        fill: "none", stroke: "var(--teal)", "stroke-width": 1.3,
      }),
      el("text.mono.ink", {
        x: (x5 + x17) / 2, y: yOf(32) - 13, "text-anchor": "middle",
        text: EN ? "13 × 32 = 416 tok (641.5 tok/s)" : "连续 13 步 × 32 = 416 tok (641.5 tok/s)",
      })
    );

    TURN19.forEach(([stepNo, rows, committed, neural, ms], i) => {
      const x = padL + i * (bw + gap);
      const yTop = yOf(rows);
      const yCom = yOf(committed);
      const isSel = i === curStep;
      const isMiss = rows - committed >= 14;
      const fillCol = isMiss
        ? "var(--clay)"
        : neural
        ? "var(--blue)"
        : "var(--teal)";

      const g = el(
        "g.ed-step-bar",
        {
          tabindex: "0",
          role: "button",
          "aria-label": `Step ${stepNo}: ${committed}/${rows} tokens`,
          on: {
            click: () => {
              stopPlay();
              curStep = i;
              render();
            },
            keydown: e => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                stopPlay();
                curStep = i;
                render();
              }
            },
          },
        },
        el("rect.bg", {
          x, y: yTop, width: bw, height: padT + ph - yTop, rx: 3,
          fill: "var(--line)",
          stroke: isSel ? "var(--ink)" : "none",
          "stroke-width": isSel ? 1.6 : 0,
        }),
        el("rect", {
          x, y: yCom, width: bw, height: padT + ph - yCom, rx: 3,
          fill: fillCol,
        })
      );
      if (stepNo === 1 || stepNo === 5 || stepNo === 9 || stepNo === 13 || stepNo === 18 || stepNo === 24) {
        g.append(
          el("text.mono", {
            x: x + bw / 2, y: H - 8, "text-anchor": "middle",
            fill: isSel ? "var(--ink)" : "var(--muted)",
            text: String(stepNo),
          })
        );
      }
      if (isSel) {
        g.append(
          el("circle", { cx: x + bw / 2, cy: yTop - 6, r: 3, fill: "var(--clay)" })
        );
      }
      kids.push(g);
    });
    svg.replaceChildren(...kids);

    const [sNo, sRows, sCom, sNeural, sMs] = TURN19[curStep];
    const localTps = (sCom * 1000) / sMs;
    const cumTok = TURN19.slice(0, curStep + 1).reduce((a, r) => a + r[2], 0);
    const wasted = sRows - sCom;

    let explain;
    if (sNo === 1) {
      explain = EN
        ? "Step 1 starts with 8-row neural DFlash2 drafting while matching the bash heredoc prefix."
        : "第 1 步尚未累积长匹配，先走 8 行 DFlash2 v19 神经草稿开局。";
    } else if (sNo <= 4) {
      explain = EN
        ? "Steps 2–4 match the earlier test script in history and escalate to 16-row copy verification, accepting all 16 rows each time."
        : "第 2–4 步命中上一条测试脚本前缀，升至 16 行验证并连续三次满额通过，确认进入稳定长复制。";
    } else if (sNo <= 17) {
      explain = EN
        ? "Confirmed streak ≥ 64 tokens unlocks 32-row Chain32 verification: all 32 rows commit in ~50 ms (641.5 tok/s)."
        : "累计连续匹配跨过 64 token 门槛，开启 32 行物理验证：单步约 50 ms 满额提交 32 个 token，局部吞吐达 641.5 tok/s。";
    } else if (sNo === 18) {
      explain = EN
        ? "Step 18 hits line 38 where the new test script changes `--modes swe` to `--modes stock swe fusion`: only 2 of 32 rows survive (42.4 tok/s)."
        : "第 18 步撞上第 38 行参数修改处（`--modes swe` 改为 `stock swe fusion`）：32 行只保留 2 个 token，30 行作废并从 GdnTape 恢复第 2 行递归状态。";
    } else {
      explain = EN
        ? "After the diff, EnvDraft immediately drops back to 8-row neural drafting and short 14–16 row copies to finish the script."
        : "遇到修改分歧后，下一步立刻退回 8 行神经草稿改写新参数，末尾再接短复制收尾。";
    }

    const kpi = (v, t, cls = "") =>
      el("div.ed-kpi" + (cls ? "." + cls : ""), {}, el("b", { text: v }), el("span", { text: t }));

    body.replaceChildren(
      el(
        "div.ed-controls-row",
        {},
        playBtn,
        el("span", {
          style: "font-size:12px;color:var(--muted)",
          text: EN
            ? "Click any bar to inspect that verification cycle (blue = neural, green = copy, red = early miss)"
            : "点击任意柱子查看该步底层数据（蓝 = 神经起草，绿 = 环境/历史复制，红 = 长验证分歧）",
        })
      ),
      svg,
      el(
        "div.ed-kpis",
        {},
        kpi(
          EN ? `Step ${sNo} / 24` : `第 ${sNo} / 24 步`,
          sNeural
            ? EN ? "Source: DFlash2 v19 (8-row tree)" : "来源：DFlash2 v19 神经树"
            : EN ? "Source: History copy chain" : "来源：历史长复制链"
        ),
        kpi(
          `${sCom} / ${sRows}`,
          EN ? `Committed / verified (${wasted} wasted)` : `提交 / 验证行数（作废 ${wasted} 行）`,
          wasted >= 14 ? "hot" : "good"
        ),
        kpi(
          `${sMs.toFixed(2)} ms`,
          EN ? `Cumulative: ${cumTok} / 518 tok` : `累计已写出：${cumTok} / 518 tok`
        ),
        kpi(
          `${localTps.toFixed(1)} tok/s`,
          EN ? "Instantaneous step rate" : "该步瞬时解码吞吐",
          localTps > 500 ? "good" : localTps < 80 ? "hot" : ""
        )
      ),
      el("div.ed-note-box", { text: explain })
    );
  }

  function renderFault() {
    const posPills = pills(
      FAULT_CASES.map((c, idx) => [
        idx,
        c.pos === 0 ? (EN ? "All match" : "全对") : `#${c.pos}`,
      ]),
      faultIdx,
      id => {
        faultIdx = +id;
        render();
      }
    );

    const pSlider = slider({
      label: EN ? "P(need 2nd 16-row block) p" : "需要验证后半块的概率 p",
      min: 0,
      max: 1,
      step: 0.01,
      value: probP,
      format: v => Math.round(v * 100) + "%",
      oninput: v => {
        probP = v;
        updateEstimate();
      },
    });

    const fc = FAULT_CASES[faultIdx];
    const slots = [];
    for (let s = 0; s < 32; s++) {
      let cls = "ed-slot";
      let label = s === 0 ? "A" : String(s);
      if (s === 0) {
        cls += " anchor";
      } else if (fc.pos === 0 || s < fc.pos) {
        cls += " ok";
      } else if (s === fc.pos) {
        cls += " miss";
        label = "!";
      } else {
        cls += " skip";
      }
      slots.push(el("div", { class: cls, text: label }));
    }

    // Break-even SVG: E[T_split] = 24.86 + 25.19 * p vs T_32 = 39.11
    const W = 668, H = 156;
    const padL = 42, padR = 20, padT = 16, padB = 28;
    const pw = W - padL - padR, ph = H - padT - padB;
    const xOf = p => padL + p * pw;
    const yOf = ms => padT + ph - ((ms - 18) / (54 - 18)) * ph;

    const svg = el("svg.ed-svg", {
      viewBox: `0 0 ${W} ${H}`,
      role: "img",
      "aria-label": EN
        ? "Expected verification latency of split 16+16 vs single 32-row pass"
        : "分块 16+16 与单次 32 行验证的期望耗时交点图",
    });

    const pStar = (39.11 - 24.86) / 25.19; // 0.5657
    const markers = el("g");
    let estimate = el("div");
    // Keep the range input mounted during a drag or keyboard adjustment.
    function updateEstimate() {
      const curSplit = 24.86 + 25.19 * probP;
      markers.replaceChildren(
        el("line", {
          x1: xOf(probP), x2: xOf(probP), y1: Math.min(yOf(curSplit), yOf(39.11)), y2: padT + ph,
          stroke: "var(--clay)", "stroke-dasharray": "2 2",
        }),
        el("circle", { cx: xOf(probP), cy: yOf(curSplit), r: 4.5, fill: "var(--violet)" }),
        el("circle", { cx: xOf(probP), cy: yOf(39.11), r: 4.5, fill: "var(--teal)" })
      );
      const next = kpi(
          `${curSplit.toFixed(2)} vs 39.11 ms`,
          probP > pStar
            ? EN ? `At p=${Math.round(probP * 100)}%, 32-row wins` : `p=${Math.round(probP * 100)}% > 56.6%，一次 32 行更快`
            : EN ? `At p=${Math.round(probP * 100)}%, split 16 wins` : `p=${Math.round(probP * 100)}% < 56.6%，分两次 16 行更快`,
          probP > pStar ? "good" : "hot"
        );
      estimate.replaceWith(next);
      estimate = next;
    }
    const kids = [];
    for (const mv of [20, 30, 40, 50]) {
      const yy = yOf(mv);
      kids.push(
        el("line", {
          x1: padL, x2: W - padR, y1: yy, y2: yy,
          stroke: "var(--grid)", "stroke-dasharray": "3 3",
        }),
        el("text.mono", { x: padL - 6, y: yy + 3.5, "text-anchor": "end", text: `${mv}` })
      );
    }
    for (const pv of [0, 0.2, 0.4, 0.6, 0.8, 1.0]) {
      kids.push(
        el("text.mono", {
          x: xOf(pv), y: H - 7, "text-anchor": "middle",
          text: Math.round(pv * 100) + "%",
        })
      );
    }
    kids.push(
      // 32-row horizontal line
      el("line", {
        x1: padL, x2: W - padR, y1: yOf(39.11), y2: yOf(39.11),
        stroke: "var(--teal)", "stroke-width": 2.3,
      }),
      // Split 16+p*16 line
      el("line", {
        x1: padL, x2: W - padR, y1: yOf(24.86), y2: yOf(24.86 + 25.19),
        stroke: "var(--violet)", "stroke-width": 2.3,
      }),
      // Break-even vertical marker
      el("line", {
        x1: xOf(pStar), x2: xOf(pStar), y1: yOf(39.11), y2: padT + ph,
        stroke: "var(--line)", "stroke-dasharray": "3 3",
      }),
      el("circle", { cx: xOf(pStar), cy: yOf(39.11), r: 4, fill: "var(--ink)" }),
      el("text.mono.ink", {
        x: xOf(pStar), y: yOf(39.11) - 8, "text-anchor": "middle",
        text: "p* = 56.6%",
      }),
      markers
    );
    svg.replaceChildren(...kids);

    const splitWins = fc.splitMs < fc.wideMs;
    const kpi = (v, t, cls = "") =>
      el("div.ed-kpi" + (cls ? "." + cls : ""), {}, el("b", { text: v }), el("span", { text: t }));

    const boundaryNote =
      fc.pos === 16
        ? EN
          ? "Injected error at candidate #16: Block 1 feeds 1 anchor + 15 guesses, and row 16's output already reveals candidate #16 is wrong—so Block 2 never launches (23.90 ms vs 39.96 ms)."
          : "错误恰好在第 16 个候选：首块 16 行由 1 个锚点 + 15 个候选组成，第 16 行的目标输出已经提前算出第 16 个词错了，因此根本不用启动第二块（23.90 ms 对 39.96 ms）。"
        : splitWins
        ? EN
          ? `Early mismatch at #${fc.pos}: Split 16+16 stops after Block 1 (${fc.splitMs.toFixed(2)} ms), saving ${(fc.wideMs - fc.splitMs).toFixed(2)} ms over an unconditional 32-row pass.`
          : `错误发生在前半段（#${fc.pos}）：分块验证跑完首块 16 行即停（${fc.splitMs.toFixed(2)} ms），比直接跑 32 行省下 ${(fc.wideMs - fc.splitMs).toFixed(2)} ms。`
        : EN
        ? `Second-half reach: Split must launch two 16-row passes (${fc.splitMs.toFixed(2)} ms), whereas a single 32-row pass finishes in ${fc.wideMs.toFixed(2)} ms.`
        : `推进进入后半段：分块方案必须连跑两次 16 行（${fc.splitMs.toFixed(2)} ms），一次算完 32 行只需 ${fc.wideMs.toFixed(2)} ms。`;

    body.replaceChildren(
      el(
        "div.ed-controls-row",
        {},
        el("span", {
          style: "font-size:12.5px;color:var(--ink)",
          text: EN ? "Injected mismatch position:" : "注入首个错误候选的位置：",
        }),
        posPills
      ),
      el("div.ed-slots", {}, ...slots),
      el(
        "div.ed-kpis",
        {},
        kpi(
          `${fc.splitMs.toFixed(2)} ms`,
          EN ? `Split 16+16 (ran ${fc.blocks})` : `分块 16+16 实测（执行 ${fc.blocks}）`,
          splitWins ? "good" : ""
        ),
        kpi(
          `${fc.wideMs.toFixed(2)} ms`,
          EN ? "Single 32-row pass" : "单次 32 行实测",
          !splitWins ? "good" : ""
        ),
        estimate
      ),
      el("div.ed-note-box", { style: "margin-bottom:10px", text: boundaryNote }),
      pSlider,
      svg
    );
    updateEstimate();
  }

  function render() {
    if (tab === "trace") renderTrace();
    else renderFault();
  }

  render();
}
