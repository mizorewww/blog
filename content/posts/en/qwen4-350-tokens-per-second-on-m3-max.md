---
title: "Making Qwen4 Decode at 350 Tokens/s on an M3 Max"
subtitle: "what’s past is prologue"
subtitle_source: "William Shakespeare, The Tempest, Act 2, Scene 1"
subtitle_url: "https://www.folger.edu/explore/shakespeares-works/the-tempest/read/2/1/#line-2.1.289"
description: "How I tuned speculative decoding in Splash to get about 350 tok/s out of Qwen4 on software engineering tasks on my M3 Max."
date: 2026-12-30
tag: "Tech"
tags:
  - "LLM"
  - "Qwen4"
  - "Apple Silicon"
  - "speculative decoding"
  - "Agent"
---

I wanted to see how fast I could get Qwen4 to run on my M3 Max.

After tinkering with speculative decoding in Splash, I got it up to about 350 tok/s on software engineering tasks.

## 1. Speculative decoding

Suppose Qwen has written `return` and the rest of the Python line will be `a + b`. For this example, count `a`, `+` and `b` as one token each.

Normally Qwen runs three times. It writes `a`, reads `return a` to predict `+`, then reads `return a +` to predict `b`.

What if a small model guesses `a + c` first?

Qwen can check all three positions in one pass. The first two guesses match. At the third position Qwen picks `b`, so we keep `a +` and append `b`. We get the same `a + b` with just one call to Qwen.

That's speculative decoding. Spending a little time on a draft can save several calls to the big model. If the very first guess misses, we get only the token the big model picked and the drafting time goes to waste.

### How can Qwen check three positions at once?

Feed Qwen the confirmed `return` together with the draft `a + c`. Each token occupies one row of the input matrix and each row predicts the next token. In the diagram $x_t$ stands for `return`.

```sketch title="Why a wrong third guess still gives three tokens" note="Blue cells show the prefix visible to each row under the causal mask; green tokens match and survive; the brick-red token replaces the first miss; the final row saw the wrong token c and is discarded."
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
  <g class="node teal"><rect x="442" y="90" width="40" height="32" rx="5"/><tex class="mid" x="462" y="106">+</tex></g>
  <text class="b" x="500" y="106">Matches guess → keep +</text>

  <tex class="mid" x="48" y="150">+</tex>
  <g class="node blue"><rect x="112" y="134" width="66" height="32" rx="5"/><tex class="mid" x="145" y="150">x_t</tex></g>
  <g class="node blue"><rect x="184" y="134" width="66" height="32" rx="5"/><tex class="mid" x="217" y="150">a</tex></g>
  <g class="node blue"><rect x="256" y="134" width="66" height="32" rx="5"/><tex class="mid" x="289" y="150">+</tex></g>
  <g class="node"><rect x="328" y="134" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 150 H438" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="442" y="134" width="40" height="32" rx="5"/><tex class="mid" x="462" y="150">b</tex></g>
  <text class="b accent" x="500" y="150">Reject c → emit fix b</text>

  <tex class="mid" x="48" y="194">c</tex>
  <g class="node plain"><rect x="112" y="178" width="66" height="32" rx="5"/><tex class="mid" x="145" y="194">x_t</tex></g>
  <g class="node plain"><rect x="184" y="178" width="66" height="32" rx="5"/><tex class="mid" x="217" y="194">a</tex></g>
  <g class="node plain"><rect x="256" y="178" width="66" height="32" rx="5"/><tex class="mid" x="289" y="194">+</tex></g>
  <g class="node plain"><rect x="328" y="178" width="66" height="32" rx="5"/><tex class="mid" x="361" y="194">c</tex></g>
  <path class="edge dash" d="M402 194 H438" marker-end="url(#arrow)"/>
  <g class="node"><rect x="442" y="178" width="40" height="32" rx="5"/><tex class="mid" x="462" y="194">\cdots</tex></g>
  <text class="small mute" x="500" y="194">Saw wrong c → discard</text>

  <text class="mid small" x="352" y="232">Row 3 sees only return a + and predicts b. The output is a + b.</text>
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
  <g class="node teal"><rect x="213" y="86" width="30" height="30" rx="4"/><tex class="mid" x="228" y="101">+</tex></g>
  <text class="small b" x="250" y="101">Keep +</text>

  <tex class="mid" x="30" y="144">+</tex>
  <g class="node blue"><rect x="60" y="128" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="143">x_t</tex></g>
  <g class="node blue"><rect x="95" y="128" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="143">a</tex></g>
  <g class="node blue"><rect x="130" y="128" width="31" height="30" rx="4"/><tex class="mid" x="145.5" y="143">+</tex></g>
  <g class="node"><rect x="165" y="128" width="31" height="30" rx="4"/></g>
  <path class="edge" d="M198 143 H209" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="213" y="128" width="30" height="30" rx="4"/><tex class="mid" x="228" y="143">b</tex></g>
  <text class="small b accent" x="250" y="143">Fix c → b</text>

  <tex class="mid" x="30" y="186">c</tex>
  <g class="node plain"><rect x="60" y="170" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="185">x_t</tex></g>
  <g class="node plain"><rect x="95" y="170" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="185">a</tex></g>
  <g class="node plain"><rect x="130" y="170" width="31" height="30" rx="4"/><tex class="mid" x="145.5" y="185">+</tex></g>
  <g class="node plain"><rect x="165" y="170" width="31" height="30" rx="4"/><tex class="mid" x="180.5" y="185">c</tex></g>
  <path class="edge dash" d="M198 185 H209" marker-end="url(#arrow)"/>
  <g class="node"><rect x="213" y="170" width="30" height="30" rx="4"/><tex class="mid" x="228" y="185">\cdots</tex></g>
  <text class="small mute" x="250" y="185">Drop</text>

  <text class="mid small" x="170" y="226">Row 3 never saw c; it predicts b</text>
</svg>
```

Row three predicts what follows the plus sign. The input already contains `c`, but the causal mask lets this row see only `return a +`. It therefore predicts the same `b` that Qwen would have picked generating one token at a time. Row four has seen the wrong `c`, so we discard its prediction. If all three guesses match, row four gives us an extra token.

Checking several rows takes more arithmetic than checking one, but the rows can share a read of the weights. We save time if drafting and checking together cost less than generating the tokens one by one.

Yaniv Leviathan and colleagues[@leviathan] and Charlie Chen and colleagues[@chen] described how to accept and correct guesses when sampling so the result follows the original model's distribution. I used greedy decoding throughout. Each model picks its highest-scoring token, so I can compare their choices directly.

### Where does the draft come from?

If a second, smaller model writes `a + c` one token at a time, it still runs three times. The longer the draft, the more of our savings go toward waiting for it.

