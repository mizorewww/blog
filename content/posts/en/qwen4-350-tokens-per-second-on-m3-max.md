---
title: "Making Qwen4 Decode at 350 Tokens/s on an M3 Max"
subtitle: "what’s past is prologue"
subtitle_source: "William Shakespeare, The Tempest, Act 2, Scene 1"
subtitle_url: "https://www.folger.edu/explore/shakespeares-works/the-tempest/read/2/1/#line-2.1.289"
description: "How I sped up Qwen4-35B-A3B for a coding agent on an M3 Max. I derive speculative verification from the causal mask, fine-tune DFlash2 to get longer prefixes right, reposition cached keys with RoPE, and measure the cost of verifying 32 rows. I test the result on Pi replays and live maintenance tasks. Code, weight deltas and reproduction instructions are included."
date: 2026-12-30
tag: "Tech"
tags:
  - "LLM"
  - "Qwen4"
  - "Apple Silicon"
  - "speculative decoding"
  - "Agent"
---

On my M3 Max, I sped up Qwen4 from **225 tok/s to 373 tok/s** on a Python refactoring task.

I use [Pi](https://pi.dev/) to write code in the terminal. This time I wanted to pull the test setup out of a function so I could reuse it elsewhere. I saved the request Pi sent to the model and ran it twice on each version of the inference engine. I reversed the order on the second run.

```data title="One Pi request, the same edit" bars="tok/s" mark="EnvDraft" note="3,827 input tokens. Each version ran twice. Time is the mean per replay. Throughput pools both runs."
Engine | Tokens | Decode | tok/s
Splash | 793 | 3.53 s | 224.77
EnvDraft | 793 | 2.13 s | 373.16
```

Both versions passed the same arguments to the edit tool and decoded the same number of tokens. I left Qwen4's weights alone. Generating the edit used to take 3.53 seconds. Now it takes 2.13.

To see where I'd saved those 1.4 seconds, I worked out how long each step took, counting one step per pass through the large model. The average had gone up from 23.68 ms to 31.25 ms.

**If each step took longer, how did the whole reply get so much faster?**

I ran [4-bit Qwen4-35B-A3B](https://huggingface.co/mlx-community/Qwen4-35B-A3B-4bit) on an M3 Max MacBook Pro with 128 GB of memory. I started with [Splash 1.9.2](https://github.com/incoai/splash/tree/9b9c018a3c98277a1c245917b24a96858ec18f5a) and called my version [EnvDraft](https://github.com/mizorewww/envdraft). Stock Splash already uses speculative decoding, so it can generate several tokens in one step.

The **350 tok/s** in the title comes from a separate experiment. I gave Pi three repository maintenance tasks and let it read files, edit code and run commands on its own. I ran each task three times.

Across all nine runs, the decode rate was 352.04 tok/s. Six runs passed my tests. If I count just the two tasks Pi got right, the rate drops to 268.92 tok/s. I'll come back to why the model wrote fastest on the one task it couldn't solve.

1. How can an autoregressive model generate several tokens at once? We'll start with the Transformer's causal mask and derive the speedup from speculative decoding.
2. What should a draft model learn? I'll use the number of tokens it gets right in a row to derive the loss I used to fine-tune DFlash2.
3. What's special about writing code? We'll break down that edit and see how much of it we knew before the model started writing.
4. How can the draft model see code it read a long time ago? I'll use attention scores to select relevant parts of the history and RoPE to move them into the recent window.
5. How many positions should the GPU verify at once? We'll measure the cost of a pass, work out when to verify 16 or 32 rows, and go back to Pi.

## 1. How Can an Autoregressive Model Generate Several Tokens in Parallel?

### 1. Why Can We Train on a Whole Sentence but Decode Only One Token at a Time?

In my [post on Muon](/en/posts/from-transformer-matrices-to-muon/), I used a three-word sentence to work through the matrix operations in a Transformer during training and inference. Let's pick up at the output layer.

Given a sequence of length $T$, a language model factors its joint probability into a product of conditional probabilities.

$$
P_\theta(x_{1:T})=\prod_{t=1}^{T}P_\theta(x_t\mid x_{<t})
$$

During training we have the entire sequence. After the embedding layer and the Transformer blocks, we have a matrix of final hidden states $H\in\mathbb R^{T\times D}$. Multiply it by the transpose of the output weight matrix.

$$
\underbrace{Z}_{T\times V}
=
\underbrace{H}_{T\times D}
\underbrace{W_{\mathrm{head}}^\top}_{D\times V}
$$

Here $D$ is the hidden dimension and $V$ is the vocabulary size. Each row of $Z$ holds $V$ scores for the token immediately following that position.

If we've already fed the answers into the model, how can we use the earlier positions to predict them? Take the causal mask for four positions.

$$
M=\begin{bmatrix}
0&-\infty&-\infty&-\infty\\
0&0&-\infty&-\infty\\
0&0&0&-\infty\\
0&0&0&0
\end{bmatrix}
$$

We add it to the attention scores.

$$
\operatorname{Attention}(Q,K,V)
=\operatorname{softmax}\left(\frac{QK^\top}{\sqrt{d_k}}+M\right)V
$$

After softmax, every entry masked with $-\infty$ has exactly zero weight. The second row can see only the first two positions. The third can see only the first three. **One forward pass already predicts the next token for several different prefix lengths at once.**

At inference time we have only the prefix $x_{1:t}$. The next entry we'd put in the input matrix, $x_{t+1}$, is precisely the token we're trying to predict. We have to compute it, append it to the sequence and repeat.

What if I filled in a few guesses first?

### 2. Putting the Guesses in the Input Matrix

Call the model that has the final say the target model $p$. Let a much cheaper draft model $q$ guess the next three tokens, $a,b,c$.

We chose $x_t$ in the previous step. Feed it and the three guesses to the target model. That gives us four input rows. Suppose we take the highest-scoring token in each output row and get $a,b,d,e$, in that order.

```sketch title="Each row predicts the next token" note="Each row sees only the filled-in tokens. Row three can check c because it has yet to see c."
<svg viewBox="0 0 704 255">
<rect class="panel" x="0" y="0" width="704" height="255" rx="12"/>
<text class="caps" x="28" y="29">Input</text><text class="mid caps" x="291" y="29">Visible prefix</text>
<text class="mid caps" x="511" y="29">Next</text>
<tex class="mid" x="50" y="63" height="16">x_t</tex>
<g class="node blue"><rect  x="141" y="46" width="71" height="32" rx="5"/><tex class="mid" x="176.5" y="62" height="16">x_t</tex></g>
<g class="node "><rect  x="216" y="46" width="71" height="32" rx="5"/></g>
<g class="node "><rect  x="291" y="46" width="71" height="32" rx="5"/></g>
<g class="node "><rect  x="366" y="46" width="71" height="32" rx="5"/></g>
<path class="edge" d="M440 62L490 62" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="494" y="46" width="34" height="32" rx="5"/><tex class="mid" x="511" y="62" height="16">a</tex></g>
<text class="b" x="551" y="62">Keep</text>
<tex class="mid" x="50" y="107" height="16">a</tex>
<g class="node blue"><rect  x="141" y="90" width="71" height="32" rx="5"/><tex class="mid" x="176.5" y="106" height="16">x_t</tex></g>
<g class="node blue"><rect  x="216" y="90" width="71" height="32" rx="5"/><tex class="mid" x="251.5" y="106" height="16">a</tex></g>
<g class="node "><rect  x="291" y="90" width="71" height="32" rx="5"/></g>
<g class="node "><rect  x="366" y="90" width="71" height="32" rx="5"/></g>
<path class="edge" d="M440 106L490 106" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="494" y="90" width="34" height="32" rx="5"/><tex class="mid" x="511" y="106" height="16">b</tex></g>
<text class="b" x="551" y="106">Keep</text>
<tex class="mid" x="50" y="151" height="16">b</tex>
<g class="node blue"><rect  x="141" y="134" width="71" height="32" rx="5"/><tex class="mid" x="176.5" y="150" height="16">x_t</tex></g>
<g class="node blue"><rect  x="216" y="134" width="71" height="32" rx="5"/><tex class="mid" x="251.5" y="150" height="16">a</tex></g>
<g class="node blue"><rect  x="291" y="134" width="71" height="32" rx="5"/><tex class="mid" x="326.5" y="150" height="16">b</tex></g>
<g class="node "><rect  x="366" y="134" width="71" height="32" rx="5"/></g>
<path class="edge" d="M440 150L490 150" marker-end="url(#arrow)"/>
<g class="node clay"><rect  x="494" y="134" width="34" height="32" rx="5"/><tex class="mid" x="511" y="150" height="16">d</tex></g>
<text class="b" x="551" y="150">Fix c</text>
<tex class="mid" x="50" y="195" height="16">c</tex>
<g class="node plain"><rect  x="141" y="178" width="71" height="32" rx="5"/><tex class="mid" x="176.5" y="194" height="16">x_t</tex></g>
<g class="node plain"><rect  x="216" y="178" width="71" height="32" rx="5"/><tex class="mid" x="251.5" y="194" height="16">a</tex></g>
<g class="node plain"><rect  x="291" y="178" width="71" height="32" rx="5"/><tex class="mid" x="326.5" y="194" height="16">b</tex></g>
<g class="node plain"><rect  x="366" y="178" width="71" height="32" rx="5"/><tex class="mid" x="401.5" y="194" height="16">c</tex></g>
<path class="edge" d="M440 194L490 194" marker-end="url(#arrow)"/>
<g class="node "><rect  x="494" y="178" width="34" height="32" rx="5"/><tex class="mid" x="511" y="194" height="16">e</tex></g>
<text class="b" x="551" y="194">Drop</text>
<text class="mid small" x="352" y="231">The last row saw c. The next token has to follow d.</text>
</svg>
<svg viewBox="0 0 340 255">
<rect class="panel" x="0" y="0" width="340" height="255" rx="12"/>
<text class="caps" x="18" y="29">Input</text><text class="mid caps" x="137" y="29">Visible prefix</text>
<text class="mid caps" x="240" y="29">Next</text>
<tex class="mid" x="34" y="63" height="16">x_t</tex>
<g class="node blue"><rect  x="69" y="46" width="30" height="32" rx="5"/><tex class="mid" x="84" y="62" height="16">x_t</tex></g>
<g class="node "><rect  x="103" y="46" width="30" height="32" rx="5"/></g>
<g class="node "><rect  x="137" y="46" width="30" height="32" rx="5"/></g>
<g class="node "><rect  x="171" y="46" width="30" height="32" rx="5"/></g>
<path class="edge" d="M204 62L219 62" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="223" y="46" width="34" height="32" rx="5"/><tex class="mid" x="240" y="62" height="16">a</tex></g>
<text class="small" x="266" y="62">Keep</text>
<tex class="mid" x="34" y="107" height="16">a</tex>
<g class="node blue"><rect  x="69" y="90" width="30" height="32" rx="5"/><tex class="mid" x="84" y="106" height="16">x_t</tex></g>
<g class="node blue"><rect  x="103" y="90" width="30" height="32" rx="5"/><tex class="mid" x="118" y="106" height="16">a</tex></g>
<g class="node "><rect  x="137" y="90" width="30" height="32" rx="5"/></g>
<g class="node "><rect  x="171" y="90" width="30" height="32" rx="5"/></g>
<path class="edge" d="M204 106L219 106" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="223" y="90" width="34" height="32" rx="5"/><tex class="mid" x="240" y="106" height="16">b</tex></g>
<text class="small" x="266" y="106">Keep</text>
<tex class="mid" x="34" y="151" height="16">b</tex>
<g class="node blue"><rect  x="69" y="134" width="30" height="32" rx="5"/><tex class="mid" x="84" y="150" height="16">x_t</tex></g>
<g class="node blue"><rect  x="103" y="134" width="30" height="32" rx="5"/><tex class="mid" x="118" y="150" height="16">a</tex></g>
<g class="node blue"><rect  x="137" y="134" width="30" height="32" rx="5"/><tex class="mid" x="152" y="150" height="16">b</tex></g>
<g class="node "><rect  x="171" y="134" width="30" height="32" rx="5"/></g>
<path class="edge" d="M204 150L219 150" marker-end="url(#arrow)"/>
<g class="node clay"><rect  x="223" y="134" width="34" height="32" rx="5"/><tex class="mid" x="240" y="150" height="16">d</tex></g>
<text class="small" x="266" y="150">Fix c</text>
<tex class="mid" x="34" y="195" height="16">c</tex>
<g class="node plain"><rect  x="69" y="178" width="30" height="32" rx="5"/><tex class="mid" x="84" y="194" height="16">x_t</tex></g>
<g class="node plain"><rect  x="103" y="178" width="30" height="32" rx="5"/><tex class="mid" x="118" y="194" height="16">a</tex></g>
<g class="node plain"><rect  x="137" y="178" width="30" height="32" rx="5"/><tex class="mid" x="152" y="194" height="16">b</tex></g>
<g class="node plain"><rect  x="171" y="178" width="30" height="32" rx="5"/><tex class="mid" x="186" y="194" height="16">c</tex></g>
<path class="edge" d="M204 194L219 194" marker-end="url(#arrow)"/>
<g class="node "><rect  x="223" y="178" width="34" height="32" rx="5"/><tex class="mid" x="240" y="194" height="16">e</tex></g>
<text class="small" x="266" y="194">Drop</text>
<text class="mid small" x="170" y="231">The last row saw c. The next token has to follow d.</text>
</svg>
```

The first two guesses match. To check $c$, we read the row whose input is $b$. That row can't see $c$ yet, so it sees exactly the prefix it would have seen had we decoded one token at a time. It picks $d$.

We keep $a,b$ and append $d$. The last row also produced $e$, but it answered a different question. What comes after $a,b,c$? Once the prefix ends in $a,b,d$, we can't use that answer.

If all three guesses match, the last row gives us one extra token. We've written four tokens in one forward pass.

This is speculative decoding[@leviathan][@chen]. We've worked through the greedy case. With random sampling, the ratio of the target and draft probabilities determines whether we accept a guess. On rejection, we sample from a corrected distribution. I use greedy decoding in all the experiments below.

### 3. How Can Doing More Multiplications Save Time?

Take an ordinary linear layer $Y=XW^\top$ in a Transformer. The weight matrix $W$ has shape $D_{\mathrm{out}}\times D_{\mathrm{in}}$.

Ordinary decoding feeds in one row at a time, so we do a matrix-vector multiplication (GEMV). Assume we store each weight in 4 bits. For now, count only the bytes we read for the weights. Ignore quantization parameters, activations and cache hits.

$$
\begin{aligned}
B_W&=\tfrac12 D_{\mathrm{in}}D_{\mathrm{out}}\ \mathrm{Bytes}\\
F&\approx 2D_{\mathrm{in}}D_{\mathrm{out}}\ \mathrm{FLOPs}
\end{aligned}
$$

Dividing the FLOP count by the bytes read gives us the arithmetic intensity $I=F/B_W$. We do about four floating-point operations per byte of weights.

Now give the layer $m$ rows of input. We do $m$ times as many multiplications and additions. Ideally we can read a shared block of weights once and use it for all $m$ rows.

```sketch title="How many rows can share a weight tile?" note="A single linear layer. Each purple block represents a weight tile fetched from memory."
<svg viewBox="0 0 704 208">
<rect class="panel" x="0" y="0" width="346" height="208" rx="12"/>
<text class="caps" x="22" y="25">GEMV</text><text class="end small" x="319" y="25">Four separate calls</text>
<g class="node blue"><rect  x="24" y="45" width="46" height="25" rx="5"/><tex class="mid" x="47" y="57.5" height="16">x_1</tex></g>
<path class="edge" d="M76 57L112 57" marker-end="url(#arrow)"/><path class="edge" d="M228 57L264 57" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="45" width="46" height="25" rx="5"/><tex class="mid" x="293" y="57.5" height="16">y_1</tex></g>
<g class="node violet"><rect  x="118" y="45" width="104" height="25" rx="5"/><tex class="mid" x="170" y="57.5" height="16">W^\top</tex></g>
<g class="node blue"><rect  x="24" y="76" width="46" height="25" rx="5"/><tex class="mid" x="47" y="88.5" height="16">x_2</tex></g>
<path class="edge" d="M76 88L112 88" marker-end="url(#arrow)"/><path class="edge" d="M228 88L264 88" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="76" width="46" height="25" rx="5"/><tex class="mid" x="293" y="88.5" height="16">y_2</tex></g>
<g class="node violet"><rect  x="118" y="76" width="104" height="25" rx="5"/><tex class="mid" x="170" y="88.5" height="16">W^\top</tex></g>
<g class="node blue"><rect  x="24" y="107" width="46" height="25" rx="5"/><tex class="mid" x="47" y="119.5" height="16">x_3</tex></g>
<path class="edge" d="M76 119L112 119" marker-end="url(#arrow)"/><path class="edge" d="M228 119L264 119" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="107" width="46" height="25" rx="5"/><tex class="mid" x="293" y="119.5" height="16">y_3</tex></g>
<g class="node violet"><rect  x="118" y="107" width="104" height="25" rx="5"/><tex class="mid" x="170" y="119.5" height="16">W^\top</tex></g>
<g class="node blue"><rect  x="24" y="138" width="46" height="25" rx="5"/><tex class="mid" x="47" y="150.5" height="16">x_4</tex></g>
<path class="edge" d="M76 150L112 150" marker-end="url(#arrow)"/><path class="edge" d="M228 150L264 150" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="138" width="46" height="25" rx="5"/><tex class="mid" x="293" y="150.5" height="16">y_4</tex></g>
<g class="node violet"><rect  x="118" y="138" width="104" height="25" rx="5"/><tex class="mid" x="170" y="150.5" height="16">W^\top</tex></g>
<text class="mid b" x="170" y="184">A weight read per call</text>
<rect class="panel" x="358" y="0" width="346" height="208" rx="12"/>
<text class="caps" x="380" y="25">GEMM</text><text class="end small" x="677" y="25">One batched call</text>
<g class="node blue"><rect  x="382" y="45" width="46" height="25" rx="5"/><tex class="mid" x="405" y="57.5" height="16">x_1</tex></g>
<path class="edge" d="M434 57L470 57" marker-end="url(#arrow)"/><path class="edge" d="M586 57L622 57" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="628" y="45" width="46" height="25" rx="5"/><tex class="mid" x="651" y="57.5" height="16">y_1</tex></g>
<g class="node blue"><rect  x="382" y="76" width="46" height="25" rx="5"/><tex class="mid" x="405" y="88.5" height="16">x_2</tex></g>
<path class="edge" d="M434 88L470 88" marker-end="url(#arrow)"/><path class="edge" d="M586 88L622 88" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="628" y="76" width="46" height="25" rx="5"/><tex class="mid" x="651" y="88.5" height="16">y_2</tex></g>
<g class="node blue"><rect  x="382" y="107" width="46" height="25" rx="5"/><tex class="mid" x="405" y="119.5" height="16">x_3</tex></g>
<path class="edge" d="M434 119L470 119" marker-end="url(#arrow)"/><path class="edge" d="M586 119L622 119" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="628" y="107" width="46" height="25" rx="5"/><tex class="mid" x="651" y="119.5" height="16">y_3</tex></g>
<g class="node blue"><rect  x="382" y="138" width="46" height="25" rx="5"/><tex class="mid" x="405" y="150.5" height="16">x_4</tex></g>
<path class="edge" d="M434 150L470 150" marker-end="url(#arrow)"/><path class="edge" d="M586 150L622 150" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="628" y="138" width="46" height="25" rx="5"/><tex class="mid" x="651" y="150.5" height="16">y_4</tex></g>
<g class="node violet"><rect  x="476" y="45" width="104" height="118" rx="5"/><tex class="mid" x="528" y="104" height="16">W^\top</tex></g>
<text class="mid b" x="528" y="184">One weight tile serves four rows</text>
</svg>
<svg viewBox="0 0 340 424">
<rect class="panel" x="0" y="0" width="340" height="208" rx="12"/>
<text class="caps" x="22" y="25">GEMV</text><text class="end small" x="319" y="25">Four separate calls</text>
<g class="node blue"><rect  x="24" y="45" width="46" height="25" rx="5"/><tex class="mid" x="47" y="57.5" height="16">x_1</tex></g>
<path class="edge" d="M76 57L112 57" marker-end="url(#arrow)"/><path class="edge" d="M228 57L264 57" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="45" width="46" height="25" rx="5"/><tex class="mid" x="293" y="57.5" height="16">y_1</tex></g>
<g class="node violet"><rect  x="118" y="45" width="104" height="25" rx="5"/><tex class="mid" x="170" y="57.5" height="16">W^\top</tex></g>
<g class="node blue"><rect  x="24" y="76" width="46" height="25" rx="5"/><tex class="mid" x="47" y="88.5" height="16">x_2</tex></g>
<path class="edge" d="M76 88L112 88" marker-end="url(#arrow)"/><path class="edge" d="M228 88L264 88" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="76" width="46" height="25" rx="5"/><tex class="mid" x="293" y="88.5" height="16">y_2</tex></g>
<g class="node violet"><rect  x="118" y="76" width="104" height="25" rx="5"/><tex class="mid" x="170" y="88.5" height="16">W^\top</tex></g>
<g class="node blue"><rect  x="24" y="107" width="46" height="25" rx="5"/><tex class="mid" x="47" y="119.5" height="16">x_3</tex></g>
<path class="edge" d="M76 119L112 119" marker-end="url(#arrow)"/><path class="edge" d="M228 119L264 119" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="107" width="46" height="25" rx="5"/><tex class="mid" x="293" y="119.5" height="16">y_3</tex></g>
<g class="node violet"><rect  x="118" y="107" width="104" height="25" rx="5"/><tex class="mid" x="170" y="119.5" height="16">W^\top</tex></g>
<g class="node blue"><rect  x="24" y="138" width="46" height="25" rx="5"/><tex class="mid" x="47" y="150.5" height="16">x_4</tex></g>
<path class="edge" d="M76 150L112 150" marker-end="url(#arrow)"/><path class="edge" d="M228 150L264 150" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="138" width="46" height="25" rx="5"/><tex class="mid" x="293" y="150.5" height="16">y_4</tex></g>
<g class="node violet"><rect  x="118" y="138" width="104" height="25" rx="5"/><tex class="mid" x="170" y="150.5" height="16">W^\top</tex></g>
<text class="mid b" x="170" y="184">A weight read per call</text>
<rect class="panel" x="0" y="216" width="340" height="208" rx="12"/>
<text class="caps" x="22" y="241">GEMM</text><text class="end small" x="319" y="241">One batched call</text>
<g class="node blue"><rect  x="24" y="261" width="46" height="25" rx="5"/><tex class="mid" x="47" y="273.5" height="16">x_1</tex></g>
<path class="edge" d="M76 273L112 273" marker-end="url(#arrow)"/><path class="edge" d="M228 273L264 273" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="261" width="46" height="25" rx="5"/><tex class="mid" x="293" y="273.5" height="16">y_1</tex></g>
<g class="node blue"><rect  x="24" y="292" width="46" height="25" rx="5"/><tex class="mid" x="47" y="304.5" height="16">x_2</tex></g>
<path class="edge" d="M76 304L112 304" marker-end="url(#arrow)"/><path class="edge" d="M228 304L264 304" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="292" width="46" height="25" rx="5"/><tex class="mid" x="293" y="304.5" height="16">y_2</tex></g>
<g class="node blue"><rect  x="24" y="323" width="46" height="25" rx="5"/><tex class="mid" x="47" y="335.5" height="16">x_3</tex></g>
<path class="edge" d="M76 335L112 335" marker-end="url(#arrow)"/><path class="edge" d="M228 335L264 335" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="323" width="46" height="25" rx="5"/><tex class="mid" x="293" y="335.5" height="16">y_3</tex></g>
<g class="node blue"><rect  x="24" y="354" width="46" height="25" rx="5"/><tex class="mid" x="47" y="366.5" height="16">x_4</tex></g>
<path class="edge" d="M76 366L112 366" marker-end="url(#arrow)"/><path class="edge" d="M228 366L264 366" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="270" y="354" width="46" height="25" rx="5"/><tex class="mid" x="293" y="366.5" height="16">y_4</tex></g>
<g class="node violet"><rect  x="118" y="261" width="104" height="118" rx="5"/><tex class="mid" x="170" y="320" height="16">W^\top</tex></g>
<text class="mid b" x="170" y="400">One weight tile serves four rows</text>
</svg>
```

$$
I(m)\approx
\frac{2mD_{\mathrm{in}}D_{\mathrm{out}}}
{\tfrac12D_{\mathrm{in}}D_{\mathrm{out}}}
=4m\ \mathrm{FLOP/Byte}
$$

Going from one row to eight raises the ideal arithmetic intensity from 4 to 32 FLOP/Byte. When memory bandwidth limits a kernel, computing a few more rows can be much cheaper than reading the weights again.

This estimate assumes the rows share the same weights. Qwen4-35B-A3B is a mixture-of-experts (MoE) model. Different tokens can pick different experts. Reading past keys and values (KV) and updating recurrent states also take time. We'll measure those costs on the M3 Max.

### 4. How Much Speedup Can We Expect?

Suppose the draft model proposes $k$ tokens and gets the first $A$ right before it misses. If we ignore end-of-sequence tokens and length limits, one verification step advances by

$$
L=1+A
$$

The extra 1 is the token the target model picks on its own. Let $T_d,T_v,T_o$ denote the time spent drafting, verifying with the target model, and handling scheduling and synchronization, respectively. For now assume these don't overlap.

$$
T_{\mathrm{cycle}}=T_d(k)+T_v(k+1)+T_o
$$

Over $N$ steps, throughput is the total number of tokens we wrote divided by the total time. Dividing both by $N$ gives a ratio of two averages.

$$
\mathrm{TPS}
=\frac{\sum_i L_i}{\sum_i T_i}
=\frac{\overline L}{\overline T}
$$

If ordinary autoregressive decoding takes $T_1$ seconds per token, the long-run speedup is

$$
\boxed{S=\frac{(1+\mathbb E[A])T_1}{\mathbb E[T_{\mathrm{cycle}}]}}
$$

In practice, drafting and verification can overlap. I use the wall-clock time for the entire decoding interval as the denominator.

That gives us three ways to improve throughput. We can get the draft model to guess more tokens correctly in a row, make drafting cheaper or get the target model to verify the same number of candidates in less time.

Let's start with the first. If we raise the draft model's accuracy from 80% to 90%, how much faster can we decode?

## 2. What Should the Draft Model Learn?

### 1. Both Drafts Get Six Right. How Many Can We Keep?

Suppose we draft seven tokens at a time. Compare two drafts with the full reference sequence, position by position. Both get six out of seven right.

```sketch title="Both drafts match six out of seven tokens" note="Green tokens survive. The target corrects the first miss in red. Later matches in gray are discarded."
<svg viewBox="0 0 704 207">
<rect class="panel" x="0" y="0" width="704" height="207" rx="12"/>
<text class="b" x="28" y="28">Miss at position 2</text><text class="end b" x="676" y="28">Advance 2 tokens</text>
<g class="node teal"><rect  x="28" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="72.2857" y="64">✓</text></g>
<g class="node clay"><rect  x="120.571" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="164.857" y="64">×</text></g>
<g class="node "><rect  x="213.143" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="257.429" y="64">✓</text></g>
<g class="node "><rect  x="305.714" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="350" y="64">✓</text></g>
<g class="node "><rect  x="398.286" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="442.571" y="64">✓</text></g>
<g class="node "><rect  x="490.857" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="535.143" y="64">✓</text></g>
<g class="node "><rect  x="583.429" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="627.714" y="64">✓</text></g>
<path class="edge" d="M28 87v4h181.143v-4"/>
<text class="b" x="28" y="118">Miss at position 7</text><text class="end b" x="676" y="118">Advance 7 tokens</text>
<g class="node teal"><rect  x="28" y="137" width="88.5714" height="34" rx="5"/><text class="mid" x="72.2857" y="154">✓</text></g>
<g class="node teal"><rect  x="120.571" y="137" width="88.5714" height="34" rx="5"/><text class="mid" x="164.857" y="154">✓</text></g>
<g class="node teal"><rect  x="213.143" y="137" width="88.5714" height="34" rx="5"/><text class="mid" x="257.429" y="154">✓</text></g>
<g class="node teal"><rect  x="305.714" y="137" width="88.5714" height="34" rx="5"/><text class="mid" x="350" y="154">✓</text></g>
<g class="node teal"><rect  x="398.286" y="137" width="88.5714" height="34" rx="5"/><text class="mid" x="442.571" y="154">✓</text></g>
<g class="node teal"><rect  x="490.857" y="137" width="88.5714" height="34" rx="5"/><text class="mid" x="535.143" y="154">✓</text></g>
<g class="node clay"><rect  x="583.429" y="137" width="88.5714" height="34" rx="5"/><text class="mid" x="627.714" y="154">×</text></g>
<path class="edge" d="M28 177v4h644v-4"/>
</svg>
<svg viewBox="0 0 340 207">
<rect class="panel" x="0" y="0" width="340" height="207" rx="12"/>
<text class="b" x="18" y="28">Miss at position 2</text><text class="end b" x="322" y="28">Advance 2 tokens</text>
<g class="node teal"><rect  x="18" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="37.7143" y="64">✓</text></g>
<g class="node clay"><rect  x="61.4286" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="81.1429" y="64">×</text></g>
<g class="node "><rect  x="104.857" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="124.571" y="64">✓</text></g>
<g class="node "><rect  x="148.286" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="168" y="64">✓</text></g>
<g class="node "><rect  x="191.714" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="211.429" y="64">✓</text></g>
<g class="node "><rect  x="235.143" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="254.857" y="64">✓</text></g>
<g class="node "><rect  x="278.571" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="298.286" y="64">✓</text></g>
<path class="edge" d="M18 87v4h82.8571v-4"/>
<text class="b" x="18" y="118">Miss at position 7</text><text class="end b" x="322" y="118">Advance 7 tokens</text>
<g class="node teal"><rect  x="18" y="137" width="39.4286" height="34" rx="5"/><text class="mid" x="37.7143" y="154">✓</text></g>
<g class="node teal"><rect  x="61.4286" y="137" width="39.4286" height="34" rx="5"/><text class="mid" x="81.1429" y="154">✓</text></g>
<g class="node teal"><rect  x="104.857" y="137" width="39.4286" height="34" rx="5"/><text class="mid" x="124.571" y="154">✓</text></g>
<g class="node teal"><rect  x="148.286" y="137" width="39.4286" height="34" rx="5"/><text class="mid" x="168" y="154">✓</text></g>
<g class="node teal"><rect  x="191.714" y="137" width="39.4286" height="34" rx="5"/><text class="mid" x="211.429" y="154">✓</text></g>
<g class="node teal"><rect  x="235.143" y="137" width="39.4286" height="34" rx="5"/><text class="mid" x="254.857" y="154">✓</text></g>
<g class="node clay"><rect  x="278.571" y="137" width="39.4286" height="34" rx="5"/><text class="mid" x="298.286" y="154">×</text></g>
<path class="edge" d="M18 177v4h300v-4"/>
</svg>
```

The first draft misses at the second position. The remaining five tokens happen to match the reference, but they follow the wrong prefix. The second draft makes its first mistake at position seven.

Counting the correction from the target model, we advance by 2 tokens in one case and 7 in the other. Both drafts have token accuracy $6/7$. One takes us 3.5 times as far.

### 2. How Many Tokens Do We Expect to Keep?

Let $E_i$ be the event that the draft and target models pick the same token at position $i$ given the correct prefix. Write the conditional probability of a match as

$$
p_i=P(E_i\mid E_1,\ldots,E_{i-1})
$$

The probability of getting at least the first $j$ tokens right is then

$$
P(A\ge j)=\prod_{i=1}^{j}p_i
$$

This follows from the chain rule of probability. We don't need to assume the positions are independent.

Here's a useful identity. Suppose we get three tokens right in a row. We count one each for “at least one,” “at least two” and “at least three.” Adding up these indicators gives us $A$.

$$
A=\sum_{j=1}^{k}\mathbf 1[A\ge j]
$$

Take expectations on both sides and add the token from the target model.

$$
\boxed{\mathbb E[L]=1+\sum_{j=1}^{k}\prod_{i=1}^{j}p_i}
$$

If we further assume the conditional match probability is the same $\alpha$ at every position, we get a geometric series.

$$
\mathbb E[L]=1+\alpha+\cdots+\alpha^k
=\frac{1-\alpha^{k+1}}{1-\alpha}
$$

When $\alpha=1$, the answer is simply $k+1$.

```sketch title="The payoff from a better draft grows with its hit rate" note="The curve evaluates the geometric sum for seven proposals plus the target token."
<svg viewBox="0 0 704 276">
<rect class="panel" x="0" y="0" width="704" height="276" rx="12"/>
<text class="caps" x="28" y="25">Tokens per step</text>
<text class="end small" x="676" y="25">7 proposals</text>
<path class="edge dash" d="M45 220H677"/><text class="small end" x="35" y="220">0</text>
<path class="edge dash" d="M45 178.75H677"/><text class="small end" x="35" y="178.75">2</text>
<path class="edge dash" d="M45 137.5H677"/><text class="small end" x="35" y="137.5">4</text>
<path class="edge dash" d="M45 96.25H677"/><text class="small end" x="35" y="96.25">6</text>
<path class="edge dash" d="M45 55H677"/><text class="small end" x="35" y="55">8</text>
<text class="mid small" x="45" y="238">50%</text>
<text class="mid small" x="171.4" y="238">60%</text>
<text class="mid small" x="297.8" y="238">70%</text>
<text class="mid small" x="424.2" y="238">80%</text>
<text class="mid small" x="550.6" y="238">90%</text>
<text class="mid small" x="677" y="238">100%</text>
<text class="mid small" x="352" y="258">Conditional hit rate per position</text>
<path fill="none" stroke="var(--teal)" stroke-width="2.4" stroke-linejoin="round" d="M45.00 178.91 L51.32 178.51 L57.64 178.10 L63.96 177.68 L70.28 177.26 L76.60 176.83 L82.92 176.39 L89.24 175.94 L95.56 175.49 L101.88 175.02 L108.20 174.55 L114.52 174.07 L120.84 173.58 L127.16 173.08 L133.48 172.57 L139.80 172.05 L146.12 171.52 L152.44 170.98 L158.76 170.43 L165.08 169.87 L171.40 169.30 L177.72 168.72 L184.04 168.13 L190.36 167.52 L196.68 166.91 L203.00 166.28 L209.32 165.64 L215.64 164.99 L221.96 164.32 L228.28 163.64 L234.60 162.95 L240.92 162.24 L247.24 161.52 L253.56 160.79 L259.88 160.04 L266.20 159.27 L272.52 158.49 L278.84 157.70 L285.16 156.89 L291.48 156.06 L297.80 155.21 L304.12 154.35 L310.44 153.47 L316.76 152.57 L323.08 151.66 L329.40 150.72 L335.72 149.77 L342.04 148.80 L348.36 147.81 L354.68 146.79 L361.00 145.76 L367.32 144.70 L373.64 143.63 L379.96 142.53 L386.28 141.41 L392.60 140.26 L398.92 139.09 L405.24 137.90 L411.56 136.69 L417.88 135.44 L424.20 134.18 L430.52 132.88 L436.84 131.56 L443.16 130.21 L449.48 128.84 L455.80 127.44 L462.12 126.00 L468.44 124.54 L474.76 123.05 L481.08 121.52 L487.40 119.97 L493.72 118.38 L500.04 116.76 L506.36 115.11 L512.68 113.42 L519.00 111.70 L525.32 109.94 L531.64 108.14 L537.96 106.31 L544.28 104.44 L550.60 102.53 L556.92 100.59 L563.24 98.60 L569.56 96.57 L575.88 94.50 L582.20 92.39 L588.52 90.23 L594.84 88.03 L601.16 85.79 L607.48 83.50 L613.80 81.16 L620.12 78.78 L626.44 76.34 L632.76 73.86 L639.08 71.32 L645.40 68.74 L651.72 66.10 L658.04 63.41 L664.36 60.66 L670.68 57.86 L677.00 55.00"/>
<path class="edge dash" d="M424.2 134.177V220"/><circle cx="424.2" cy="134.177" r="4" fill="var(--teal)"/>
<text class="end b" x="415.2" y="120.177">80% · 4.16</text>
<path class="edge dash" d="M550.6 102.534V220"/><circle cx="550.6" cy="102.534" r="4" fill="var(--teal)"/>
<text class="end b" x="541.6" y="81.5339">90% · 5.70</text>
</svg>
<svg viewBox="0 0 340 276">
<rect class="panel" x="0" y="0" width="340" height="276" rx="12"/>
<text class="caps" x="18" y="25">Tokens per step</text>
<text class="end small" x="322" y="25">7 proposals</text>
<path class="edge dash" d="M45 220H313"/><text class="small end" x="35" y="220">0</text>
<path class="edge dash" d="M45 178.75H313"/><text class="small end" x="35" y="178.75">2</text>
<path class="edge dash" d="M45 137.5H313"/><text class="small end" x="35" y="137.5">4</text>
<path class="edge dash" d="M45 96.25H313"/><text class="small end" x="35" y="96.25">6</text>
<path class="edge dash" d="M45 55H313"/><text class="small end" x="35" y="55">8</text>
<text class="mid small" x="45" y="238">50%</text>
<text class="mid small" x="98.6" y="238">60%</text>
<text class="mid small" x="152.2" y="238">70%</text>
<text class="mid small" x="205.8" y="238">80%</text>
<text class="mid small" x="259.4" y="238">90%</text>
<text class="mid small" x="313" y="238">100%</text>
<text class="mid small" x="170" y="258">Conditional hit rate per position</text>
<path fill="none" stroke="var(--teal)" stroke-width="2.4" stroke-linejoin="round" d="M45.00 178.91 L47.68 178.51 L50.36 178.10 L53.04 177.68 L55.72 177.26 L58.40 176.83 L61.08 176.39 L63.76 175.94 L66.44 175.49 L69.12 175.02 L71.80 174.55 L74.48 174.07 L77.16 173.58 L79.84 173.08 L82.52 172.57 L85.20 172.05 L87.88 171.52 L90.56 170.98 L93.24 170.43 L95.92 169.87 L98.60 169.30 L101.28 168.72 L103.96 168.13 L106.64 167.52 L109.32 166.91 L112.00 166.28 L114.68 165.64 L117.36 164.99 L120.04 164.32 L122.72 163.64 L125.40 162.95 L128.08 162.24 L130.76 161.52 L133.44 160.79 L136.12 160.04 L138.80 159.27 L141.48 158.49 L144.16 157.70 L146.84 156.89 L149.52 156.06 L152.20 155.21 L154.88 154.35 L157.56 153.47 L160.24 152.57 L162.92 151.66 L165.60 150.72 L168.28 149.77 L170.96 148.80 L173.64 147.81 L176.32 146.79 L179.00 145.76 L181.68 144.70 L184.36 143.63 L187.04 142.53 L189.72 141.41 L192.40 140.26 L195.08 139.09 L197.76 137.90 L200.44 136.69 L203.12 135.44 L205.80 134.18 L208.48 132.88 L211.16 131.56 L213.84 130.21 L216.52 128.84 L219.20 127.44 L221.88 126.00 L224.56 124.54 L227.24 123.05 L229.92 121.52 L232.60 119.97 L235.28 118.38 L237.96 116.76 L240.64 115.11 L243.32 113.42 L246.00 111.70 L248.68 109.94 L251.36 108.14 L254.04 106.31 L256.72 104.44 L259.40 102.53 L262.08 100.59 L264.76 98.60 L267.44 96.57 L270.12 94.50 L272.80 92.39 L275.48 90.23 L278.16 88.03 L280.84 85.79 L283.52 83.50 L286.20 81.16 L288.88 78.78 L291.56 76.34 L294.24 73.86 L296.92 71.32 L299.60 68.74 L302.28 66.10 L304.96 63.41 L307.64 60.66 L310.32 57.86 L313.00 55.00"/>
<path class="edge dash" d="M205.8 134.177V220"/><circle cx="205.8" cy="134.177" r="4" fill="var(--teal)"/>
<text class="end b" x="196.8" y="120.177">80% · 4.16</text>
<path class="edge dash" d="M259.4 102.534V220"/><circle cx="259.4" cy="102.534" r="4" fill="var(--teal)"/>
<text class="end b" x="250.4" y="81.5339">90% · 5.70</text>
</svg>
```

With seven candidates, raising the conditional match rate from 80% to 90% takes us from 4.16 to 5.70 tokens per step on average. At the same cost per step, throughput would go up by about 37%.

At $\alpha=0.7$, even an infinitely long draft would only give us $1/(1-0.7)\approx3.33$ tokens per step. Seven candidates already get us to 3.14.

That's why I handle writing new code and copying long stretches of code separately. When we're writing new code, another twenty-odd guesses might buy us a fraction of a token. When we're copying, we might use every one of them.

### 3. How Do DFlash and DFlash2 Make Drafting Cheaper?

Early work on speculative decoding often had a small language model write a draft for a large one to check. The small model still had to run seven times in sequence before the large one could check seven guesses.

DFlash[@dflash] reuses work the target model has already done to understand the prefix. It passes hidden states from several of the target model's layers to the draft model, along with the token we just chose and a few masked positions. The draft model predicts all those positions in one forward pass.

```sketch title="Drafting seven positions in one pass" note="An arrow marks a dependency. DFlash computes the positions inside the dashed box together."
<svg viewBox="0 0 704 231">
<rect class="panel" x="0" y="0" width="704" height="231" rx="12"/>
<text class="b" x="28" y="28">Autoregressive draft</text><text class="end small" x="676" y="28">7 passes</text>
<g class="node plain"><rect  x="28" y="48" width="79.4286" height="31" rx="5"/><tex class="mid" x="67.7143" y="63.5" height="16">y_1</tex></g>
<path class="edge" d="M108.429 64L117.429 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="119.429" y="48" width="79.4286" height="31" rx="5"/><tex class="mid" x="159.143" y="63.5" height="16">y_2</tex></g>
<path class="edge" d="M199.857 64L208.857 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="210.857" y="48" width="79.4286" height="31" rx="5"/><tex class="mid" x="250.571" y="63.5" height="16">y_3</tex></g>
<path class="edge" d="M291.286 64L300.286 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="302.286" y="48" width="79.4286" height="31" rx="5"/><tex class="mid" x="342" y="63.5" height="16">y_4</tex></g>
<path class="edge" d="M382.714 64L391.714 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="393.714" y="48" width="79.4286" height="31" rx="5"/><tex class="mid" x="433.429" y="63.5" height="16">y_5</tex></g>
<path class="edge" d="M474.143 64L483.143 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="485.143" y="48" width="79.4286" height="31" rx="5"/><tex class="mid" x="524.857" y="63.5" height="16">y_6</tex></g>
<path class="edge" d="M565.571 64L574.571 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="576.571" y="48" width="79.4286" height="31" rx="5"/><tex class="mid" x="616.286" y="63.5" height="16">y_7</tex></g>
<text class="b" x="28" y="113">DFlash</text><text class="end small" x="676" y="113">Target states + masks</text>
<rect class="window" x="23" y="135" width="651" height="54" rx="9"/>
<g class="node teal"><rect  x="29" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="71.7143" y="162" height="16">y_1</tex></g>
<g class="node teal"><rect  x="120.429" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="163.143" y="162" height="16">y_2</tex></g>
<g class="node teal"><rect  x="211.857" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="254.571" y="162" height="16">y_3</tex></g>
<g class="node teal"><rect  x="303.286" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="346" y="162" height="16">y_4</tex></g>
<g class="node teal"><rect  x="394.714" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="437.429" y="162" height="16">y_5</tex></g>
<g class="node teal"><rect  x="486.143" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="528.857" y="162" height="16">y_6</tex></g>
<g class="node teal"><rect  x="577.571" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="620.286" y="162" height="16">y_7</tex></g>
<text class="mid b" x="352" y="207">All 7 positions in one pass</text>
</svg>
<svg viewBox="0 0 340 231">
<rect class="panel" x="0" y="0" width="340" height="231" rx="12"/>
<text class="b" x="18" y="28">Autoregressive draft</text><text class="end small" x="322" y="28">7 passes</text>
<g class="node plain"><rect  x="18" y="48" width="30.2857" height="31" rx="5"/><tex class="mid" x="33.1429" y="63.5" height="16">y_1</tex></g>
<path class="edge" d="M49.2857 64L58.2857 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="60.2857" y="48" width="30.2857" height="31" rx="5"/><tex class="mid" x="75.4286" y="63.5" height="16">y_2</tex></g>
<path class="edge" d="M91.5714 64L100.571 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="102.571" y="48" width="30.2857" height="31" rx="5"/><tex class="mid" x="117.714" y="63.5" height="16">y_3</tex></g>
<path class="edge" d="M133.857 64L142.857 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="144.857" y="48" width="30.2857" height="31" rx="5"/><tex class="mid" x="160" y="63.5" height="16">y_4</tex></g>
<path class="edge" d="M176.143 64L185.143 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="187.143" y="48" width="30.2857" height="31" rx="5"/><tex class="mid" x="202.286" y="63.5" height="16">y_5</tex></g>
<path class="edge" d="M218.429 64L227.429 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="229.429" y="48" width="30.2857" height="31" rx="5"/><tex class="mid" x="244.571" y="63.5" height="16">y_6</tex></g>
<path class="edge" d="M260.714 64L269.714 64" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="271.714" y="48" width="30.2857" height="31" rx="5"/><tex class="mid" x="286.857" y="63.5" height="16">y_7</tex></g>
<text class="b" x="18" y="113">DFlash</text><text class="end small" x="322" y="113">Target states + masks</text>
<rect class="window" x="13" y="135" width="307" height="54" rx="9"/>
<g class="node teal"><rect  x="19" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="37.1429" y="162" height="16">y_1</tex></g>
<g class="node teal"><rect  x="61.2857" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="79.4286" y="162" height="16">y_2</tex></g>
<g class="node teal"><rect  x="103.571" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="121.714" y="162" height="16">y_3</tex></g>
<g class="node teal"><rect  x="145.857" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="164" y="162" height="16">y_4</tex></g>
<g class="node teal"><rect  x="188.143" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="206.286" y="162" height="16">y_5</tex></g>
<g class="node teal"><rect  x="230.429" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="248.571" y="162" height="16">y_6</tex></g>
<g class="node teal"><rect  x="272.714" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="290.857" y="162" height="16">y_7</tex></g>
<text class="mid b" x="170" y="207">All 7 positions in one pass</text>
</svg>
```

That leaves a problem. What comes second depends on whether the first token is `return` or `raise`. When we compute both positions at once, the second doesn't know which token the first will pick.

DFlash2[@dflash2] scores the possible pairs in advance. At each position $i$, it keeps the 16 highest-scoring candidates. Suppose the previous position picked $a$ and we're considering $b$ at the current one. Its conditional score is

$$
S_i(a,b)=U_i(b)+\langle A_a\odot g(h_i),B_b\rangle
$$

Here $U_i(b)$ measures how much the draft model favors $b$ at this position on its own. $A_a$ and $B_b$ are low-dimensional representations of the two tokens. The current hidden state determines $g(h_i)$. The elementwise product $\odot$ lets it weight the dimensions that matter in this context.

With 16 candidates at each of two adjacent positions, we get a $16\times16$ table of scores. We can compute all the tables in parallel. Once we know the previous token, we just look up its row.

```sketch title="The previous token changes how the next choices rank" note="A schematic with two candidates per position. The actual table has 16 rows and 16 columns."
<svg viewBox="0 0 704 201">
<rect class="panel" x="0" y="0" width="704" height="201" rx="12"/>
<text class="caps" x="28" y="27">Previous</text><text class="mid caps" x="390.5" y="27">Two possible next tokens</text>
<text class="mid mono" x="247.75" y="56">result</text>
<text class="mid mono" x="533.25" y="56">ValueError</text>
<g class="node blue"><rect  x="28" y="73" width="66" height="32" rx="5"/><text class="mid mono" x="61" y="89">return</text></g>
<g class="node teal"><rect  x="108" y="73" width="279.5" height="32" rx="5"/><text class="mid" x="247.75" y="89">Likely</text></g>
<g class="node plain"><rect  x="393.5" y="73" width="279.5" height="32" rx="5"/><text class="mid" x="533.25" y="89">·</text></g>
<g class="node blue"><rect  x="28" y="116" width="66" height="32" rx="5"/><text class="mid mono" x="61" y="132">raise</text></g>
<g class="node plain"><rect  x="108" y="116" width="279.5" height="32" rx="5"/><text class="mid" x="247.75" y="132">·</text></g>
<g class="node teal"><rect  x="393.5" y="116" width="279.5" height="32" rx="5"/><text class="mid" x="533.25" y="132">Likely</text></g>
<text class="mid small" x="352" y="176">Choose the previous token, then read its row.</text>
</svg>
<svg viewBox="0 0 340 201">
<rect class="panel" x="0" y="0" width="340" height="201" rx="12"/>
<text class="caps" x="18" y="27">Previous</text><text class="mid caps" x="208.5" y="27">Two possible next tokens</text>
<text class="mid mono" x="151.75" y="56">result</text>
<text class="mid mono" x="265.25" y="56">ValueError</text>
<g class="node blue"><rect  x="18" y="73" width="66" height="32" rx="5"/><text class="mid mono" x="51" y="89">return</text></g>
<g class="node teal"><rect  x="98" y="73" width="107.5" height="32" rx="5"/><text class="mid" x="151.75" y="89">Likely</text></g>
<g class="node plain"><rect  x="211.5" y="73" width="107.5" height="32" rx="5"/><text class="mid" x="265.25" y="89">·</text></g>
<g class="node blue"><rect  x="18" y="116" width="66" height="32" rx="5"/><text class="mid mono" x="51" y="132">raise</text></g>
<g class="node plain"><rect  x="98" y="116" width="107.5" height="32" rx="5"/><text class="mid" x="151.75" y="132">·</text></g>
<g class="node teal"><rect  x="211.5" y="116" width="107.5" height="32" rx="5"/><text class="mid" x="265.25" y="132">Likely</text></g>
<text class="mid small" x="170" y="176">Choose the previous token, then read its row.</text>
</svg>
```

Stock Splash[@splash] also arranges alternative guesses in a tree and sends them to the target model for verification in one pass. Each node can see only its ancestors. We follow the path the target model selects.

Call the candidate tree $\mathcal T$. Each candidate node $v$ contributes one token if the target model reaches it. The same argument we used for a single chain gives us

$$
\mathbb E[L]=1+\sum_{v\in\mathcal T}
P(\text{the target model reaches }v)
$$

To decide if a node is worth a row of verification, we need the probability of reaching it all the way from the root. The probability of the last transition from its parent only tells us part of that.

### 4. How I Fine-Tuned DFlash2

When we train a language model, we usually add up the cross-entropies at individual positions. We now know that an early miss affects the rest of the draft. Can we put the length of the correct prefix directly into the loss?

Start with a single path. Given the reference prefix, let $y_i$ be the correct token and abbreviate the conditional score above to $S_i(v)$. The margin between the correct token and its strongest competitor is

$$
m_i=S_i(y_i)-\max_{v\ne y_i}S_i(v)
$$

Ignoring ties, the correct token ranks first when $m_i>0$. The indicator $\mathbf 1[m_i>0]$ has zero gradient almost everywhere. I used a smooth approximation for training, with the temperature $\tau$ set to 0.75.

$$
s_i=\sigma\left(\frac{m_i}{\tau}\right)
$$

Substitute this into the tail-sum formula above. For a path of seven positions, the reward is

$$
\boxed{R_{\mathrm{prefix}}=\sum_{j=1}^{7}\prod_{i=1}^{j}s_i}
$$

During training, $s_i$ is a smooth approximation to whether the correct token wins. I haven't calibrated it against actual acceptance probabilities. The reward also approximates just one path. At inference time we still verify the entire tree.

There's an interesting consequence. Differentiate the reward with respect to the margin at position $i$.

$$
\begin{aligned}
\frac{\partial R_{\mathrm{prefix}}}{\partial m_i}
&=\sum_{j=i}^{7}\frac{\partial}{\partial m_i}
\prod_{r=1}^{j}s_r\\
&=\frac{1-s_i}{\tau}
\sum_{j=i}^{7}\prod_{r=1}^{j}s_r
\end{aligned}
$$

Why does the sum start at $i$? The first $i-1$ terms contain no factor of $s_i$. Every term from $i$ onward contains it. Substituting $\partial s_i/\partial m_i=s_i(1-s_i)/\tau$ gives us the second line.

Suppose the correct answer ties with its strongest competitor at all seven positions. Then every $s_i$ is 0.5. Scale the gradients so the magnitude at the last position is 1.

```data title="Which margin gets the largest gradient at a tie?" bars="Relative gradient" note="All seven soft wins equal 0.5. Gradients are relative to the last position."
Position | Relative gradient
1 | 127
2 | 63
3 | 31
4 | 15
5 | 7
6 | 3
7 | 1
```

The gradient at the first position is **127 times** as large as the one at the last. I didn't choose that ratio. The first position appears in all seven products. The last appears only in the smallest one.

This also shows what can go wrong if we train on this reward alone. Once the scores at the first few positions get too low, the later positions get almost no training signal.

So I kept two cross-entropy terms in the final loss. I also had to deal with one more problem. If the correct token misses the top 16, no transition score can get it back.

$$
\begin{aligned}
\mathcal L={}&0.25\mathcal L_{\mathrm{vocab}}
+0.65\mathcal L_{\mathrm{edge}}\\
&+0.10\mathcal L_{\mathrm{top16}}
-0.25R_{\mathrm{prefix}}
\end{aligned}
$$

- $\mathcal L_{\mathrm{vocab}}$ is the cross-entropy over the full vocabulary.
- $\mathcal L_{\mathrm{edge}}$ is the conditional cross-entropy over the correct token and 16 competitors, given the correct preceding token. It keeps training each position even if the draft went wrong earlier.
- $\mathcal L_{\mathrm{top16}}$ penalizes the correct token for having too little margin over the 16th competitor. That gives it some room to stay in the candidate set.
- $R_{\mathrm{prefix}}$ rewards a longer correct prefix, so we subtract it from the loss.

I've left out the weights for different prediction depths, the mask for valid positions and the average over the batch. See the [training loss](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/tuning/fit.py#L70-L194) for the implementation.

### 5. Changing the Draft Model Moves the Start of the Next Draft

Suppose the old draft model took us five tokens forward in one step. If we record that run, the next training example starts five tokens later.

What if the new model advances by only four tokens here?

```sketch title="The old trace skips the start at token 4" note="Blue marks the original starts. Filling the gaps also trains the draft to start at position 4."
<svg viewBox="0 0 704 245">
<rect class="panel" x="0" y="0" width="704" height="245" rx="12"/>
<text class="b" x="28" y="26">Recorded starts</text>
<text class="end small" x="676" y="26">Advance 5 tokens</text>
<path class="edge" d="M45 66v-14H659v14" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="28" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="45" y="86">0</text></g>
<g class="node "><rect  x="150.8" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="167.8" y="86">1</text></g>
<g class="node "><rect  x="273.6" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="290.6" y="86">2</text></g>
<g class="node "><rect  x="396.4" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="413.4" y="86">3</text></g>
<g class="node "><rect  x="519.2" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="536.2" y="86">4</text></g>
<g class="node blue"><rect  x="642" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="659" y="86">5</text></g>
<text class="b" x="28" y="127">Expanded starts</text>
<text class="end small" x="676" y="127">Advance 4 tokens</text>
<path class="edge" d="M45 167v-14H536.2v14" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="28" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="45" y="187">0</text></g>
<g class="node violet"><rect  x="150.8" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="167.8" y="187">1</text></g>
<g class="node violet"><rect  x="273.6" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="290.6" y="187">2</text></g>
<g class="node violet"><rect  x="396.4" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="413.4" y="187">3</text></g>
<g class="node teal"><rect  x="519.2" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="536.2" y="187">4</text></g>
<g class="node blue"><rect  x="642" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="659" y="187">5</text></g>
<text class="mid b" x="352" y="219">9,833 recorded + 33,264 additional starts</text>
</svg>
<svg viewBox="0 0 340 245">
<rect class="panel" x="0" y="0" width="340" height="245" rx="12"/>
<text class="b" x="18" y="26">Recorded starts</text>
<text class="end small" x="322" y="26">Advance 5 tokens</text>
<path class="edge" d="M35 66v-14H305v14" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="18" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="35" y="86">0</text></g>
<g class="node "><rect  x="72" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="89" y="86">1</text></g>
<g class="node "><rect  x="126" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="143" y="86">2</text></g>
<g class="node "><rect  x="180" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="197" y="86">3</text></g>
<g class="node "><rect  x="234" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="251" y="86">4</text></g>
<g class="node blue"><rect  x="288" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="305" y="86">5</text></g>
<text class="b" x="18" y="127">Expanded starts</text>
<text class="end small" x="322" y="127">Advance 4 tokens</text>
<path class="edge" d="M35 167v-14H251v14" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="18" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="35" y="187">0</text></g>
<g class="node violet"><rect  x="72" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="89" y="187">1</text></g>
<g class="node violet"><rect  x="126" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="143" y="187">2</text></g>
<g class="node violet"><rect  x="180" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="197" y="187">3</text></g>
<g class="node teal"><rect  x="234" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="251" y="187">4</text></g>
<g class="node blue"><rect  x="288" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="305" y="187">5</text></g>
<text class="mid b" x="170" y="219">9,833 recorded + 33,264 additional starts</text>
</svg>
```

I added the positions between successive verification steps. At each one, I recomputed the draft using the KV history committed before that position, the current token and seven masks. The future reference tokens enter only into the loss.

I added 33,264 starting positions to the original 9,833. For this round I continued training from an earlier fine-tuned checkpoint on all 43,097 positions.

I applied rank-64 updates to selected matrices in the five-layer draft network and adjusted some normalization and convolution parameters. That came to about 12.23 million trainable parameters. I kept the target model frozen.

To see whether this helped, I switched off history lookup and tool-call candidates and fixed verification at eight rows per step. I took 26 replies involving the Python standard library modules `string` and `filecmp`, both held out of this round of training. Each new draft started wherever the previous step actually ended.

```data title="Covering the same 10,548 tokens" bars="Steps" mark="v19" note="26 held-out completions with lookup disabled and at most eight tokens per step."
Draft | Steps | Tokens / step
DFlash2 | 2444 | 4.32
v5 | 2257 | 4.67
v16 | 2207 | 4.78
v19 | 2154 | 4.90
```

Both runs covered the same 10,548 tokens. The fine-tuned draft took 11.87% fewer verification steps. This replay didn't run the target model, and I didn't time it. The last round of training also did worse on my original, very small development set.

The table tells us how many steps it took to cover these held-out replies. A drop of 11.87% in the step count doesn't translate directly into a speedup.

By then I had another question. Here I was training a small model to guess seven tokens at a time. When I ask Pi to edit a file, I often know hundreds of tokens in advance. Why make the model guess them?

## 3. Sometimes the File Already Contains the Draft

### 1. Why Did It Take 793 Tokens to Add Six Lines?

Back to `rollout.py` from the opening example. The original `run()` set up the test environment and ran the tests. I wanted to pull the setup into a separate `fixture()` so two different ways of running the tests could share the same inputs and checks.

The code grew from 29 lines to 35. Two of the six new lines were blank. Where did all 793 tokens go?

Pi's `edit` tool asks the model to supply both versions of the code. It locates `oldText` in the file and replaces it with `newText`. I counted tokens using the boundaries in Qwen4's actual output.

```sketch title="Why six new lines take 793 tokens" note="Widths above count tokens. The remaining 55 include the tool name, path and formatting. Each mark below is one line."
<svg viewBox="0 0 704 224">
<rect class="panel" x="0" y="0" width="704" height="224" rx="12"/>
<text class="caps" x="28" y="27">One edit call</text><text class="end b" x="676" y="27">793 tokens</text>
<rect fill="var(--blue)" opacity="1" x="28" y="50" width="276.648" height="27" rx="3"/>
<text class="mid mono" x="167.324" y="95">oldText  341</text>
<rect fill="var(--teal)" opacity="1" x="306.648" y="50" width="322.409" height="27" rx="3"/>
<text class="mid mono" x="468.852" y="95">newText  397</text>
<rect fill="var(--orange)" opacity="1" x="631.057" y="50" width="42.9433" height="27" rx="3"/>
<text class="end mono" x="676" y="95">Rest  55</text>
<text class="b" x="28" y="135">35 lines in newText</text><text class="end small" x="676" y="135">29 reused + 6 new</text>
<rect fill="var(--blue)" opacity="1" x="28" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="46.5143" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="65.0286" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="83.5429" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="102.057" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="120.571" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="139.086" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="157.6" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="176.114" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="194.629" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="213.143" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="231.657" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="250.171" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="268.686" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="287.2" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="305.714" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="324.229" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="342.743" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="361.257" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="379.771" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="398.286" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="416.8" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="435.314" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="453.829" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="472.343" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="490.857" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="509.371" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="527.886" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="546.4" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="564.914" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="583.429" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="601.943" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="620.457" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="638.971" y="156" width="16.5143" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="657.486" y="156" width="16.5143" height="25" rx="2"/>
<text class="mid small" x="352" y="202">Grouped by origin. Two of the six additions are blank.</text>
</svg>
<svg viewBox="0 0 340 224">
<rect class="panel" x="0" y="0" width="340" height="224" rx="12"/>
<text class="caps" x="18" y="27">One edit call</text><text class="end b" x="322" y="27">793 tokens</text>
<rect fill="var(--blue)" opacity="1" x="18" y="50" width="128.724" height="27" rx="3"/>
<text class="mid mono" x="83.3619" y="95">oldText  341</text>
<rect fill="var(--teal)" opacity="1" x="148.724" y="50" width="150.192" height="27" rx="3"/>
<text class="mid mono" x="224.82" y="95">newText  397</text>
<rect fill="var(--orange)" opacity="1" x="300.916" y="50" width="19.0845" height="27" rx="3"/>
<text class="end mono" x="322" y="95">55</text>
<text class="b" x="18" y="135">35 lines in newText</text><text class="end small" x="322" y="135">29 reused + 6 new</text>
<rect fill="var(--blue)" opacity="1" x="18" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="26.6857" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="35.3714" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="44.0571" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="52.7429" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="61.4286" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="70.1143" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="78.8" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="87.4857" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="96.1714" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="104.857" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="113.543" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="122.229" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="130.914" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="139.6" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="148.286" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="156.971" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="165.657" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="174.343" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="183.029" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="191.714" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="200.4" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="209.086" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="217.771" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="226.457" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="235.143" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="243.829" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="252.514" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--blue)" opacity="1" x="261.2" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="269.886" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="278.571" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="287.257" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="295.943" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="304.629" y="156" width="6.68571" height="25" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="313.314" y="156" width="6.68571" height="25" rx="2"/>
<text class="mid small" x="170" y="202">Grouped by origin. Two of the six additions are blank.</text>
</svg>
```

The old code took 341 tokens and the new code took another 397. This refactoring happened to keep all 29 original lines. Qwen had just read those lines. Then it wrote them out twice.

When I [distilled word frequencies for Rime](/en/posts/rime-llm-word-frequency/), I merged shared prefixes from many dictionary entries into a tree to save repeated computation. Here we can turn the idea around. Take a short stretch of tokens we just generated and find where it last appeared in the context. Can we use what followed it as the draft?

### 2. From Grammatical Error Correction to Prompt Lookup Decoding

Sun et al. used this idea for English grammar correction back in 2021[@gec]. A sentence might contain only one or two errors. Use the original sentence as the draft and have the model check it from the beginning. Once it fixes a word and the output lines up with the original again, it can go back to copying.

Prompt Lookup Decoding[@lookup] later applied the idea to general-purpose language models. Take the last $n$ tokens of the current sequence and look for an earlier position $j$ such that

$$
x_{j-n+1:j}=x_{t-n+1:t}
$$

We can use the tokens $x_{j+1:j+k}$ we've already seen after the match as the draft.

Stock Splash already does this. When it finds a long stretch it can copy with enough confidence, it can skip DFlash2 altogether.

Those 341 tokens ought to be easy to find, then. I ran the same request again and saved the full sequence of token IDs. I searched the 3,827 input tokens Qwen had just read for the contents of `oldText`. The longest contiguous match was **18 tokens**.

### 3. The Same Python Code Looks Different Inside JSON

The code in the file might look like this.

```python
def run():
    return "test"
```

Now put the same code in the tool arguments as a JSON string.

```json
"def run():\n    return \"test\""
```

Each line break becomes `\n`, and each double quote needs a backslash in front of it. The tokenizer works directly on the string. The same code now gives us two different sequences of tokens.

I escaped the original function on the CPU, tokenized it again and repeated the search. **All 341 tokens matched in a row.**

```sketch title="Longest contiguous match for the same oldText" note="The snippet illustrates escaping. Bars measure the whole function from the recorded request."
<svg viewBox="0 0 704 226">
<rect class="panel" x="0" y="0" width="704" height="226" rx="12"/>
<text class="b" x="28" y="26">Raw file</text>
<text class="end mono" x="676" y="26">18 / 341</text>
<text class="mono" x="28" y="57">def run():  ↵      return "test"</text>
<rect fill="var(--line)" opacity="1" x="28" y="78" width="648" height="15" rx="3"/><rect fill="var(--violet)" opacity="1" x="28" y="78" width="34.2053" height="15" rx="3"/>
<text class="b" x="28" y="127">Escaped for JSON</text>
<text class="end mono" x="676" y="127">341 / 341</text>
<text class="mono" x="28" y="158">def run():\n    return \"test\"</text>
<rect fill="var(--line)" opacity="1" x="28" y="179" width="648" height="15" rx="3"/><rect fill="var(--teal)" opacity="1" x="28" y="179" width="648" height="15" rx="3"/>
</svg>
<svg viewBox="0 0 340 226">
<rect class="panel" x="0" y="0" width="340" height="226" rx="12"/>
<text class="b" x="18" y="26">Raw file</text>
<text class="end mono" x="322" y="26">18 / 341</text>
<text class="mono" x="18" y="57">def run():  ↵      return "test"</text>
<rect fill="var(--line)" opacity="1" x="18" y="78" width="304" height="15" rx="3"/><rect fill="var(--violet)" opacity="1" x="18" y="78" width="16.0469" height="15" rx="3"/>
<text class="b" x="18" y="127">Escaped for JSON</text>
<text class="end mono" x="322" y="127">341 / 341</text>
<text class="mono" x="18" y="158">def run():\n    return \"test\"</text>
<rect fill="var(--line)" opacity="1" x="18" y="179" width="304" height="15" rx="3"/><rect fill="var(--teal)" opacity="1" x="18" y="179" width="304" height="15" rx="3"/>
</svg>
```

In a live run, of course, the CPU doesn't know which function Qwen wants to edit. I split the files Pi just read at function and class boundaries. I rank the snippets by the filename, the identifiers in the question and the feedback from the tools. Then I take the top two and assemble the corresponding tool arguments ahead of time.

The inference engine keeps these candidates in its own index. They add no tokens to the prompt. Once Qwen starts writing, I match the end of its output against the candidates and hand it the continuation to verify.

```sketch title="What the CPU can prepare before decoding" note="The CPU prepares continuations. Only candidates that line up with the generated suffix reach the verifier."
<svg viewBox="0 0 704 222">
<rect class="panel" x="0" y="0" width="704" height="222" rx="12"/>
<text class="caps" x="28" y="27">CPU · split, escape and tokenize</text><text class="caps" x="464" y="27">During generation</text>
<g class="node plain"><rect  x="28" y="78" width="106" height="56" rx="5"/><text class="mid" x="81" y="106">File</text></g>
<path class="edge" d="M139 106H157V66H174" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="180" y="50" width="100" height="32" rx="5"/><text class="mid" x="230" y="66">Function A</text></g>
<path class="edge" d="M285 66L307 66" marker-end="url(#arrow)"/><g class="node orange"><rect  x="312" y="50" width="110" height="32" rx="5"/><text class="mid mono" x="367" y="66">oldText A</text></g>
<path class="edge dash" d="M427 66H452V105H480" marker-end="url(#arrow)"/>
<path class="edge" d="M139 106H157V154H174" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="180" y="138" width="100" height="32" rx="5"/><text class="mid" x="230" y="154">Function B</text></g>
<path class="edge" d="M285 154L307 154" marker-end="url(#arrow)"/><g class="node orange"><rect  x="312" y="138" width="110" height="32" rx="5"/><text class="mid mono" x="367" y="154">oldText B</text></g>
<path class="edge dash" d="M427 154H452V105H480" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="486" y="41" width="166" height="32" rx="5"/><text class="mid" x="569" y="57">Output suffix</text></g>
<g class="node violet"><rect  x="486" y="93" width="166" height="32" rx="5"/><text class="mid" x="569" y="109">Match and extend</text></g><path class="edge" d="M569 77L569 89" marker-end="url(#arrow)"/>
<path class="edge" d="M569 129L569 151" marker-end="url(#arrow)"/><g class="node teal"><rect  x="486" y="157" width="166" height="36" rx="5"/><text class="mid" x="569" y="175">Qwen verifies</text></g>
<text class="small" x="28" y="189">Both candidates stay in the index, outside the prompt.</text>
</svg>
<svg viewBox="0 0 340 300">
<rect class="panel" x="0" y="0" width="340" height="300" rx="12"/>
<text class="caps" x="18" y="25">CPU · prepare</text><text class="end small" x="322" y="25">No prompt tokens</text>
<g class="node plain"><rect  x="18" y="45" width="125" height="30" rx="5"/><text class="mid" x="80.5" y="60">Function A</text></g><g class="node plain"><rect  x="18" y="85" width="125" height="30" rx="5"/><text class="mid" x="80.5" y="100">Function B</text></g>
<path class="edge" d="M146 60L181 60" marker-end="url(#arrow)"/><path class="edge" d="M146 100L181 100" marker-end="url(#arrow)"/>
<g class="node orange"><rect  x="186" y="45" width="136" height="30" rx="5"/><text class="mid mono" x="254" y="60">oldText A</text></g><g class="node orange"><rect  x="186" y="85" width="136" height="30" rx="5"/><text class="mid mono" x="254" y="100">oldText B</text></g>
<text class="caps" x="18" y="151">At decode time</text>
<path class="edge dash" d="M323 60H330V160H254V178" marker-end="url(#arrow)"/><path class="edge dash" d="M323 100H330"/><g class="node blue"><rect  x="18" y="182" width="125" height="36" rx="5"/><text class="mid" x="80.5" y="200">Output suffix</text></g>
<path class="edge" d="M147 200L181 200" marker-end="url(#arrow)"/><g class="node violet"><rect  x="186" y="182" width="136" height="36" rx="5"/><text class="mid" x="254" y="200">Match and extend</text></g>
<path class="edge" d="M254 222L254 241" marker-end="url(#arrow)"/><g class="node teal"><rect  x="186" y="246" width="136" height="34" rx="5"/><text class="mid" x="254" y="263">Qwen verifies</text></g>
<text class="end small" x="143" y="263">Proposals only</text><path class="edge" d="M148 263L181 263" marker-end="url(#arrow)"/>
</svg>
```

In the trace for that refactoring, one candidate I'd prepared in advance matched the beginning of the output for its entire length of 384 tokens. Counting the first token from prefill, the first 37 tokens opened the tool call and specified the path. The next 341 supplied the old code. The last 6 moved on to the next field. The candidate ended exactly here.

```text
", "newText": "
```

Qwen still decides what to call the new function and where to move the old code. By the time it starts writing the docstring in `newText`, there's little left to copy. DFlash2 takes over again.

What if Splash finds one continuation in the prompt and my index finds another? I trained a decision tree on earlier verification runs. It looks at how far back each match goes, how much text is left, whether the sources agree on the first few tokens and how well they've done recently. I can even score a candidate I didn't choose. Once Qwen finishes the step, I compare that candidate with the first few tokens Qwen actually wrote.

When two sources agree on all seven initial tokens, this comparison can't tell them apart. I still want to draft beyond those seven. For tool calls I use the kind of tool and the length of the match to break the tie.

Of the 68 steps in that run, 28 used candidates I'd prepared this way. Several methods can guess the same stretch of code, so counting how often each one wins doesn't tell us how many steps it saves. Other people have also been building escaped candidates for tool arguments. There's a [related discussion in Splash](https://github.com/incoai/splash/pull/1258).

## 4. How Can the Draft Model See Code It Read Earlier?

### 1. What Should We Keep in the Window?

There's another case we haven't covered. The model reads a function definition, makes several tool calls and then needs to call that function from another file. It's seen the function name, the arguments and their order. But a call looks different enough from a definition that we can rarely copy the whole thing.

The version of DFlash2 I used can attend directly to 2,048 positions. Once the context grows to 16K, earlier code can still influence the draft through the target model's hidden states. Most of the KV history the draft model reads directly, though, comes from the recent window.

Extending that window to 16K would mean reading more history. I had a different question. We reserve one slot for the current token, or anchor. Why should the last 2,047 tokens always get the remaining 2,047 slots?

Qwen4 already scores the relevance of earlier tokens when it computes sparse attention. I use the scores from the last node we kept in the previous verification step to select history for the next draft. I group tokens into blocks of four, pick 383 older blocks and put them back in their original order. I keep the most recent 515 positions together.

```sketch title="Bringing earlier code back into the draft window" note="Top, selection in the original order. Bottom, the actual token budget. One additional slot holds the anchor."
<svg viewBox="0 0 704 263">
<rect class="panel" x="0" y="0" width="704" height="263" rx="12"/>
<text class="b" x="28" y="28">Select older blocks in order</text><text class="end small" x="676" y="28">Recent</text>
<rect fill="var(--violet)" opacity="1" x="28" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M48.6 82L63 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="28" y="131" width="69" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="71.2" y="50" width="40.2" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="114.4" y="50" width="40.2" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="157.6" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M178.2 82L135 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="100" y="131" width="69" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="200.8" y="50" width="40.2" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="244" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M264.6 82L207 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="172" y="131" width="69" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="287.2" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M307.8 82L279 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="244" y="131" width="69" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="330.4" y="50" width="40.2" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="373.6" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M394.2 82L351 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="316" y="131" width="69" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="416.8" y="50" width="40.2" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="460" y="50" width="40.2" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="503.2" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M523.8 82L423 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="388" y="131" width="69" height="26" rx="3"/>
<rect fill="var(--teal)" opacity="1" x="546.4" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M567 82L495 124" marker-end="url(#arrow)"/>
<rect fill="var(--teal)" opacity="1" x="460" y="131" width="69" height="26" rx="3"/>
<rect fill="var(--teal)" opacity="1" x="589.6" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M610.2 82L567 124" marker-end="url(#arrow)"/>
<rect fill="var(--teal)" opacity="1" x="532" y="131" width="69" height="26" rx="3"/>
<rect fill="var(--teal)" opacity="1" x="632.8" y="50" width="40.2" height="26" rx="3"/>
<path class="edge" d="M653.4 82L639 124" marker-end="url(#arrow)"/>
<rect fill="var(--teal)" opacity="1" x="604" y="131" width="69" height="26" rx="3"/>
<text class="caps" x="28" y="181">Draft history budget</text><text class="end mono" x="676" y="181">2,047</text>
<g class="node violet"><rect  x="28" y="202" width="481.971" height="36" rx="5"/><text class="mid mono" x="268.986" y="220">383 × 4 = 1,532</text></g><g class="node teal"><rect  x="512.971" y="202" width="163.029" height="36" rx="5"/><text class="mid mono" x="594.486" y="220">515</text></g>
</svg>
<svg viewBox="0 0 340 263">
<rect class="panel" x="0" y="0" width="340" height="263" rx="12"/>
<text class="b" x="18" y="28">Select older blocks in order</text><text class="end small" x="322" y="28">Recent</text>
<rect fill="var(--violet)" opacity="1" x="18" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M27.1333 82L33.8889 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="18" y="131" width="30.7778" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="38.2667" y="50" width="17.2667" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="58.5333" y="50" width="17.2667" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="78.8" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M87.9333 82L67.6667 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="51.7778" y="131" width="30.7778" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="99.0667" y="50" width="17.2667" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="119.333" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M128.467 82L101.444 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="85.5556" y="131" width="30.7778" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="139.6" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M148.733 82L135.222 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="119.333" y="131" width="30.7778" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="159.867" y="50" width="17.2667" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="180.133" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M189.267 82L169 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="153.111" y="131" width="30.7778" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="200.4" y="50" width="17.2667" height="26" rx="3"/>
<rect fill="var(--line)" opacity="1" x="220.667" y="50" width="17.2667" height="26" rx="3"/>
<rect fill="var(--violet)" opacity="1" x="240.933" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M250.067 82L202.778 124" marker-end="url(#arrow)"/>
<rect fill="var(--violet)" opacity="1" x="186.889" y="131" width="30.7778" height="26" rx="3"/>
<rect fill="var(--teal)" opacity="1" x="261.2" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M270.333 82L236.556 124" marker-end="url(#arrow)"/>
<rect fill="var(--teal)" opacity="1" x="220.667" y="131" width="30.7778" height="26" rx="3"/>
<rect fill="var(--teal)" opacity="1" x="281.467" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M290.6 82L270.333 124" marker-end="url(#arrow)"/>
<rect fill="var(--teal)" opacity="1" x="254.444" y="131" width="30.7778" height="26" rx="3"/>
<rect fill="var(--teal)" opacity="1" x="301.733" y="50" width="17.2667" height="26" rx="3"/>
<path class="edge" d="M310.867 82L304.111 124" marker-end="url(#arrow)"/>
<rect fill="var(--teal)" opacity="1" x="288.222" y="131" width="30.7778" height="26" rx="3"/>
<text class="caps" x="18" y="181">Draft history budget</text><text class="end mono" x="322" y="181">2,047</text>
<g class="node violet"><rect  x="18" y="202" width="224.517" height="36" rx="5"/><text class="mid mono" x="130.259" y="220">383 × 4 = 1,532</text></g><g class="node teal"><rect  x="245.517" y="202" width="76.4827" height="36" rx="5"/><text class="mid mono" x="283.759" y="220">515</text></g>
</svg>
```

$$
383\times4+515=2047
$$

The first time I tried this, I got the opposite of what I expected.

At the same 1,198 starting positions, we kept 4,892 tokens from the fine-tuned DFlash2 with the recent window. Switching to retrieved history brought that down to 4,406, a drop of 9.93%.

It turns out the position where I store a token in the cache and the position the model thinks it occupies are two different things.

### 2. Moving a Cached Key with the RoPE Rotation Matrix

Let's review rotary position embeddings (RoPE)[@rope]. In a two-dimensional subspace the rotation matrix is

$$
R_\theta=\begin{bmatrix}
\cos\theta&-\sin\theta\\
\sin\theta&\cos\theta
\end{bmatrix}
$$

Pick one frequency $\omega$. Rotate the query at position $m$ and the key at position $n$.

$$
\tilde q_m=R_{m\omega}q_m,\qquad
\tilde k_n=R_{n\omega}k_n
$$

When we compute attention, their dot product is

$$
\begin{aligned}
\tilde q_m^\top\tilde k_n
&=q_m^\top R_{m\omega}^\top R_{n\omega}k_n\\
&=q_m^\top R_{(n-m)\omega}k_n
\end{aligned}
$$

That's how the relative distance $n-m$ enters the attention score.

Now move a key from its old position $n$ to position $n'$ in a temporary window. If we simply copy it, the stored vector is still $R_{n\omega}k_n$. Its memory address has changed. Its angle relative to the query hasn't.

Can we fix that without running the original text through the network again?

We want $R_{n'\omega}k_n$. Insert an identity matrix and use the fact that the inverse of a rotation is a rotation in the opposite direction.

$$
\begin{aligned}
\tilde k_{n'}&=R_{n'\omega}R_{n\omega}^{-1}
               R_{n\omega}k_n\\
&=R_{(n'-n)\omega}\tilde k_n
\end{aligned}
$$

We only need to **rotate the cached key once more, using just the difference in position**. The value never went through this rotation, so we can copy it as is.

```sketch title="How far should a cached key rotate?" note="One pair of rotary dimensions. Purple marks the old position, green the new one."
<svg viewBox="0 0 704 240">
<rect class="panel" x="0" y="0" width="704" height="240" rx="12"/>
<circle cx="182" cy="120" r="75" stroke="var(--edge)" stroke-dasharray="3 4" fill="none"/>
<path class="edge" d="M84 120h196M182 30v110m0 29v41"/>
<path fill="none" stroke="var(--violet)" stroke-width="2.4" stroke-linejoin="round" d="M182 120l70 -27"/><circle cx="252" cy="93" r="4" fill="var(--violet)"/>
<tex class="violet" x="261" y="83" height="16">\tilde k_n</tex>
<path fill="none" stroke="var(--teal)" stroke-width="2.4" stroke-linejoin="round" d="M182 120l-31 -68"/><circle cx="151" cy="52" r="4" fill="var(--teal)"/>
<tex class="end teal" x="139" y="42" height="16">\tilde k_{n'}</tex>
<path class="edge" d="M221 101a43 43 0 0 0 -52 -22" marker-end="url(#arrow)"/><circle cx="182" cy="120" r="3" fill="var(--edge)"/>
<tex class="mid" x="182" y="154" height="16">(n'-n)\omega</tex>
<g class="node violet"><rect  x="341" y="57" width="56" height="36" rx="5"/><text class="mid" x="369" y="75">Key</text></g><g class="node teal"><rect  x="613" y="57" width="63" height="36" rx="5"/><text class="mid" x="644.5" y="75">Key</text></g>
<path class="edge" d="M401 80L607 80" marker-end="url(#arrow)"/>
<text class="mid small" x="508.5" y="66">Rotate by the offset</text>
<g class="node violet"><rect  x="341" y="106" width="56" height="36" rx="5"/><text class="mid" x="369" y="124">Value</text></g><g class="node teal"><rect  x="613" y="106" width="63" height="36" rx="5"/><text class="mid" x="644.5" y="124">Value</text></g>
<path class="edge" d="M401 129L607 129" marker-end="url(#arrow)"/>
<text class="mid small" x="508.5" y="115">Copy unchanged</text>
<text class="mid small" x="508.5" y="189">Only the temporary draft window changes.</text>
</svg>
<svg viewBox="0 0 340 320">
<rect class="panel" x="0" y="0" width="340" height="320" rx="12"/>
<circle cx="170" cy="113" r="75" stroke="var(--edge)" stroke-dasharray="3 4" fill="none"/>
<path class="edge" d="M72 113h196M170 23v110m0 29v41"/>
<path fill="none" stroke="var(--violet)" stroke-width="2.4" stroke-linejoin="round" d="M170 113l70 -27"/><circle cx="240" cy="86" r="4" fill="var(--violet)"/>
<tex class="violet" x="249" y="76" height="16">\tilde k_n</tex>
<path fill="none" stroke="var(--teal)" stroke-width="2.4" stroke-linejoin="round" d="M170 113l-31 -68"/><circle cx="139" cy="45" r="4" fill="var(--teal)"/>
<tex class="end teal" x="127" y="35" height="16">\tilde k_{n'}</tex>
<path class="edge" d="M209 94a43 43 0 0 0 -52 -22" marker-end="url(#arrow)"/><circle cx="170" cy="113" r="3" fill="var(--edge)"/>
<tex class="mid" x="170" y="147" height="16">(n'-n)\omega</tex>
<g class="node violet"><rect  x="18" y="212" width="56" height="36" rx="5"/><text class="mid" x="46" y="230">Key</text></g><g class="node teal"><rect  x="259" y="212" width="63" height="36" rx="5"/><text class="mid" x="290.5" y="230">Key</text></g>
<path class="edge" d="M78 235L253 235" marker-end="url(#arrow)"/>
<text class="mid small" x="170" y="221">Rotate by the offset</text>
<g class="node violet"><rect  x="18" y="261" width="56" height="36" rx="5"/><text class="mid" x="46" y="279">Value</text></g><g class="node teal"><rect  x="259" y="261" width="63" height="36" rx="5"/><text class="mid" x="290.5" y="279">Value</text></g>
<path class="edge" d="M78 284L253 284" marker-end="url(#arrow)"/>
<text class="mid small" x="170" y="270">Copy unchanged</text>
</svg>
```

I implemented this in Metal. For each frequency, I compute the angle corresponding to the position difference and write the result only to the draft model's temporary window. The original archive and the target model's KV cache stay intact. This changes the position encoded by the rotation while preserving the context that went into the key.

### 3. Measuring Which Blocks We Pick and Where We Put Them

I held the selected blocks fixed and ran the same test with their original positions and their new ones. I also picked the same number of blocks at random and repositioned those.

```data title="Same history, different positions" bars="Kept" mark="Retrieved + shift" note="1,198 identical starting points with v19. Changes are relative to the recent window."
History | Kept | Change
Recent | 4892 | —
Retrieved, unshifted | 4406 | −9.93%
Retrieved + shift | 5071 | +3.66%
Random + shift | 4854 | −0.78%
```

I was most interested in the middle two rows. Every four-token block was identical between them. Changing only the positions of the keys took the number of tokens we kept from 4,406 to 5,071. Repositioning random blocks brought it back down to 4,854.

In the live system, I set aside 80 MiB to archive up to 16,384 committed positions in the draft model's KV cache. During continuous decoding I can append new entries as I go and select blocks again every 128 committed tokens.

After a rollback, a request switch or a gap in the history, I have to check which entries I can reuse. On a cold start, it also takes time to build up a full 16K archive.

The 3.66% gain in the table measures how many more tokens we kept in a replay with fixed starting positions. Retrieval, sorting and rotation all take time. To find the change in tok/s, we have to measure it separately.

## 5. How Many Tokens Should We Verify at Once?

### 1. If We Have 256 Candidates Ready, How Many Passes Do We Need?

We now have a fine-tuned DFlash2 for writing new code. For long copies we can take candidates straight from the history or the extra index. The useful thing about copying is that once we've found the starting position, taking 31 tokens costs little more than taking 7.

Suppose we can predict a stretch of 384 tokens perfectly. At 8 rows per pass, verification takes 48 steps. At 16 rows it takes 24. At 32 rows it takes just 12.

In the single-request configuration I used, stock Splash could process at most 16 rows at a time. [Upstream PR #1186](https://github.com/incoai/splash/pull/1186) does something quite natural. Once the model settles into copying from the context, it remembers where it left off and plans a longer stretch to copy, up to 256 positions ahead.

I built [that version](https://github.com/incoai/splash/commit/271d19ef1e5c2fced676f05142a46225fcd92b95) separately and wrote seven tasks. Some involved copying files, some renaming variables and some writing functions from scratch. I ran three rounds with the feature switched on and off in the same binary.

With Burst on, the target model accepted 5,051 of the 5,129 candidates Burst proposed. That's a 98.5% acceptance rate.

How many steps did the two configurations take?

| Same binary | Verification steps | Decode speed |
|---|---:|---:|
| Burst off | 619 | 503.84 tok/s |
| Burst on | 617 | 496.76 tok/s |

Burst was faster in only one of the three rounds. The existing lookup already got much of that text right. More importantly, **how far ahead we plan a draft and how many rows the GPU verifies in one pass are separate decisions.** This version still verified at most 16 rows per pass.

### 2. Extending Metal Verification to 32 Rows

Some Qwen4 layers maintain a recurrent state as the sequence grows. With ordinary attention, we can drop the KV entries for rejected positions after verification. Recurrent state takes a little more work.

Suppose the state update is $S_t=f_t(S_{t-1})$. If we process 32 rows and end up keeping only the first 17, the next step needs

$$
S_{17}=f_{17}\circ f_{16}\circ\cdots\circ f_1(S_0)
$$

If we save only $S_{32}$, we no longer have that intermediate state.

```sketch title="Compute 32 rows, resume from row 17" note="The 15 gray updates must be dropped. The next step needs the state along the accepted path."
<svg viewBox="0 0 704 205">
<rect class="panel" x="0" y="0" width="704" height="205" rx="12"/>
<text class="caps" x="28" y="25">Verify 32 rows</text><text class="end small" x="676" y="25">Keep 17</text>
<rect fill="var(--teal)" opacity="1" x="28" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="48.25" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="68.5" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="88.75" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="109" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="129.25" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="149.5" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="169.75" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="190" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="210.25" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="230.5" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="250.75" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="271" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="291.25" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="311.5" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="331.75" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="352" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="372.25" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="392.5" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="412.75" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="433" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="453.25" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="473.5" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="493.75" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="514" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="534.25" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="554.5" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="574.75" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="595" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="615.25" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="635.5" y="50" width="18.25" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="655.75" y="50" width="18.25" height="36" rx="2"/>
<text class="mid small" x="37.125" y="102">1</text>
<text class="mid small" x="361.125" y="102">17</text>
<text class="mid small" x="664.875" y="102">32</text>
<path class="edge hot" d="M371.25 44V89"/>
<g class="node plain"><rect  x="28" y="144" width="50" height="35" rx="5"/><tex class="mid" x="53" y="161.5" height="16">S_0</tex></g><g class="node teal"><rect  x="336.25" y="144" width="70" height="35" rx="5"/><tex class="mid" x="371.25" y="161.5" height="16">S_{17}</tex></g><g class="node "><rect  x="621" y="144" width="55" height="35" rx="5"/><tex class="mid" x="648.5" y="161.5" height="16">S_{32}</tex></g>
<path class="edge" d="M83 161L332.25 161" marker-end="url(#arrow)"/><path class="edge dash" d="M411.25 161H616" marker-end="url(#arrow)"/>
<text class="mid small" x="371.25" y="127">Resume here</text>
</svg>
<svg viewBox="0 0 340 205">
<rect class="panel" x="0" y="0" width="340" height="205" rx="12"/>
<text class="caps" x="18" y="25">Verify 32 rows</text><text class="end small" x="322" y="25">Keep 17</text>
<rect fill="var(--teal)" opacity="1" x="18" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="27.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="37" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="46.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="56" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="65.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="75" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="84.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="94" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="103.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="113" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="122.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="132" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="141.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="151" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="160.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="170" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="179.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="189" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="198.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="208" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="217.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="227" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="236.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="246" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="255.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="265" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="274.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="284" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="293.5" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="303" y="50" width="7.5" height="36" rx="2"/>
<rect fill="var(--line)" opacity="1" x="312.5" y="50" width="7.5" height="36" rx="2"/>
<text class="mid small" x="21.75" y="102">1</text>
<text class="mid small" x="173.75" y="102">17</text>
<text class="mid small" x="316.25" y="102">32</text>
<path class="edge hot" d="M178.5 44V89"/>
<g class="node plain"><rect  x="18" y="144" width="50" height="35" rx="5"/><tex class="mid" x="43" y="161.5" height="16">S_0</tex></g><g class="node teal"><rect  x="143.5" y="144" width="70" height="35" rx="5"/><tex class="mid" x="178.5" y="161.5" height="16">S_{17}</tex></g><g class="node "><rect  x="267" y="144" width="55" height="35" rx="5"/><tex class="mid" x="294.5" y="161.5" height="16">S_{32}</tex></g>
<path class="edge" d="M73 161L139.5 161" marker-end="url(#arrow)"/><path class="edge dash" d="M218.5 161H262" marker-end="url(#arrow)"/>
<text class="mid small" x="178.5" y="127">Resume here</text>
</svg>
```

Splash could already record the updates for each candidate and reconstruct the state along the accepted path. I needed to keep that working at 32 rows. Simply doubling the arrays put pressure on Metal's shared threadgroup memory.

I made three changes to the 32-row path.

1. Read the rows on the accepted path directly from the update records saved in the previous step. That saves a temporary copy of the whole block.
2. Use the output buffer to hold intermediate results before gating. Once we're done with the query matrix, we can reuse that space too.
3. Split some of the index computations into two groups of 16 rows. Both groups can read all the keys.

I wrote Metal tests for every case from keeping 1 row to keeping all 32. Each test checks the recurrent state and the output of the next step. The experimental build reduced the maximum concurrent batch size from 64 to 32. I was happy with that tradeoff since I only run one Pi request at a time.

### 3. What Happens If I Deliberately Get One Token Wrong?

I ported the part of the PR that decides where to copy from and how far ahead to copy. Now I could hold the input, the generated prefix, the candidate source and all 31 candidate IDs fixed. All I changed was the number of rows verified at once.

I could match up 228 cases across the two versions. Here are the average times to verify the same stretch of tokens.

```data title="How many calls to verify the same 31 proposals?" bars="Mean time (ms)" mark="1 × 32" note="57 starting points repeated four times, giving 228 paired trials. Time sums all calls needed for a trial."
Calls × rows | Mean time (ms)
4 × 8 | 69.16
2 × 16 | 50.88
1 × 32 | 39.55
```

One pass of 32 rows took 22.26% less time than two passes of 16. Across the seven tasks I'd written, throughput rose from 504.37 to 584.21 tok/s.

But in 220 of those 228 cases, we advanced all 32 positions. What if we missed on the third token?

I picked a stretch of code where every guess had been right. Keeping the input and the target model fixed, I replaced one candidate with a plain `!` and moved the error along the sequence.

```data title="Moving the first wrong token" note="Times in milliseconds. A mismatch in the first block lets the split version stop early."
First miss | 16 + optional 16 | 1 × 32
1 | 24.69 | 38.87
4 | 25.55 | 39.77
8 | 25.87 | 39.32
12 | 25.19 | 38.91
16 | 23.90 | 39.96
24 | 49.34 | 39.92
31 | 49.25 | 38.68
None | 50.65 | 37.48
```

I moved the error eight positions beyond the 16th, and the faster version became the slower one.

The first 16 rows contained only 15 candidates. How did we know the 16th candidate was wrong?

Recall the first section. Row one holds the anchor token we committed in the previous step. If the 15th guess matches, the output of its row is exactly the token the target model picks for position 16. Compare that with the 16th guess we already have, and we know whether we need another block.

### 4. Deriving the Decision Rule from the Timings

Let $C_{16}$ be the cost of the first 16 rows. If we need the second block, it costs an additional $C'_{16}$. Let $C_{32}$ be the cost of all 32 rows in one pass, and $p$ the probability that we'll still need to verify more tokens after the first block.

Assume those costs are roughly stable at a given position. We stop at the first mismatch or the end of the span, whichever comes first. The two expected times are

$$
\begin{aligned}
\mathbb E[T_{\mathrm{split}}]&=C_{16}+pC'_{16}\\
\mathbb E[T_{\mathrm{wide}}]&=C_{32}
\end{aligned}
$$

Verifying all 32 rows at once is faster when

$$
\boxed{p>\frac{C_{32}-C_{16}}{C'_{16}}}
$$

For the fixed prefix above, I averaged over eight cases and two restarts. The first block took 24.86 ms. The second, when needed, took 25.19 ms. A single wide pass took 39.11 ms.

$$
p>\frac{39.11-24.86}{25.19}\approx56.6\%
$$

```sketch title="When does it pay to verify both blocks at once?" note="Purple gives expected time for two blocks, green for a single wide call. The crossing depends on the prefix and hardware."
<svg viewBox="0 0 704 276">
<rect class="panel" x="0" y="0" width="704" height="276" rx="12"/>
<text class="caps" x="28" y="25">Verification · ms</text>
<path class="edge dash" d="M45 220H677"/><text class="small end" x="35" y="220">20</text>
<path class="edge dash" d="M45 168.438H677"/><text class="small end" x="35" y="168.438">30</text>
<path class="edge dash" d="M45 116.875H677"/><text class="small end" x="35" y="116.875">40</text>
<path class="edge dash" d="M45 65.3125H677"/><text class="small end" x="35" y="65.3125">50</text>
<text class="mid small" x="45" y="238">0%</text>
<text class="mid small" x="171.4" y="238">20%</text>
<text class="mid small" x="297.8" y="238">40%</text>
<text class="mid small" x="424.2" y="238">60%</text>
<text class="mid small" x="550.6" y="238">80%</text>
<text class="mid small" x="677" y="238">100%</text>
<text class="mid small" x="352" y="258">Probability of needing the second block</text>
<path fill="none" stroke="var(--teal)" stroke-width="2.3" stroke-linejoin="round" d="M45 121.464H677"/>
<path fill="none" stroke="var(--violet)" stroke-width="2.3" stroke-linejoin="round" d="M45 194.941L677 65.0547"/>
<path class="edge dash" d="M402.523 121.464V220"/><circle cx="402.523" cy="121.464" r="4.5" fill="var(--clay)"/>
<text class="b mid" x="402.523" y="79">56.6%</text>
<text class="b" x="49" y="104.464">1 × 32</text><text class="end b" x="674" y="34">16 + optional 16</text>
<text class="mid small" x="203" y="202">Split wins</text><text class="mid small" x="550.6" y="202">Wide wins</text>
</svg>
<svg viewBox="0 0 340 276">
<rect class="panel" x="0" y="0" width="340" height="276" rx="12"/>
<text class="caps" x="18" y="25">Verification · ms</text>
<path class="edge dash" d="M45 220H313"/><text class="small end" x="35" y="220">20</text>
<path class="edge dash" d="M45 168.438H313"/><text class="small end" x="35" y="168.438">30</text>
<path class="edge dash" d="M45 116.875H313"/><text class="small end" x="35" y="116.875">40</text>
<path class="edge dash" d="M45 65.3125H313"/><text class="small end" x="35" y="65.3125">50</text>
<text class="mid small" x="45" y="238">0%</text>
<text class="mid small" x="98.6" y="238">20%</text>
<text class="mid small" x="152.2" y="238">40%</text>
<text class="mid small" x="205.8" y="238">60%</text>
<text class="mid small" x="259.4" y="238">80%</text>
<text class="mid small" x="313" y="238">100%</text>
<text class="mid small" x="170" y="258">Probability of needing the second block</text>
<path fill="none" stroke="var(--teal)" stroke-width="2.3" stroke-linejoin="round" d="M45 121.464H313"/>
<path fill="none" stroke="var(--violet)" stroke-width="2.3" stroke-linejoin="round" d="M45 194.941L313 65.0547"/>
<path class="edge dash" d="M196.608 121.464V220"/><circle cx="196.608" cy="121.464" r="4.5" fill="var(--clay)"/>
<text class="b mid" x="196.608" y="79">56.6%</text>
<text class="b" x="49" y="104.464">1 × 32</text><text class="end b" x="310" y="34">16 + optional 16</text>
<text class="mid small" x="112" y="202">Split wins</text><text class="mid small" x="259.4" y="202">Wide wins</text>
</svg>
```

Here I'd be willing to compute both halves together if I were 60% sure we'd use the second half. At a different context length I'd measure all three costs again. Since I placed the errors myself, I can't use this experiment to estimate how often the draft will miss on real requests.

In practice I use a fairly conservative rule. The previous long copy must have matched in full. At least 64 consecutive tokens must match looking back, and I must have 31 aligned candidates ready to go. Only then, with enough budget left and the other checks satisfied, do I try 32 rows. When Qwen starts writing new code, I often go back to 8.

```sketch title="Where does a wide step go to waste?" note="Turn 19 of a v105 development run. Each bar is one step. Gray rows went unused. Step 18 advanced just two tokens."
<svg viewBox="0 0 704 272">
<rect class="panel" x="0" y="0" width="704" height="272" rx="12"/>
<text class="caps" x="28" y="24">Tokens per step</text><text class="end b" x="676" y="24">518 total</text>
<text class="mid b" x="318.812" y="56">13 × 32 = 416</text>
<path class="edge" d="M146.833 79V70H490.792V79"/>
<text class="end small" x="32" y="215">0</text><path class="edge dash" d="M41 215H676"/>
<text class="end small" x="32" y="183">8</text><path class="edge dash" d="M41 183H676"/>
<text class="end small" x="32" y="151">16</text><path class="edge dash" d="M41 151H676"/>
<text class="end small" x="32" y="119">24</text><path class="edge dash" d="M41 119H676"/>
<text class="end small" x="32" y="87">32</text><path class="edge dash" d="M41 87H676"/>
<rect fill="var(--line)" opacity="1" x="42" y="183" width="24.4583" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="42" y="183" width="24.4583" height="32" rx="2"/>
<text class="mid small" x="54.2292" y="231">1</text>
<rect fill="var(--line)" opacity="1" x="68.4583" y="151" width="24.4583" height="64" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="68.4583" y="151" width="24.4583" height="64" rx="2"/>
<rect fill="var(--line)" opacity="1" x="94.9167" y="151" width="24.4583" height="64" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="94.9167" y="151" width="24.4583" height="64" rx="2"/>
<rect fill="var(--line)" opacity="1" x="121.375" y="151" width="24.4583" height="64" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="121.375" y="151" width="24.4583" height="64" rx="2"/>
<rect fill="var(--line)" opacity="1" x="147.833" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="147.833" y="87" width="24.4583" height="128" rx="2"/>
<text class="mid small" x="160.062" y="231">5</text>
<rect fill="var(--line)" opacity="1" x="174.292" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="174.292" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="200.75" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="200.75" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="227.208" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="227.208" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="253.667" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="253.667" y="87" width="24.4583" height="128" rx="2"/>
<text class="mid small" x="265.896" y="231">9</text>
<rect fill="var(--line)" opacity="1" x="280.125" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="280.125" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="306.583" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="306.583" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="333.042" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="333.042" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="359.5" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="359.5" y="87" width="24.4583" height="128" rx="2"/>
<text class="mid small" x="371.729" y="231">13</text>
<rect fill="var(--line)" opacity="1" x="385.958" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="385.958" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="412.417" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="412.417" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="438.875" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="438.875" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="465.333" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="465.333" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="491.792" y="87" width="24.4583" height="128" rx="2"/>
<rect fill="var(--clay)" opacity="1" x="491.792" y="207" width="24.4583" height="8" rx="2"/>
<text class="mid small" x="504.021" y="231">18</text>
<text class="mid b" x="504.021" y="192">2</text>
<rect fill="var(--line)" opacity="1" x="518.25" y="183" width="24.4583" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="518.25" y="183" width="24.4583" height="32" rx="2"/>
<rect fill="var(--line)" opacity="1" x="544.708" y="151" width="24.4583" height="64" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="544.708" y="207" width="24.4583" height="8" rx="2"/>
<rect fill="var(--line)" opacity="1" x="571.167" y="183" width="24.4583" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="571.167" y="191" width="24.4583" height="24" rx="2"/>
<rect fill="var(--line)" opacity="1" x="597.625" y="183" width="24.4583" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="597.625" y="191" width="24.4583" height="24" rx="2"/>
<rect fill="var(--line)" opacity="1" x="624.083" y="183" width="24.4583" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="624.083" y="183" width="24.4583" height="32" rx="2"/>
<rect fill="var(--line)" opacity="1" x="650.542" y="159" width="24.4583" height="56" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="650.542" y="159" width="24.4583" height="56" rx="2"/>
<text class="mid small" x="662.771" y="231">24</text>
<text class="mid small" x="352" y="252">Verification step</text>
</svg>
<svg viewBox="0 0 340 272">
<rect class="panel" x="0" y="0" width="340" height="272" rx="12"/>
<text class="caps" x="18" y="24">Tokens per step</text><text class="end b" x="322" y="24">518 total</text>
<text class="mid b" x="163.938" y="56">13 × 32 = 416</text>
<path class="edge" d="M87.8333 79V70H240.042V79"/>
<text class="end small" x="32" y="215">0</text><path class="edge dash" d="M41 215H322"/>
<text class="end small" x="32" y="183">8</text><path class="edge dash" d="M41 183H322"/>
<text class="end small" x="32" y="151">16</text><path class="edge dash" d="M41 151H322"/>
<text class="end small" x="32" y="119">24</text><path class="edge dash" d="M41 119H322"/>
<text class="end small" x="32" y="87">32</text><path class="edge dash" d="M41 87H322"/>
<rect fill="var(--line)" opacity="1" x="42" y="183" width="9.70833" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="42" y="183" width="9.70833" height="32" rx="2"/>
<text class="mid small" x="46.8542" y="231">1</text>
<rect fill="var(--line)" opacity="1" x="53.7083" y="151" width="9.70833" height="64" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="53.7083" y="151" width="9.70833" height="64" rx="2"/>
<rect fill="var(--line)" opacity="1" x="65.4167" y="151" width="9.70833" height="64" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="65.4167" y="151" width="9.70833" height="64" rx="2"/>
<rect fill="var(--line)" opacity="1" x="77.125" y="151" width="9.70833" height="64" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="77.125" y="151" width="9.70833" height="64" rx="2"/>
<rect fill="var(--line)" opacity="1" x="88.8333" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="88.8333" y="87" width="9.70833" height="128" rx="2"/>
<text class="mid small" x="93.6875" y="231">5</text>
<rect fill="var(--line)" opacity="1" x="100.542" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="100.542" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="112.25" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="112.25" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="123.958" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="123.958" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="135.667" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="135.667" y="87" width="9.70833" height="128" rx="2"/>
<text class="mid small" x="140.521" y="231">9</text>
<rect fill="var(--line)" opacity="1" x="147.375" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="147.375" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="159.083" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="159.083" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="170.792" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="170.792" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="182.5" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="182.5" y="87" width="9.70833" height="128" rx="2"/>
<text class="mid small" x="187.354" y="231">13</text>
<rect fill="var(--line)" opacity="1" x="194.208" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="194.208" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="205.917" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="205.917" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="217.625" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="217.625" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="229.333" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="229.333" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--line)" opacity="1" x="241.042" y="87" width="9.70833" height="128" rx="2"/>
<rect fill="var(--clay)" opacity="1" x="241.042" y="207" width="9.70833" height="8" rx="2"/>
<text class="mid small" x="245.896" y="231">18</text>
<text class="mid b" x="245.896" y="192">2</text>
<rect fill="var(--line)" opacity="1" x="252.75" y="183" width="9.70833" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="252.75" y="183" width="9.70833" height="32" rx="2"/>
<rect fill="var(--line)" opacity="1" x="264.458" y="151" width="9.70833" height="64" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="264.458" y="207" width="9.70833" height="8" rx="2"/>
<rect fill="var(--line)" opacity="1" x="276.167" y="183" width="9.70833" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="276.167" y="191" width="9.70833" height="24" rx="2"/>
<rect fill="var(--line)" opacity="1" x="287.875" y="183" width="9.70833" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="287.875" y="191" width="9.70833" height="24" rx="2"/>
<rect fill="var(--line)" opacity="1" x="299.583" y="183" width="9.70833" height="32" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="299.583" y="183" width="9.70833" height="32" rx="2"/>
<rect fill="var(--line)" opacity="1" x="311.292" y="159" width="9.70833" height="56" rx="2"/>
<rect fill="var(--teal)" opacity="1" x="311.292" y="159" width="9.70833" height="56" rx="2"/>
<text class="mid small" x="316.146" y="231">24</text>
<text class="mid small" x="170" y="252">Verification step</text>
</svg>
```

From step 5 through step 17, we had 13 full matches in a row and wrote 416 tokens. Each step took 49.88 ms on average, for a local rate of about $32/0.04988=641.5$ tok/s.

Step 18 also verified 32 rows. It took 47.16 ms and advanced by just two tokens, or $2/0.04716\approx42.4$ tok/s.

Even two adjacent steps in the same reply on the same machine can differ in throughput by more than an order of magnitude.

### 5. How Much Time Did We Save on the Whole Request?

I took four more real requests from Pi traces. I used the stock DFlash2 weights, turned off the extra CPU candidates and varied only the number of rows the GPU could verify at once during long copies.

In 68 of the 72 matched cases, we needed the second half. Total time at those positions fell from 4.43 seconds to 3.69 seconds. What happens if we time all four requests from beginning to end?

At 16 rows I got 306.38 tok/s. At 32 rows I got 306.43 tok/s.

Including the short blocks at the end of a copy that couldn't fill 32 rows, copying saved 757.53 ms in total. The rest of decoding took 755.30 ms longer. Even a request that never triggered a long copy ran at 207 tok/s in one configuration and 179 in the other. With just two rounds, I can't tell how much of the extra time came from changing the width.

I had a similar experience with a lower-level kernel. I shrank the threadgroup scratch buffer for the eight-row MoE expert computation from 8 KiB to 5 KiB. The compiled Metal pipeline confirmed a 3 KiB drop in static memory.

I kept the inputs and outputs fixed and rotated through six execution orders. Throughput went from 112.73 to 111.42 tok/s. I couldn't measure a consistent speedup.

To explain the 66% gain in the opening example, we need to count how much work the whole system did.

## 6. How Did I Get to 350 tok/s?

### 1. The Same 793 Tokens in 81 Fewer Steps

Let's add up the logs from the two runs of the function extraction request. Each version generated 1,586 tokens during decoding. How many candidates did it propose, and how many did it use?

```sketch title="More proposals per step, 645 fewer overall" note="Totals over two replays. Unused proposals include branches the target never followed."
<svg viewBox="0 0 704 210">
<rect class="panel" x="0" y="0" width="704" height="210" rx="12"/>
<text class="b" x="28" y="26">Splash</text><text class="end small" x="676" y="26">2,589 proposals</text>
<g class="node teal"><rect  x="28" y="45" width="320.373" height="34" rx="5"/><text class="mid mono" x="188.187" y="62">1,288</text></g><g class="node "><rect  x="350.373" y="45" width="325.627" height="34" rx="5"/><text class="mid mono" x="513.187" y="62">1,301</text></g>
<text class="mid small" x="189.187" y="93">Accepted</text><text class="mid small" x="513.187" y="93">Unused</text>
<text class="b" x="28" y="118">EnvDraft</text><text class="end small" x="676" y="118">1,944 proposals</text>
<g class="node teal"><rect  x="28" y="137" width="360.92" height="34" rx="5"/><text class="mid mono" x="208.46" y="154">1,450</text></g><g class="node "><rect  x="390.92" y="137" width="123.643" height="34" rx="5"/><text class="mid mono" x="452.742" y="154">494</text></g>
</svg>
<svg viewBox="0 0 340 210">
<rect class="panel" x="0" y="0" width="340" height="210" rx="12"/>
<text class="b" x="18" y="26">Splash</text><text class="end small" x="322" y="26">2,589 proposals</text>
<g class="node teal"><rect  x="18" y="45" width="149.237" height="34" rx="5"/><text class="mid mono" x="92.6184" y="62">1,288</text></g><g class="node "><rect  x="169.237" y="45" width="152.763" height="34" rx="5"/><text class="mid mono" x="245.618" y="62">1,301</text></g>
<text class="mid small" x="93.6184" y="93">Accepted</text><text class="mid small" x="245.618" y="93">Unused</text>
<text class="b" x="18" y="118">EnvDraft</text><text class="end small" x="322" y="118">1,944 proposals</text>
<g class="node teal"><rect  x="18" y="137" width="168.259" height="34" rx="5"/><text class="mid mono" x="102.129" y="154">1,450</text></g><g class="node "><rect  x="188.259" y="137" width="58.0054" height="34" rx="5"/><text class="mid mono" x="217.261" y="154">494</text></g>
</svg>
```

I sent more candidates to the GPU at each step. Yet over the two complete replies, the GPU checked 645 fewer candidates and we used 162 more.

Take a single run. Of the original 793 tokens, 644 came from accepted drafts. The target model supplied the remaining 149, one per step. With my changes those numbers became 725 and 68.

$$
\begin{aligned}
793&=644+149\\
793&=725+68
\end{aligned}
$$

Filling just 81 more positions from the draft saved 81 passes through the large model.

```data title="One edit, step by step" note="Each step includes one token from the target itself."
Per replay | Splash | EnvDraft
Steps | 149 | 68
Proposed / step | 8.69 | 14.29
Accepted / step | 4.32 | 10.66
Tokens / step | 5.32 | 11.66
ms / step | 23.68 | 31.25
```

For outputs of the same length, the speedup is the ratio of the total times.

$$
\frac{\mathrm{TPS}_{\mathrm{new}}}{\mathrm{TPS}_{\mathrm{old}}}
=\underbrace{\frac{149}{68}}_{\text{steps}}
\times\underbrace{\frac{23.68}{31.25}}_{\text{time per step}}
\approx1.66
$$

Each step took about 32% longer, but we needed about 54% fewer steps. That's where those 1.4 seconds went.

On another request, writing a test script in Bash, stock Splash already ran at 496.81 tok/s. I got 536.95 tok/s. I ran each of these requests only twice per version. Two other replays gave different outputs, so I left them out of the equal-output comparison.

I checked that the tool names, text, arguments, output lengths and stop reasons matched. Greedy decoding picks the highest-scoring token at every step. When the shapes of floating-point computations change, there's no guarantee that the same token will still rank first. I haven't traced every divergence and can't rule out bugs in my implementation.

I changed the draft weights, candidate sources, history window and verification policy together. This comparison tells us how much faster the whole system ran. It doesn't tell us how much each change contributed on its own.

### 2. Letting Pi Read Files, Edit Code and Run Tests

I don't normally shut Pi down as soon as it finishes writing a command. So I picked three real changes from projects I maintain, rolled the files back and asked Pi to make the changes again.

1. Extract a shared function to set up the test environment. This was the edit in the opening example.
2. When a benchmark fails, keep the failed run in the CSV and exit with a nonzero status.
3. Let the benchmark run a single configuration while keeping the option to compare several configurations in one run.

I kept these tasks out of draft fine-tuning, though I ran them repeatedly during development. Pi had 65 seconds per task and decided for itself what to read, edit and run. Once Pi exited, I ran my own functional tests. Each round covered all three tasks. I restarted the inference server for each round and rotated the task order.

```data title="Three fresh starts with Pi" mark="Total" note="Each round includes all three tasks. Only decode time counts. Totals use unrounded times."
Run | Tokens | Sec | Steps | tok/s
1 | 12817 | 35.258 | 1504 | 363.52
2 | 11380 | 33.179 | 1439 | 342.99
3 | 12853 | 36.808 | 1517 | 349.19
Total | 37050 | 105.245 | 4460 | 352.04
```

There were 116 assistant replies. Prefill produced the first token of each, leaving 37,050 tokens generated during decoding. I divided that total by the total decoding time. Reading input, running tools and waiting are all excluded.

$$
\mathrm{TPS}=\frac{37050}{105.244997}
\approx352.04
$$

Across 4,460 steps we averaged 8.31 tokens and 23.60 ms per step. That's the 350 in the title. All three rounds used EnvDraft. I didn't run the full Pi tasks against stock Splash.

### 3. The Fastest Task Failed All Three Times

```data title="The same nine runs grouped by task" bars="tok/s" note="Pass counts come from the separate functional checks."
Task | Tokens / step | tok/s | Pass
Extract | 6.05 | 283.99 | 3/3
Exit code | 4.68 | 239.49 | 3/3
Single | 9.79 | 389.00 | 0/3
```

The third task alone accounted for 28,338 tokens, or 76.5% of the output. Counting only the first two tasks, which passed, gives us

$$
\frac{8712}{32.396138}\approx268.92\ \mathrm{tok/s}
$$

Later I rebuilt the runtime from the same source, loaded the same weights and ran the tasks again. The first round came in at 358.84 tok/s. In both subsequent rounds the third task timed out. I couldn't reproduce three consecutive rounds above 340 tok/s this time.

Before publishing, I packaged the changes as a patch against Splash and ran three more rounds on the same Mac. I got 292.19 tok/s in the first round and 276.51 in the third. The third task timed out in round two, so there is no pooled speed for this run. Six of the nine attempts still passed. Here are the [per-task results](https://github.com/mizorewww/envdraft/blob/v1.0.0/evidence/release.csv).

Why was Qwen so fast on the third task? I went back to the logs from development.

To test its changes, Qwen wrote two Bash commands in succession. Each contained a 42-line Python test script. I diffed the scripts. Only lines 38 and 40 differed. In the first 37 lines, it hadn't changed so much as a comma.

What could be easier for this drafter to predict?

Both commands ran to completion. So why did my tests fail? I went back a dozen lines or so. On line 27, both scripts filled in the same field in a mock timing record.

```python
"first_token_ms": 20.0
```

One of my test records happened to be missing that field. The program read it directly and raised a `KeyError`.

## 7. Running It on Your Own Machine

I've put the code to reproduce the experiments in [EnvDraft](https://github.com/mizorewww/envdraft). It patches a pinned version of Splash and downloads the public Qwen4 and DFlash2 weights. It then applies my trained deltas to the draft model locally. You don't need the original Pi conversations.

```sh
git clone -b v1.0.0 --depth 1 \
  https://github.com/mizorewww/envdraft
cd envdraft
./envdraft report
```

For live inference you need Apple Silicon, macOS 26.4 or later, a recent Xcode with the Metal 4 toolchain and `uv`. The first run builds Splash and downloads about 34 GB of model files. Start with `replay` to run the function extraction from the opening example. It checks prompt length and output agreement and reverses the order of the builds in the second round.

```sh
./envdraft replay
```

For three full rounds, install Docker and npm. Pi reads and edits the task files and runs commands in disposable containers. The results go in `.local/`.

```sh
./envdraft benchmark
```

I ran the opening comparison again with the release build. All four runs had 3,827 input tokens, 793 net decode tokens and identical edit arguments. Stock Splash ran at 207.62 tok/s and EnvDraft at 342.78 tok/s. Both were slower than in the original run. The ratio held at 1.65×.

You can check the numbers in this post even without a Mac. The repository contains the timings for all the runs, even the later ones that timed out. I've stripped out the request bodies. When you run your own model, first check whether it completed the tool calls. Then look at how far each step advanced and what it cost.

Let's go back to the equation we started with. For a single draft path of fixed width, ignoring overlap between computations, we're optimizing

$$
\boxed{\mathrm{TPS}\approx
\frac{1+\sum_{j=1}^k\prod_{i=1}^jp_i}
{T_d+T_v+T_o}}
$$

Fine-tuning the draft model and rearranging the history aim to raise the chance of getting several tokens right in a row. Converting source code to tool arguments in advance lowers the cost of drafting and gives us much longer candidates. Once the candidates are long enough, the cost on the actual hardware tells us how many rows are worth verifying at once.

This is why I think coding agents are a good fit for speculative decoding. A little string processing can supply the original text of a function. A compiler can tell us more precisely which references a rename will affect. A small model can guess the rest. The same target model can verify all three kinds of drafts.

What I'd most like to try next is to let the system learn who to ask for a draft at each position and how much time to spend checking it.

When Qwen extracted that function at the beginning, I wanted it to copy every one of the original 29 lines. With those two test scripts, though, I wish it had tried leaving out line 27 the second time around.

## References

- [@leviathan] Leviathan, Y., Kalman, M., & Matias, Y. (2023). [Fast Inference from Transformers via Speculative Decoding](https://proceedings.mlr.press/v202/leviathan23a.html). _ICML_.
- [@chen] Chen, C., et al. (2023). [Accelerating Large Language Model Decoding with Speculative Sampling](https://arxiv.org/abs/2302.01318).
- [@dflash] Chen, J., et al. (2026). [DFlash: Block Diffusion for Flash Speculative Decoding](https://arxiv.org/abs/2602.06036).
- [@dflash2] Inco AI. [DFlash2](https://inco.ai/blog/dflash2/). [Qwen4-35B-A3B-DFlash2](https://huggingface.co/incoai/Qwen4-35B-A3B-DFlash2).
- [@splash] Inco AI. [Splash 1.9.2, The tree of proposals](https://github.com/incoai/splash/blob/9b9c018a3c98277a1c245917b24a96858ec18f5a/docs/models.md#the-tree-of-proposals).
- [@gec] Sun, X., et al. (2021). [Instantaneous Grammatical Error Correction with Shallow Aggressive Decoding](https://arxiv.org/abs/2106.04970).
- [@lookup] Saxena, A. [Prompt Lookup Decoding](https://github.com/apoorvumang/prompt-lookup-decoding).
- [@rope] Su, J., et al. (2021). [RoFormer: Enhanced Transformer with Rotary Position Embedding](https://arxiv.org/abs/2104.09864).
