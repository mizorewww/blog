---
title: "Making Qwen4 Decode at 350 Tokens/s on an M3 Max"
subtitle: "what’s past is prologue"
subtitle_source: "William Shakespeare, The Tempest, Act 2, Scene 1"
subtitle_url: "https://www.folger.edu/explore/shakespeares-works/the-tempest/read/2/1/#line-2.1.289"
description: "Replaying one code edit on my M3 Max, I got Qwen4 from 215 to 378 tokens/s. First I had to work out why it couldn’t find code it had just read."
date: 2026-12-30
tag: "Tech"
tags:
  - "LLM"
  - "Qwen4"
  - "Apple Silicon"
  - "speculative decoding"
  - "Agent"
---

I wanted to see how much faster I could get Qwen4 to write code on my M3 Max.

I was running the 4-bit version of [Qwen4-35B-A3B](https://huggingface.co/mlx-community/Qwen4-35B-A3B-4bit) in 128 GB of unified memory with Inco AI’s [Splash](https://github.com/incoai/splash/tree/9b9c018a3c98277a1c245917b24a96858ec18f5a)[@splash]. Qwen managed about 85 tokens/s one token at a time. Splash was already getting over 200 on some edits.

## 1. How many times do you write the same line?

I went through some Terminal-Bench traces to see what coding agents actually ask the model to write. For a surprising amount of the code in a reply, I could scroll up a few screens and find the original.

Take [Pi](https://pi.dev/), the coding agent I use in my terminal. Here’s how the model would call its `edit` tool to add type annotations to a Python function.

```json
{
  "path": "example.py",
  "oldText": "def add(a, b):\n    return a + b",
  "newText": "def add(a: int, b: int) -> int:\n    return a + b"
}
```

Pi opens the file at `path`, finds `oldText` and replaces it with `newText`.

Only the signature changed, yet Qwen wrote `return a + b` twice. Count the copy Pi had just brought in with `read` and we’ve seen the same line three times.

I picked a longer example from my Pi logs. Qwen was extracting the setup code in a test into a function. The tool call took 793 tokens. Of those, 341 went into `oldText` just to locate the code. Every character had to match the file.

Could I fill that part in and let Qwen check it all at once?

### Using the file as a draft

I didn’t know where Qwen would start or stop the replacement. Even if I picked the right function, I could easily copy a few lines too many.

Suppose Qwen has written `return` and the rest of the Python line will be `a + b`. For this example, count `a`, `+` and `b` as one token each.

Normally Qwen runs three times. It writes `a`, reads `return a` to predict `+`, then reads `return a +` to predict `b`.

Suppose I find a similar line in the file and offer `a + c`. The last guess is wrong.

Qwen can check all three positions in one pass. The first two guesses match. At the third position Qwen picks `b`, so we keep `a +` and append `b`. We get the same `a + b` with just one call to Qwen.

That’s **speculative decoding**. Each consecutive match at the start of a draft buys an extra token on that pass. Qwen supplies the first correction itself, so it’s safe to try a piece of code even when I’m unsure about it.

Checking three guesses takes four rows of input. The first holds the confirmed `return`. The next three hold the draft `a + c`. Each row predicts the next token. In the diagram $x_t$ stands for `return`.

```sketch title="Why a wrong third guess still gives three tokens" note="Each row predicts the next token using only what it has seen so far."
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

I used greedy decoding, so I could just compare the top choices. For random sampling, Yaniv Leviathan and colleagues[@leviathan] and Charlie Chen and colleagues[@chen] independently showed how to preserve the original distribution.

Splash already looks for drafts in earlier text. In Apoorv Saxena’s Prompt Lookup[@lookup], once the model writes `return a`, you find an earlier `return a` and try the `+ b` that followed it. Xin Sun and colleagues used a similar overlap between original and corrected sentences for grammar correction[@gec].

Those 341 tokens in `oldText` should have been an easy match. I searched the input. The longest stretch I could match was **18 tokens**.

## 2. Where did the code Pi just read go?

It’s easier to see what happened with the short addition example. Here’s the source Pi read.

```python
def add(a, b):
    return a + b
```

Inside `oldText`, the same code becomes a JSON string.

```json
"def add(a, b):\n    return a + b"
```

A newline becomes a backslash and an `n`. Quotes in the code pick up backslashes too. The tokenizer can group a newline with the indentation, so several token IDs can change at once.

I changed what the lookup searches. While the GPU reads the prompt, the CPU splits recently read files at function and class boundaries. It picks two likely edits using filenames, identifiers and recent errors, fills in the path and `oldText`, serializes the result as JSON and tokenizes it. I keep those tokens in a separate index. Nothing gets added to the prompt.

```sketch title="Escaping the source makes all 341 tokens match" note="Tokenizing the escaped text gives the lookup an exact match for the whole span."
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

I went through 110 replies across six tasks. At each position in a recorded reply I asked whether I could copy at least eight correct tokens in a row from there.

In the four `edit` calls, adding the escaped drafts raised that share from 42.8% to 72.1%. It barely moved in the 28 replies that passed a whole script to Bash. An earlier command was often right there in the conversation, already in the right format.

### What if the name has changed?

Suppose `writer` is a `Writer` and `alarm` belongs to an unrelated class. Both classes have a method named `put`. Which calls should change if I rename `Writer.put` to `saveRecord`?

```diff
- writer.put(x)
+ writer.saveRecord(x)
  alarm.put(x)
```

My editor already knows how to do this. In a separate experiment I kept a [TypeScript language service](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/router/rename.cjs) running in the background. It built an in-memory project from the files Pi had seen in the session and prepared the updated callers as a draft.

Splash also has a small model called DFlash2 that guesses the next few tokens. Turning lookup off and using DFlash2 alone took throughput from 358 to 393 tok/s. The trouble starts after `writer.`. Lookup finds `writer.put` in the old file just as Qwen is about to write `writer.saveRecord`.

The TypeScript drafts got to 401 tok/s. They took a median of 4.09 milliseconds to prepare and were ready before decoding began in all 60 runs.

### When should I trust a match?

The compiler can tell which calls need changing. It can't tell whether Qwen wants to explain the change first or run `sed`. Even the format of the next few tokens could be JSON or a shell command.

After `writer.`, the file and TypeScript agree on everything so far and disagree on the very next token. Halfway through `oldText`, several sources might agree for dozens more tokens. I’d spend much more time checking a draft in the second case.

I trained a regression tree on 5,358 steps. At each step it considers how much has matched, how much is left, where the sources agree and how well each has done recently. I use a prepared draft only when I expect extra matches. Otherwise Splash makes its usual choice.

I put the changes in [EnvDraft](https://github.com/mizorewww/envdraft). The CPU prepares code while the GPU reads the input. As Qwen writes, I can choose again at every step.

```sketch title="How EnvDraft handles an edit" note="Qwen checks the draft whichever source it comes from."
<svg viewBox="0 0 704 298">
  <rect class="panel" x="0" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="18" y="24">CPU · Reuse code</text>
  <g class="node orange"><rect x="18" y="40" width="188" height="44" rx="6"/><text class="mid b" x="112" y="55">Split the file</text><text class="mid small" x="112" y="73">Escape it for oldText</text></g>
  <g class="node orange"><rect x="18" y="94" width="188" height="44" rx="6"/><text class="mid b" x="112" y="109">Try a rename</text><text class="mid small" x="112" y="127">Find affected calls</text></g>
  <g class="node plain"><rect x="18" y="148" width="188" height="38" rx="6"/><text class="mid b" x="112" y="167">Search earlier text</text></g>
  <path class="edge" d="M112 186 V206" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="18" y="210" width="188" height="66" rx="6"/><text class="mid b" x="112" y="229">Choose a draft</text><text class="mid small" x="112" y="248">How much matches?</text><text class="mid small" x="112" y="264">Do the sources agree?</text></g>

  <rect class="panel" x="240" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="258" y="24">GPU · Draft new code</text>
  <g class="node violet"><rect x="258" y="40" width="188" height="52" rx="6"/><text class="mid b" x="352" y="57">Find relevant code</text><text class="mid small" x="352" y="78">Keep recent text too</text></g>
  <path class="edge" d="M352 92 V110" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="258" y="114" width="188" height="62" rx="6"/><text class="mid b" x="352" y="132">DFlash2</text><text class="mid small" x="352" y="150">Predict what follows</text><text class="mid small" x="352" y="166">Seven tokens at once</text></g>
  <path class="edge" d="M206 243 H254" marker-end="url(#arrow)"/>
  <path class="edge" d="M352 176 V206" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="258" y="210" width="188" height="66" rx="6"/><text class="mid b" x="352" y="229">Pick a batch size</text><text class="mid small" x="352" y="248">Short for new code</text><text class="mid small" x="352" y="264">Long for copies</text></g>

  <rect class="panel" x="480" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="498" y="24">Qwen · Verify</text>
  <g class="node teal"><rect x="498" y="40" width="188" height="72" rx="6"/><text class="mid b" x="592" y="58">Qwen4-35B-A3B</text><text class="mid small" x="592" y="77">Check several rows</text><text class="mid small" x="592" y="95">Count initial matches</text></g>
  <path class="edge" d="M446 243 H466 V76 H494" marker-end="url(#arrow)"/>
  <path class="edge" d="M592 112 V134" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="498" y="138" width="188" height="58" rx="6"/><text class="mid b" x="592" y="156">At the first miss</text><text class="mid small" x="592" y="178">Use Qwen’s own token</text></g>
  <path class="edge" d="M592 196 V218" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="498" y="222" width="188" height="42" rx="21"/><text class="mid b" x="592" y="243">Continue from there</text></g>
  <path class="edge dash" d="M592 264 V286 H232 V66 H254" marker-end="url(#arrow)"/>
</svg>
<svg viewBox="0 0 340 554">
  <rect class="panel" x="0" y="0" width="340" height="170" rx="12"/>
  <text class="caps" x="16" y="24">1 · Prepare drafts</text>
  <g class="node orange"><rect x="16" y="38" width="148" height="46" rx="6"/><text class="mid b" x="90" y="54">Escape code</text><text class="mid small" x="90" y="72">Fill oldText</text></g>
  <g class="node orange"><rect x="176" y="38" width="148" height="46" rx="6"/><text class="mid b" x="250" y="54">Try a rename</text><text class="mid small" x="250" y="72">Find affected calls</text></g>
  <path class="edge" d="M90 84 V102 H170 V108" marker-end="url(#arrow)"/>
  <path class="edge" d="M250 84 V102 H170" />
  <g class="node violet"><rect x="16" y="112" width="308" height="42" rx="6"/><text class="mid b" x="170" y="127">Choose a draft</text><text class="mid small" x="170" y="144">Check length, agreement and recent matches</text></g>

  <rect class="panel" x="0" y="184" width="340" height="176" rx="12"/>
  <text class="caps" x="16" y="208">2 · Ask the small model</text>
  <g class="node violet"><rect x="16" y="222" width="308" height="42" rx="6"/><text class="mid b" x="170" y="237">When writing new code</text><text class="mid small" x="170" y="254">Include earlier code alongside recent text</text></g>
  <path class="edge" d="M170 264 V276" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="16" y="280" width="148" height="62" rx="6"/><text class="mid b" x="90" y="300">DFlash2</text><text class="mid small" x="90" y="318">Draft seven</text><text class="mid small" x="90" y="333">tokens at once</text></g>
  <g class="node plain"><rect x="176" y="280" width="148" height="62" rx="6"/><text class="mid b" x="250" y="300">Pick a batch</text><text class="mid small" x="250" y="318">Short for edits</text><text class="mid small" x="250" y="333">Long for copies</text></g>

  <rect class="panel" x="0" y="374" width="340" height="180" rx="12"/>
  <text class="caps" x="16" y="398">3 · Check with Qwen</text>
  <g class="node teal"><rect x="16" y="412" width="308" height="48" rx="6"/><text class="mid b" x="170" y="429">Check several positions at once</text><text class="mid small" x="170" y="447">Keep the matching prefix</text></g>
  <path class="edge" d="M170 460 V476" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="16" y="480" width="308" height="36" rx="18"/><text class="mid b" x="170" y="498">Append Qwen’s own token</text></g>
  <text class="mid small mute" x="170" y="536">Choose again on the next step</text>
</svg>
```

I could now recover all of `oldText`. With hundreds of tokens ready to go, how many could Qwen actually check at once?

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

I’d been counting matches. To work out whether a longer draft paid off, I also needed the time per step, including drafting, waiting and verification.

$$
\mathrm{tok/s} = \frac{\text{mean tokens written per pass}}{\text{mean seconds per pass}}
$$

### Changing 16 to 32

One row took 11.8 milliseconds on my M3 Max. Sixteen took 24.9. About 13 extra milliseconds bought me another 15 rows.

In a dense layer, several rows can use the weights I fetch once. Qwen4 is a mixture of experts (MoE). Besides a shared expert, each row picks eight of 256 routed experts. Different picks mean fetching different weights.

I logged 8,720 passes of eight rows. Across 64 picks per layer I saw just 28.23 distinct routed experts on average. There was enough overlap to make me wonder how much time I could save by combining two 16-row passes.

I tried setting `Rows` to 32 in the Metal kernel, the GPU program that checks the draft. It wouldn't compile. Each group of GPU threads gets a small pool of fast shared memory. The M3 Max allows 32 KiB per group and the existing layout asked for over 52 KiB.

Some of that memory was there to deal with wrong guesses.

### What if row 18 is wrong?

Suppose I finish 32 rows and can keep only 17. An ordinary attention layer stores a pair of vectors per position. Later the model matches against the key and reads information from the value. The collection of those pairs is the KV cache.

To discard everything from row 18 onward, I can move the write pointer back and overwrite those rows next time.

Three quarters of Qwen4's layers use Gated DeltaNet (GDN). Each row changes the same state. If $f_{18}$ is the update for row 18, then $S_{18}=f_{18}(S_{17})$. After 32 rows, I have $S_{32}$ in hand and need $S_{17}$ to continue.

I kept the per-row updates in `GdnTape` in device memory. Once I knew which rows survived, I could replay them in the original order and stop at row 17. That let me drop the big `GdnPendingShared` buffer from threadgroup memory.

I reused the space for the queries once I was done with them and split history scoring between two threadgroups of 16 rows each.

```sketch title="Getting back to row 17 after computing 32" note="Save the updates for each row and replay only the ones we keep."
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

I ran four rounds at 57 starting positions. Two passes averaged 50.88 milliseconds. One took 39.55.

### When I'd rather do it in two passes

In 220 of the 228 runs I got all the way through 32 rows. What if the fourth guess was wrong? With 16 rows I could stop after the first batch. With 32 I'd have paid for the whole thing.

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

A six-in-ten chance of needing the second half was enough. DeepSeek’s DSpark[@dspark] estimates how far the draft will survive and accounts for engine load when choosing a length. On my Mac I only had to pick between two widths, so I used a simple rule.

I use 32 rows when the previous copy filled its block, at least 64 tokens match behind the current position and 31 guesses are available ahead with no stop token.

In this replay the model wrote two Python test scripts in a row. The first tested one configuration. The second compared three. The first change was on line 38, in the arguments passed to the command-line tool.

```diff
- '--modes', 'swe'
+ '--modes', 'stock', 'swe', 'fusion'
```

Each bar is one verification pass. While copying the first 37 lines into the second script, Qwen wrote 32 tokens on each of 13 consecutive passes. Click bar 18 to see where it reached the changed arguments and kept just two tokens.

```widget src="../../widgets/envdraft/burst.js" title="Step 18 produced just two tokens" note="On the second tab, move the first error to compare the two strategies."
../../images/envdraft/w-burst-en.png | Static image: Verified rows vs. committed tokens across 24 steps of a 518-token reply, highlighting 13 consecutive 32-row hits (416 tokens at 641.5 tok/s) and Step 18's 2-token diff boundary
../../images/envdraft/w-burst-en-n.png | Mobile version of the static figure
```

## 4. What happens when the copy runs out?

Back in the edit that extracted a function, the 384 tokens I’d prepared on the CPU took me right up to this quote.

```text
", "newText": "
```

Beyond that last quote, the file can't tell me what to call the new function, which arguments to pass or how to update the caller.

Here I really did need a guess. A small model generating seven guesses one by one would still need seven passes. If Qwen could check them all at once, could I draft them all at once too?

**Multi-token prediction (MTP)** gives the model an extra training task. At `return`, it learns to predict `a` and also looks ahead to `+` and `b`. Fabian Gloeckle and colleagues attached independent prediction heads to a shared backbone, one per position[@mtp]. DeepSeek-V3 instead passes the result of one prediction module to the next[@v3]. At inference time the extra predictions can serve as guesses for the main model to check.

**DFlash** uses a separately trained network. Jian Chen, Yesheng Liang and Zhijian Liu gave it intermediate outputs from the big model and a row of blank positions to fill in one pass[@dflash]. This removes the wait between guesses. The catch is that the second position doesn't yet know what the first will pick.

Consider `return result` and `raise ValueError` in Python. Picking each token independently might give us `return ValueError`. That's valid Python, but now the function returns an exception class.

DSpark computes the representations in parallel and then makes the choices in order with a lightweight module. Splash uses Inco AI’s **DFlash2**[@dflash2]. It keeps 16 candidates per position and scores all $16\times16$ pairs at adjacent positions in parallel. Once it picks `raise`, it can look up the row for `raise` without running the network again.

Splash asks DFlash2 to guess seven tokens at once. Qwen checks them from the start and stops accepting guesses at the first mismatch.

### Is six out of seven good enough?

```sketch title="Six correct guesses each. How many can we keep?" note="Each draft misses once. Only the position of the miss changes."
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

I wanted to push the first mistake as far back as possible. I kept DFlash2’s network and scoring method and changed what I rewarded during fine-tuning.

If the second guess is wrong, the streak length $A$ is one. Let $p_i$ be the probability of getting guess $i$ right given that all earlier guesses were right. The chance of keeping the first three is $p_1p_2p_3$. In general,

$$
P(A \ge j) = \prod_{i=1}^{j} p_i
$$

A streak of three counts once toward each of “at least one,” “at least two” and “at least three.” Summing those probabilities gives the mean streak length. With $k$ guesses and one extra token from Qwen, the expected output length $L$ per pass is

$$
\mathbb{E}[L] = 1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i
$$

For training I needed a stand-in for those probabilities. I compared the correct token with the highest-scoring wrong one. If `raise` scores five and `return` scores three, the margin $m_i$ is two. I use the row of the pair table corresponding to the correct previous token.

A positive margin wins. A negative one loses. To get a differentiable score, I use $s_i=\sigma(m_i/\tau)$ with the sigmoid function $\sigma$ and temperature $\tau=0.75$. A tie scores 0.5 and a big lead scores close to 1. For DFlash2, $k=7$. I substitute these scores for $p_i$ and drop the constant 1 to get the training reward.

$$
\boxed{R_{\mathrm{prefix}} = \sum_{j=1}^{7} \prod_{i=1}^{j} s_i}
$$

The first score now appears in all seven products. The last appears just once. When the correct and best wrong answers tie at every position, the gradient on the first margin is **127 times** the gradient on the last.

That cuts both ways. Get the first token badly wrong and $s_1$ approaches zero. The other six positions barely learn anything. And the correct token can lose even earlier by missing the top 16.

In [the training code](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/tuning/fit.py) I kept cross-entropy over the vocabulary for individual tokens and conditional cross-entropy given the correct predecessor for pairs. I added a penalty for missing the top 16 and subtracted the prefix reward.

### The starting points missing from my logs

I turned Pi's logs into training examples. Each time the system called the drafter, I took its input and asked it to predict what came next.

Suppose it starts at position 0, gets four right and Qwen supplies one more. The next call starts at position 5. The log gives me examples starting at 0 and 5.

What if the new drafter gets one more right? It'll have to start at position 6, which it never saw as a starting point in training.

I went back through Pi's replies. To start at position 6, for example, I reconstructed the drafter's key and value cache from the confirmed text up to that point. The continuation served only as the answer. Doing this at every position turned 9,833 starting points into 43,097.

According to [Splash’s model notes](https://github.com/incoai/splash/blob/9b9c018a3c98277a1c245917b24a96858ec18f5a/docs/models.md#L49-L53), Inco AI fine-tuned RadixArk’s Qwen4 draft weights. I started from [Inco AI’s checkpoint](https://huggingface.co/incoai/Qwen4-35B-A3B-DFlash2/tree/c5a9152602aa9af9165e518f1df3aa09688217fe) and continued training on Pi sessions.

On an RTX A6000 I used LoRA to learn a low-rank update to the five draft layers, with rank set to 64. Including convolution coefficients and RMSNorm gains, that came to 12.23 million trainable parameters. I merged the updates into the drafter before running it on the Mac. Qwen stayed untouched.

To isolate the fine-tuning I disabled all lookup and fixed the width at eight rows. I used 26 held-out replies about Python's `string` and `filecmp` modules.

```data title="How many passes did Qwen need for 10,548 tokens?" bars="Target Passes" mark="Full anchors + prefix reward" note="I disabled lookup and fixed the width at eight rows. Only the drafter changed."
Training setup | Target Passes | Mean Advance (tok/step) | Pass Reduction
Stock DFlash2 | 2444 | 4.32 | —
Multi-turn Rank-64 | 2257 | 4.67 | -7.65%
Add live top-16 margin | 2207 | 4.78 | -9.70%
Full anchors + prefix reward | 2154 | 4.90 | -11.87%
```

For the same 10,548 tokens, Qwen went from 2,444 passes to 2,154. One kind of mistake was hard to fix with more practice.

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

```sketch title="Saving 1,532 slots for earlier code" note="Each block holds four tokens. Retrieved blocks go in chronological order before the recent text."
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

```sketch title="Rotate the key again and copy the value" note="The cached content stays the same. Only the position encoded in the key changes."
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

## 6. How long does that same edit take now?

I gave Splash and EnvDraft the original request to extract the test setup. Both produced the same 793 tokens, byte for byte.

I instrumented each step to see where the time went. A step actually got slower, from 23.68 milliseconds in Splash to 31.25 in EnvDraft. But Qwen only needed 68 passes instead of 149. In 28 of them it used a draft prepared on the CPU.

```widget src="../../widgets/envdraft/verify.js" title="How far did each engine get in 2.10 seconds?" note="Playback uses average speeds. The one-token baseline is estimated at 85 tokens/s. The other two use replays of this edit."
../../images/envdraft/w-verify-en.png | Static image: Progress comparison at 2.10 s between 1-row autoregressive decoding (85 tok/s), stock Splash (215 tok/s, 149 passes), and EnvDraft (378 tok/s, 68 passes), paired with predicted throughput curves across hit rates for 8, 16, and 32 rows
../../images/envdraft/w-verify-en-n.png | Mobile version of the static figure
```

I removed the timers and repeated the replay four times, alternating the order. Stock Splash took **3.68 seconds** to write the `edit` call. EnvDraft took **2.10 seconds**. On my M3 Max that took this edit from **215 to 378 tokens/s**.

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

I also sent Splash three PRs covering [divergence after restoring a prefix snapshot](https://github.com/incoai/splash/pull/1588), [sampling tests across verification blocks](https://github.com/incoai/splash/pull/1589) and [a benchmark for a complete file edit](https://github.com/incoai/splash/pull/1590).

## Appendix: The gradient of the prefix reward

DFlash2[@dflash2] keeps 16 candidates per position and scores all $16\times16$ pairs at adjacent positions. Given previous token $a$, token $b$ gets its own score $U_i(b)$ plus a score for the pair.

$$
S_i(a, b) = U_i(b) + \bigl\langle A_a \odot g(h_i),\; B_b \bigr\rangle
$$

$A_a$ and $B_b$ are the two token embeddings. The gate $g(h_i)$ lets the context influence the pairing. Once the previous position picks `raise`, I can look up the corresponding score for `ValueError`.

With the correct previous token fixed, let $y_i$ be the correct current token. Its margin over the highest-scoring alternative is

$$
m_i = S_i(y_i) - \max_{v \ne y_i} S_i(v)
$$

Take the derivative with respect to margin $i$. The first $i-1$ terms don't contain $s_i$. Every term after that does.

$$
\frac{\partial R_{\mathrm{prefix}}}{\partial m_i} = \sum_{j=i}^{7} \left(\prod_{r \ne i}^{j} s_r\right) \frac{\partial s_i}{\partial m_i} = \frac{1 - s_i}{\tau} \sum_{j=i}^{7} \prod_{r=1}^{j} s_r
$$

Suppose every position is tied, so $s_i=1/2$. Set the last gradient to one and each position gets $2^{8-i}-1$.

**127, 63, 31, 15, 7, 3, 1.**

The first score appears in all seven products, the last in just one. At a tie, that gives the first position 127 times the gradient of the last.

```plot title="How match rates and position affect the reward" note="Compare the expected tokens per step with the influence of each margin on the reward."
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

I subtract the reward from the three loss terms to get the objective I minimize.

$$
\mathcal{L} = 0.25\,\mathcal{L}_{\mathrm{vocab}} + 0.65\,\mathcal{L}_{\mathrm{edge}} + 0.10\,\mathcal{L}_{\mathrm{top16}} - 0.25\,R_{\mathrm{prefix}}
$$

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

In isolation, the speed difference for the last change was within the noise on eight-row passes.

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