**Multi-token prediction (MTP)** gives the model an extra training task. At `return`, it learns to predict `a` and also looks ahead to `+` and `b`. Fabian Gloeckle and colleagues attached independent prediction heads to a shared backbone, one per position[@mtp]. DeepSeek-V3 instead passes the result of one prediction module to the next[@v3]. At inference time the extra predictions can serve as guesses for the main model to check.

**DFlash** uses a separately trained network. Jian Chen, Yesheng Liang and Zhijian Liu gave it intermediate outputs from the big model and a row of blank positions to fill in one pass[@dflash]. This removes the wait between guesses. The catch is that the second position doesn't yet know what the first will pick.

Consider `return result` and `raise ValueError` in Python. Picking each token independently might give us `return ValueError`. That's valid Python, but now the function returns an exception class.

**DSpark** and **DFlash2** handle this dependency differently.

- DeepSeek's DSpark[@dspark] computes representations for the whole block in parallel, then runs a lightweight module sequentially. The second prediction can take account of whether the first was `return` or `raise`. DSpark also chooses how many guesses to verify based on the probability of the prefix surviving and the current load on the engine.
- Inco AI's DFlash2[@dflash2] drafts in parallel. It keeps 16 candidates per position and scores all $16 \times 16$ pairs at adjacent positions in advance. Once the first position picks `raise`, the next one can look up the row for `raise` without another network pass.

Sometimes we don't need a small model at all. If the file already contains `return a + b` and the model writes `return a` again, we can try `+ b` as the continuation. That's the idea behind Apoorv Saxena's **Prompt Lookup**[@lookup].

### What I changed in Splash

I used Inco AI's inference engine [Splash](https://github.com/incoai/splash/tree/9b9c018a3c98277a1c245917b24a96858ec18f5a)[@splash] to run 4-bit [Qwen4-35B-A3B](https://huggingface.co/mlx-community/Qwen4-35B-A3B-4bit) on my 128 GB M3 Max. Qwen gets about 85 tok/s on its own. Stock Splash already combines **DFlash2 and lookup** and gets past 200 on some edits. I didn't benchmark MTP or DSpark here.

I added draft sources from the editor, fine-tuned DFlash2 on coding sessions and gave it access to code it had read earlier. I also changed Splash's Metal kernels so Qwen could check more positions at once during long copies.

A longer streak saves calls to Qwen, but checking more guesses can make each call slower. I compared the two effects using this ratio, including drafting, verification and waiting time in each step.

$$
\mathrm{tok/s} = \frac{\text{mean tokens written per pass}}{\text{mean seconds per pass}}
$$

## 2. Reusing code the model has already read

