---
title: "Making Qwen4 Decode at 350 Tokens/s on an M3 Max"
subtitle: "what’s past is prologue"
subtitle_source: "William Shakespeare, The Tempest, Act 2, Scene 1"
subtitle_url: "https://www.folger.edu/explore/shakespeares-works/the-tempest/read/2/1/#line-2.1.289"
description: "Full-stack speculative decoding for local coding agents on Apple Silicon: deriving the governing throughput equation for sparse MoE models, turning AST/JSON slices and an in-memory TypeScript compiler into zero-cost semantic drafters, fine-tuning DFlash2 with a prefix-aligned reward and in-place RoPE KV rotation, and building a 32-row Metal verifier with Gated DeltaNet state rollback to push Qwen4-35B-A3B from 215 to 378 tok/s on code edits and 352 tok/s across live multi-turn Pi tasks."
date: 2026-12-30
tag: "Tech"
tags:
  - "LLM"
  - "Qwen4"
  - "Apple Silicon"
  - "speculative decoding"
  - "Agent"
---

When you run a local large language model behind a coding agent on Apple Silicon, single-request decode throughput sets the pace of every edit and test loop.

On a 128 GB M3 Max MacBook Pro, decoding 4-bit [`Qwen4-35B-A3B`](https://huggingface.co/mlx-community/Qwen4-35B-A3B-4bit) (35B total parameters, roughly 3B active per token) one token at a time runs at roughly **85 tok/s**.

Switching to [Splash 1.9.2](https://github.com/incoai/splash/tree/9b9c018a3c98277a1c245917b24a96858ec18f5a), which already pairs a block-diffusion neural drafter (`DFlash2`) with suffix matching (`Prompt Lookup`), brings a 793-token Python refactoring turn in the terminal agent [Pi](https://pi.dev/) to **215–225 tok/s** (3.53 to 3.68 seconds).

Inspecting the agent's actual execution trace, however, reveals a sharp mismatch: **before the model writes a single token, most of what it is about to emit already exists in the surrounding software environment.**

Whether it is verbatim `oldText` copied into an edit call, JSON-escaped tool payloads, symbol renames governed by lexical scope, or function signatures read ten turns earlier, a general-purpose speculative engine treats all of it as unfamiliar text:

- Raw token-ID lookup breaks across JSON string escaping, matching at most 18 consecutive tokens out of a 341-token function copy.
- The neural drafter is trained with position-wise cross-entropy and sees only a 2,048-token sliding KV window, losing sight of definitions read earlier in the session.
- The Metal verification kernel is capped at 16 rows per forward pass, forcing hundreds of deterministic tokens through dozens of sequential 35B target passes.

Around the same frozen `Qwen4-35B-A3B` target weights, I built [EnvDraft](https://github.com/mizorewww/envdraft), an environment-aware speculative decoding stack for coding agents. With greedy outputs verified byte-for-byte identical, that same 793-token Python edit drops from 3.68 seconds to **2.10 seconds**, reaching **378.17 tok/s (1.76×)**. Across three consecutive server restarts on live multi-turn repository maintenance tasks in bare Pi, pooled net decode throughput reaches **352.04 tok/s**.

```stats title="Measured EnvDraft Decode Performance on M3 Max" meta="Qwen4-35B-A3B 4-bit · 128 GB M3 Max" note="Single-edit figures come from two paired ABBA replays of the v1.0.0 release build with byte-identical tool arguments; multi-turn figures pool three fresh-server bare Pi rounds (116 turns, 37,050 net decoded tokens)."
## Single Python Refactoring Replay (793 tokens)
Decode Rate | +75.7% | 215.23 → 378.17 tok/s
Decode Time | 2.10 s | Stock Splash 3.68 s
Target Passes | 68 steps | Stock 149 steps (-54.4%)
## Live Multi-Turn Repo Maintenance (3 Pi Rounds)
Pooled Rate | 352.04 tok/s | Rounds: 363.52 / 342.99 / 349.19
Mean Advance | 8.31 tok | 4,460 steps in 105.25 s
Peak Single Task | +401.93 tok/s | Round 1 single-config task
```

Checking the step-level profiler logs surfaces an initially counterintuitive detail: in the instrumented paired replay, each forward pass through the 35B target model actually got *slower*—rising from **23.68 ms to 31.25 ms per step**—while overall throughput jumped from 224.77 to 373.16 tok/s.

Why did slower steps produce a much faster reply? We will work through the entire hardware-software co-design in six connected steps, anchored to a single governing throughput equation:

1. **Baseline and Governing Equation (Section 1)**: Derive lossless parallel verification from the causal mask, compare dense linear layers against sparse MoE routing under a memory-bandwidth roofline, and write down the master throughput fraction.
2. **Environment and Compiler as Zero-Cost Drafters (Section 2)**: Bridge the tokenization gap between raw source files and JSON tool calls, turn an in-memory `TypeScript` language service into a scope-aware semantic drafter, and arbitrate sources with a tournament router inspired by CPU branch prediction.
3. **Prefix-Aligned Loss and Full-Anchor Training for `DFlash2` (Section 3)**: For fresh code where nothing can be copied, derive the $2^{8-i} - 1$ positional gradient weights from expected prefix length, formulate a four-term composite objective, and eliminate off-policy anchor shift.
4. **Sparse-Attention Block Retrieval and In-Place RoPE Rotation (Section 4)**: Explain why loading high-attention historical blocks directly into the 2,047-slot draft window *hurts* acceptance by $9.93\%$, and derive zero-recompute key repositioning from the orthogonal rotation group of RoPE.
5. **32-Row Metal Verification, Recurrent State Rollback, and the 56.6% Rule (Section 5)**: Fit 32-row Gated DeltaNet state recovery inside Apple Silicon's 32 KiB threadgroup SRAM ceiling, derive the exact $56.6\%$ break-even threshold between split 16-row and single 32-row passes, and co-optimize MoE Metal kernels.
6. **End-to-End Accounting, the Fastest-Failure Post-Mortem, and Reproduction (Section 6)**: Reconcile per-step latency against total target passes, examine why a task decoding at 389 tok/s failed all three functional checks, and list our upstream Splash PRs alongside three reproduction commands.

### Bird's-Eye View: How CPU Drafters, GPU Neural Drafts, and Metal Verification Fit Together

Before diving into individual derivations, here is the complete `EnvDraft` dataflow across CPU and GPU on Apple Silicon unified memory.

```sketch title="EnvDraft Architecture: CPU Environment & Compiler Bank, GPU Neural Drafts, and Dynamic Metal Verification" note="Orange nodes run asynchronously on CPU during prefill; blue and purple nodes manage the 5-layer GPU neural drafter and RoPE virtual KV window; green nodes run the frozen 4-bit Qwen4-35B-A3B verifier, checking every proposed token before commit."
<svg viewBox="0 0 704 298">
  <rect class="panel" x="0" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="18" y="24">CPU · ENVIRONMENT BANK</text>
  <g class="node orange"><rect x="18" y="40" width="188" height="44" rx="6"/><text class="mid b" x="112" y="55">AST Slicing &amp; JSON Escaping</text><text class="mid small" x="112" y="73">Pre-serialized oldText &amp; shell spans</text></g>
  <g class="node orange"><rect x="18" y="94" width="188" height="44" rx="6"/><text class="mid b" x="112" y="109">TS experiment</text><text class="mid small" x="112" y="127">Scope-aware renames</text></g>
  <g class="node plain"><rect x="18" y="148" width="188" height="38" rx="6"/><text class="mid b" x="112" y="167">Suffix &amp; Cross-Turn Retrieval</text></g>
  <path class="edge" d="M112 186 V206" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="18" y="210" width="188" height="66" rx="6"/><text class="mid b" x="112" y="229">Fusion Tournament Router</text><text class="mid small" x="112" y="248">Depth · votes · feedback</text><text class="mid small" x="112" y="264">Zero prompt tokens added</text></g>

  <rect class="panel" x="240" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="258" y="24">GPU · NEURAL &amp; VIRTUAL KV</text>
  <g class="node violet"><rect x="258" y="40" width="188" height="52" rx="6"/><text class="mid b" x="352" y="57">16K Archive + RoPE Shift</text><tex class="mid small" x="352" y="78">\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n</tex></g>
  <path class="edge" d="M352 92 V110" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="258" y="114" width="188" height="62" rx="6"/><text class="mid b" x="352" y="132">DFlash2 v19 (5-Block Drafter)</text><text class="mid small" x="352" y="150">Rank-64 LoRA · Prefix reward loss</text><text class="mid small" x="352" y="166">7 slots · 16×16 edge tables</text></g>
  <path class="edge" d="M206 243 H254" marker-end="url(#arrow)"/>
  <path class="edge" d="M352 176 V206" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="258" y="210" width="188" height="66" rx="6"/><text class="mid b" x="352" y="229">Dynamic Width Gate</text><text class="mid small" x="352" y="248">Fresh code → 8-row neural tree</text><text class="mid small" x="352" y="264">64-token match → 32 rows</text></g>

  <rect class="panel" x="480" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="498" y="24">METAL · TARGET VERIFIER</text>
  <g class="node teal"><rect x="498" y="40" width="188" height="72" rx="6"/><text class="mid b" x="592" y="58">Qwen4-35B-A3B (4-bit)</text><text class="mid small" x="592" y="77">Chain32 Verifier (8 / 16 / 32 rows)</text><text class="mid small" x="592" y="95">Heavy-first MoE · 5.27 KiB</text></g>
  <path class="edge" d="M446 243 H466 V76 H494" marker-end="url(#arrow)"/>
  <path class="edge" d="M592 112 V134" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="498" y="138" width="188" height="58" rx="6"/><text class="mid b" x="592" y="156">Commit &amp; State Rollback</text><tex class="mid small" x="592" y="178">S_r = (f_r \circ \cdots \circ f_1)(S_0)</tex></g>
  <path class="edge" d="M592 196 V218" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="498" y="222" width="188" height="42" rx="21"/><text class="mid b" x="592" y="243">Emit L = 1 + A exact tokens</text></g>
  <path class="edge dash" d="M592 264 V286 H232 V66 H254" marker-end="url(#arrow)"/>
</svg>
<svg viewBox="0 0 340 554">
  <rect class="panel" x="0" y="0" width="340" height="170" rx="12"/>
  <text class="caps" x="16" y="24">1 · CPU ENVIRONMENT BANK (SEC. 2)</text>
  <g class="node orange"><rect x="16" y="38" width="148" height="46" rx="6"/><text class="mid b" x="90" y="54">AST / JSON Escape</text><text class="mid small" x="90" y="72">oldText &amp; shell spans</text></g>
  <g class="node orange"><rect x="176" y="38" width="148" height="46" rx="6"/><text class="mid b" x="250" y="54">TS experiment</text><text class="mid small" x="250" y="72">Scope symbol rename</text></g>
  <path class="edge" d="M90 84 V102 H170 V108" marker-end="url(#arrow)"/>
  <path class="edge" d="M250 84 V102 H170" />
  <g class="node violet"><rect x="16" y="112" width="308" height="42" rx="6"/><text class="mid b" x="170" y="127">Fusion Tournament Decision Tree</text><text class="mid small" x="170" y="144">Built during prefill · zero prompt overhead</text></g>

  <rect class="panel" x="0" y="184" width="340" height="176" rx="12"/>
  <text class="caps" x="16" y="208">2 · GPU DRAFTER &amp; WIDTH GATE (SEC. 3–4)</text>
  <g class="node violet"><rect x="16" y="222" width="308" height="42" rx="6"/><text class="mid b" x="170" y="237">16K Block Retrieval + In-Place RoPE Shift</text><tex class="mid small" x="170" y="254">\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n</tex></g>
  <path class="edge" d="M170 264 V276" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="16" y="280" width="148" height="62" rx="6"/><text class="mid b" x="90" y="300">DFlash2 v19</text><text class="mid small" x="90" y="318">Prefix reward LoRA</text><text class="mid small" x="90" y="333">8-row neural tree</text></g>
  <g class="node plain"><rect x="176" y="280" width="148" height="62" rx="6"/><text class="mid b" x="250" y="300">Width Gate</text><text class="mid small" x="250" y="318">64-tok confirmed match</text><text class="mid small" x="250" y="333">16 / 32-row burst</text></g>

  <rect class="panel" x="0" y="374" width="340" height="180" rx="12"/>
  <text class="caps" x="16" y="398">3 · METAL TARGET VERIFIER (SEC. 5)</text>
  <g class="node teal"><rect x="16" y="412" width="308" height="48" rx="6"/><text class="mid b" x="170" y="429">Qwen4-35B-A3B · Chain32 Verifier</text><text class="mid small" x="170" y="447">GdnTape state rollback · 5.27 KiB lean MoE stage</text></g>
  <path class="edge" d="M170 460 V476" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="16" y="480" width="308" height="36" rx="18"/><text class="mid b" x="170" y="498">Commit L = 1 + A exact tokens &amp; update KV</text></g>
  <text class="mid small mute" x="170" y="536">Target weights and output distribution remain untouched</text>
</svg>
```

---

## 1. Baseline and Governing Equation: How Can an Autoregressive MoE Decode in Parallel?

To evaluate every algorithmic and kernel change on a common scale, we first establish three foundations from the forward matrix equations of a Transformer: **exact parallel verification**, **effective arithmetic intensity on sparse MoE layers**, and **the master throughput equation**.

### 1.1 From the Causal Mask to Exact Parallel Verification

In my earlier [post deriving the Muon optimizer](/en/posts/from-transformer-matrices-to-muon/), we traced how a Transformer processes an entire sequence in parallel during training yet drops to one row at a time during inference.

Given a token sequence $x_{1:T}$, an autoregressive language model factors the joint probability into conditional probabilities:

$$
P_\theta(x_{1:T}) = \prod_{t=1}^{T} P_\theta(x_t \mid x_{<t})
$$

Training avoids a token-by-token loop because the ground-truth sequence is known up front. Passing all $T$ tokens through the network produces final hidden states $H \in \mathbb{R}^{T \times D}$, which project onto the vocabulary of size $V$:

$$
\underbrace{Z}_{T \times V} = \underbrace{H}_{T \times D} \underbrace{W_{\mathrm{head}}^\top}_{D \times V}
$$

Row $r$ of $Z$ scores every candidate for position $r + 1$. Feeding future tokens in the same batch never leaks future information backward because causal self-attention adds a strictly upper-triangular $-\infty$ mask $M_{\mathrm{causal}}$ before Softmax:

$$
\operatorname{Attention}(Q, K, V_{\mathrm{val}}) = \operatorname{softmax}\!\left(\frac{Q K^\top}{\sqrt{d_k}} + M_{\mathrm{causal}}\right) V_{\mathrm{val}}, \qquad M_{\mathrm{causal}} = \begin{bmatrix} 0 & -\infty & -\infty & -\infty \\ 0 & 0 & -\infty & -\infty \\ 0 & 0 & 0 & -\infty \\ 0 & 0 & 0 & 0 \end{bmatrix}
$$

Every masked entry becomes zero after exponentiation. **A single multi-row forward pass already answers several next-token prediction problems at different prefix lengths simultaneously.**

At inference time we normally lack the future input rows, holding only the last committed anchor token $x_t$. Now suppose an inexpensive drafter $q$ proposes three upcoming tokens $a, b, c$. Stacking the known anchor with those three guesses gives a four-row input $[x_t, a, b, c]^\top$ for the target model $p$. Suppose greedy argmax across the four output rows yields $a, b, d, e$:

```sketch title="Checking four prefixes in one pass: the causal mask makes correction identical to serial decoding" note="Blue cells show the prefix visible to each row under the causal mask; green tokens match and survive; the brick-red token replaces the first miss; the final row saw the wrong token c and is discarded."
<svg viewBox="0 0 704 252">
  <rect class="panel" x="0" y="0" width="704" height="252" rx="12"/>
  <text class="caps" x="24" y="28">INPUT</text>
  <text class="mid caps" x="253" y="28">VISIBLE PREFIX UNDER CAUSAL MASK</text>
  <text class="mid caps" x="462" y="28">TARGET</text>
  <text class="caps" x="500" y="28">DECISION</text>

  <tex class="mid" x="48" y="62">x_t</tex>
  <g class="node blue"><rect x="112" y="46" width="66" height="32" rx="5"/><tex class="mid" x="145" y="62">x_t</tex></g>
  <g class="node"><rect x="184" y="46" width="66" height="32" rx="5"/></g>
  <g class="node"><rect x="256" y="46" width="66" height="32" rx="5"/></g>
  <g class="node"><rect x="328" y="46" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 62 H438" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="442" y="46" width="40" height="32" rx="5"/><tex class="mid" x="462" y="62">a</tex></g>
  <text class="b" x="500" y="62">Matches guess → keep a</text>

  <tex class="mid" x="48" y="106">a</tex>
  <g class="node blue"><rect x="112" y="90" width="66" height="32" rx="5"/><tex class="mid" x="145" y="106">x_t</tex></g>
  <g class="node blue"><rect x="184" y="90" width="66" height="32" rx="5"/><tex class="mid" x="217" y="106">a</tex></g>
  <g class="node"><rect x="256" y="90" width="66" height="32" rx="5"/></g>
  <g class="node"><rect x="328" y="90" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 106 H438" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="442" y="90" width="40" height="32" rx="5"/><tex class="mid" x="462" y="106">b</tex></g>
  <text class="b" x="500" y="106">Matches guess → keep b</text>

  <tex class="mid" x="48" y="150">b</tex>
  <g class="node blue"><rect x="112" y="134" width="66" height="32" rx="5"/><tex class="mid" x="145" y="150">x_t</tex></g>
  <g class="node blue"><rect x="184" y="134" width="66" height="32" rx="5"/><tex class="mid" x="217" y="150">a</tex></g>
  <g class="node blue"><rect x="256" y="134" width="66" height="32" rx="5"/><tex class="mid" x="289" y="150">b</tex></g>
  <g class="node"><rect x="328" y="134" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 150 H438" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="442" y="134" width="40" height="32" rx="5"/><tex class="mid" x="462" y="150">d</tex></g>
  <text class="b accent" x="500" y="150">Reject c → emit fix d</text>

  <tex class="mid" x="48" y="194">c</tex>
  <g class="node plain"><rect x="112" y="178" width="66" height="32" rx="5"/><tex class="mid" x="145" y="194">x_t</tex></g>
  <g class="node plain"><rect x="184" y="178" width="66" height="32" rx="5"/><tex class="mid" x="217" y="194">a</tex></g>
  <g class="node plain"><rect x="256" y="178" width="66" height="32" rx="5"/><tex class="mid" x="289" y="194">b</tex></g>
  <g class="node plain"><rect x="328" y="178" width="66" height="32" rx="5"/><tex class="mid" x="361" y="194">c</tex></g>
  <path class="edge dash" d="M402 194 H438" marker-end="url(#arrow)"/>
  <g class="node"><rect x="442" y="178" width="40" height="32" rx="5"/><tex class="mid" x="462" y="194">e</tex></g>
  <text class="small mute" x="500" y="194">Saw wrong c → discard</text>

  <text class="mid small" x="352" y="232">Row 3 never saw c; its visible prefix matches serial decoding, advancing 3 lossless tokens (a, b, d).</text>
</svg>
<svg viewBox="0 0 340 256">
  <rect class="panel" x="0" y="0" width="340" height="256" rx="12"/>
  <text class="caps" x="16" y="26">IN</text>
  <text class="mid caps" x="128" y="26">VISIBLE PREFIX</text>
  <text class="mid caps" x="228" y="26">OUT</text>
  <text class="caps" x="256" y="26">ACTION</text>

  <tex class="mid" x="30" y="60">x_t</tex>
  <g class="node blue"><rect x="60" y="44" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="59">x_t</tex></g>
  <g class="node"><rect x="95" y="44" width="31" height="30" rx="4"/></g>
  <g class="node"><rect x="130" y="44" width="31" height="30" rx="4"/></g>
  <g class="node"><rect x="165" y="44" width="31" height="30" rx="4"/></g>
  <path class="edge" d="M198 59 H209" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="213" y="44" width="30" height="30" rx="4"/><tex class="mid" x="228" y="59">a</tex></g>
  <text class="small b" x="250" y="59">Keep a</text>

  <tex class="mid" x="30" y="102">a</tex>
  <g class="node blue"><rect x="60" y="86" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="101">x_t</tex></g>
  <g class="node blue"><rect x="95" y="86" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="101">a</tex></g>
  <g class="node"><rect x="130" y="86" width="31" height="30" rx="4"/></g>
  <g class="node"><rect x="165" y="86" width="31" height="30" rx="4"/></g>
  <path class="edge" d="M198 101 H209" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="213" y="86" width="30" height="30" rx="4"/><tex class="mid" x="228" y="101">b</tex></g>
  <text class="small b" x="250" y="101">Keep b</text>

  <tex class="mid" x="30" y="144">b</tex>
  <g class="node blue"><rect x="60" y="128" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="143">x_t</tex></g>
  <g class="node blue"><rect x="95" y="128" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="143">a</tex></g>
  <g class="node blue"><rect x="130" y="128" width="31" height="30" rx="4"/><tex class="mid" x="145.5" y="143">b</tex></g>
  <g class="node"><rect x="165" y="128" width="31" height="30" rx="4"/></g>
  <path class="edge" d="M198 143 H209" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="213" y="128" width="30" height="30" rx="4"/><tex class="mid" x="228" y="143">d</tex></g>
  <text class="small b accent" x="250" y="143">Fix c → d</text>

  <tex class="mid" x="30" y="186">c</tex>
  <g class="node plain"><rect x="60" y="170" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="185">x_t</tex></g>
  <g class="node plain"><rect x="95" y="170" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="185">a</tex></g>
  <g class="node plain"><rect x="130" y="170" width="31" height="30" rx="4"/><tex class="mid" x="145.5" y="185">b</tex></g>
  <g class="node plain"><rect x="165" y="170" width="31" height="30" rx="4"/><tex class="mid" x="180.5" y="185">c</tex></g>
  <path class="edge dash" d="M198 185 H209" marker-end="url(#arrow)"/>
  <g class="node"><rect x="213" y="170" width="30" height="30" rx="4"/><tex class="mid" x="228" y="185">e</tex></g>
  <text class="small mute" x="250" y="185">Drop e</text>

  <text class="mid small" x="170" y="226">Row 3 never saw c; correction d is exact</text>
</svg>
```

Look at row 3, whose input is $b$. Protected by the causal mask, row 3 sees only the verified prefix $(x_t, a, b)$ and has no knowledge of the mistaken guess $c$. Its argmax $d$ is guaranteed to match what serial decoding would have chosen at step 3.

Row 4's output $e$ conditioned on $c$ and is discarded. Had $c$ also matched, row 4 would have contributed a bonus fourth token for free.

This is the central guarantee of speculative decoding[@leviathan][@chen]: **no matter where a draft comes from—a small neural network, a regex transform, or a compiler frontend—target verification preserves the exact target distribution.** Under stochastic sampling, candidates are accepted with probability $\min(1, p(x)/q(x))$ and rejections resample from $(p - q)_+$; all experiments below use deterministic greedy decoding.

### 1.2 Arithmetic Intensity: Dense GEMM vs. Sparse MoE Routing

If verifying $m = k + 1$ rows multiplies floating-point operations by $m$, why doesn't each target pass take $m$ times as long?

Start with a **4-bit dense linear layer** $Y = X W^\top$ of shape $D_{\mathrm{out}} \times D_{\mathrm{in}}$. Neglecting activations and group quantization scales, streaming the weights from unified memory reads $B_W = \frac{1}{2} D_{\mathrm{in}} D_{\mathrm{out}}$ bytes while performing $F = 2 m D_{\mathrm{in}} D_{\mathrm{out}}$ FLOPs. Their ratio is the arithmetic intensity:

$$
I_{\mathrm{dense}}(m) = \frac{F}{B_W} \approx \frac{2 m D_{\mathrm{in}} D_{\mathrm{out}}}{\frac{1}{2} D_{\mathrm{in}} D_{\mathrm{out}}} = 4m \;\mathrm{FLOP/Byte}
$$

At $m = 1$ (matrix-vector multiplication, GEMV), the GPU performs only 4 FLOPs per byte of weight fetched and stalls on memory bandwidth. Batching $m = 8$ or $32$ rows (GEMM) reuses every weight tile across all $m$ rows, raising arithmetic intensity linearly to $32$ or $128\;\mathrm{FLOP/Byte}$.

`Qwen4-35B-A3B`, however, is a **40-layer sparse Mixture-of-Experts (MoE) model**: each layer has 1 shared expert plus 256 routed experts, of which each token activates $K = 8$ (hidden size $D = 2048$, expert intermediate size $D_{\mathrm{moe}} = 512$ across gate, up, and down projections).

In an MoE layer, $m$ candidate rows do not necessarily pick the same 8 routed experts. Let $U(m)$ denote the number of **distinct** routed experts activated across the $m$ rows ($K \le U(m) \le \min(256, mK)$). Memory traffic scales with $U(m) + 1$ experts while compute scales with $m(K + 1)$ expert evaluations, giving the **effective MoE arithmetic intensity**:

$$
I_{\mathrm{MoE}}(m) = \frac{2 m (K + 1) \cdot 3 D D_{\mathrm{moe}}}{\frac{1}{2}\bigl(U(m) + 1\bigr) \cdot 3 D D_{\mathrm{moe}}} = \frac{4 m (K + 1)}{U(m) + 1} \;\mathrm{FLOP/Byte}
$$

Notice the two extremes:
- When all $m$ rows route to the exact same experts ($U(m) = K$), $I_{\mathrm{MoE}}(m) = 4m$, recovering full dense weight reuse.
- When every row scatters to disjoint experts ($U(m) = mK$), weight reads grow alongside compute and reuse shrinks.

```sketch title="Weight Reuse in Dense Linear Layers vs. Scattered Expert Routing in Sparse MoE" note="Purple blocks denote weight tiles fetched from unified memory. Dense layers share one weight read across all rows; MoE reuse depends on the deduplicated count of active routed experts U(m)."
<svg viewBox="0 0 704 214">
  <rect class="panel" x="0" y="0" width="344" height="214" rx="12"/>
  <text class="caps" x="22" y="26">DENSE GEMM · FULL WEIGHT SHARING</text>
  <g class="node blue"><rect x="22" y="46" width="52" height="24" rx="4"/><tex class="mid" x="48" y="58">x_1</tex></g>
  <g class="node blue"><rect x="22" y="76" width="52" height="24" rx="4"/><tex class="mid" x="48" y="88">x_2</tex></g>
  <g class="node blue"><rect x="22" y="106" width="52" height="24" rx="4"/><tex class="mid" x="48" y="118">x_3</tex></g>
  <g class="node blue"><rect x="22" y="136" width="52" height="24" rx="4"/><tex class="mid" x="48" y="148">x_4</tex></g>
  <path class="edge" d="M74 58 H114" marker-end="url(#arrow)"/>
  <path class="edge" d="M74 88 H114" marker-end="url(#arrow)"/>
  <path class="edge" d="M74 118 H114" marker-end="url(#arrow)"/>
  <path class="edge" d="M74 148 H114" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="118" y="46" width="112" height="114" rx="6"/><tex class="mid" x="174" y="94">W^\top</tex><text class="mid small" x="174" y="118">Fetched once</text></g>
  <path class="edge" d="M230 58 H266" marker-end="url(#arrow)"/>
  <path class="edge" d="M230 88 H266" marker-end="url(#arrow)"/>
  <path class="edge" d="M230 118 H266" marker-end="url(#arrow)"/>
  <path class="edge" d="M230 148 H266" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="270" y="46" width="52" height="114" rx="6"/><tex class="mid" x="296" y="103">Y_{1:4}</tex></g>
  <tex class="mid small" x="172" y="188">I_{\mathrm{dense}}(m) = 4m\;\mathrm{FLOP/Byte}</tex>

  <rect class="panel" x="360" y="0" width="344" height="214" rx="12"/>
  <text class="caps" x="382" y="26">SPARSE MOE · 256 ROUTED + 1 SHARED</text>
  <g class="node blue"><rect x="382" y="46" width="52" height="24" rx="4"/><tex class="mid" x="408" y="58">x_1</tex></g>
  <g class="node blue"><rect x="382" y="76" width="52" height="24" rx="4"/><tex class="mid" x="408" y="88">x_2</tex></g>
  <g class="node blue"><rect x="382" y="106" width="52" height="24" rx="4"/><tex class="mid" x="408" y="118">x_3</tex></g>
  <g class="node blue"><rect x="382" y="136" width="52" height="24" rx="4"/><tex class="mid" x="408" y="148">x_4</tex></g>
  <path class="edge" d="M434 58 H478" marker-end="url(#arrow)"/>
  <path class="edge" d="M434 88 H460 V62 H478" marker-end="url(#arrow)"/>
  <path class="edge" d="M434 118 H466 V98 H478" marker-end="url(#arrow)"/>
  <path class="edge" d="M434 148 H478" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="482" y="44" width="198" height="32" rx="5"/><text class="mid small b" x="581" y="60">Shared + hot experts (GEMM)</text></g>
  <g class="node plain"><rect x="482" y="86" width="198" height="32" rx="5"/><text class="mid small" x="581" y="102">Partially shared (2–3 rows)</text></g>
  <g class="node clay"><rect x="482" y="128" width="198" height="32" rx="5"/><text class="mid small" x="581" y="144">Scattered tail (1-row GEMV)</text></g>
  <tex class="mid small" x="532" y="188">I_{\mathrm{MoE}}(m) = \frac{4m(K+1)}{U(m)+1}\;\mathrm{FLOP/Byte}</tex>
</svg>
<svg viewBox="0 0 340 420">
  <rect class="panel" x="0" y="0" width="340" height="202" rx="12"/>
  <text class="caps" x="18" y="24">DENSE GEMM · FULL SHARING</text>
  <g class="node blue"><rect x="18" y="42" width="48" height="108" rx="5"/><tex class="mid" x="42" y="96">X_{1:4}</tex></g>
  <path class="edge" d="M66 96 H104" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="108" y="42" width="120" height="108" rx="6"/><tex class="mid" x="168" y="86">W^\top</tex><text class="mid small" x="168" y="110">Fetched once</text></g>
  <path class="edge" d="M228 96 H266" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="270" y="42" width="52" height="108" rx="5"/><tex class="mid" x="296" y="96">Y_{1:4}</tex></g>
  <tex class="mid small" x="170" y="176">I_{\mathrm{dense}}(m) = 4m\;\mathrm{FLOP/Byte}</tex>

  <rect class="panel" x="0" y="216" width="340" height="204" rx="12"/>
  <text class="caps" x="18" y="240">SPARSE MOE · ROUTED TILES</text>
  <g class="node blue"><rect x="18" y="258" width="48" height="108" rx="5"/><tex class="mid" x="42" y="312">X_{1:4}</tex></g>
  <path class="edge" d="M66 274 H104" marker-end="url(#arrow)"/>
  <path class="edge" d="M66 312 H104" marker-end="url(#arrow)"/>
  <path class="edge" d="M66 350 H104" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="108" y="256" width="214" height="30" rx="5"/><text class="mid small b" x="215" y="271">Shared + hot experts (GEMM)</text></g>
  <g class="node plain"><rect x="108" y="296" width="214" height="30" rx="5"/><text class="mid small" x="215" y="311">Partially shared (2–3 rows)</text></g>
  <g class="node clay"><rect x="108" y="336" width="214" height="30" rx="5"/><text class="mid small" x="215" y="351">Scattered tail (1-row GEMV)</text></g>
  <tex class="mid small" x="170" y="394">I_{\mathrm{MoE}}(m) = 4m(K+1) / (U(m)+1)</tex>
</svg>
```

Sampling 8,720 layer dispatches of 8-row verification on the M3 Max (246,161 routed expert tiles across Go, prose, and a real Pi request) gives the empirical value of $U(8)$: out of $8 \times 8 = 64$ routed slots, an 8-row step activates **$U(8) = 28.23$ distinct routed experts per layer on average**. Substituting into our formula raises effective MoE arithmetic intensity from $4\;\mathrm{FLOP/Byte}$ to $4 \times 8 \times 9 / 29.23 \approx 9.85\;\mathrm{FLOP/Byte}$ ($2.46\times$), while 32-row code bursts activate only $53.35$–$72.33$ distinct experts per layer ($15.7$–$21.1\;\mathrm{FLOP/Byte}$).

```echarts title="During 8-row verification, half of routed expert tiles serve 1 row, while multi-row tiles carry bulk compute" note="Measured across 8,720 layer dispatches on M3 Max (246,161 routed expert tiles; 1 additional shared expert always processes all 8 rows). Splash runs column GEMV for 1–2 rows and tiled GEMM for ≥3 rows." height="300"
{
  "tooltip": {"trigger": "axis"},
  "xAxis": {
    "type": "category",
    "data": ["1 row", "2 rows", "3 rows", "4 rows", "5 rows", "6 rows", "7 rows", "8 rows"],
    "name": "Rows assigned to a single routed expert within an 8-row pass",
    "nameLocation": "middle",
    "nameGap": 28
  },
  "yAxis": {
    "type": "value",
    "axisLabel": {"formatter": "{value}K"}
  },
  "series": [
    {
      "name": "Routed expert tiles (thousands)",
      "type": "bar",
      "label": {"show": true, "position": "top", "formatter": "{c}K"},
      "data": [
        {"value": 123.5, "itemStyle": {"color": "var(--stone)"}},
        {"value": 50.2, "itemStyle": {"color": "var(--stone)"}},
        {"value": 26.4, "itemStyle": {"color": "var(--clay)"}},
        {"value": 15.6, "itemStyle": {"color": "var(--clay)"}},
        {"value": 10.5, "itemStyle": {"color": "var(--clay)"}},
        {"value": 7.1, "itemStyle": {"color": "var(--clay)"}},
        {"value": 5.7, "itemStyle": {"color": "var(--clay)"}},
        {"value": 7.2, "itemStyle": {"color": "var(--clay)"}}
      ]
    }
  ]
}
```

Two practical consequences follow directly from this histogram:
1. **Batched verification still pays off handsomely on MoE**: whereas a 1-row step takes ~11.8 ms on the M3 Max, an 8-row pass takes ~19.5 ms, a 16-row pass ~24.9 ms, and a full 32-row pass ~39.1 ms—roughly one-tenth the cost of 32 serial passes.
2. **Expert work is heavily skewed**: 1-row and 2-row GEMV tiles make up $70.6\%$ of tile dispatches, while $\ge 3$-row GEMM tiles (brick red) plus the shared expert dominate matrix-multiply occupancy—motivating the heavy-first expert scheduler in Section 5.

### 1.3 The Governing Throughput Equation and Four Optimization Levers

Let a draft step propose $k$ tokens ($m = k + 1$ verification rows including the anchor). Let $E_i$ denote a match at position $i$ along the true prefix, with conditional match probability $p_i = P(E_i \mid E_1, \dots, E_{i-1})$. By the chain rule of probability, the chance of matching at least the first $j$ tokens is:

$$
P(A \ge j) = \prod_{i=1}^{j} p_i
$$

Applying the tail-sum identity $A = \sum_{j=1}^k \mathbf{1}[A \ge j]$ and adding the guaranteed target token yields the exact expected step advance $L = 1 + A$:

$$
\mathbb{E}[L] = 1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i
$$

For a candidate tree $\mathcal{T}$ of $m - 1$ nodes, linearity of expectation generalizes the numerator to $1 + \sum_{v \in \mathcal{T}} \prod_{u \preceq v} p_u$; for a single chain with constant conditional hit rate $\alpha$, it reduces to the geometric sum $\frac{1 - \alpha^{k+1}}{1 - \alpha}$.

Dividing by the mean cycle wall time $T_{\mathrm{cycle}} = T_d(k) + T_v(m) + T_o$ (drafting, $m$-row target verification, and scheduling/synchronization) gives the **master throughput equation**:

$$
\boxed{\mathrm{TPS} = \frac{1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i}{T_d(k) + T_v(m) + T_o}}
$$

Every optimization in the next four sections targets a specific term of this fraction:

- **Section 2 (CPU Environment & Compiler Drafting)**: Drive $T_d \to 0$ off the critical path and push $p_i \to 1$ across spans of dozens to hundreds of structured tokens.
- **Section 3 (`DFlash2` Prefix-Reward Fine-Tuning)**: On novel code where lookup cannot help, differentiate the numerator $\sum_{j=1}^7 \prod_{i=1}^j p_i$ directly to train the 5-block GPU drafter.
- **Section 4 (Sparse-Attention Retrieval & In-Place RoPE Shift)**: Rotate relevant blocks from a 16K history archive into the 2,047-slot draft window to lift $p_i$ in multi-turn sessions.
- **Section 5 (32-Row Metal Verifier & MoE Kernels)**: Raise physical verification capacity $m$ from 16 to 32 rows, derive the hardware break-even gate, and trim $T_v(m)$.

Use the interactive widget below to replay the 3-lane decoding race on the 793-token `rollout.py` refactoring request, and drag the conditional hit rate $\alpha$ across verification widths $m \in \{8, 16, 32\}$:

```widget src="../../widgets/envdraft/verify.js" title="Interactive Demo: 3-Lane Decoding Race on a 793-Token Refactoring Turn and Master Throughput Explorer" note="The animation uses the mean v1.0.0 replay rates for Splash and EnvDraft, step counts from the instrumented replay, and the 84.91 tok/s Terminal-Bench rate for the projected AR lane. The curves use measured 8-, 16-, and 32-row latencies."
../../images/envdraft/w-verify-en.png | Static image: Progress comparison at 2.10 s between 1-row autoregressive decoding (85 tok/s), stock Splash (215 tok/s, 149 passes), and EnvDraft (378 tok/s, 68 passes), paired with predicted throughput curves across hit rates for 8, 16, and 32 rows
../../images/envdraft/w-verify-en-n.png | Mobile version of the static figure
```

---

## 2. Advantage 1: Turning the Software Environment and Compiler into Zero-Cost Drafters

Looking at the master equation, the highest-leverage move is immediate: before asking a small neural network to guess tokens 7 at a time, check how much of the upcoming reply is already determined by the files, tool schemas, and language semantics in front of the agent.

### 2.1 Why a 6-Line Edit Emits 793 Tokens—and Why Raw Lookup Stops at Token 18

Return to the `rollout.py` refactoring turn. The original 29-line `run()` function set up a temporary test fixture and ran a subprocess; we asked Pi to extract the setup lines into a reusable `fixture()` helper.

The file grew from 29 lines to 35—six new lines, two of which were blank. Why did Qwen4 decode **793 tokens** to add four lines of code?

Because Pi's `edit` tool requires a JSON object containing both the exact existing snippet `oldText` (to locate the patch uniquely) and the replacement `newText`. Counting tokens along Qwen4's actual output boundaries:

- `oldText` takes **341 tokens**, repeating the 29 lines just loaded by `read` verbatim.
- `newText` takes **397 tokens**, repeating those same 29 lines a second time around the extracted helper signature.
- Tool call framing, file path, and JSON punctuation take the remaining **55 tokens**.

Copying from context goes back to shallow aggressive decoding for grammatical error correction[@gec] and Prompt Lookup Decoding[@lookup]: match the last $n$ generated tokens $x_{t-n+1:t}$ against an earlier occurrence $x_{j-n+1:j}$ and propose the following span $x_{j+1:j+k}$. Stock Splash already implements suffix lookup and skips `DFlash2` whenever a reliable continuation is found.

Since all 29 lines of `run()` sit inside the 3,827 prompt tokens, stock lookup ought to sweep all 341 tokens of `oldText`. Yet searching the prompt token stream for `oldText` matches at most **18 consecutive tokens**.

The culprit is **JSON string escaping across BPE token boundaries**:

```python
# Raw file content inside the read tool output: literal newline and quotes
def run():
    return "test"
```

```json
// Tool call argument inside edit JSON: escaped \n and \"
"def run():\n    return \"test\""
```

A few backslashes barely change the characters, but a BPE tokenizer segments literal newlines and `"test"` into completely different integer token IDs than `\n    ` and `\"test\"`. Token-level suffix matching breaks at the first escaped quote or newline boundary.

Fixing this representation mismatch requires zero changes to the prompt. While the GPU begins prefill, the CPU slices recently read files along AST function and class boundaries, ranks the top candidates by filename, prompt identifiers, and tool diagnostics, **JSON-escapes and tokenizes them in advance**, and stages the resulting `oldText` argument sequences in an out-of-prompt candidate bank.

```sketch title="A 6-line edit emits 793 tokens: pre-escaping AST slices raises consecutive match length from 18 to 341" note="Top bar scales to Qwen4's exact token counts on the rollout.py edit; bottom bars show measured longest contiguous match of oldText against raw prompt tokens versus the CPU JSON-escaped candidate bank."
<svg viewBox="0 0 704 250">
  <rect class="panel" x="0" y="0" width="704" height="250" rx="12"/>
  <text class="caps" x="24" y="26">ANATOMY OF ONE EDIT CALL · 793 TOKENS</text>
  <rect x="24" y="42" width="282" height="28" rx="4" fill="var(--blue)"/>
  <rect x="309" y="42" width="328" height="28" rx="4" fill="var(--teal)"/>
  <rect x="640" y="42" width="40" height="28" rx="4" fill="var(--orange)"/>
  <text class="mid small b" x="165" y="86">oldText copy: 341 tok (43.0%)</text>
  <text class="mid small b" x="473" y="86">newText result: 397 tok (29 old lines + 6 new)</text>
  <text class="end small" x="680" y="86">JSON 55</text>

  <line x1="24" y1="106" x2="680" y2="106" stroke="var(--line)" stroke-dasharray="3 3"/>

  <text class="small b ink" x="24" y="130">Raw prompt lookup: searching unescaped source tokens for JSON oldText</text>
  <text class="end mono b accent" x="680" y="130">18 / 341 tok (5.3%)</text>
  <text class="mono small mute" x="24" y="150">Raw file: def run():  ↵      return "test"   ≠   JSON arg: def run():\n    return \"test\"</text>
  <rect x="24" y="162" width="656" height="14" rx="3" fill="var(--line)"/>
  <rect x="24" y="162" width="34.6" height="14" rx="3" fill="var(--clay)"/>

  <text class="small b ink" x="24" y="198">EnvDraft: CPU AST slicing + JSON escaping &amp; tokenization (zero prompt tokens)</text>
  <text class="end mono b" x="680" y="198" fill="var(--teal-ink)">341 / 341 tok (100%)</text>
  <rect x="24" y="212" width="656" height="14" rx="3" fill="var(--teal)"/>
</svg>
<svg viewBox="0 0 340 288">
  <rect class="panel" x="0" y="0" width="340" height="288" rx="12"/>
  <text class="caps" x="18" y="24">ONE EDIT CALL · 793 TOKENS</text>
  <rect x="18" y="40" width="130" height="24" rx="4" fill="var(--blue)"/>
  <rect x="150" y="40" width="151" height="24" rx="4" fill="var(--teal)"/>
  <rect x="303" y="40" width="19" height="24" rx="4" fill="var(--orange)"/>
  <text class="small b" x="18" y="82">oldText 341 · newText 397 · JSON 55</text>
  <text class="small mute" x="18" y="100">Only 6 lines added; 29 lines repeated twice</text>

  <line x1="18" y1="116" x2="322" y2="116" stroke="var(--line)" stroke-dasharray="3 3"/>

  <text class="small b ink" x="18" y="140">Raw prompt lookup</text>
  <text class="end mono b accent" x="322" y="140">18 / 341</text>
  <text class="mono small mute" x="18" y="160">↵ and "test" ≠ \n and \"test\"</text>
  <rect x="18" y="172" width="304" height="13" rx="3" fill="var(--line)"/>
  <rect x="18" y="172" width="16.1" height="13" rx="3" fill="var(--clay)"/>

  <text class="small b ink" x="18" y="212">CPU pre-escaped AST slice</text>
  <text class="end mono b" x="322" y="212" fill="var(--teal-ink)">341 / 341</text>
  <text class="small mute" x="18" y="232">384 contiguous tokens incl. tool header</text>
  <rect x="18" y="246" width="304" height="13" rx="3" fill="var(--teal)"/>
</svg>
```

On the `rollout.py` turn, one pre-built CPU candidate spans **384 contiguous tokens**—37 tokens of tool call and file path, all 341 tokens of `oldText`, and 6 tokens transitioning cleanly to `", "newText": "`—matching Qwen4's greedy output from start to finish.

Across **110 deduplicated Pi replies (52,734 tokens)** from six scored maintenance and Terminal-Bench tasks, measuring the share of output positions covered by $\ge 8$-token exact draft continuations confirms where environment candidates add the most headroom:

```data title="Share of Output Tokens Covered by ≥8-Token Exact Copy Proposals Across 110 Real Pi Replies" bars="Native Lookup,Environment Pool" mark="Edit file patch" note="Scored at every committed anchor using only previously visible messages. Edit turns gain nearly 30 percentage points once serialized patch views enter the bank."
Agent Turn Type | Replies | Scored Tokens | Native Lookup | Environment Pool
Bash heredoc script | 28 | 15426 | 55.5% | 55.6%
Edit file patch | 4 | 2764 | 42.8% | 72.1%
Write full file | 11 | 8138 | 33.6% | 33.8%
Bash run or debug | 48 | 23120 | 14.7% | 14.9%
Other Bash | 3 | 166 | 7.8% | 18.7%
Read file call | 11 | 1832 | 9.3% | 13.4%
Plain text reply | 5 | 1288 | 8.3% | 8.3%
```

`Bash heredoc` turns mostly reuse earlier commands that already sit in the prompt in identical format ($55.5\%$). On `Edit` turns, pre-escaping and patch views raise $\ge 8$-token coverage from **$42.8\%$ to $72.1\%$**.

### 2.2 The Compiler as a Semantic Drafter: In-Memory TypeScript vs. Blind Text Replacement

What happens when the agent is *not* copying verbatim—for example, migrating a caller file after renaming `Writer.put` to `saveRecord`?

Naive whole-word text substitution (`put` $\to$ `saveRecord`) fails whenever lexical bindings diverge:
- **Mixed receivers (`mixed`)**: `writer.put(x)` sits alongside `alarm.put(x)` on an unrelated class.
- **Shadowed identifiers (`shadow`)**: an inner function parameter named `put` masks the outer receiver.
- **Import aliases (`alias`)**: renamed imports sit beside unrelated methods.
- **String literals (`literal`)**: log messages like `console.log("put failed")` contain the word `"put"` inside quotes.

Across the four collision cases, whole-word replacement matched the first 31 to 54 tokens of the expected file.

Because CPU cores sit idle while the M3 Max GPU runs prefill, the rename experiment keeps a warm **in-memory TypeScript 5.8.3 Language Service** ([`router/rename.cjs`](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/router/rename.cjs)) running over an isolated virtual filesystem populated strictly from files observed in the conversation. Resolving symbol references against the AST rewrites *only* call sites bound to `Writer.put`:

```sketch title="Whole-Word Text Substitution vs. TypeScript Compiler Drafting Under Lexical Scope Collisions" note="Across four name collisions, the matching prefix of the expected file grew from 31–54 to 143–162 tokens. Both methods matched 84 tokens on the fifth file, which had no collisions."
<svg viewBox="0 0 704 226">
  <rect class="panel" x="0" y="0" width="344" height="226" rx="12"/>
  <text class="caps" x="22" y="26">WHOLE-WORD REPLACE · REGEX SUBSTITUTE</text>
  <g class="node teal"><rect x="18" y="44" width="308" height="32" rx="5"/><text class="mono small" x="28" y="60">writer.saveRecord(item);  // ✓ valid</text></g>
  <g class="node clay"><rect x="18" y="86" width="308" height="32" rx="5"/><text class="mono small" x="28" y="102">alarm.saveRecord(alert);  // ✗ wrong class</text></g>
  <g class="node clay"><rect x="18" y="128" width="308" height="32" rx="5"/><text class="mono small" x="28" y="144">log("saveRecord failed"); // ✗ literal</text></g>
  <text class="small accent b" x="22" y="186">4 collisions · 31–54 matching tokens</text>
  <text class="small mute" x="22" y="206">Median time to ready 1.48 ms · 382.34 tok/s</text>

  <rect class="panel" x="360" y="0" width="344" height="226" rx="12"/>
  <text class="caps" x="382" y="26">TS LANGUAGE SERVICE · COMPILER DRAFT</text>
  <g class="node teal"><rect x="378" y="44" width="308" height="32" rx="5"/><text class="mono small" x="388" y="60">writer.saveRecord(item);  // ✓ bound</text></g>
  <g class="node teal"><rect x="378" y="86" width="308" height="32" rx="5"/><text class="mono small" x="388" y="102">alarm.put(alert);         // ✓ intact</text></g>
  <g class="node teal"><rect x="378" y="128" width="308" height="32" rx="5"/><text class="mono small" x="388" y="144">log("put failed");        // ✓ intact</text></g>
  <text class="small b" x="382" y="186" fill="var(--teal-ink)">4 collisions · 143–162 matching tokens</text>
  <text class="small mute" x="382" y="206">Median time to ready 4.09 ms · 401.24 tok/s</text>
</svg>
<svg viewBox="0 0 340 436">
  <rect class="panel" x="0" y="0" width="340" height="208" rx="12"/>
  <text class="caps" x="18" y="24">WHOLE-WORD REPLACE</text>
  <g class="node teal"><rect x="18" y="40" width="304" height="30" rx="5"/><text class="mono small" x="28" y="55">writer.saveRecord(item);  // ✓</text></g>
  <g class="node clay"><rect x="18" y="78" width="304" height="30" rx="5"/><text class="mono small" x="28" y="93">alarm.saveRecord(alert);  // ✗ wrong</text></g>
  <g class="node clay"><rect x="18" y="116" width="304" height="30" rx="5"/><text class="mono small" x="28" y="131">log("saveRecord failed"); // ✗ wrong</text></g>
  <text class="small accent b" x="18" y="168">4 collisions · 31–54 matching tokens</text>
  <text class="small mute" x="18" y="188">Median 1.48 ms · 382.34 tok/s</text>

  <rect class="panel" x="0" y="222" width="340" height="214" rx="12"/>
  <text class="caps" x="18" y="246">TS LANGUAGE SERVICE DRAFT</text>
  <g class="node teal"><rect x="18" y="262" width="304" height="30" rx="5"/><text class="mono small" x="28" y="277">writer.saveRecord(item);  // ✓ bound</text></g>
  <g class="node teal"><rect x="18" y="300" width="304" height="30" rx="5"/><text class="mono small" x="28" y="315">alarm.put(alert);         // ✓ intact</text></g>
  <g class="node teal"><rect x="18" y="338" width="304" height="30" rx="5"/><text class="mono small" x="28" y="353">log("put failed");        // ✓ intact</text></g>
  <text class="small b" x="18" y="390" fill="var(--teal-ink)">4 collisions · 143–162 matching tokens</text>
  <text class="small mute" x="18" y="410">Median 4.09 ms · 401.24 tok/s</text>
</svg>
```

Across 60 controlled M3 Max requests covering all five binding patterns plus a short-answer control (`brief`, fixed 8-row verification, 1,404 identical net decoded tokens per arm), the warm TypeScript worker finished building and tokenizing its bank in a median **4.09 ms** during prefill, with zero late or missing banks:

```echarts title="Controlled TypeScript Rename Replay on M3 Max: Compiler Drafting Reaches 401 tok/s" note="60 cold-cache requests across 5 arms in rotated and reversed orders (1,404 identical net decoded tokens per arm, matching token-ID digests). Verification width fixed at 8 rows to isolate candidate quality." height="260"
{
  "tooltip": {"trigger": "axis", "valueFormatter": "{value} tok/s"},
  "grid": {"left": 12, "right": 64, "top": 12, "bottom": 36},
  "xAxis": {
    "type": "value",
    "min": 320,
    "max": 420,
    "axisLabel": {"formatter": "{value}"},
    "name": "Net decode throughput (tok/s)",
    "nameLocation": "middle",
    "nameGap": 24
  },
  "yAxis": {
    "type": "category",
    "inverse": true,
    "data": ["Native Lookup", "Text Replace", "Frozen Router", "Neural v19 Alone", "TS Compiler"]
  },
  "series": [
    {
      "type": "bar",
      "label": {"show": true, "position": "right", "formatter": "{c}"},
      "data": [
        {"value": 358.26, "itemStyle": {"color": "var(--stone)"}},
        {"value": 382.34, "itemStyle": {"color": "var(--stone)"}},
        {"value": 390.37, "itemStyle": {"color": "var(--blue)"}},
        {"value": 392.79, "itemStyle": {"color": "var(--stone)"}},
        {"value": 401.24, "itemStyle": {"color": "var(--clay)"}}
      ]
    }
  ]
}
```

Compare the top and fourth bars: on a symbol rename, stock suffix lookup (`358.26 tok/s`) is actually **nearly 9% slower** than running neural `DFlash2` alone (`392.79 tok/s`), because lookup repeatedly proposes stale pre-rename identifiers that waste verification slots. Replacing stale text matches with compiler-resolved AST drafts pushes throughput to **401.24 tok/s** ($+12.0\%$ over stock lookup).

### 2.3 A Tournament Router Inspired by CPU Branch Prediction (`Fusion`)

With 8 structured CPU sources (AST patches, JSON-escaped `oldText`, TypeScript compiler renames, Python AST slices, shell heredocs, and cross-turn retrieval) competing alongside native lookup and GPU `DFlash2`, who gets the verification budget on any given step? Even when the compiler predicts the updated file accurately, the LLM might choose to explain its plan first or run `sed` instead.

This arbitration problem mirrors **McFarling's tournament branch predictor and TAGE** in superscalar CPUs—and follows Rich Sutton's *Bitter Lesson*: deterministic tools supply exact candidates, while a learned policy allocates verification slots from empirical feedback rather than brittle `if is_editing()` heuristics.

`EnvDraft`'s `Fusion` router operates in two stages:
1. **Decoupled asynchronous staging**: As soon as a request arrives, the gateway lets the GPU begin prefill while the CPU packs up to 96 candidate spans (capped at 12,288 token IDs). When no external switch occurs, median extra CPU time is **1.26 ms (0.16% of request wall time)**.
2. **Per-cycle feedback decision tree**: Before each verification step, the C++ runtime probes the bank with the latest token trigram and evaluates a zero-dependency C++ regression tree (`Fusion.inc`, trained on 5,358 recorded verification cycles) over 28 features—backward match length, forward continuation length, 7-token cross-source consensus votes, and trailing `1-, 2-, 4-, and 8-step` acceptance rates.

When two sources agree on the first 7 tokens—making a 7-token local tree indifferent—a tie-breaker selects the tool-aligned source with the deeper forward continuation. On the 68-step `rollout.py` edit, **28 steps** switched to external environment proposals.

---

## 3. Advantage 2: When Writing Fresh Code, What Objective Should the Neural Drafter Optimize?

Once Qwen4 finishes copying `oldText`, crosses `", "newText": "`, and begins inventing a new helper name, docstring, or control flow, no file or compiler holds the answer. Execution falls back to the 5-block GPU neural drafter `DFlash2`. How can we make `DFlash2` land longer accepted prefixes without making the draft network any larger?

### 3.1 Parallel Block Drafting and $16 \times 16$ Pairwise Scoring in `DFlash2`

Early speculative decoding used a small autoregressive model to draft tokens one by one, paying 7 serial forward passes just to propose 7 tokens.

`DFlash`[@dflash] amortizes drafting by reusing intermediate hidden states from the target model's latest pass, feeding them alongside the committed anchor and 7 masked positions into a lightweight 5-layer network to **predict all 7 future slots in a single forward pass**.

Predicting 7 slots simultaneously introduces a coordination problem: if slot 1 is split between `return` and `raise`, slot 2 does not yet know which word slot 1 will pick, risking incoherent combinations like `return ValueError`.

`DFlash2`[@dflash2] resolves adjacent dependencies in parallel with a factored bilinear transition score. Retaining the top 16 unary candidates $U_i(\cdot)$ at each slot $i$, the conditional score of candidate $b$ at slot $i$ given choice $a$ at slot $i - 1$ is:

$$
S_i(a, b) = U_i(b) + \bigl\langle A_a \odot g(h_i),\; B_b \bigr\rangle
$$

Here $A_a$ and $B_b$ are low-rank token embeddings and $g(h_i)$ gates feature dimensions from the draft hidden state $h_i$. Evaluating all $16 \times 16$ pairs per adjacent boundary happens in one batched pass; tree construction simply looks up the row matching each chosen parent token.

### 3.2 Deriving the Prefix Reward and Its $2^{8-i} - 1$ Positional Gradient

Why doesn't standard cross-entropy train `DFlash2` optimally for speculative verification?

Compare two 7-token drafts against a reference sequence. Both match **6 out of 7 positions** ($85.7\%$ token accuracy):

```sketch title="Two drafts with identical 6/7 token accuracy advance by 2 vs. 7 tokens (3.5× difference)" note="Green slots survive along the unbroken prefix; brick-red marks the first mismatch corrected by the target model; gray matches after the miss are discarded."
<svg viewBox="0 0 704 198">
  <rect class="panel" x="0" y="0" width="704" height="198" rx="12"/>
  <text class="small b ink" x="28" y="28">Draft A: Misses at slot 2 (five later matches follow a broken prefix)</text>
  <text class="end small b accent" x="676" y="28">Advances 2 tokens</text>
  <g class="node teal"><rect x="28" y="42" width="88" height="32" rx="5"/><text class="mid b" x="72" y="58">✓</text></g>
  <g class="node clay"><rect x="121" y="42" width="88" height="32" rx="5"/><text class="mid b" x="165" y="58">✗ fix</text></g>
  <g class="node"><rect x="214" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="258" y="58">✓ drop</text></g>
  <g class="node"><rect x="307" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="351" y="58">✓ drop</text></g>
  <g class="node"><rect x="400" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="444" y="58">✓ drop</text></g>
  <g class="node"><rect x="493" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="537" y="58">✓ drop</text></g>
  <g class="node"><rect x="586" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="630" y="58">✓ drop</text></g>

  <text class="small b ink" x="28" y="114">Draft B: Matches slots 1–6 consecutively, misses at slot 7</text>
  <text class="end small b" x="676" y="114" fill="var(--teal-ink)">Advances 7 tokens (3.5×)</text>
  <g class="node teal"><rect x="28" y="128" width="88" height="32" rx="5"/><text class="mid b" x="72" y="144">✓</text></g>
  <g class="node teal"><rect x="121" y="128" width="88" height="32" rx="5"/><text class="mid b" x="165" y="144">✓</text></g>
  <g class="node teal"><rect x="214" y="128" width="88" height="32" rx="5"/><text class="mid b" x="258" y="144">✓</text></g>
  <g class="node teal"><rect x="307" y="128" width="88" height="32" rx="5"/><text class="mid b" x="351" y="144">✓</text></g>
  <g class="node teal"><rect x="400" y="128" width="88" height="32" rx="5"/><text class="mid b" x="444" y="144">✓</text></g>
  <g class="node teal"><rect x="493" y="128" width="88" height="32" rx="5"/><text class="mid b" x="537" y="144">✓</text></g>
  <g class="node clay"><rect x="586" y="128" width="88" height="32" rx="5"/><text class="mid b" x="630" y="144">✗ fix</text></g>
</svg>
<svg viewBox="0 0 340 202">
  <rect class="panel" x="0" y="0" width="340" height="202" rx="12"/>
  <text class="small b ink" x="18" y="26">Miss at slot 2</text>
  <text class="end small b accent" x="322" y="26">Advance 2 tok</text>
  <g class="node teal"><rect x="18" y="40" width="40" height="32" rx="4"/><text class="mid" x="38" y="56">✓</text></g>
  <g class="node clay"><rect x="62" y="40" width="40" height="32" rx="4"/><text class="mid" x="82" y="56">✗</text></g>
  <g class="node"><rect x="106" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="126" y="56">✓</text></g>
  <g class="node"><rect x="150" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="170" y="56">✓</text></g>
  <g class="node"><rect x="194" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="214" y="56">✓</text></g>
  <g class="node"><rect x="238" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="258" y="56">✓</text></g>
  <g class="node"><rect x="282" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="302" y="56">✓</text></g>

  <text class="small b ink" x="18" y="114">Miss at slot 7</text>
  <text class="end small b" x="322" y="114" fill="var(--teal-ink)">Advance 7 tok</text>
  <g class="node teal"><rect x="18" y="128" width="40" height="32" rx="4"/><text class="mid" x="38" y="144">✓</text></g>
  <g class="node teal"><rect x="62" y="128" width="40" height="32" rx="4"/><text class="mid" x="82" y="144">✓</text></g>
  <g class="node teal"><rect x="106" y="128" width="40" height="32" rx="4"/><text class="mid" x="126" y="144">✓</text></g>
  <g class="node teal"><rect x="150" y="128" width="40" height="32" rx="4"/><text class="mid" x="170" y="144">✓</text></g>
  <g class="node teal"><rect x="194" y="128" width="40" height="32" rx="4"/><text class="mid" x="214" y="144">✓</text></g>
  <g class="node teal"><rect x="238" y="128" width="40" height="32" rx="4"/><text class="mid" x="258" y="144">✓</text></g>
  <g class="node clay"><rect x="282" y="128" width="40" height="32" rx="4"/><text class="mid" x="302" y="144">✗</text></g>
</svg>
```

Uniform token-level cross-entropy penalizes a miss at slot 2 and a miss at slot 7 equally, whereas speculative decoding extracts 2 tokens from the first and 7 from the second.

To optimize the numerator $\sum_{j=1}^7 \prod_{i=1}^j p_i$ directly, let $y_i$ be the ground-truth token at slot $i$ given the true predecessor, and define the margin over the strongest rival:

$$
m_i = S_i(y_i) - \max_{v \ne y_i} S_i(v)
$$

Replacing the step function $\mathbf{1}[m_i > 0]$ with a smooth sigmoid win probability $s_i = \sigma(m_i / \tau)$ at temperature $\tau = 0.75$ gives a differentiable **prefix reward**:

$$
\boxed{R_{\mathrm{prefix}} = \sum_{j=1}^{7} \prod_{i=1}^{j} s_i}
$$

Differentiating $R_{\mathrm{prefix}}$ with respect to margin $m_i$ reveals its built-in credit assignment. Because the first $i - 1$ products ($j < i$) do not contain $s_i$, they vanish; every product from $j = i$ to $7$ contains $s_i$, and $\partial s_i / \partial m_i = s_i(1 - s_i) / \tau$, yielding:

$$
\frac{\partial R_{\mathrm{prefix}}}{\partial m_i} = \sum_{j=i}^{7} \left(\prod_{r \ne i}^{j} s_r\right) \frac{\partial s_i}{\partial m_i} = \frac{1 - s_i}{\tau} \sum_{j=i}^{7} \prod_{r=1}^{j} s_r
$$

At the tie boundary $s_1 = \dots = s_7 = \frac{1}{2}$, the sum reduces to $\sum_{j=i}^7 2^{-j} = 2^{-7}(2^{8-i} - 1)$. Normalizing slot 7's gradient to $1$ gives an exact closed-form gradient ratio of **$2^{8-i} - 1$** (`127, 63, 31, 15, 7, 3, 1`):

```plot title="Superlinear Prefix Payoff Curves and the 127:1 Positional Gradient Ratio of $R_{\mathrm{prefix}}$" note="First panel: geometric series $\mathbb{E}[L]$ for $k=7$ (8 rows), $k=15$ (16 rows), and $k=31$ (32 rows). Second panel: exact relative partial derivative $2^{8-i} - 1$ across slots $i = 1\dots 7$ when each slot ties its top rival ($s_i = 0.5$)."
{
  "cols": 2,
  "legend": [
    {"label": "32-row verify (k=31)", "color": "var(--clay)", "shape": "line"},
    {"label": "16-row verify (k=15)", "color": "var(--blue)", "shape": "line"},
    {"label": "8-row verify (k=7)", "color": "var(--teal)", "shape": "line"}
  ],
  "panels": [
    {
      "title": "Expected advance $\\mathbb{E}[L]$ vs. hit rate $\\alpha$",
      "height": 265,
      "narrowHeight": 230,
      "x": {"domain": [0.5, 1.0], "tickFormat": ".0%", "label": "Hit rate α"},
      "y": {"domain": [0, 33], "label": "Tokens per step"},
      "grid": true,
      "marks": [
        {"mark": "line", "data": [
          {"a": 0.50, "l": 2.00}, {"a": 0.55, "l": 2.22}, {"a": 0.60, "l": 2.50}, {"a": 0.65, "l": 2.86},
          {"a": 0.70, "l": 3.33}, {"a": 0.75, "l": 4.00}, {"a": 0.80, "l": 4.99}, {"a": 0.85, "l": 6.62},
          {"a": 0.90, "l": 9.69}, {"a": 0.93, "l": 13.02}, {"a": 0.96, "l": 19.23}, {"a": 0.98, "l": 25.33}, {"a": 1.00, "l": 32.00}
        ], "x": "a", "y": "l", "stroke": "var(--clay)", "strokeWidth": 2.2},
        {"mark": "line", "data": [
          {"a": 0.50, "l": 2.00}, {"a": 0.55, "l": 2.22}, {"a": 0.60, "l": 2.50}, {"a": 0.65, "l": 2.85},
          {"a": 0.70, "l": 3.32}, {"a": 0.75, "l": 3.96}, {"a": 0.80, "l": 4.86}, {"a": 0.85, "l": 6.17},
          {"a": 0.90, "l": 8.15}, {"a": 0.93, "l": 9.81}, {"a": 0.96, "l": 12.00}, {"a": 0.98, "l": 13.79}, {"a": 1.00, "l": 16.00}
        ], "x": "a", "y": "l", "stroke": "var(--blue)", "strokeWidth": 2},
        {"mark": "line", "data": [
          {"a": 0.50, "l": 1.99}, {"a": 0.55, "l": 2.20}, {"a": 0.60, "l": 2.46}, {"a": 0.65, "l": 2.77},
          {"a": 0.70, "l": 3.14}, {"a": 0.75, "l": 3.60}, {"a": 0.80, "l": 4.16}, {"a": 0.85, "l": 4.85},
          {"a": 0.90, "l": 5.70}, {"a": 0.95, "l": 6.73}, {"a": 1.00, "l": 8.00}
        ], "x": "a", "y": "l", "stroke": "var(--teal)", "strokeWidth": 2.2},
        {"mark": "dot", "data": [
          {"a": 0.80, "l": 4.16}, {"a": 0.90, "l": 5.70}
        ], "x": "a", "y": "l", "fill": "var(--teal)", "r": 4, "tip": ["a", "l"]},
        {"mark": "text", "data": [
          {"a": 0.80, "l": 4.16, "t": "80% → 4.16"}
        ], "x": "a", "y": "l", "text": "t", "dx": -18, "dy": -12, "fill": "var(--ink)"},
        {"mark": "text", "data": [
          {"a": 0.90, "l": 5.70, "t": "90% → 5.70 (+37%)"}
        ], "x": "a", "y": "l", "text": "t", "dx": -6, "dy": 15, "fill": "var(--ink)"}
      ]
    },
    {
      "title": "Natural gradient ratio of $R_{\\mathrm{prefix}}$ by slot",
      "height": 265,
      "narrowHeight": 230,
      "x": {"label": "Draft slot i", "domain": ["1", "2", "3", "4", "5", "6", "7"]},
      "y": {"domain": [0, 142], "label": "Relative gradient (slot 7 = 1)"},
      "grid": true,
      "marks": [
        {"mark": "barY", "data": [
          {"i": "1", "g": 127}, {"i": "2", "g": 63}, {"i": "3", "g": 31},
          {"i": "4", "g": 15}, {"i": "5", "g": 7}, {"i": "6", "g": 3}, {"i": "7", "g": 1}
        ], "x": "i", "y": "g", "fill": "var(--clay)", "tip": ["i", "g"]},
        {"mark": "text", "data": [
          {"i": "1", "g": 127, "t": "127"}, {"i": "2", "g": 63, "t": "63"}, {"i": "3", "g": 31, "t": "31"},
          {"i": "4", "g": 15, "t": "15"}, {"i": "5", "g": 7, "t": "7"}, {"i": "6", "g": 3, "t": "3"}, {"i": "7", "g": 1, "t": "1"}
        ], "x": "i", "y": "g", "text": "t", "dy": -8, "fill": "var(--ink)"}
      ]
    }
  ]
}
```

Both panels illuminate a concrete design decision:
1. **Why novel code and exact copies need different widths**: At $\alpha = 0.70$, an infinitely long draft would average at most $1 / (1 - 0.7) \approx 3.33$ tokens, and 7 candidates already achieve $3.14$. Only when environment candidates push $\alpha > 0.95$ does a 32-row window separate dramatically. Meanwhile, within 8-row neural drafting, lifting $\alpha$ from $80\%$ to $90\%$ expands step progress from $4.16$ to $5.70$ ($+37\%$).
2. **Why $-R_{\mathrm{prefix}}$ needs companion supervision**: Slot 1 naturally receives **127×** the gradient of slot 7 because every downstream product depends on it. Yet if slot 1 misses badly ($s_1 \approx 0$), downstream gradients vanish; and if the true token falls outside unary top-16, pairwise scoring never even sees it.

Combining four complementary terms in [`tuning/fit.py`](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/tuning/fit.py) solves both failure modes:

$$
\mathcal{L} = 0.25\,\mathcal{L}_{\mathrm{vocab}} + 0.65\,\mathcal{L}_{\mathrm{edge}} + 0.10\,\mathcal{L}_{\mathrm{top16}} - 0.25\,R_{\mathrm{prefix}}
$$

- $\mathcal{L}_{\mathrm{vocab}}$ supervises full-vocabulary unary logits across all 248,320 tokens.
- $\mathcal{L}_{\mathrm{edge}}$ applies teacher-forced conditional cross-entropy over the gold token and its 16 live top rivals so later edges keep learning even after an early miss.
- $\mathcal{L}_{\mathrm{top16}} = \frac{1}{2}\ln\bigl(1 + \exp(2(U_i(r_{16}) - U_i(y_i) + 0.5))\bigr)$ penalizes falling behind the 16th rival $r_{16}$, keeping the true token inside the candidate pool.
- $-R_{\mathrm{prefix}}$ directly rewards unbroken prefix streaks.

### 3.3 Off-Policy Anchor Shift and Full-Position Expansion (9,833 → 43,097)

Fine-tuning quickly exposed a second subtlety: **changing the drafter changes which anchor positions get visited next**.

If stock `DFlash2` advanced 5 tokens from offset $0$ to offset $5$, our recorded rollout contained no training example starting at offset $4$. Once an updated drafter advances 4 tokens instead of 5, it lands on an interior token position never seen during training:

```sketch title="Eliminating Off-Policy Anchor Shift: Expanding All Interior Committed Positions" note="Blue nodes mark the 9,833 anchors visited during stock rollouts; purple and green nodes mark the 33,264 interior positions reconstructed from committed draft KV states, totaling 43,097 training anchors."
<svg viewBox="0 0 704 222">
  <rect class="panel" x="0" y="0" width="704" height="222" rx="12"/>
  <text class="small b ink" x="28" y="26">Visited anchors only: interior offsets have zero training examples</text>
  <text class="end small mute" x="676" y="26">Stock jump: 5 tokens (0 → 5)</text>
  <path class="edge" d="M52 62 V46 H652 V62" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="28" y="66" width="48" height="30" rx="5"/><text class="mid mono" x="52" y="81">t+0</text></g>
  <g class="node"><rect x="148" y="66" width="48" height="30" rx="5"/><text class="mid mono mute" x="172" y="81">t+1</text></g>
  <g class="node"><rect x="268" y="66" width="48" height="30" rx="5"/><text class="mid mono mute" x="292" y="81">t+2</text></g>
  <g class="node"><rect x="388" y="66" width="48" height="30" rx="5"/><text class="mid mono mute" x="412" y="81">t+3</text></g>
  <g class="node"><rect x="508" y="66" width="48" height="30" rx="5"/><text class="mid mono mute" x="532" y="81">t+4</text></g>
  <g class="node blue"><rect x="628" y="66" width="48" height="30" rx="5"/><text class="mid mono" x="652" y="81">t+5</text></g>

  <text class="small b ink" x="28" y="124">Full-anchor expansion: replay committed KV + 7 masks at every offset</text>
  <text class="end small" x="676" y="124" fill="var(--teal-ink)">Covers new landing at t+4</text>
  <path class="edge" d="M52 156 V140 H532 V156" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="28" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="52" y="175">t+0</text></g>
  <g class="node violet"><rect x="148" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="172" y="175">t+1</text></g>
  <g class="node violet"><rect x="268" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="292" y="175">t+2</text></g>
  <g class="node violet"><rect x="388" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="412" y="175">t+3</text></g>
  <g class="node teal"><rect x="508" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="532" y="175">t+4</text></g>
  <g class="node blue"><rect x="628" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="652" y="175">t+5</text></g>
  <text class="mid small b" x="352" y="206">9,833 original anchors + 33,264 expanded interior positions = 43,097 training anchors</text>
</svg>
<svg viewBox="0 0 340 230">
  <rect class="panel" x="0" y="0" width="340" height="230" rx="12"/>
  <text class="small b ink" x="18" y="24">Visited anchors only (0 → 5)</text>
  <path class="edge" d="M36 56 V42 H304 V56" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="18" y="60" width="36" height="28" rx="4"/><text class="mid mono" x="36" y="74">0</text></g>
  <g class="node"><rect x="71.6" y="60" width="36" height="28" rx="4"/><text class="mid mono mute" x="89.6" y="74">1</text></g>
  <g class="node"><rect x="125.2" y="60" width="36" height="28" rx="4"/><text class="mid mono mute" x="143.2" y="74">2</text></g>
  <g class="node"><rect x="178.8" y="60" width="36" height="28" rx="4"/><text class="mid mono mute" x="196.8" y="74">3</text></g>
  <g class="node"><rect x="232.4" y="60" width="36" height="28" rx="4"/><text class="mid mono mute" x="250.4" y="74">4</text></g>
  <g class="node blue"><rect x="286" y="60" width="36" height="28" rx="4"/><text class="mid mono" x="304" y="74">5</text></g>

  <text class="small b ink" x="18" y="118">Full expansion (covers new landing at 4)</text>
  <path class="edge" d="M36 150 V136 H250.4 V150" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="18" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="36" y="168">0</text></g>
  <g class="node violet"><rect x="71.6" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="89.6" y="168">1</text></g>
  <g class="node violet"><rect x="125.2" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="143.2" y="168">2</text></g>
  <g class="node violet"><rect x="178.8" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="196.8" y="168">3</text></g>
  <g class="node teal"><rect x="232.4" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="250.4" y="168">4</text></g>
  <g class="node blue"><rect x="286" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="304" y="168">5</text></g>
  <text class="mid small b" x="170" y="206">9,833 + 33,264 = 43,097 training anchors</text>
</svg>
```

Replaying committed draft KV states across every interior offset added **33,264 positions to the original 9,833 anchors (43,097 total)**, with future tokens strictly excluded from the forward pass.

Training rank-64 LoRA adapters across `Q/O/gate/up/down` and dynamic convolutions in all five draft blocks (12.23M parameters with straight-through 4-bit group-64 quantization simulation on an RTX A6000, merged directly back into BF16 weights at export) steadily reduced closed-loop verification passes on 26 held-out replies (`10,548` tokens from Python's `string` and `filecmp`, all lookup and external banks disabled, fixed 8-row verification):

```data title="Closed-Loop Target Passes Needed to Decode 10,548 Held-Out Tokens (Neural Draft Only)" bars="Target Passes" mark="v19 (full anchors + prefix reward)" note="26 held-out replies on Python's string and filecmp modules. All lookup and external banks disabled; fixed 8-row verification."
Draft Checkpoint | Target Passes | Mean Advance (tok/step) | Pass Reduction
Stock DFlash2 | 2444 | 4.32 | —
v5 (multi-turn Rank-64) | 2257 | 4.67 | -7.65%
v16 (+ live top-16 margin) | 2207 | 4.78 | -9.70%
v19 (full anchors + prefix reward) | 2154 | 4.90 | -11.87%
```

Across the exact same 10,548 tokens, `v19` eliminates **290 full target passes ($-11.87\%$)**.

---

## 4. Advantage 3: Seeing Earlier Code—Sparse-Attention Retrieval and In-Place RoPE Rotation

Fine-tuning `v19` sharpens local drafting, yet multi-turn coding sessions routinely stretch past 8K–16K tokens. When the agent reads a function signature in turn 2 and writes a call to it in turn 15, that signature has long scrolled past `DFlash2`'s **2,048-token direct KV window**.

### 4.1 Why Loading High-Attention History Blocks Cut Retained Tokens by 9.93%

Widening `DFlash2`'s attention window to 16K would inflate $T_d$ on every step. Instead, since we have 2,047 history slots (plus 1 anchor = 2,048), why spend all 2,047 on the most recent tokens—which are often verbose test logs—rather than packing the most relevant earlier blocks?

During the previous verification pass, `Qwen4`'s sparse-attention indexer already scored every 4-token block in history. Using the last accepted row's relevance scores, we partition the 2,047 draft history slots into two zones:

- **Retrieved archive blocks ($383 \times 4 = 1{,}532$ slots)**: the top-scoring 383 four-token blocks from a 16K committed draft-KV archive, kept in chronological order.
- **Contiguous recent tail ($515$ slots)**: the 515 most recent committed tokens ($1{,}532 + 515 = 2{,}047$).

```sketch title="Reallocating the Drafter's 2,047 History Slots: 383 High-Score Archive Blocks + 515 Recent Tokens" note="Block relevance scores come free from Qwen4's previous sparse-attention pass. The 16K draft KV ring archive occupies 80 MiB and repacks every 128 committed tokens."
<svg viewBox="0 0 704 228">
  <rect class="panel" x="0" y="0" width="704" height="228" rx="12"/>
  <text class="caps" x="24" y="26">16K COMMITTED DRAFT KV ARCHIVE · SCORED BY TARGET SPARSE ATTENTION</text>
  <rect x="24" y="42" width="44" height="24" rx="3" fill="var(--violet)"/>
  <rect x="72" y="42" width="44" height="24" rx="3" fill="var(--line)"/>
  <rect x="120" y="42" width="44" height="24" rx="3" fill="var(--line)"/>
  <rect x="168" y="42" width="44" height="24" rx="3" fill="var(--violet)"/>
  <rect x="216" y="42" width="44" height="24" rx="3" fill="var(--line)"/>
  <rect x="264" y="42" width="44" height="24" rx="3" fill="var(--violet)"/>
  <rect x="312" y="42" width="44" height="24" rx="3" fill="var(--violet)"/>
  <rect x="360" y="42" width="44" height="24" rx="3" fill="var(--line)"/>
  <rect x="408" y="42" width="44" height="24" rx="3" fill="var(--violet)"/>
  <rect x="456" y="42" width="44" height="24" rx="3" fill="var(--line)"/>
  <rect x="504" y="42" width="44" height="24" rx="3" fill="var(--violet)"/>
  <rect x="552" y="42" width="128" height="24" rx="3" fill="var(--teal)"/>

  <path class="edge" d="M46 68 L74 114" marker-end="url(#arrow)"/>
  <path class="edge" d="M190 68 L148 114" marker-end="url(#arrow)"/>
  <path class="edge" d="M286 68 L222 114" marker-end="url(#arrow)"/>
  <path class="edge" d="M334 68 L296 114" marker-end="url(#arrow)"/>
  <path class="edge" d="M430 68 L370 114" marker-end="url(#arrow)"/>
  <path class="edge" d="M526 68 L444 114" marker-end="url(#arrow)"/>
  <path class="edge" d="M616 68 L596 114" marker-end="url(#arrow)"/>

  <text class="caps" x="24" y="136">VIRTUAL DRAFT WINDOW · 2,047 HISTORY + 1 ANCHOR = 2,048</text>
  <g class="node violet"><rect x="24" y="150" width="482" height="38" rx="5"/><text class="mid mono b" x="265" y="169">383 retrieved 4-token blocks = 1,532 tok</text></g>
  <g class="node teal"><rect x="512" y="150" width="168" height="38" rx="5"/><text class="mid mono b" x="596" y="169">Recent 515 tok</text></g>
  <text class="mid small mute" x="352" y="210">80 MiB unified-memory ring archive; repacks every 128 committed tokens and appends incrementally in between.</text>
</svg>
<svg viewBox="0 0 340 236">
  <rect class="panel" x="0" y="0" width="340" height="236" rx="12"/>
  <text class="caps" x="18" y="24">16K ARCHIVE · BLOCK SELECTION</text>
  <rect x="18" y="38" width="24" height="22" rx="3" fill="var(--violet)"/>
  <rect x="46" y="38" width="24" height="22" rx="3" fill="var(--line)"/>
  <rect x="74" y="38" width="24" height="22" rx="3" fill="var(--violet)"/>
  <rect x="102" y="38" width="24" height="22" rx="3" fill="var(--line)"/>
  <rect x="130" y="38" width="24" height="22" rx="3" fill="var(--violet)"/>
  <rect x="158" y="38" width="24" height="22" rx="3" fill="var(--violet)"/>
  <rect x="186" y="38" width="24" height="22" rx="3" fill="var(--line)"/>
  <rect x="214" y="38" width="24" height="22" rx="3" fill="var(--violet)"/>
  <rect x="242" y="38" width="80" height="22" rx="3" fill="var(--teal)"/>

  <path class="edge" d="M30 62 L54 102" marker-end="url(#arrow)"/>
  <path class="edge" d="M86 62 L98 102" marker-end="url(#arrow)"/>
  <path class="edge" d="M142 62 L142 102" marker-end="url(#arrow)"/>
  <path class="edge" d="M226 62 L192 102" marker-end="url(#arrow)"/>
  <path class="edge" d="M282 62 L282 102" marker-end="url(#arrow)"/>

  <text class="caps" x="18" y="124">DRAFT WINDOW · 2,047 SLOTS</text>
  <g class="node violet"><rect x="18" y="138" width="218" height="38" rx="5"/><text class="mid mono b" x="127" y="157">383 × 4 = 1,532</text></g>
  <g class="node teal"><rect x="242" y="138" width="80" height="38" rx="5"/><text class="mid mono b" x="282" y="157">515</text></g>
  <text class="mid small mute" x="170" y="204">Repacks every 128 committed tokens</text>
</svg>
```

Testing this straightforward retrieval (`raw`) across **1,198 paired multi-turn anchors** (context lengths $4{,}308$ to $17{,}109$ on two held-out projects) produced the exact opposite of what we wanted:

With the plain sliding window (`recent`), `v19` retained **4,892 tokens**. With the retrieved high-attention blocks (`raw`), retained tokens dropped to **4,406 ($-9.93\%$)**—and stock `DFlash2` fell by $8.17\%$ as well.

### 4.2 Deriving Zero-Recompute KV Repositioning from the RoPE Rotation Group

Why did feeding genuinely relevant code into the draft cache degrade predictions?

Because **where a cached Key sits in memory and where the model believes it sits in sequence position are two separate things.**

Recall Rotary Position Embedding (RoPE)[@rope]. On each 2D frequency subspace with angular frequency $\omega$, position is encoded by planar rotation:

$$
R_\theta = \begin{bmatrix} \cos\theta & -\sin\theta \\ \sin\theta & \cos\theta \end{bmatrix}, \qquad \tilde{q}_m = R_{m\omega} q_m, \qquad \tilde{k}_n = R_{n\omega} k_n
$$

Because orthogonal rotations satisfy $R_\alpha^\top R_\beta = R_{\beta - \alpha}$, the attention dot product depends strictly on relative distance $n - m$:

$$
\tilde{q}_m^\top \tilde{k}_n = q_m^\top R_{m\omega}^\top R_{n\omega} k_n = q_m^\top R_{(n - m)\omega} k_n
$$

When decoding reaches position $m = 12{,}000$ and we copy an archived Key $\tilde{k}_n$ from position $n = 1{,}200$ into a temporary buffer slot, its baked-in angle is still $1{,}200\,\omega$. The resulting relative distance $|n - m| = 10{,}800$ falls far outside `DFlash2`'s trained local attention horizon `[0, 2048)`, scrambling the attention distribution.

To place that cached Key at a contiguous virtual slot $n' \in [m - 2047, m)$ *without* re-running the network on old tokens, we insert $R_{n\omega}^{-1} R_{n\omega} = I$ and use closure of the 2D rotation group:

$$
\tilde{k}_{n'} = R_{n'\omega} k_n = R_{n'\omega} R_{n\omega}^{-1} \bigl(R_{n\omega} k_n\bigr) = \boxed{R_{(n' - n)\omega} \tilde{k}_n}
$$

- **Cached Keys $\tilde{k}_n$** simply rotate in place by the position delta $(n' - n)\omega$ as they are packed into the temporary 2,047-slot draft buffer.
- **Cached Values $v_n$** carry no RoPE phase and copy verbatim, preserving the contextual features computed when the block was originally read.

```sketch title="In-Place RoPE Key Repositioning: Rotating Cached Keys by (n' - n)ω Without Recomputing Prefill" note="Purple marks the archived Key with old phase nω, rotated in a Metal kernel to contiguous virtual slot phase n'ω (green). Values carry no rotation and copy directly; target KV and the 16K archive remain untouched."
<svg viewBox="0 0 704 226">
  <rect class="panel" x="0" y="0" width="704" height="226" rx="12"/>
  <circle cx="164" cy="113" r="74" stroke="var(--edge)" stroke-dasharray="3 4" fill="none"/>
  <line class="edge" x1="72" y1="113" x2="256" y2="113"/>
  <line class="edge" x1="164" y1="26" x2="164" y2="136"/>
  <line class="edge" x1="164" y1="168" x2="164" y2="200"/>

  <path d="M164 113 L232 86" fill="none" stroke="var(--violet)" stroke-width="2.4"/>
  <circle cx="232" cy="86" r="4" fill="var(--violet)"/>
  <tex class="violet" x="240" y="80">\tilde{k}_n</tex>

  <path d="M164 113 L134 46" fill="none" stroke="var(--teal)" stroke-width="2.4"/>
  <circle cx="134" cy="46" r="4" fill="var(--teal)"/>
  <tex class="end teal" x="124" y="40">\tilde{k}_{n'}</tex>

  <path class="edge" d="M202 96 A42 42 0 0 0 150 74" fill="none" marker-end="url(#arrow)"/>
  <circle cx="164" cy="113" r="3" fill="var(--ink)"/>
  <tex class="mid small" x="164" y="152">(n' - n)\omega</tex>

  <g class="node violet"><rect x="318" y="48" width="120" height="38" rx="5"/><text class="mid b" x="378" y="67">Archive Key (n)</text></g>
  <path class="edge" d="M438 67 H544" marker-end="url(#arrow)"/>
  <tex class="mid small" x="491" y="53">\times\;R_{(n'-n)\omega}</tex>
  <g class="node teal"><rect x="548" y="48" width="132" height="38" rx="5"/><text class="mid b" x="614" y="67">Window Key (n')</text></g>

  <g class="node violet"><rect x="318" y="110" width="120" height="38" rx="5"/><text class="mid b" x="378" y="129">Archive Value</text></g>
  <path class="edge" d="M438 129 H544" marker-end="url(#arrow)"/>
  <text class="mid small" x="491" y="117">Verbatim copy</text>
  <g class="node teal"><rect x="548" y="110" width="132" height="38" rx="5"/><text class="mid b" x="614" y="129">Window Value</text></g>

  <text class="mid small mute" x="499" y="182">2,047-slot temp view · max err 0.0079 (121K probes)</text>
</svg>
<svg viewBox="0 0 340 314">
  <rect class="panel" x="0" y="0" width="340" height="314" rx="12"/>
  <circle cx="170" cy="106" r="70" stroke="var(--edge)" stroke-dasharray="3 4" fill="none"/>
  <line class="edge" x1="82" y1="106" x2="258" y2="106"/>
  <line class="edge" x1="170" y1="22" x2="170" y2="126"/>
  <line class="edge" x1="170" y1="158" x2="170" y2="188"/>

  <path d="M170 106 L234 80" fill="none" stroke="var(--violet)" stroke-width="2.4"/>
  <circle cx="234" cy="80" r="4" fill="var(--violet)"/>
  <tex class="violet" x="242" y="76">\tilde{k}_n</tex>

  <path d="M170 106 L142 42" fill="none" stroke="var(--teal)" stroke-width="2.4"/>
  <circle cx="142" cy="42" r="4" fill="var(--teal)"/>
  <tex class="end teal" x="132" y="38">\tilde{k}_{n'}</tex>

  <path class="edge" d="M206 90 A40 40 0 0 0 156 68" fill="none" marker-end="url(#arrow)"/>
  <tex class="mid small" x="170" y="142">(n' - n)\omega</tex>

  <g class="node violet"><rect x="18" y="206" width="98" height="34" rx="5"/><text class="mid b" x="67" y="223">Archive Key</text></g>
  <path class="edge" d="M116 223 H216" marker-end="url(#arrow)"/>
  <tex class="mid small" x="166" y="210">R_{(n'-n)\omega}</tex>
  <g class="node teal"><rect x="220" y="206" width="102" height="34" rx="5"/><text class="mid b" x="271" y="223">Window Key</text></g>

  <g class="node violet"><rect x="18" y="254" width="98" height="34" rx="5"/><text class="mid b" x="67" y="271">Archive Val</text></g>
  <path class="edge" d="M116 271 H216" marker-end="url(#arrow)"/>
  <text class="mid small" x="166" y="259">Direct copy</text>
  <g class="node teal"><rect x="220" y="254" width="102" height="34" rx="5"/><text class="mid b" x="271" y="271">Window Val</text></g>
</svg>
```

### 4.3 Orthogonal $2 \times 2$ Ablation: Separating What to Pick from Where to Place It

Running a four-way controlled ablation across the exact same 1,198 anchors isolates content selection from RoPE phase repositioning (including a random-block control that applies the same RoPE shift to 383 randomly sampled blocks):

```echarts title="Four-Way Ablation Across 1,198 Long-Context Anchors: Retrieval Needs RoPE Shift (+8.06% at 8–16K)" note="Fixed v19 draft weights across 22 held-out multi-turn requests (filedetail and templatego, context lengths 4.3K–17.1K). Bars report percentage change in retained tokens relative to the contiguous recent-2,047 baseline across raw (unshifted), random (+ RoPE shift), and virtual (attention-selected + RoPE shift)." height="330"
{
  "tooltip": {"trigger": "axis", "valueFormatter": "{value}%"},
  "legend": {},
  "grid": {"top": 66, "bottom": 42, "left": 30, "right": 16},
  "xAxis": {
    "type": "category",
    "axisLabel": {"interval": 0},
    "data": ["4–8K\n(678)", "8–16K\n(374)", "16K+\n(146)", "All\n(1,198)"]
  },
  "yAxis": {
    "type": "value",
    "min": -15,
    "max": 11,
    "axisLabel": {"formatter": "{value}%"}
  },
  "series": [
    {
      "name": "Retrieve only",
      "type": "bar",
      "itemStyle": {"color": "var(--stone)"},
      "label": {"show": true, "position": "bottom", "formatter": "{c}%"},
      "data": [-11.87, -7.28, -7.13, -9.93]
    },
    {
      "name": "Random + RoPE",
      "type": "bar",
      "itemStyle": {"color": "var(--blue)"},
      "data": [-1.12, 0.19, -1.78, -0.78]
    },
    {
      "name": "Retrieve + RoPE",
      "type": "bar",
      "itemStyle": {"color": "var(--clay)"},
      "label": {"show": true, "position": "top", "formatter": "+{c}%"},
      "data": [1.26, 8.06, 3.76, 3.66]
    }
  ]
}
```

The contrast is clean:
- Comparing `raw` and `virtual` over the *exact same* 383 four-token blocks, applying $R_{(n'-n)\omega}$ flips retained tokens from `4,406` ($-9.93\%$) to **`5,071` ($+3.66\%$ overall, and $+8.06\%$ in the 8–16K sweet spot where early definitions first leave the 2K window)**.
- Applying the same RoPE shift to randomly chosen blocks (`random`) falls back to $-0.78\%$. **Relevance selection and phase repositioning are jointly necessary.**

---

## 5. Advantage 4: 32-Row Metal Verification—Recurrent Rollback, the 32 KiB Wall, and the 56.6% Rule

With 300-token deterministic drafts ready on CPU (Section 2) and stronger long-context neural drafts on GPU (Sections 3–4), a physical bottleneck stood in the way: verifying the 384-token candidate containing `oldText` 8 rows at a time takes 48 target passes; 16 rows takes 24 passes; **32 rows takes just 12 passes**. Why was Splash capped at 16 verification rows?

### 5.1 Planning 256 Copy Tokens vs. Executing 32 Rows: A Lesson from Upstream `#1186`

While we were working on wide verification, an upstream PR ([Splash #1186](https://github.com/incoai/splash/pull/1186)) tackled long copies from the planning side: once the model matches an existing span, it grows a planned copy window from 32 up to 256 tokens and skips `DFlash2` along the way.

Compiling that upstream branch cleanly and running a 3-round rotated ABBA benchmark across 7 coding tasks (7,602 identical decoded tokens per arm) revealed an instructive result:

- Burst planning proposed `5,129` tokens and the target accepted `5,051`—a **98.48% acceptance rate**.
- Yet total target passes went from **619 (503.84 tok/s)** with Burst off to **617 (496.76 tok/s)** with Burst on—five thousand accurate proposals saved just two forward passes.

Why? Because `SPLASH_TARGET_VERIFY_ROWS` remained `16u`. Stock suffix lookup was already filling 15 accurate tokens per step and skipping neural drafting. **Planning 256 tokens ahead while executing 16 rows per GPU pass still invokes the 35B model 16 times.** Cutting target invocations in half requires widening the Metal verification kernel itself to **32 rows (`Chain32`)**.

### 5.2 Two Hard Obstacles at 32 Rows: Gated DeltaNet Rollback and the 32 KiB Threadgroup Ceiling

Doubling physical verification from 16 to 32 rows on `Qwen4-35B-A3B` hits two architectural walls.

**Obstacle 1: Intermediate recurrent state recovery.** Three out of every four layers in `Qwen4` are Gated DeltaNet (GDN) linear-attention layers with recurrent state $S_t = f_t(S_{t-1})$. Unlike standard attention—where rejecting rows 18–32 simply rewinds the KV write cursor—if a 32-row pass advances $S_0 \to S_{32}$ and row 18 misses, the next step requires the exact intermediate recurrent state:

$$
S_{17} = (f_{17} \circ f_{16} \circ \cdots \circ f_1)(S_0)
$$

**Obstacle 2: Apple Silicon's 32 KiB threadgroup shared-memory limit.** Splash's 16-row GDN kernel stages both `rows` and a `GdnPendingShared` rollback array in `threadgroup` SRAM. Naively doubling `Rows` from 16 to 32 pushes per-threadgroup shared memory past **52 KiB**, exceeding Apple Silicon's hard 32 KiB hardware ceiling.

```sketch title="32-Row Hybrid Recurrent State Rollback Within Apple Silicon's 32 KiB Threadgroup SRAM Limit" note="When 17 rows survive and 15 are discarded, GDN replays accepted updates straight from device GdnTape to recover $S_{17}$ without allocating >52 KiB of threadgroup buffers; v131 also trims 8-row MoE static SRAM by 36.3%."
<svg viewBox="0 0 704 252">
  <rect class="panel" x="0" y="0" width="704" height="252" rx="12"/>
  <text class="caps" x="24" y="24">CHAIN32 VERIFICATION · 32 ROWS SUBMITTED, MISMATCH AT ROW 18</text>
  <rect x="24" y="38" width="346" height="26" rx="4" fill="var(--teal)"/>
  <rect x="374" y="38" width="306" height="26" rx="4" fill="var(--line)"/>
  <text class="mid small b" x="197" y="51" fill="var(--paper)">Keep rows 1–17 (1 anchor + 16 hits)</text>
  <text class="mid small mute" x="527" y="51">Discard rows 18–32 (15 speculative updates)</text>
  <line class="edge hot" x1="372" y1="32" x2="372" y2="74"/>

  <g class="node plain"><rect x="24" y="84" width="66" height="32" rx="5"/><tex class="mid" x="57" y="100">S_0</tex></g>
  <path class="edge" d="M90 100 H332" marker-end="url(#arrow)"/>
  <text class="mid small" x="211" y="89">Stream accepted bitmask directly from device GdnTape</text>
  <g class="node teal"><rect x="336" y="84" width="72" height="32" rx="5"/><tex class="mid" x="372" y="100">S_{17}</tex></g>
  <path class="edge dash" d="M408 100 H610" marker-end="url(#arrow)"/>
  <g class="node"><rect x="614" y="84" width="66" height="32" rx="5"/><tex class="mid mute" x="647" y="100">S_{32}</tex></g>

  <line x1="24" y1="134" x2="680" y2="134" stroke="var(--line)" stroke-dasharray="3 3"/>
  <text class="caps" x="24" y="156">APPLE SILICON 32 KIB THREADGROUP SRAM · THREE KERNEL COMPACTIONS</text>

  <g class="node clay"><rect x="24" y="170" width="208" height="58" rx="6"/><text class="mid b" x="128" y="188">Naive 32-row GDN double</text><text class="mid small" x="128" y="208">&gt; 52 KiB (exceeds 32 KiB limit)</text></g>
  <g class="node teal"><rect x="248" y="170" width="208" height="58" rx="6"/><text class="mid b" x="352" y="188">Chain32 Tape + Query Alias</text><text class="mid small" x="352" y="208">Drops pending block · splits indexer</text></g>
  <g class="node blue"><rect x="472" y="170" width="208" height="58" rx="6"/><text class="mid b" x="576" y="188">v131 Lean Chained MoE</text><text class="mid small" x="576" y="208">8,464 → 5,392 B (-36.3% SRAM)</text></g>
</svg>
<svg viewBox="0 0 340 346">
  <rect class="panel" x="0" y="0" width="340" height="346" rx="12"/>
  <text class="caps" x="18" y="24">CHAIN32 · KEEP 17, ROLL BACK 15</text>
  <rect x="18" y="38" width="160" height="24" rx="4" fill="var(--teal)"/>
  <rect x="182" y="38" width="140" height="24" rx="4" fill="var(--line)"/>
  <line class="edge hot" x1="180" y1="32" x2="180" y2="70"/>

  <g class="node plain"><rect x="18" y="80" width="54" height="32" rx="5"/><tex class="mid" x="45" y="96">S_0</tex></g>
  <path class="edge" d="M72 96 H142" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="146" y="80" width="68" height="32" rx="5"/><tex class="mid" x="180" y="96">S_{17}</tex></g>
  <path class="edge dash" d="M214 96 H264" marker-end="url(#arrow)"/>
  <g class="node"><rect x="268" y="80" width="54" height="32" rx="5"/><tex class="mid mute" x="295" y="96">S_{32}</tex></g>
  <text class="mid small mute" x="170" y="130">Replay accepted mask from device GdnTape to row 17</text>

  <line x1="18" y1="146" x2="322" y2="146" stroke="var(--line)" stroke-dasharray="3 3"/>
  <text class="caps" x="18" y="168">THREADGROUP SRAM COMPACTION</text>
  <g class="node clay"><rect x="18" y="180" width="304" height="44" rx="5"/><text class="mid b" x="170" y="196">Naive 32-row GDN: &gt; 52 KiB</text><text class="mid small" x="170" y="213">Exceeds Apple Silicon 32 KiB ceiling</text></g>
  <g class="node teal"><rect x="18" y="232" width="304" height="44" rx="5"/><text class="mid b" x="170" y="248">Chain32 tape replay + buffer reuse</text><text class="mid small" x="170" y="265">Verified across all 1–32 truncation lengths</text></g>
  <g class="node blue"><rect x="18" y="284" width="304" height="44" rx="5"/><text class="mid b" x="170" y="300">v131 MoE stage: 8,464 → 5,392 B (-36.3%)</text><text class="mid small" x="170" y="317">Bit-exact across 4,718,592 output values</text></g>
</svg>
```

Three kernel changes in `Chain32` (`scripts/chain32.py`) fit 32-row hybrid verification cleanly under 32 KiB:
1. **Direct `GdnTape` replay**: On the `Rows == 32` specialization, omit `GdnPendingShared` in threadgroup SRAM and fold accepted rows directly from the previous step's device-memory `GdnTape` in identical FMA order.
2. **Dead-buffer aliasing**: Once the scan completes, reuse the dead `shared.queries` tile and pre-gate output space for `Table16` packing.
3. **Two-group sparse indexer**: Split `block_indexer_score_tree16` into two 16-row query threadgroups that both read all 32 path keys.

### 5.3 Deriving the 56.6% Width Break-Even Threshold and Co-Optimizing MoE Kernels

Porting `#1186`'s copy scheduler onto `Chain32` lets us hold the prefix, candidate source, and all 31 proposed token IDs identical while varying only physical verification width across 228 paired opportunities (10,136 identical decoded tokens per arm):

```data title="Latency to Verify the Exact Same 31 Copy Candidates Across Physical GPU Widths" bars="Mean Wall Time (ms)" mark="1 × 32 rows" note="57 distinct anchors × 4 rotated restarts = 228 aligned pairs; all 28 full completions match token-for-token across arms. 1 × 32 beat 2 × 16 on all 228 pairs."
Calls × Physical Rows | Mean Wall Time (ms) | Mean GPU Time (ms) | Suite Throughput (tok/s)
4 × 8 rows | 69.16 | 66.88 | 416.67
2 × 16 rows | 50.88 | 49.64 | 504.37
1 × 32 rows | 39.55 | 38.94 | 584.21
```

Checking 32 rows in one pass cuts wall latency by **22.26%** compared to two 16-row passes ($50.88 \to 39.55\;\mathrm{ms}$) and lifts suite throughput from `504.37` to **`584.21 tok/s`**.

What if a long draft misses early? Injecting a single `!` mismatch at positions `1, 4, 8, 12, 16, 24, 31` exposes a sharp trade-off—along with a neat boundary property at position 16: the first 16-row block checks **1 anchor + 15 candidates**, and when all 15 match, row 16's target output *already* reveals the true 16th token. Comparing it against candidate #16 tells us whether to abort before launching the second 16-row pass.

Let $C_{16}$ be the cost of the first 16-row pass, $p$ the probability that the draft survives past token 16 so the second pass actually runs, $C'_{16}$ the incremental cost of that second pass, and $C_{32}$ the cost of a single 32-row pass:

$$
\mathbb{E}[T_{\mathrm{split}}] = C_{16} + p\,C'_{16}, \qquad \mathbb{E}[T_{\mathrm{wide}}] = C_{32}
$$

A single 32-row pass wins in expectation whenever $\mathbb{E}[T_{\mathrm{wide}}] < \mathbb{E}[T_{\mathrm{split}}]$:

$$
\boxed{p > p^* = \frac{C_{32} - C_{16}}{C'_{16}}}
$$

Plugging in the M3 Max fault-injection means ($C_{16} = 24.86\;\mathrm{ms}$, $C'_{16} = 25.19\;\mathrm{ms}$, $C_{32} = 39.11\;\mathrm{ms}$) gives:

$$
p^* = \frac{39.11 - 24.86}{25.19} \approx 56.6\%
$$

Whenever a copy has roughly a six-in-ten chance of surviving into the second half, verifying all 32 rows up front wins. In production, `EnvDraft` gates 32-row verification on **a prior full 16/32-row hit, at least 64 tokens of contiguous backward match, and 31 stop-free lookahead tokens**—dropping right back to 8-row neural drafting on the first mismatch.

Explore both sides of this trade-off in the two-tab interactive widget below—Tab 1 steps through a real 518-token reply (`turn19.csv`, 13 consecutive 32-row hits at `641.5 tok/s` followed by a 2-token diff collision at Step 18), while Tab 2 lets you move the injected fault across slots 1–31 and sweep probability $p$:

```widget src="../../widgets/envdraft/burst.js" title="Interactive Demo: 24-Step Dynamic-Width Reply Playback and 16 vs. 32 Row Fault-Injection Explorer" note="Backed by real M3 Max measurements (turn19.csv and width.csv). Switch tabs at the top to play the 24-step trace or test injected mismatch positions."
../../images/envdraft/w-burst-en.png | Static image: Verified rows vs. committed tokens across 24 steps of a 518-token reply, highlighting 13 consecutive 32-row hits (416 tokens at 641.5 tok/s) and Step 18's 2-token diff boundary
../../images/envdraft/w-burst-en-n.png | Mobile version of the static figure
```

Finally, to trim $T_v$ on ordinary 8-row steps as well, we paired `Chain32` with three bit-exact Metal kernel optimizations for `Qwen4`'s 4-bit `AF4G64` weights:

1. **Heavy-first MoE scheduling (`heavy`)**: Prefix-sum reordering dispatches the 8-row shared expert and $\ge 3$-row GEMM routed tiles ahead of 1–2 row GEMV tiles ($+1.82\%$ across 52 equal-output pairs).
2. **Register-direct `AF4G64` scale loads (`register-input` / `turbo`)**: Group-64 scales and offsets share index $\lfloor(2u + q)/2\rfloor = u$ across $q \in \{0, 1\}$; reading them directly into registers removes two threadgroup barriers and shrinks dense static shared memory from `2,064 B` to `16 B` ($+1.14\%$ to $+2.63\%$ across 42 equal-output Pi pairs).
3. **Lean chained MoE staging (`v131` `lean-stage` + `register-gate`)**: Compacts 8-row MoE down-projection staging from two $32\times 32$ weight views (`8,192 B`) to one $32\times 32$ weight tile plus one $8\times 32$ live input tile (`5,120 B`), cutting compiled threadgroup static SRAM by **36.3% (`8,464 B → 5,392 B`)** with **4,718,592 bit-exact outputs**. While indistinguishable from noise on a truncated 8-row microbenchmark, integrating `lean-stage` into the full dynamic-width stack lifted our 3-round live Pi benchmark from `326.72 tok/s` (`v105`) to **`352.04 tok/s` (`v131`)** (and $+4.59\%$ on the two deterministic passing tasks alone, `257.11 → 268.92 tok/s`).

---

## 6. End-to-End Synthesis, the Fastest-Failure Post-Mortem, and Local Reproduction

Putting the CPU environment bank, `DFlash2 v19`, RoPE virtual history, and the `Chain32` Metal verifier together closes the loop on our opening question and tests the full stack inside live isolated containers.

### 6.1 Resolving the Opening Paradox: 32% Slower Steps, 1.66–1.76× Faster Edits

Pooling both runs of the step-instrumented `rollout.py` replay ($793 \times 2 = 1{,}586$ identical net decoded tokens), look at how many total candidate tokens each engine sent to the GPU—and how many went unused:

```sketch title="Writing 1,586 Identical Tokens Across Two Replays: Wider Steps Checked 645 Fewer Total Candidates" note="Summed across two rotated replays. Gray includes unvisited tree branches and post-mismatch tokens."
<svg viewBox="0 0 704 196">
  <rect class="panel" x="0" y="0" width="704" height="196" rx="12"/>
  <text class="small b ink" x="28" y="28">Stock Splash (149 steps/run · 23.68 ms/step)</text>
  <text class="end mono small mute" x="676" y="28">2,589 proposed</text>
  <g class="node teal"><rect x="28" y="42" width="320" height="34" rx="5"/><text class="mid mono b" x="188" y="59">1,288 accepted (49.7%)</text></g>
  <g class="node"><rect x="352" y="42" width="324" height="34" rx="5"/><text class="mid mono mute" x="514" y="59">1,301 unused</text></g>

  <text class="small b ink" x="28" y="112">EnvDraft v131 (68 steps/run · 31.25 ms/step)</text>
  <text class="end mono small" x="676" y="112" fill="var(--teal-ink)">1,944 proposed (-645 checked)</text>
  <g class="node teal"><rect x="28" y="126" width="361" height="34" rx="5"/><text class="mid mono b" x="208.5" y="143">1,450 accepted (74.6%)</text></g>
  <g class="node"><rect x="393" y="126" width="123" height="34" rx="5"/><text class="mid mono mute" x="454.5" y="143">494 unused</text></g>
</svg>
<svg viewBox="0 0 340 202">
  <rect class="panel" x="0" y="0" width="340" height="202" rx="12"/>
  <text class="small b ink" x="18" y="26">Splash (149 steps)</text>
  <text class="end mono small mute" x="322" y="26">2,589 prop.</text>
  <g class="node teal"><rect x="18" y="40" width="149" height="32" rx="5"/><text class="mid mono b" x="92.5" y="56">1,288 kept</text></g>
  <g class="node"><rect x="171" y="40" width="151" height="32" rx="5"/><text class="mid mono mute" x="246.5" y="56">1,301 drop</text></g>

  <text class="small b ink" x="18" y="112">EnvDraft (68 steps)</text>
  <text class="end mono small" x="322" y="112" fill="var(--teal-ink)">1,944 prop.</text>
  <g class="node teal"><rect x="18" y="126" width="168" height="32" rx="5"/><text class="mid mono b" x="102" y="142">1,450 kept</text></g>
  <g class="node"><rect x="190" y="126" width="58" height="32" rx="5"/><text class="mid mono mute" x="219" y="142">494</text></g>
</svg>
```

On a single 793-token run, every verification pass contributes 1 target token plus accepted draft tokens, giving the exact conservation identity:

$$
\begin{aligned}
\text{Splash}:\quad 793 &= \underbrace{644}_{\text{accepted draft}} + \underbrace{149}_{\text{target passes}} \\
\text{EnvDraft}:\quad 793 &= \underbrace{725}_{\text{accepted draft}} + \underbrace{68}_{\text{target passes}}
\end{aligned}
$$

Accepting just **81 additional draft tokens** along contiguous spans eliminated **81 full forward passes of the 35B target model** (cutting steps from 149 to 68).

Because many of those 68 passes verified 16 or 32 rows at once, mean step time rose by $32.0\%$ (`23.68 → 31.25 ms`), while step count fell by $54.4\%$:

$$
\frac{\mathrm{TPS}_{\mathrm{EnvDraft}}}{\mathrm{TPS}_{\mathrm{Splash}}} = \underbrace{\frac{149}{68}}_{\text{pass ratio } 2.19\times} \times \underbrace{\frac{23.68\;\mathrm{ms}}{31.25\;\mathrm{ms}}}_{\text{step latency ratio } 0.76\times} \approx 1.66\times
$$

On the clean `v1.0.0` release build without experimental telemetry hooks, two fresh ABBA pairs matched byte-for-byte at **215.23 → 378.17 tok/s (1.76×, 3.68 s → 2.10 s)**; on a copy-heavy Bash test turn (`single-18`), throughput rose from `496.81` to `536.95 tok/s`.

### 6.2 Three Live Multi-Turn Bare Pi Rounds—and Why the Fastest Task Failed All Three Checks

To test autonomous multi-turn coding rather than static replays, I placed unmodified Pi 1.11.0 inside isolated 1-CPU, 2 GB Linux containers across three real single-file maintenance tasks (65-second limit per task, graded by hidden tests after Pi exits):

1. **`extract`**: Pull test environment setup into a reusable helper function.
2. **`exit`**: Keep failed benchmark rows in the CSV and exit with a nonzero code.
3. **`single`**: Add a single-configuration flag while keeping multi-configuration comparisons intact.

Across three consecutive server restarts with rotated task orders:

```echarts title="From 1-Row Autoregressive Decoding to EnvDraft v131 Across Live 3-Round Bare Pi Benchmarks (tok/s)" note="1-row AR and stock Splash edit runs are same-machine baselines; v94, v105, and v131 show pooled net decode tok/s across three consecutive fresh-server bare Pi rounds (subtracting 1 prefill token per assistant turn, excluding tool runtime)." height="335"
{
  "tooltip": {"trigger": "axis", "valueFormatter": "{value} tok/s"},
  "grid": {"left": 8, "right": 45, "top": 28, "bottom": 12},
  "xAxis": {
    "type": "value",
    "max": 400,
    "interval": 100
  },
  "yAxis": {
    "type": "category",
    "inverse": true,
    "axisLabel": {"interval": 0, "fontSize": 11},
    "data": ["1-row AR", "Stock Splash", "v94 × 3", "v105 × 3", "v131 · 1", "v131 · 2", "v131 · 3", "v131 pooled"]
  },
  "series": [
    {
      "type": "bar",
      "label": {"show": true, "position": "right", "formatter": "{c}", "color": "var(--ink)"},
      "markLine": {
        "silent": true,
        "z": 0,
        "symbol": "none",
        "lineStyle": {"color": "var(--muted)", "type": "dashed", "width": 1},
        "label": {"position": "start", "formatter": "340", "color": "var(--muted)", "textBorderColor": "transparent"},
        "data": [{"xAxis": 340}]
      },
      "data": [
        {"value": 84.9, "itemStyle": {"color": "var(--stone)"}},
        {"value": 215.2, "itemStyle": {"color": "var(--stone)"}},
        {"value": 316.4, "itemStyle": {"color": "var(--blue)"}},
        {"value": 326.7, "itemStyle": {"color": "var(--blue)"}},
        {"value": 363.5, "itemStyle": {"color": "var(--teal)"}},
        {"value": 343.0, "itemStyle": {"color": "var(--teal)"}},
        {"value": 349.2, "itemStyle": {"color": "var(--teal)"}},
        {"value": 352.0, "itemStyle": {"color": "var(--clay)"}}
      ]
    }
  ]
}
```

All nine runs completed normally across 116 assistant turns, decoding **37,050 net tokens in 105.245 seconds (4,460 steps, 8.31 tok/step, 23.60 ms/step) for a pooled rate of 352.04 tok/s**.

Breaking those nine runs down by task reveals an instructive twist:

```data title="Nine Autonomous Bare Pi Runs Broken Down by Task" bars="Decode tok/s" mark="single (single-config mode)" note="Functional pass rates come from hidden post-exit tests. Pooling only the six passing runs (8,712 tokens / 32.40 s) yields 268.92 tok/s."
Maintenance Task | Net Tokens | Mean Advance (tok/step) | Decode tok/s | Hidden Tests
extract (helper extraction) | 6084 | 6.05 | 283.99 | 3 / 3 pass
exit (keep row & exit code) | 2628 | 4.68 | 239.49 | 3 / 3 pass
single (single-config mode) | 28338 | 9.79 | 389.00 | 0 / 3 pass
```

**The task that decoded at 389 tok/s (peaking at 401.93 tok/s in Round 1) failed its hidden test suite all three times.**

Inspecting the container logs shows why. To test its changes, Qwen4 ran two back-to-back `bash` commands in turns 18 and 19, each embedding a 42-line Python test script via heredoc:

```trace title="Two back-to-back 42-line test scripts copied the same blind spot at 641.5 tok/s" note="Selected lines 27 and 38–40 from turns 18–19 of the v105 single-config run and the grading error."
cmd | python3 - <<'EOF'
  # Lines 1–26: set up temporary directory and synthetic timing fixture
  "timing": {"predicted_n": 10, "predicted_ms": 100.0, "first_token_ms": 20.0},
  # …
  sys.argv = ['fusion_terminal.py', '--id', 'abc', '--save', '/tmp/x.csv', '--modes', 'swe']
  ft.main()
  print("single-mode run completed")
  EOF
note | Turn 18: Qwen4 writes a 42-line test; line 27 includes "first_token_ms": 20.0
out | single-mode run completed
cmd | python3 - <<'EOF'
  # Lines 1–37 are character-for-character identical (including line 27)
  sys.argv = ['fusion_terminal.py', '--id', 'abc', '--save', '/tmp/x.csv', '--modes', 'stock', 'swe', 'fusion']
  ft.main()
  print("multi-mode run completed")
  EOF
note | Turn 19: 37 identical lines trigger 13 consecutive 32-row hits (641.5 tok/s local burst)
out | multi-mode run completed
error | KeyError: 'first_token_ms'
note | One hidden test record omits first_token_ms; unguarded dict indexing raises KeyError
```

A diff between the two 42-line scripts shows edits on only lines 38 and 40; lines 1–37 did not change by a single comma. For `EnvDraft`, nothing is faster to verify—those 13 consecutive 32-row hits in Section 5's widget came straight from turn 19 copying lines 1–37 at `641.5 tok/s`.

Unfortunately, line 27 of both scripts populated `"first_token_ms": 20.0` in the mock fixture, reinforcing Qwen4's assumption that every record carried that key until the hidden test suite omitted it and raised `KeyError`.

That contrast captures what lossless speculative decoding does and does not do: **it accelerates the target model's exact output distribution without second-guessing it.** When Qwen4 copies 29 lines of `rollout.py` to extract a helper, we want every line verified as fast as silicon allows; when it copies a flawed mock assumption across two test scripts, a faster engine simply gets it to its own conclusion sooner.

### 6.3 Upstream Contributions and Three-Command Reproduction

Along the way, we contributed three standalone diagnostic and benchmarking PRs upstream to `incoai/splash`:

- [incoai/splash#1588](https://github.com/incoai/splash/pull/1588): Added a `decode-profile` probe comparing live prefill against restored `DFlash2` prefix snapshots, isolating a reproducible greedy divergence after snapshot restore at token 2,048.
- [incoai/splash#1589](https://github.com/incoai/splash/pull/1589): Added 36 Metal verification tests covering lookup acceptance, target correction, and re-anchoring across block boundaries (such as mismatches landing right on slot 16).
- [incoai/splash#1590](https://github.com/incoai/splash/pull/1590): Added a streaming SWE `read → edit` benchmark that applies generated patches and verifies resulting files end to end.

The Python edit replay, runtime patch, `v19` weight delta, and sanitized timing CSVs are published at [mizorewww/envdraft](https://github.com/mizorewww/envdraft) (`v1.0.0`) as a thin overlay on pinned Splash 1.9.2. Any machine with Python 3 can recompute the live and paired-replay metrics offline without downloading model weights:

```sh
git clone -b v1.0.0 --depth 1 https://github.com/mizorewww/envdraft.git
cd envdraft
./envdraft report
```

On an Apple Silicon Mac running macOS 26.4+, Xcode with the Metal 4 toolchain, and `uv` (first run compiles both stock and patched engines, downloads ~34 GB of public weights plus the `v19` delta, and verifies all SHA-256 checksums), run the paired four-way `rollout.py` speed test or start a local OpenAI-compatible server for your editor:

```sh
# Run two reversed ABBA pairs comparing stock Splash and EnvDraft on the exact same edit
./envdraft replay

# Serve local OpenAI Chat Completions on http://127.0.0.1:18382/v1 (model: qwen4)
./envdraft serve
```

With Docker and npm installed, `./envdraft benchmark` runs the three autonomous bare Pi tasks inside disposable containers (note that free multi-turn agent trajectories vary across runs and thermal states; use `./envdraft replay` for strict equal-output speed comparisons).

Returning one last time to our governing equation:

$$
\mathrm{TPS} = \frac{1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i}{T_d(k) + T_v(m) + T_o}
$$

Every piece of `EnvDraft` follows from taking the coding environment seriously: let AST slices, JSON escaping, and compiler frontends draft what is already determined (cutting $T_d$ and lifting $p_i$), align the neural drafter's loss and RoPE phases with unbroken prefix streaks, and widen Metal verification to 32 rows wherever the $56.6\%$ hardware break-even rule holds.

## References

- [@leviathan] Leviathan, Y., Kalman, M., & Matias, Y. (2023). [Fast Inference from Transformers via Speculative Decoding](https://proceedings.mlr.press/v202/leviathan23a.html). _Proceedings of the 40th International Conference on Machine Learning (ICML)_, 19274–19286.
- [@chen] Chen, C., Borgeaud, S., Irving, G., Lespiau, J.-B., Sifre, L., & Jumper, J. (2023). [Accelerating Large Language Model Decoding with Speculative Sampling](https://arxiv.org/abs/2302.01318). _arXiv preprint arXiv:2302.01318_.
- [@dflash] Chen, J., Liang, Y., & Liu, Z. (2026). [DFlash: Block Diffusion for Flash Speculative Decoding](https://arxiv.org/abs/2602.06036). _arXiv preprint arXiv:2602.06036_.
- [@dflash2] Inco AI. (2026). [DFlash2 Drafters](https://inco.ai/blog/dflash2/) & [Qwen4-35B-A3B-DFlash2 Weights](https://huggingface.co/incoai/Qwen4-35B-A3B-DFlash2).
- [@splash] Inco AI. (2026). [Splash Inference Engine: The Tree of Proposals](https://github.com/incoai/splash/blob/9b9c018a3c98277a1c245917b24a96858ec18f5a/docs/models.md#the-tree-of-proposals).
- [@gec] Sun, X., Ge, T., Wei, F., & Wang, H. (2021). [Instantaneous Grammatical Error Correction with Shallow Aggressive Decoding](https://arxiv.org/abs/2106.04970). _Proceedings of ACL-IJCNLP 2021_, 5937–5947.
- [@lookup] Saxena, A. (2023). [Prompt Lookup Decoding](https://github.com/apoorvumang/prompt-lookup-decoding).
- [@rope] Su, J., Ahmed, M., Lu, Y., Pan, S., Bo, W., & Liu, Y. (2024). [RoFormer: Enhanced Transformer with Rotary Position Embedding](https://arxiv.org/abs/2104.09864). _Neurocomputing, 568_, 127063.

# Cards

type: cloze
tags: ML/LLM ML/SpeculativeDecoding ML/Systems
uuid: 5f8a21c0-7d3b-4c9e-9a12-1e5b8d03f201

## Lossless Causal-Mask Verification and the Token Conservation Identity

In greedy speculative decoding, stacking the last committed anchor $x_t$ with $k$ draft guesses feeds $m = k + 1$ rows into a single target forward pass:

1. If the first $A$ guesses match ($0 \le A \le k$), row $A + 1$ is shielded by the **{{c1::lower-triangular causal mask $M_{\mathrm{causal}}$}}**, seeing only the verified prefix $(x_{\le t}, \hat{x}_{1:A})$ and never the mistaken guess $\hat{x}_{A+1}$; its argmax correction therefore matches serial decoding bit-for-bit.
2. Each verification pass commits **{{c2::$L = 1 + A$}}** tokens, so total net decoded tokens $N_{\mathrm{net}}$ always equal **{{c2::accepted draft tokens + target passes}}**.

Extra
Every additional draft token accepted along a contiguous streak directly eliminates a full forward pass of the target model.

---

type: cloze
tags: ML/LLM ML/MoE ML/Hardware
uuid: 5f8a21c0-7d3b-4c9e-9a12-1e5b8d03f202

## Arithmetic Intensity of 4-Bit Dense Linear Layers vs. Sparse MoE Verification

Neglecting activations and quantization metadata, widening a verification pass from $1$ to $m$ rows changes weight reuse differently across layer types:

1. **4-bit dense linear layer**: weights stream once and serve all $m$ rows, yielding $I_{\mathrm{dense}}(m)$ equal to **{{c1::$4m\;\mathrm{FLOP/Byte}$}}**.
2. **Sparse MoE layer** ($K$ routed experts per token + $1$ shared expert): if $m$ rows activate $U(m)$ distinct routed experts, effective arithmetic intensity $I_{\mathrm{MoE}}(m)$ equals **{{c2::$\dfrac{4m(K+1)}{U(m)+1}\;\mathrm{FLOP/Byte}$}}**.

Extra
On `Qwen4-35B-A3B` ($K = 8$), 8-row verification activates $U(8) = 28.23$ distinct routed experts per layer on average; $50.2\%$ of routed tiles serve 1 row. Tiles with 1–2 rows use GEMV. Tiles with 3–8 rows and the shared expert run tiled GEMM.

---

type: basic
tags: ML/LLM ML/SpeculativeDecoding ML/Training
uuid: 5f8a21c0-7d3b-4c9e-9a12-1e5b8d03f203

## Positional Gradient Ratio of the Differentiable Prefix Reward

Front
Define the 7-slot smooth prefix reward $R_{\mathrm{prefix}} = \sum_{j=1}^7 \prod_{i=1}^j s_i$, where $s_i = \sigma(m_i / \tau)$ is the sigmoid win rate of margin $m_i$ at slot $i$.
1. Derive $\frac{\partial R_{\mathrm{prefix}}}{\partial m_i}$.
2. When every slot ties its top rival ($s_1 = \dots = s_7 = 0.5$), what is the gradient weight of slot $i$ relative to slot $7$, and why can't $-R_{\mathrm{prefix}}$ be used alone?

Back
1. Terms $j < i$ do not depend on $s_i$, so:
   $$\frac{\partial R_{\mathrm{prefix}}}{\partial m_i} = \frac{1 - s_i}{\tau} \sum_{j=i}^{7} \prod_{r=1}^{j} s_r$$
2. At $s_r = 1/2$, $\sum_{j=i}^7 2^{-j} = 2^{-7}(2^{8-i} - 1)$. Normalizing slot 7 to $1$ yields an exact ratio of **$2^{8-i} - 1$** (slot 1 receives **127×** the gradient of slot 7).
3. Used alone, an early miss ($s_1 \approx 0$) zeroes out gradients to all later slots; companion unary cross-entropy, teacher-forced top-16 edge cross-entropy, and a top-16 membership margin keep all slots supervised.

---

type: cloze
tags: ML/LLM ML/RoPE ML/LongContext
uuid: 5f8a21c0-7d3b-4c9e-9a12-1e5b8d03f204

## Zero-Recompute In-Place RoPE Key Repositioning

When retrieving an archived cached Key $\tilde{k}_n = R_{n\omega} k_n$ from early position $n$ into virtual draft slot $n'$:

1. Copying $\tilde{k}_n$ unmodified leaves relative attention phase at **{{c1::$(n - m)\omega$}}**, exceeding the drafter's local training horizon and reducing retained tokens by $9.93\%$.
2. By closure of 2D orthogonal rotations, multiplying in place by **{{c2::$R_{(n' - n)\omega}$}}** gives $\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n$ without re-running prefill, while cached Values **{{c3::copy verbatim}}**.

Extra
Across 1,198 long-context anchors, applying this rotation to the exact same 383 retrieved blocks flipped retention from $-9.93\%$ to $+3.66\%$ ($+8.06\%$ in 8–16K contexts).

---

type: basic
tags: ML/LLM ML/Systems ML/AppleSilicon
uuid: 5f8a21c0-7d3b-4c9e-9a12-1e5b8d03f205

## Hardware Break-Even Rule Between Split 16+16 and Single 32-Row Verification

Front
To check 31 copy candidates, Split runs 16 rows first (cost $C_{16}$) and launches a second 16-row pass (cost $C'_{16}$) only if the draft survives past candidate 16 (probability $p$); Wide runs all 32 rows at once (cost $C_{32}$).
Derive the break-even threshold $p^*$ where Wide wins, and evaluate it for M3 Max timings ($C_{16}=24.86\;\mathrm{ms}, C'_{16}=25.19\;\mathrm{ms}, C_{32}=39.11\;\mathrm{ms}$).

Back
Comparing $\mathbb{E}[T_{\mathrm{split}}] = C_{16} + p\,C'_{16}$ against $C_{32}$, a single 32-row pass has lower expected wall time iff:

$$p > p^* = \frac{C_{32} - C_{16}}{C'_{16}}$$

Substituting the M3 Max measurements gives $p^* = (39.11 - 24.86) / 25.19 \approx \mathbf{56.6\%}$.