[Pi](https://pi.dev/) is a terminal coding agent. To add type annotations to a Python function, the model sends both the original and replacement code to Pi’s `edit` tool.

```json
{
  "path": "example.py",
  "oldText": "def add(a, b):\n    return a + b",
  "newText": "def add(a: int, b: int) -> int:\n    return a + b"
}
```

Pi opens the file at `path`, finds `oldText` and replaces it with `newText`.

The old text has to match the original file exactly. By the time the model calls `edit`, it has usually called `read` and seen the code. Even the `return a + b` in `newText` is there to copy.

Xin Sun and colleagues exploited long spans shared by a sentence and its correction[@gec]. I followed Prompt Lookup[@lookup] in matching the last few output tokens against earlier text and drafting from what followed. For code edits there is a format change to handle. The model reads this Python source:

```python
def add(a, b):
    return a + b
```

Inside `oldText`, the same code becomes a JSON string.

```json
"def add(a, b):\n    return a + b"
```

A newline becomes a backslash and an `n`. Quotes in the code pick up backslashes too. The tokenizer can group a newline with the indentation, so several token IDs can change at once.

I picked an actual edit request to see how much this mattered. The task was to pull test setup code into a Python function. Of the 793 tokens in the reply, 341 went into `oldText`. The longest contiguous match in the input was just 18 tokens.

I changed what the lookup searches. While the GPU reads the prompt, the CPU splits recently read files at function and class boundaries. It picks two likely edits using filenames, identifiers and recent errors, fills in the path and `oldText`, serializes the result as JSON and tokenizes it. I keep those tokens in a separate index. Nothing gets added to the prompt.

```sketch title="Escaping the source makes all 341 tokens match" note="Top bar scales to Qwen4's exact token counts in the test setup refactor; bottom bars show measured longest contiguous match of oldText against raw prompt tokens versus the CPU JSON-escaped candidate bank."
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
  <text class="mono small mute" x="24" y="150">Source: line break ↵ before return    JSON: def add(a, b):\n    return a + b</text>
  <rect x="24" y="162" width="656" height="14" rx="3" fill="var(--line)"/>
  <rect x="24" y="162" width="34.6" height="14" rx="3" fill="var(--clay)"/>

  <text class="small b ink" x="24" y="198">CPU: escape code as JSON before tokenizing it for lookup</text>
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
  <text class="mono small mute" x="18" y="160">Line break ↵ becomes \n in JSON</text>
  <rect x="18" y="172" width="304" height="13" rx="3" fill="var(--line)"/>
  <rect x="18" y="172" width="16.1" height="13" rx="3" fill="var(--clay)"/>

  <text class="small b ink" x="18" y="212">CPU: escape as JSON first</text>
  <text class="end mono b" x="322" y="212" fill="var(--teal-ink)">341 / 341</text>
  <text class="small mute" x="18" y="232">384 contiguous tokens incl. tool header</text>
  <rect x="18" y="246" width="304" height="13" rx="3" fill="var(--teal)"/>
</svg>
```

In the function extraction, the tool name and path took 37 tokens, the original code took 341, and another six took me up to the opening quote of `newText`. Qwen accepted all 384.

I went through 110 replies across six tasks. At each position I tried to copy at least eight consecutive tokens. For `edit`, plain lookup managed that at 42.8% of positions. Adding the CPU drafts brought it to 72.1%.

Some commands pass a whole script to Bash between `<<'EOF'` and `EOF`. The table calls these Bash heredocs. Earlier commands are often already in the right format, so escaping buys little there.

```data title="Which replies can reuse earlier text?" bars="Native Lookup,With CPU drafts" mark="Edit file patch" note="Scored at every committed anchor using only previously visible messages. Edit turns gain nearly 30 percentage points once serialized patch views enter the bank."
Agent Turn Type | Replies | Scored Tokens | Native Lookup | With CPU drafts
Bash heredoc script | 28 | 15426 | 55.5% | 55.6%
Edit file patch | 4 | 2764 | 42.8% | 72.1%
Write full file | 11 | 8138 | 33.6% | 33.8%
Bash run or debug | 48 | 23120 | 14.7% | 14.9%
Other Bash | 3 | 166 | 7.8% | 18.7%
Read file call | 11 | 1832 | 9.3% | 13.4%
Plain text reply | 5 | 1288 | 8.3% | 8.3%
```

### A little help from TypeScript

Suppose `writer` is a `Writer` and `alarm` belongs to an unrelated class. Both classes have a method named `put`. Which calls should change if I rename `Writer.put` to `saveRecord`?

```diff
- writer.put(x)
+ writer.saveRecord(x)
  alarm.put(x)
```

My editor already knows how to do this. In a separate experiment I kept a [TypeScript language service](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/router/rename.cjs) running in the background. It built an in-memory project from the files Pi had seen in the session and prepared the updated callers as a draft.

```sketch title="Only one of these calls to put should change" note="Across four name collisions, the matching prefix of the expected file grew from 31–54 to 143–162 tokens. Both methods matched 84 tokens on the fifth file, which had no collisions."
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

Splash also has a small model called DFlash2 that guesses the next few tokens. Turning lookup off and using DFlash2 alone took throughput from 358 to 393 tok/s. The trouble starts after `writer.`. Lookup finds `writer.put` in the old file just as Qwen is about to write `writer.saveRecord`.

The TypeScript drafts got to 401 tok/s. They took a median of 4.09 milliseconds to prepare and were ready before decoding began in all 60 runs.

```echarts title="Turning off lookup helped on renames" note="60 cold-cache requests across 5 arms in rotated and reversed orders (1,404 identical net decoded tokens per arm, matching token-ID digests). Verification width fixed at 8 rows to isolate candidate quality." height="260"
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
    "data": ["Native Lookup", "Text Replace", "Fixed Router", "Neural Only", "TS Compiler"]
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

The compiler can tell which calls need changing. It can't tell whether Qwen wants to explain the change first or run `sed`. Even the format of the next few tokens could be JSON or a shell command.

I trained a regression tree on 5,358 steps to choose a draft at each pass. It looks at how much text already matches, how much is left to copy, whether the sources agree and how well each has done lately. Unless it expects extra matches, I leave Splash to its own devices.

## 3. How do you get 98% right and still go slower?

In Splash [PR #1186](https://github.com/incoai/splash/pull/1186), Luckycat133 extended the copy window during long matches. The planner looks ahead 32 tokens, then 64, 128 and eventually 256, skipping calls to the drafter along the way.

I built that branch and picked seven cases, ranging from copying a file and editing a few lines to writing a function from scratch. With identical inputs and outputs, I ran three rounds each with long-copy planning on and off. When enabled it proposed 5,129 tokens. Qwen accepted 5,051, or 98.48%.

- Off, 619 passes at 503.84 tok/s.
- On, 617 passes at 496.76 tok/s.

Qwen accepted 5,051 guesses but saved only two passes. Splash capped the number of rows it could verify at once.

```cpp
SPLASH_TARGET_VERIFY_ROWS = 16u
```

Those 16 rows are rows of Qwen's input matrix, regardless of how many lines of source code there are. The first holds the last confirmed token, leaving 15 for guesses. If all 15 match, Qwen supplies token 16 too.

On easy copies the original lookup often filled all 15 slots already. Even with 256 tokens ready, the GPU still needed 16 passes.

### Changing 16 to 32

One row took 11.8 milliseconds on my M3 Max. Sixteen took 24.9. About 13 extra milliseconds bought me another 15 rows.

In a dense layer, once I've paid to read the weights from memory, I can use them on several rows. Each 4-bit weight costs half a byte and each multiply-add counts as two operations. With $m$ rows I get $4m$ operations per byte.

Qwen4 uses a mixture of experts (MoE). Each expert is a small network with its own weights. Every token goes through a shared expert and eight more chosen from 256 routed experts. Wherever two tokens pick the same expert, they can share a read of its weights.

```sketch title="How much can different rows share?" note="Purple blocks denote weight tiles fetched from unified memory. Dense layers share one weight read across all rows; MoE reuse depends on the deduplicated count of active routed experts U(m)."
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

I logged expert assignments across 8,720 eight-row passes. The 64 picks per layer averaged 28.23 distinct routed experts. I wouldn't get the eightfold reuse of a dense layer, but there was enough overlap to try going wider.

I tried setting `Rows` to 32 in the Metal kernel, the GPU program that checks the draft. It wouldn't compile. Each group of GPU threads gets a small pool of fast shared memory. The M3 Max allows 32 KiB per group and the existing layout asked for over 52 KiB.

### What if row 18 is wrong?

Suppose I finish 32 rows and can keep only 17. An ordinary attention layer stores a pair of vectors per position. Later the model matches against the key and reads information from the value. The collection of those pairs is the KV cache.

To discard everything from row 18 onward, I can move the write pointer back and overwrite those rows next time.

Three quarters of Qwen4's layers use Gated DeltaNet (GDN). Each row changes the same state. If $f_{18}$ is the update for row 18, then $S_{18}=f_{18}(S_{17})$. After 32 rows, I have $S_{32}$ in hand and need $S_{17}$ to continue.

$$
S_{17} = (f_{17} \circ f_{16} \circ \cdots \circ f_1)(S_0)
$$

I kept the per-row updates in `GdnTape` in device memory. Once I knew which rows survived, I could replay them in the original order and stop at row 17. That let me drop the big `GdnPendingShared` buffer from threadgroup memory.

I reused the space for the queries once I was done with them and split history scoring between two threadgroups of 16 rows each.

```sketch title="Getting back to row 17 after computing 32" note="When 17 rows survive and 15 are discarded, GDN replays accepted updates straight from device GdnTape to recover $S_{17}$ without allocating >52 KiB of threadgroup buffers; the lean kernel also trims 8-row MoE static SRAM by 36.3%."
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
  <g class="node teal"><rect x="248" y="170" width="208" height="58" rx="6"/><text class="mid b" x="352" y="188">Replay and reuse buffers</text><text class="mid small" x="352" y="208">Drops pending block · splits indexer</text></g>
  <g class="node blue"><rect x="472" y="170" width="208" height="58" rx="6"/><text class="mid b" x="576" y="188">Lean Chained MoE</text><text class="mid small" x="576" y="208">8,464 → 5,392 B (-36.3% SRAM)</text></g>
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
  <g class="node teal"><rect x="18" y="232" width="304" height="44" rx="5"/><text class="mid b" x="170" y="248">Replay updates and reuse the query buffer</text><text class="mid small" x="170" y="265">Verified across all 1–32 truncation lengths</text></g>
  <g class="node blue"><rect x="18" y="284" width="304" height="44" rx="5"/><text class="mid b" x="170" y="300">MoE stage: 8,464 → 5,392 B (-36.3%)</text><text class="mid small" x="170" y="317">Bit-exact across 4,718,592 output values</text></g>
</svg>
```

I tested resuming at all 32 stopping points. Then I used the long-copy planner from Splash [PR #1186](https://github.com/incoai/splash/pull/1186) to prepare 31 guesses. With the known token at the start, that's 32 rows. I fed the same input to two 16-row passes and to a single 32-row pass.

```data title="Checking the same 31 guesses in different batch sizes" bars="Mean Wall Time (ms)" mark="1 × 32 rows" note="57 distinct anchors × 4 rotated restarts = 228 aligned pairs; all 28 full completions match token-for-token across arms. 1 × 32 beat 2 × 16 on all 228 pairs."
Calls × Physical Rows | Mean Wall Time (ms) | Mean GPU Time (ms) | Suite Throughput (tok/s)
4 × 8 rows | 69.16 | 66.88 | 416.67
2 × 16 rows | 50.88 | 49.64 | 504.37
1 × 32 rows | 39.55 | 38.94 | 584.21
```

Two passes took 50.88 milliseconds. One took 39.55.

### When I'd rather do it in two passes

In 220 of those 228 cases I got all the way through 32 rows. What if the fourth guess was wrong? With 16 rows I could stop after the first batch. With 32 I'd have paid for the whole thing.

I took a correct draft and planted a `!` at selected positions from 1 through 31. I made a point of trying position 16.

The first batch has only 15 guesses, but its last row tells me Qwen's choice for token 16. If that differs from guess 16, I can skip the second batch too.

Let $p$ be the probability that I actually need the second batch. The two batches cost $C_{16}$ and $C'_{16}$, and the wide pass costs $C_{32}$.

$$
\mathbb{E}[T_{\mathrm{split}}] = C_{16} + p\,C'_{16}, \qquad \mathbb{E}[T_{\mathrm{wide}}] = C_{32}
$$

Solving $C_{32}<C_{16}+pC'_{16}$ gives the break-even probability.

$$
\boxed{p > p^* = \frac{C_{32} - C_{16}}{C'_{16}}}
$$

Plugging in the timings from the runs with the planted errors gives

$$
p^* = \frac{39.11 - 24.86}{25.19} \approx 56.6\%
$$

DSpark also considers how far a prefix is likely to survive when deciding how much to verify[@dspark]. Here I timed two fixed widths for one request during a long copy. A roughly six-in-ten chance of needing the second half makes the wider pass worthwhile.

I use 32 rows when the previous copy filled its block, at least 64 tokens match behind the current position and 31 guesses are available ahead with no stop token.

In this replay the model wrote two Python test scripts in a row. The first tested one configuration. The second compared three. The first change was on line 38, in the arguments passed to the command-line tool.

```diff
- '--modes', 'swe'
+ '--modes', 'stock', 'swe', 'fusion'
```

Each bar is one verification pass. While copying the first 37 lines into the second script, Qwen wrote 32 tokens on each of 13 consecutive passes. Click bar 18 to see where it reached the changed arguments and kept just two tokens.

```widget src="../../widgets/envdraft/burst.js" title="Step 18 produced just two tokens" note="Backed by real M3 Max measurements (turn19.csv and width.csv). Switch tabs at the top to play the 24-step trace or test injected mismatch positions."
../../images/envdraft/w-burst-en.png | Static image: Verified rows vs. committed tokens across 24 steps of a 518-token reply, highlighting 13 consecutive 32-row hits (416 tokens at 641.5 tok/s) and Step 18's 2-token diff boundary
../../images/envdraft/w-burst-en-n.png | Mobile version of the static figure
```

## 4. What about the rest of the code?

Pi's `edit` tool asks for the original code in `oldText` and its replacement in `newText`. When extracting a helper for test setup, the CPU could prepare the path and escaped source all the way up to this point.

```text
", "newText": "
```

Beyond that last quote, the file can't tell me what to call the new function, which arguments to pass or how to update the caller.

Splash asks DFlash2 to guess seven tokens at once. Qwen checks them from the start and stops accepting guesses at the first mismatch.

```sketch title="Six correct guesses each. How many can we keep?" note="Green slots survive along the unbroken prefix; brick-red marks the first mismatch corrected by the target model; gray matches after the miss are discarded."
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

Both drafts got six tokens right. A miss at position two wastes the next five guesses and leaves just two tokens including Qwen’s correction. A miss at the end still gives seven tokens.

### Where the mistake falls

I kept Inco AI’s DFlash2 network and candidate scoring, changing the fine-tuning loss and training examples.

DFlash2[@dflash2] keeps 16 candidates per position and scores all $16\times16$ pairs at adjacent positions. Given previous token $a$, token $b$ gets its own score $U_i(b)$ plus a score for the pair.

$$
S_i(a, b) = U_i(b) + \bigl\langle A_a \odot g(h_i),\; B_b \bigr\rangle
$$

$A_a$ and $B_b$ are the two token embeddings. The gate $g(h_i)$ lets the context influence the pairing. Once the previous position picks `raise`, I can look up the corresponding score for `ValueError`.

If the second guess is wrong, the streak length $A$ is one. Let $p_i$ be the probability of getting guess $i$ right given that all earlier guesses were right. The chance of keeping the first three is $p_1p_2p_3$. In general,

$$
P(A \ge j) = \prod_{i=1}^{j} p_i
$$

A streak of three counts once toward each of “at least one,” “at least two” and “at least three.” Summing those probabilities gives the mean streak length. With $k$ guesses and one extra token from Qwen, the expected output length $L$ per pass is

$$
\mathbb{E}[L] = 1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i
$$

Here $k=7$. During training I know the correct token $y_i$. If the right answer `raise` scores 5 and its strongest rival `return` scores 3, the margin $m_i$ is 2. I evaluate each $S_i$ with the correct previous token.

$$
m_i = S_i(y_i) - \max_{v \ne y_i} S_i(v)
$$

A positive margin wins. A negative one loses. To get a differentiable score, I use $s_i=\sigma(m_i/\tau)$ with the sigmoid function $\sigma$ and temperature $\tau=0.75$. A tie scores 0.5 and a big lead scores close to 1. I substitute these scores for $p_i$ and drop the constant 1 to get the training reward.

$$
\boxed{R_{\mathrm{prefix}} = \sum_{j=1}^{7} \prod_{i=1}^{j} s_i}
$$

Take the derivative with respect to margin $i$. The first $i-1$ terms don't contain $s_i$. Every term after that does.

$$
\frac{\partial R_{\mathrm{prefix}}}{\partial m_i} = \sum_{j=i}^{7} \left(\prod_{r \ne i}^{j} s_r\right) \frac{\partial s_i}{\partial m_i} = \frac{1 - s_i}{\tau} \sum_{j=i}^{7} \prod_{r=1}^{j} s_r
$$

Suppose every position is tied, so $s_i=1/2$. Set the last gradient to one and each position gets $2^{8-i}-1$.

**127, 63, 31, 15, 7, 3, 1.**

The first score appears in all seven products, the last in just one. At a tie, that gives the first position 127 times the gradient of the last.

```plot title="How match rates and position affect the reward" note="First panel: geometric series $\mathbb{E}[L]$ for $k=7$ (8 rows), $k=15$ (16 rows), and $k=31$ (32 rows). Second panel: exact relative partial derivative $2^{8-i} - 1$ across slots $i = 1\dots 7$ when each slot ties its top rival ($s_i = 0.5$)."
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

That cuts both ways. Get the first token badly wrong and $s_1$ approaches zero. The other six positions barely learn anything. And the correct token can lose even earlier by missing the top 16.

In [the training code](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/tuning/fit.py) I kept cross-entropy over the vocabulary for individual tokens and conditional cross-entropy given the correct predecessor for pairs. I added a penalty for missing the top 16 and subtracted the prefix reward.

$$
\mathcal{L} = 0.25\,\mathcal{L}_{\mathrm{vocab}} + 0.65\,\mathcal{L}_{\mathrm{edge}} + 0.10\,\mathcal{L}_{\mathrm{top16}} - 0.25\,R_{\mathrm{prefix}}
$$

### The starting points missing from my logs

I turned Pi's logs into training examples. Each time the system called the drafter, I took its input and asked it to predict what came next.

Suppose it starts at position 0, gets four right and Qwen supplies one more. The next call starts at position 5. The log gives me examples starting at 0 and 5.

What if the new drafter gets one more right? It'll have to start at position 6, which it never saw as a starting point in training.

```sketch title="Filling in the starting points the old drafter skipped" note="Blue nodes mark the 9,833 anchors visited during stock rollouts; purple and green nodes mark the 33,264 interior positions reconstructed from committed draft KV states, totaling 43,097 training anchors."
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

I went back through Pi's replies. To start at position 6, for example, I reconstructed the drafter's key and value cache from the confirmed text up to that point. The continuation served only as the answer. Doing this at every position turned 9,833 starting points into 43,097.

According to [Splash’s model notes](https://github.com/incoai/splash/blob/9b9c018a3c98277a1c245917b24a96858ec18f5a/docs/models.md#L49-L53), Inco AI fine-tuned RadixArk’s Qwen4 draft weights. I started from [Inco AI’s checkpoint](https://huggingface.co/incoai/Qwen4-35B-A3B-DFlash2/tree/c5a9152602aa9af9165e518f1df3aa09688217fe) and continued training on Pi sessions.

On an RTX A6000 I used LoRA to learn a low-rank update to the five draft layers, with rank set to 64. Including convolution coefficients and RMSNorm gains, that came to 12.23 million trainable parameters. I merged the updates into the drafter before running it on the Mac. Qwen stayed untouched.

To isolate the fine-tuning I disabled all lookup and fixed the width at eight rows. I used 26 held-out replies about Python's `string` and `filecmp` modules.

```data title="How many passes did Qwen need for 10,548 tokens?" bars="Target Passes" mark="Full anchors + prefix reward" note="26 held-out replies on Python's string and filecmp modules. All lookup and external banks disabled; fixed 8-row verification."
Training setup | Target Passes | Mean Advance (tok/step) | Pass Reduction
Stock DFlash2 | 2444 | 4.32 | —
Multi-turn Rank-64 | 2257 | 4.67 | -7.65%
Add live top-16 margin | 2207 | 4.78 | -9.70%
Full anchors + prefix reward | 2154 | 4.90 | -11.87%
```

For the same 10,548 tokens, Qwen ran 290 fewer times.

## 5. Letting the drafter see the code Pi read earlier

Suppose Pi reads this function definition.

```python
def copy_file(source, destination):
    ...
```

A dozen turns later the model writes `copy_file(`. Does the source path or the destination go first? Qwen can still look back at the definition. Its drafter, DFlash2, can only see the latest 2,048 tokens. A single test run can push the definition out of that window.

I wanted to reuse the keys and values the drafter cached when it read the definition. With so little room in the window, which passages should I bring back?

Each time Qwen checks a draft, its sparse attention layers already score earlier text in blocks of four tokens. When Qwen writes a function name, a high score for the block containing its definition can help me find it again.

After reserving the current position I had 2,047 slots. I kept the most recent 515 tokens, took the scores from the last accepted position of the previous pass and filled the other 1,532 slots with the best 383 blocks in chronological order.

```sketch title="Saving 1,532 slots for earlier code" note="Block relevance scores come free from Qwen4's previous sparse-attention pass. The 16K draft KV ring archive occupies 80 MiB and repacks every 128 committed tokens."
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

I picked 1,198 positions from two held-out projects. At each position I ran the drafter twice, once with the most recent text and once with the retrieved blocks. For each window I counted how many consecutive guesses Qwen accepted.

The plain recent window gave me 4,892 accepted tokens. With the retrieved blocks I got 4,406. Down almost 10%.

### All I'd moved was the address in memory

Say I'm at token 12,000 and I fetch code from position 1,200. I put it close to the current token, but the key was already rotated for position 1,200 when it went into the cache.

As far as DFlash2 is concerned, it's still 10,800 positions away. That's well outside the window it saw in training.

The key still carries its rotary position embedding (RoPE)[@rope]. Attention matches a vector at the current position, called the query, against a cached key. The rotation of each vector encodes its position, so the match depends on the distance between them.

Take one pair of dimensions at a time. Each pair rotates in a plane with angular frequency $\omega$.

$$
R_\theta = \begin{bmatrix} \cos\theta & -\sin\theta \\ \sin\theta & \cos\theta \end{bmatrix}, \qquad \tilde{q}_m = R_{m\omega} q_m, \qquad \tilde{k}_n = R_{n\omega} k_n
$$

Take the dot product and the angles subtract, leaving the relative position.

$$
\tilde{q}_m^\top \tilde{k}_n = q_m^\top R_{m\omega}^\top R_{n\omega} k_n = q_m^\top R_{(n - m)\omega} k_n
$$

I want position $n'$ instead of $n$, and all I have is the rotated key $\tilde{k}_n$. Fortunately rotations add. I can rotate it again by just the difference.

$$
\tilde{k}_{n'} = R_{n'\omega} k_n = R_{n'\omega} R_{n\omega}^{-1} \bigl(R_{n\omega} k_n\bigr) = \boxed{R_{(n' - n)\omega} \tilde{k}_n}
$$

So I rotate the key by $(n'-n)\omega$ as I copy it. The value never went through RoPE, so I copy it as is. I don't have to run those ten thousand earlier tokens through the network again.

```sketch title="Rotate the key again and copy the value" note="Purple marks the archived Key with old phase nω, rotated in a Metal kernel to contiguous virtual slot phase n'ω (green). Values carry no rotation and copy directly; target KV and the 16K archive remain untouched."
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

I kept exactly the same 383 blocks and changed only the rotation. Accepted tokens went from 4,406 to 5,071, finally ahead of the original 4,892.

Rotating 383 randomly chosen blocks gave 0.78% fewer accepted tokens than the recent window.

```echarts title="The same blocks yielded 665 more tokens after rotation" note="Fixed fine-tuned draft weights across 22 held-out multi-turn requests (filedetail and templatego, context lengths 4.3K–17.1K). Bars report percentage change in retained tokens relative to the contiguous recent-2,047 baseline across raw (unshifted), random (+ RoPE shift), and virtual (attention-selected + RoPE shift)." height="330"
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

## 6. How much faster did it get?

I packaged the Splash changes as [EnvDraft](https://github.com/mizorewww/envdraft). On a code edit the CPU prepares text it can copy from files. A small model called DFlash2 can also propose a continuation. At each step the engine picks a draft and asks Qwen to check its tokens together.

```sketch title="How EnvDraft handles an edit" note="Orange nodes run asynchronously on CPU during prefill; blue and purple nodes manage the 5-layer GPU neural drafter and RoPE virtual KV window; green nodes run the frozen 4-bit Qwen4-35B-A3B verifier, checking every proposed token before commit."
<svg viewBox="0 0 704 298">
  <rect class="panel" x="0" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="18" y="24">CPU · ENVIRONMENT BANK</text>
  <g class="node orange"><rect x="18" y="40" width="188" height="44" rx="6"/><text class="mid b" x="112" y="55">Split and escape code</text><text class="mid small" x="112" y="73">Pre-serialized oldText &amp; shell spans</text></g>
  <g class="node orange"><rect x="18" y="94" width="188" height="44" rx="6"/><text class="mid b" x="112" y="109">TS experiment</text><text class="mid small" x="112" y="127">Scope-aware renames</text></g>
  <g class="node plain"><rect x="18" y="148" width="188" height="38" rx="6"/><text class="mid b" x="112" y="167">Suffix &amp; Cross-Turn Retrieval</text></g>
  <path class="edge" d="M112 186 V206" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="18" y="210" width="188" height="66" rx="6"/><text class="mid b" x="112" y="229">Pick a draft with a tree</text><text class="mid small" x="112" y="248">Depth · votes · feedback</text><text class="mid small" x="112" y="264">Zero prompt tokens added</text></g>

  <rect class="panel" x="240" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="258" y="24">GPU · NEURAL &amp; VIRTUAL KV</text>
  <g class="node violet"><rect x="258" y="40" width="188" height="52" rx="6"/><text class="mid b" x="352" y="57">16K Archive + RoPE Shift</text><tex class="mid small" x="352" y="78">\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n</tex></g>
  <path class="edge" d="M352 92 V110" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="258" y="114" width="188" height="62" rx="6"/><text class="mid b" x="352" y="132">DFlash2 (5-Block Drafter)</text><text class="mid small" x="352" y="150">Rank-64 LoRA · Prefix reward loss</text><text class="mid small" x="352" y="166">7 slots · 16×16 edge tables</text></g>
  <path class="edge" d="M206 243 H254" marker-end="url(#arrow)"/>
  <path class="edge" d="M352 176 V206" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="258" y="210" width="188" height="66" rx="6"/><text class="mid b" x="352" y="229">Dynamic Width Gate</text><text class="mid small" x="352" y="248">Fresh code → 8-row neural tree</text><text class="mid small" x="352" y="264">64-token match → 32 rows</text></g>

  <rect class="panel" x="480" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="498" y="24">METAL · TARGET VERIFIER</text>
  <g class="node teal"><rect x="498" y="40" width="188" height="72" rx="6"/><text class="mid b" x="592" y="58">Qwen4-35B-A3B (4-bit)</text><text class="mid small" x="592" y="77">Verifier (8 / 16 / 32 rows)</text><text class="mid small" x="592" y="95">Heavy-first MoE · 5.27 KiB</text></g>
  <path class="edge" d="M446 243 H466 V76 H494" marker-end="url(#arrow)"/>
  <path class="edge" d="M592 112 V134" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="498" y="138" width="188" height="58" rx="6"/><text class="mid b" x="592" y="156">Commit &amp; State Rollback</text><tex class="mid small" x="592" y="178">S_r = (f_r \circ \cdots \circ f_1)(S_0)</tex></g>
  <path class="edge" d="M592 196 V218" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="498" y="222" width="188" height="42" rx="21"/><text class="mid b" x="592" y="243">Emit L = 1 + A exact tokens</text></g>
  <path class="edge dash" d="M592 264 V286 H232 V66 H254" marker-end="url(#arrow)"/>
</svg>
<svg viewBox="0 0 340 554">
  <rect class="panel" x="0" y="0" width="340" height="170" rx="12"/>
  <text class="caps" x="16" y="24">1 · CPU ENVIRONMENT BANK</text>
  <g class="node orange"><rect x="16" y="38" width="148" height="46" rx="6"/><text class="mid b" x="90" y="54">Split and escape</text><text class="mid small" x="90" y="72">oldText &amp; shell spans</text></g>
  <g class="node orange"><rect x="176" y="38" width="148" height="46" rx="6"/><text class="mid b" x="250" y="54">TS experiment</text><text class="mid small" x="250" y="72">Scope symbol rename</text></g>
  <path class="edge" d="M90 84 V102 H170 V108" marker-end="url(#arrow)"/>
  <path class="edge" d="M250 84 V102 H170" />
  <g class="node violet"><rect x="16" y="112" width="308" height="42" rx="6"/><text class="mid b" x="170" y="127">Choose a draft with a decision tree</text><text class="mid small" x="170" y="144">Built during prefill · zero prompt overhead</text></g>

  <rect class="panel" x="0" y="184" width="340" height="176" rx="12"/>
  <text class="caps" x="16" y="208">2 · GPU DRAFTER &amp; WIDTH GATE</text>
  <g class="node violet"><rect x="16" y="222" width="308" height="42" rx="6"/><text class="mid b" x="170" y="237">16K Block Retrieval + In-Place RoPE Shift</text><tex class="mid small" x="170" y="254">\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n</tex></g>
  <path class="edge" d="M170 264 V276" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="16" y="280" width="148" height="62" rx="6"/><text class="mid b" x="90" y="300">DFlash2</text><text class="mid small" x="90" y="318">Prefix reward LoRA</text><text class="mid small" x="90" y="333">8-row neural tree</text></g>
  <g class="node plain"><rect x="176" y="280" width="148" height="62" rx="6"/><text class="mid b" x="250" y="300">Width Gate</text><text class="mid small" x="250" y="318">64-tok confirmed match</text><text class="mid small" x="250" y="333">16 / 32-row burst</text></g>

  <rect class="panel" x="0" y="374" width="340" height="180" rx="12"/>
  <text class="caps" x="16" y="398">3 · METAL TARGET VERIFIER</text>
  <g class="node teal"><rect x="16" y="412" width="308" height="48" rx="6"/><text class="mid b" x="170" y="429">Qwen4-35B-A3B · Verifier</text><text class="mid small" x="170" y="447">GdnTape state rollback · 5.27 KiB lean MoE stage</text></g>
  <path class="edge" d="M170 460 V476" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="16" y="480" width="308" height="36" rx="18"/><text class="mid b" x="170" y="498">Commit L = 1 + A exact tokens &amp; update KV</text></g>
  <text class="mid small mute" x="170" y="536">Target weights and output distribution remain untouched</text>
</svg>
```

### Replaying the same edit in both engines

I took a request from Pi's logs to extract the setup code in a Python test into a helper function. I gave stock Splash and EnvDraft the same input and let each generate the original and replacement text. Both wrote exactly the same 793 tokens.

I timed each draft verification. Stock Splash averaged 23.68 milliseconds per pass. My version took 31.25.

The wider passes cut the call count from 149 to 68. In 28 of those 68 I used a draft the CPU had prepared.

```sketch title="Qwen checked 645 fewer guesses across two replays" note="Summed across two rotated replays. Gray includes unvisited tree branches and post-mismatch tokens."
<svg viewBox="0 0 704 196">
  <rect class="panel" x="0" y="0" width="704" height="196" rx="12"/>
  <text class="small b ink" x="28" y="28">Stock Splash (149 steps/run · 23.68 ms/step)</text>
  <text class="end mono small mute" x="676" y="28">2,589 proposed</text>
  <g class="node teal"><rect x="28" y="42" width="320" height="34" rx="5"/><text class="mid mono b" x="188" y="59">1,288 accepted (49.7%)</text></g>
  <g class="node"><rect x="352" y="42" width="324" height="34" rx="5"/><text class="mid mono mute" x="514" y="59">1,301 unused</text></g>

  <text class="small b ink" x="28" y="112">EnvDraft (68 steps/run · 31.25 ms/step)</text>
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

The figure combines two runs. Here's one run on its own. Qwen contributes one token on every pass. The rest come from accepted guesses.

$$
\begin{aligned}
\text{Splash}:\quad 793 &= \underbrace{644}_{\text{accepted draft}} + \underbrace{149}_{\text{target passes}} \\
\text{EnvDraft}:\quad 793 &= \underbrace{725}_{\text{accepted draft}} + \underbrace{68}_{\text{target passes}}
\end{aligned}
$$

For the same reply, 81 extra matches saved 81 calls to Qwen. Multiplying the pass counts by the times per pass gives a 1.66× speedup in these instrumented runs.

$$
\frac{\mathrm{TPS}_{\mathrm{EnvDraft}}}{\mathrm{TPS}_{\mathrm{Splash}}} = \underbrace{\frac{149}{68}}_{\text{pass ratio } 2.19\times} \times \underbrace{\frac{23.68\;\mathrm{ms}}{31.25\;\mathrm{ms}}}_{\text{step latency ratio } 0.76\times} \approx 1.66\times
$$

I took the timers out and ran four more times, alternating the order. The two outputs matched byte for byte. The edit went from **3.68 seconds to 2.10 seconds**, or 215.23 to 378.17 tok/s.

The animation compares three ways of running the edit at their average speeds. At 2.10 seconds EnvDraft has just finished. Drag the slider to lower the chance of each guess matching and see when checking 32 rows stops paying off.

```widget src="../../widgets/envdraft/verify.js" title="How far did each engine get in 2.10 seconds?" note="The animation uses the mean v1.0.0 replay rates for Splash and EnvDraft, step counts from the instrumented replay, and the 84.91 tok/s Terminal-Bench rate for the projected AR lane. The curves use measured 8-, 16-, and 32-row latencies."
../../images/envdraft/w-verify-en.png | Static image: Progress comparison at 2.10 s between 1-row autoregressive decoding (85 tok/s), stock Splash (215 tok/s, 149 passes), and EnvDraft (378 tok/s, 68 passes), paired with predicted throughput curves across hit rates for 8, 16, and 32 rows
../../images/envdraft/w-verify-en-n.png | Mobile version of the static figure
```

### Giving Pi the keyboard

A fixed request tells me how fast the model can write one reply. To see whether Pi can finish a task, I let it read the files, choose what to edit, run commands and respond to errors on its own.

I picked three changes I'd made in repositories I maintain, rolled the code back and gave stock Pi 1.11.0 a go at each one.

- `extract` asked Pi to pull common setup code out of two tests into a helper.
- `exit` had to return a nonzero exit code on a benchmark failure and still keep the failed row in the CSV.
- `single` asked Pi to add a single-configuration mode to a benchmark tool while keeping comparisons working. For example, `--modes swe` runs one configuration and `--modes stock swe fusion` runs three.

Each task got 65 seconds in a single-core Linux container with 2 GB of memory. I ran hidden tests after Pi exited. I restarted the server and rotated the order of the three tasks each round.

```echarts title="Decode rates across three rounds of Pi tasks (tok/s)" note="One at a time and stock Splash edit runs are same-machine baselines; EnvDraft results show pooled net decode tok/s across three consecutive fresh-server bare Pi rounds (subtracting 1 prefill token per assistant turn, excluding tool runtime)." height="335"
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
    "data": ["One at a time", "Stock Splash", "Round 1", "Round 2", "Round 3", "Pooled"]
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
        {"value": 363.5, "itemStyle": {"color": "var(--teal)"}},
        {"value": 343.0, "itemStyle": {"color": "var(--teal)"}},
        {"value": 349.2, "itemStyle": {"color": "var(--teal)"}},
        {"value": 352.0, "itemStyle": {"color": "var(--clay)"}}
      ]
    }
  ]
}
```

Across three rounds I got 116 replies. Leaving out the first token of each reply, which comes from prefill, I had 37,050 tokens in 105.245 seconds of decoding. That's **352.04 tok/s**.

It excludes reading the prompt, waiting for commands and running tests.

```data title="Three attempts per task. Which was fastest?" bars="Decode tok/s" mark="single (single-config mode)" note="Functional pass rates come from hidden post-exit tests. Pooling only the six passing runs (8,712 tokens / 32.40 s) yields 268.92 tok/s."
Maintenance Task | Net Tokens | Mean Advance (tok/step) | Decode tok/s | Hidden Tests
extract (helper extraction) | 6084 | 6.05 | 283.99 | 3 / 3 pass
exit (keep row & exit code) | 2628 | 4.68 | 239.49 | 3 / 3 pass
single (single-config mode) | 28338 | 9.79 | 389.00 | 0 / 3 pass
```

### The fastest task

The task that added single-configuration runs to the benchmark tool (`single`) came in at nearly 390 tok/s. It failed the hidden tests all three times.

In a development run Qwen wrote two 42-line Python scripts to test both ways of using the tool. Turn 18 tested one configuration. Turn 19 tested three.

I diffed the scripts. Only lines 38 and 40 changed.

The arguments only changed on line 38. While copying the first 37 lines Qwen made 13 consecutive passes of 32 tokens each, hitting 641.5 tok/s over that stretch.

```trace title="Line 27 in both test scripts" note="Selected lines 27 and 38–40 from turns 18–19 of a development single-config run and the grading error."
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

Both scripts made up a timing record. On line 27, `"first_token_ms": 20.0` means the first token arrived after 20 milliseconds. That field is optional, but both scripts supplied it. A hidden test passed a record without it. Looking up the missing key directly raised `KeyError`.

## Appendix: A few Metal kernel changes

In an eight-row pass each row picks eight routed experts. If all the rows choose the same experts we only need eight sets of routed weights. If there's no overlap we need 64. Here's how I estimated the savings.

### How many times can I use one weight?

Arithmetic intensity measures floating-point operations per byte read. Let $D_{\mathrm{in}}$ and $D_{\mathrm{out}}$ be the input and output dimensions of a layer processing $m$ rows. Each weight costs four bits and each multiply-add counts as two operations. Ignoring activations and quantization metadata gives the dense layer's arithmetic intensity.

$$
I_{\mathrm{dense}}(m) = \frac{F}{B_W} \approx \frac{2 m D_{\mathrm{in}} D_{\mathrm{out}}}{\frac{1}{2} D_{\mathrm{in}} D_{\mathrm{out}}} = 4m \;\mathrm{FLOP/Byte}
$$

For MoE each row uses $K=8$ routed experts and one shared expert. If the batch picks $U(m)$ distinct routed experts, ideally I read $U(m)+1$ sets of weights. Each expert has gate, up and down projections with $D=2048$ and $D_{\mathrm{moe}}=512$.

$$
I_{\mathrm{MoE}}(m) = \frac{2 m (K + 1) \cdot 3 D D_{\mathrm{moe}}}{\frac{1}{2}\bigl(U(m) + 1\bigr) \cdot 3 D D_{\mathrm{moe}}} = \frac{4 m (K + 1)}{U(m) + 1} \;\mathrm{FLOP/Byte}
$$

With $U(8)=28.23$ that's about 9.85 operations per byte. One row gets 4. Eight dense rows get 32.

```echarts title="About half the routed experts serve just one of the eight rows" note="Measured across 8,720 layer dispatches on M3 Max (246,161 routed expert tiles; 1 additional shared expert always processes all 8 rows). Splash runs column GEMV for 1–2 rows and tiled GEMM for ≥3 rows." height="300"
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

### Three small changes

**Schedule the busiest experts first.** Blocks serving one or two rows accounted for 70.6% of the total. I reused the GPU prefix sums to submit the shared expert and the three-to-eight-row experts first. Of 52 pairs with identical output, 48 got faster. Overall throughput improved by 1.82%.

**Read quantization coefficients into registers.** Reconstructing a weight from four bits takes a scale and an offset. The quantization format I used, `AF4G64`, shares coefficients across 64 input channels. Two consecutive 32-term products use the same set. Dropping the threadgroup buffer and two barriers took static memory per group from 2,064 bytes to 16 in the dense kernel. The gains across 42 paired Pi requests ranged from 1.14% to 2.63%.

**Leave less space for the down projection.** Each expert multiplies its intermediate output by a matrix to return to the model dimension. For this step, GPU threads executing the same instruction work together in SIMD groups. I replaced two $32\times32$ weight tiles per SIMD group with one $32\times32$ weight tile and an $8\times32$ input tile. Compiled threadgroup memory fell from 8,464 to 5,392 bytes. All 4,718,592 outputs across 16 tests matched byte for byte.

On its own that last change was within the noise of the fixed eight-row benchmark. Across three full Pi rounds throughput went from 326.72 to 352.04 tok/s. Pi can take different paths on different runs, so I can't credit that whole difference to one kernel.

## Appendix: Running it locally

[EnvDraft](https://github.com/mizorewww/envdraft) includes the patches, draft weight delta, replay and sanitized timings. Python 3 is enough to read the results without downloading a model.

```sh
git clone -b v1.0.0 --depth 1 https://github.com/mizorewww/envdraft.git
cd envdraft
./envdraft report
```

To run on an Apple Silicon Mac you'll need macOS 26.4 or later, Xcode with the Metal 4 toolchain and `uv`. The first run builds both engines and downloads about 34 GB of weights and deltas.

```sh
# Run two reversed ABBA pairs comparing stock Splash and EnvDraft on the exact same edit
./envdraft replay

# Serve local OpenAI Chat Completions on http://127.0.0.1:18382/v1 (model: qwen4)
./envdraft serve
```

With Docker and npm installed, `./envdraft benchmark` runs the three tasks. Use `./envdraft replay` to compare speeds on identical output.

I also sent Splash three PRs covering [divergence after restoring a prefix snapshot](https://github.com/incoai/splash/pull/1588), [sampling tests across verification blocks](https://github.com/incoai/splash/pull/1589) and [a benchmark for a complete file edit](https://github.com/incoai/splash/pull/1590).

## References

- [@leviathan] Leviathan, Y., Kalman, M., & Matias, Y. (2023). [Fast Inference from Transformers via Speculative Decoding](https://proceedings.mlr.press/v202/leviathan23a.html). _Proceedings of the 40th International Conference on Machine Learning (ICML)_, 19274–19286.
- [@chen] Chen, C., Borgeaud, S., Irving, G., Lespiau, J.-B., Sifre, L., & Jumper, J. (2023). [Accelerating Large Language Model Decoding with Speculative Sampling](https://arxiv.org/abs/2302.01318). _arXiv preprint arXiv:2302.01318_.
- [@mtp] Gloeckle, F., et al. (2024). [Better & Faster Large Language Models via Multi-token Prediction](https://arxiv.org/abs/2404.19737).
- [@v3] DeepSeek-AI. (2024). [DeepSeek-V3 Technical Report, §2.2 Multi-Token Prediction](https://arxiv.org/html/2412.19437v1#S2.SS2).
- [@dflash] Chen, J., Liang, Y., & Liu, Z. (2026). [DFlash: Block Diffusion for Flash Speculative Decoding](https://arxiv.org/abs/2602.06036). _arXiv preprint arXiv:2602.06036_.
- [@dspark] Cheng, X., et al. (2026). [DSpark: Confidence-Scheduled Speculative Decoding with Semi-Autoregressive Generation](https://arxiv.org/abs/2607.05147).
- [@dflash2] Inco AI. (2026). [DFlash 2: Keep drafting parallel](https://inco.ai/blog/dflash2/) & [Qwen4-35B-A3B-DFlash2 Weights](https://huggingface.co/incoai/Qwen4-35B-A3B-DFlash2).
- [@lookup] Saxena, A. (2023). [Prompt Lookup Decoding](https://github.com/apoorvumang/prompt-lookup-decoding).
- [@splash] Inco AI. (2026). [Splash Inference Engine: The Tree of Proposals](https://github.com/incoai/splash/blob/9b9c018a3c98277a1c245917b24a96858ec18f5a/docs/models.md#the-tree-of-proposals).
- [@gec] Sun, X., Ge, T., Wei, F., & Wang, H. (2021). [Instantaneous Grammatical Error Correction with Shallow Aggressive Decoding](https://arxiv.org/abs/2106.04970). _Proceedings of ACL-IJCNLP 2021_, 5937–5947.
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
