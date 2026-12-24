---
title: "Offline Distillation of Word Frequencies and a Grammar Model for Rime"
subtitle: "Words, words, words."
subtitle_source: "William Shakespeare, Hamlet, Act 2, Scene 2"
subtitle_url: "https://www.folger.edu/explore/shakespeares-works/hamlet/read/2/2/#line-2.2.210"
description: "How I used Qwen3-14B-Base to estimate missing word frequencies in Rime dictionaries, boost technical terms with paired prompts, and distill a .gram model from pointwise mutual information. All inference runs offline."
date: 2026-11-25
tag: "Tech"
tags:
  - "rime"
  - "LLM"
  - "ime"
  - "distillation"
---

When I added Wikipedia titles, Moegirlpedia entries, mixed Chinese–English terms, and computer science vocabulary to the Rime input method, I ran into a problem. **The extra dictionaries listed the words and their pinyin, but had no word frequencies.**

Core dictionaries like Wanxiang and Rime Ice get their frequencies from large corpora. Export a few million entries from encyclopedias or glossaries and all you get is a list. The script that converts them to `.dict.yaml` either leaves the weight column blank or gives every entry the same placeholder.

Once you merge those dictionaries, Rime has trouble ranking words that share a spelling in pinyin. An obscure proper name can come up ahead of an everyday word. Common Chinese–English expressions and new technical terms can end up far down the list.

Type a whole sentence in one go and you run into another problem. The existing `.gram` grammar model relies on counts from web pages segmented with `jieba`. It misses technical expressions from the past two years and gives high scores to homophone errors it picked up on the web.

To get both individual words and whole sentences right, I needed two things.
1. A **prior frequency for each character or word** in the extra dictionaries, on the same scale as the core dictionary.
2. A **context score for each common word pair** to compile into a `.gram` model.

The usual approach is to collect tens of gigabytes of text from different domains, segment it into words, and count them. But open base models like `Qwen3-14B-Base` have already learned to predict the next token on trillions of tokens from multilingual web pages, encyclopedias, code, and papers. Their parameters encode how common a word is, which field it belongs to, and how likely one word is to follow another.

I extracted those distributions **offline** and converted them to the integer weights in Rime's `.dict.yaml` files and the double-array trie in its `.gram` file. As I type, Rime just looks up entries in memory-mapped tables. It never runs the model.

I've published the tools, benchmark, dictionaries, and grammar model at [mizorewww/rime-qwen-freq](https://github.com/mizorewww/rime-qwen-freq).

---

## How Rime Scores Candidates

In `librime` (`poet.cc` and `dict_compiler.cc`), Rime decodes a sentence with a beam search of width 7 over a graph of syllables. When a path extends from `context` to a candidate `word`, Rime adds two terms to the path's score.

$$
\text{Score}(\text{context} \to \text{word}) = \ln \text{weight}(\text{word}) + \text{Octagram}(\text{context}, \text{word})
$$

- $\ln \text{weight}(\text{word})$ comes from the weight column in `.dict.yaml`. It represents the word's **log prior $\ln P(\text{word})$** before we see any context.
- $\text{Octagram}(\text{context}, \text{word})$ is the score the `librime-octagram` plugin looks up in `.gram`. It's the **contextual adjustment** for the word given the preceding `context`.

We want the top path through the graph to be the most likely sentence in natural language. Under a Markov model, the two terms should recover the conditional log probability $\ln P(\text{word} \mid \text{context})$ up to a constant per word. That gives us two requirements for the static tables.

1. **Across all dictionaries, $\text{weight}(w)$ must be proportional to $P(w)$.** Taking logs gives $\ln \text{weight}(w) = \ln P(w) + C$. If every dictionary uses the same constant $C$, we can compare their weights directly.
2. **The `.gram` model should store pointwise mutual information (PMI).** Raw co-occurrence counts would give common words too much credit. The first term already includes $\ln P(\text{word})$, so `Octagram` has to subtract that prior from $\ln P(\text{word} \mid \text{context})$.
   $$
   \text{PMI}(\text{context}, \text{word}) = \ln P(\text{word} \mid \text{context}) - \ln P(\text{word})
   $$
   PMI tells us, on a log scale, **how much more likely the word becomes once we know what came before it**.

I checked the dictionaries and grammar model on my machine against those two requirements.

### Missing Frequencies Put the Extra Dictionaries on a Different Scale

The weights in the core dictionary, `wanxiang_jichu.dict.yaml`, come from corpus counts. The median (P50) is `279`, the 99th percentile (P99) is `5,256`, and the highest weight is `350,000`.

My extra dictionaries included 1.728 million Wikipedia entries (`zhwiki`), 286,000 Wiktionary entries (`zhwiktionary`), and 130,000 Moegirlpedia entries (`moegirl`). I also had a mixed Chinese–English dictionary (`wanxiang_mixed`) and an English one (`rime_ice.en`). None came with frequencies. The converters handled the missing weights in two ways.
- The mixed and English dictionaries omitted the weight column. Rime assigned a very low default at compile time, so even common technical terms rarely came up first.
- The scripts gave all 2.144 million entries from the three wikis a placeholder of `60000`. Even the most obscure names got a prior score of $\ln(60000) \approx 11.0$, higher than $99.9\%$ of everyday words in the core dictionary.

For instance, I typed `fanxiangchuanboyutidu` for 反向传播与梯度 (“backpropagation and gradients”). Rime ranked 范骧, a Ming dynasty name from `zhwiki`, above 反向 (“backward”). I got 范骧传播与梯度.

Merging the files also left a lot of duplicates. In `wanxiang_jichu`, 1.314 million rows ($88\%$) matched entries in `rime_mint.base` exactly. The wiki dictionaries shared another 362,000 rows with the core dictionaries. Of the 745,000 rows in `easy_en`, 574,000 had a weight of `0`. The compiled `build/*.bin` files took up `296.0 MiB`.

### How Segmentation Drops Idioms and Rewards Typos

I wrote a small C++ tool to walk through my copy of `wanxiang-lts-zh-hans.gram` (`400.8 MiB`, 65.49 million records). I looked up common idioms and misspellings that sound the same. A lookup of `-1` means the entry is missing, which incurs a `-6.0` penalty during decoding. For a hit, the larger the stored number, the larger the bonus.

- Correct `川流不息 = -1` (missing). Misspelled `穿流不息 = 180,687` (net bonus `+4.07`).
- Correct `莫名其妙 = -1` (missing). Misspelled `莫明其妙 = 164,433` (net bonus `+2.44`).
- Correct `再接再厉 = 176,835` (`+3.68`). Misspelled `再接再励 = 200,616` (`+6.06`).
- Other high-scoring errors included `整行医院 = 231,925`, `初略统计 = 235,638`, `强联通分量 = 223,327`, and `方向传播 = 177,727`.

Why would the grammar model leave out a common idiom and give its misspelling a high score? The upstream build script runs `jieba` on 48 GB of web text, then feeds the segmented text to KenLM to estimate $n$-gram probabilities. To turn a probability into an integer, the script **multiplies it by the number of distinct $n$-grams of that order, `ngrams_counts[n]`**.

- Four-character idioms like 川流不息 and 莫名其妙 are already in the `jieba` dictionary. The segmenter leaves each one intact, so it counts as a **1-gram**. There are relatively few distinct 1-grams. The scaled probability can round to zero, and the script drops the entry. Among phrases and idioms of 3–6 characters with weights $\ge 25$ in my dictionaries, **287,000 entries** were missing from the original `.gram` for this reason.
- Misspellings like 穿流不息, 再接再励, and 整行医院 are absent from the `jieba` dictionary. The segmenter splits them into **2-grams or 3-grams**, such as `"穿 / 流 / 不息"`. There are tens of millions of distinct 3-grams. Multiplying by that count gave these typos scores of 180,000–230,000. When I typed `xiwangdajiazaijiezaili`, the grammar model itself favored the misspelling 希望大家再接再励.

```sketch title="How missing frequencies and word segmentation distort Rime's two scores" note="The extra .dict.yaml files use blank or uniform weights. In .gram, jieba's segmentation determines the multiplier. An idiom can round to zero as a 1-gram while its misspelling scores highly as a 3-gram."
<svg viewBox="0 0 704 250">
  <rect class="panel" x="0" y="0" width="344" height="250" rx="12"/>
  <rect class="panel" x="360" y="0" width="344" height="250" rx="12"/>
  <text class="caps" x="24" y="28">UNIGRAM PRIOR</text>
  <text class="small b ink" x="24" y="52">wanxiang_jichu · corpus frequencies</text>
  <g class="node teal"><rect x="24" y="64" width="136" height="32" rx="4"/><text class="mid" x="92" y="80">P50 = 279</text></g>
  <g class="node plain"><rect x="168" y="64" width="152" height="32" rx="4"/><text class="mid" x="244" y="80">P99 = 5,256</text></g>
  <text class="small b ink" x="24" y="124">zhwiki / zhwiktionary / moegirl / mixed</text>
  <g class="node clay"><rect x="24" y="136" width="296" height="34" rx="6"/><text class="mid" x="172" y="153">Weights are blank or all the same</text></g>
  <text class="small accent" x="24" y="196">No way to compare word frequency across dictionaries</text>
  <text class="small mute" x="24" y="218">2.25M duplicate or zero-weight rows · 296.0 MiB built</text>

  <text class="caps" x="384" y="28">OCTAGRAM CONTEXT</text>
  <g class="node plain"><rect x="384" y="48" width="296" height="32" rx="4"/><text class="mid" x="532" y="64">Correct 川流不息 → jieba 1-gram</text></g>
  <text class="small accent" x="384" y="96">Small 1-gram count → rounds to 0 → miss (-1, −6.0)</text>
  <g class="node clay"><rect x="384" y="114" width="296" height="32" rx="6"/><text class="mid" x="532" y="130">Typo 穿流不息 → 2- or 3-gram</text></g>
  <text class="small accent" x="384" y="162">Large 3-gram count → 180,687 (+4.07)</text>
  <text class="small mute" x="384" y="196">莫名其妙 (-1) vs 莫明其妙 (164,433)</text>
  <text class="small mute" x="384" y="218">再接再厉 (176,835) vs 再接再励 (200,616)</text>
</svg>
<svg viewBox="0 0 340 500">
  <rect class="panel" x="0" y="0" width="340" height="240" rx="12"/>
  <rect class="panel" x="0" y="254" width="340" height="246" rx="12"/>
  <text class="caps" x="20" y="28">UNIGRAM PRIOR</text>
  <text class="small b ink" x="20" y="52">wanxiang_jichu · corpus frequencies</text>
  <g class="node teal"><rect x="20" y="64" width="142" height="32" rx="4"/><text class="mid" x="91" y="80">P50 = 279</text></g>
  <g class="node plain"><rect x="170" y="64" width="150" height="32" rx="4"/><text class="mid" x="245" y="80">P99 = 5,256</text></g>
  <text class="small b ink" x="20" y="122">zhwiki / zhwiktionary / moegirl / mixed</text>
  <g class="node clay"><rect x="20" y="134" width="300" height="34" rx="6"/><text class="mid" x="170" y="151">Weights are blank or all the same</text></g>
  <text class="small accent" x="20" y="194">No way to compare word frequency across dictionaries</text>
  <text class="small mute" x="20" y="216">2.25M duplicate or zero-weight rows</text>

  <text class="caps" x="20" y="282">OCTAGRAM CONTEXT</text>
  <g class="node plain"><rect x="20" y="300" width="300" height="30" rx="4"/><text class="mid" x="170" y="315">Correct 川流不息 → jieba 1-gram</text></g>
  <text class="small accent" x="20" y="346">Small 1-gram count → rounds to 0 → miss (-1, −6.0)</text>
  <g class="node clay"><rect x="20" y="362" width="300" height="30" rx="6"/><text class="mid" x="170" y="377">Typo 穿流不息 → 2- or 3-gram</text></g>
  <text class="small accent" x="20" y="408">Large 3-gram count → 180,687 (+4.07)</text>
  <text class="small mute" x="20" y="438">莫名其妙 (-1) vs 莫明其妙 (164,433)</text>
  <text class="small mute" x="20" y="458">再接再厉 (176,835) vs 再接再励 (200,616)</text>
</svg>
```

---

## Estimating Missing Word Frequencies

I had 2.255 million Chinese words, wiki entries, and mixed Chinese–English terms with no reliable frequencies. How could I get `Qwen3-14B-Base` to give them integer weights on the same scale as Wanxiang?

I did it in three steps. **Score each word in a fixed context $\to$ fit a regression model against the core dictionaries $\to$ share the work across prefixes with a trie.**

### Scoring a Word One Token at a Time

Given some text, a base language model predicts a probability for every token that could come next. Qwen3 has 151,936 tokens in its vocabulary.

To estimate how common a word $w$ is, I started with a fixed, neutral prompt meaning “Common entries from everyday life and encyclopedias.”

`C = "日常与百科常见词条："`

I then measured **the conditional probability $P(w \mid C)$ that the model would continue the prompt with $w$**.

Take `"深度学习"` (“deep learning”). The tokenizer splits it into `["深度", "学习"]`. We already know the text we want to score, so we can use teacher forcing and get both probabilities in one forward pass.
1. At the end of `"日常与百科常见词条："`, look up the log probability of `"深度"` in the next-token distribution, $\ln P(\text{深度} \mid C)$.
2. At the end of `"日常与百科常见词条：深度"`, look up the log probability of `"学习"`, $\ln P(\text{学习} \mid C, \text{深度})$.
3. By the chain rule, adding the two log probabilities gives the log likelihood of the whole word.
   $$
   \ln P(\text{深度学习} \mid C) = \ln P(\text{深度} \mid C) + \ln P(\text{学习} \mid C, \text{深度})
   $$

In general, for an entry $w = (t_1, t_2, \dots, t_k)$ with $k$ tokens, we add the conditional log probabilities at all $k$ steps.

$$
\ln P(w \mid C) = \sum_{i=1}^{k} \ln P(t_i \mid C, t_1, \dots, t_{i-1})
$$

Why does this tell us anything about frequency? Words that came up often in pretraining tend to be more likely after `"日常与百科常见词条："`. Common terms like `"机器学习"` (“machine learning”) and `"原神"` (*Genshin Impact*) get much higher log probabilities than a rare term like `"朗格汉斯细胞"` (“Langerhans cell”).

### Calibrating the Scores to Wanxiang's Scale

It's tempting to exponentiate $\ln P(w \mid C)$ and put the result straight into the dictionary. There are two problems with that.

- **Length bias.** Every probability is less than $1$, so every log probability is negative. A four-character word split into three tokens accumulates three negative terms. A two-character word might take just one. Multiplying those probabilities can put a longer word several orders of magnitude below a shorter one. Averaging the log probabilities, $\frac{1}{k}\ln P(w \mid C)$, goes too far the other way and overvalues rare, long words.
- **Different scales.** The model gives us log likelihoods like $-5.4$ and $-13.2$. Wanxiang's `wanxiang_jichu` uses positive integers from `1` to `350,000`. The English dictionary `easy_en` uses a linear scale from `900,000` to `999,995`.

**I used the corpus frequencies in the core dictionaries to fit a regression model.**

Both `rime_mint.base` and `wanxiang_jichu` already had hundreds of thousands of words with weights from real corpora. I drew a stratified sample of `100,000` words by length and frequency to use as anchors. I scored them with `Qwen3-14B-Base` as above and recorded four groups of features.
- **Total and mean log probability** as measures of how common a word is.
- **Log probabilities of the first and last tokens.**
- **The lowest log probability at any step.** This helps flag broken wiki titles. An unmatched parenthesis or two pieces of text spliced together often produce a very unlikely transition right at the break.
- **Length and token features**, including the token count $k$, character count $|w|$, and summary statistics for token IDs.

For each of the 100,000 anchors I now had both the model's features and a target derived from the dictionary weight, $y = \log_{10}(\text{weight} + 1)$. I trained a regularized gradient-boosted tree model (`HistGradientBoostingRegressor`) on these pairs. It learned **how to map a model probability to a Wanxiang weight for different character and token counts**.

Least squares tends to pull predictions toward the mean. It underestimates high frequencies and overestimates low ones, so the standard deviation of the predictions $\sigma_{\hat{y}}$ is slightly smaller than $\sigma_y$. Before exporting the weights, I used a linear correction to bring the spread back in line with the anchors.

$$
\hat{y}_{\text{cal}}(w) = \mu_y + \min\!\left(1.25,\; \frac{\sigma_y}{\sigma_{\hat{y}}}\right)\big(\hat{y}(w) - \mu_{\hat{y}}\big)
$$

I converted the result back to a positive integer with $10^{\hat{y}_{\text{cal}}(w)} - 1$. The extra dictionaries now used the same scale as Wanxiang, from `1` to `350,000`.

On `15,000` held-out words, the fit on the log scale had $R^2 = 0.623$ and a Spearman rank correlation of $\rho = 0.733$. For example, `"原神"` was outside the training sample. It got a weight of `11,889`, close to Wanxiang's `12,425`. The rare entry `"朗格汉斯细胞"` fell from the placeholder `60000` to `5`.

```sketch title="Where raw scores go wrong and how to calibrate them" note="All model inference runs offline. At runtime Rime loads only the compiled static tables."
<svg viewBox="0 0 704 252">
  <rect class="panel" x="0" y="0" width="328" height="252" rx="12"/>
  <rect class="panel" x="344" y="0" width="360" height="252" rx="12"/>
  <text class="caps" x="24" y="28">NAIVE APPROACHES</text>
  <g class="node plain"><rect x="24" y="48" width="280" height="32" rx="4"/><text class="mid" x="164" y="64">BPE merge ranks (only 150K subwords)</text></g>
  <text class="small accent" x="24" y="96">Merges can span words. Ranks miss the power law.</text>
  <g class="node plain"><rect x="24" y="112" width="280" height="32" rx="4"/><text class="mid" x="164" y="128">Raw sequence likelihood as the weight</text></g>
  <text class="small accent" x="24" y="160">Long words lose out. The scales don't match.</text>
  <g class="node plain"><rect x="24" y="176" width="280" height="32" rx="4"/><text class="mid" x="164" y="192">Prompt “在计算机科学中，”</text></g>
  <text class="small accent" x="24" y="224">Common function words get a boost from the prior.</text>

  <text class="caps" x="368" y="28">CALIBRATED PIPELINE</text>
  <g class="node blue"><rect x="368" y="48" width="312" height="32" rx="4"/><text class="mid" x="524" y="64">1. Read token probabilities from the BPE trie</text></g>
  <path class="edge" d="M524 80 V96" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="368" y="98" width="312" height="32" rx="4"/><text class="mid" x="524" y="114">2. Fit 100K anchors and restore the variance</text></g>
  <path class="edge" d="M524 130 V146" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="368" y="148" width="312" height="32" rx="4"/><text class="mid" x="524" y="164">3. Use paired prompts for a domain boost</text></g>
  <path class="edge" d="M524 180 V196" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="394" y="198" width="260" height="34" rx="17"/><text class="mid" x="524" y="215">Static dictionaries and .gram</text></g>
</svg>
<svg viewBox="0 0 340 500">
  <rect class="panel" x="0" y="0" width="340" height="238" rx="12"/>
  <rect class="panel" x="0" y="252" width="340" height="248" rx="12"/>
  <text class="caps" x="20" y="26">NAIVE APPROACHES</text>
  <g class="node plain"><rect x="20" y="44" width="300" height="30" rx="4"/><text class="mid" x="170" y="59">BPE merge ranks (only 150K subwords)</text></g>
  <text class="small accent" x="20" y="90">Merges can span words. Ranks miss the power law.</text>
  <g class="node plain"><rect x="20" y="106" width="300" height="30" rx="4"/><text class="mid" x="170" y="121">Log likelihood penalizes long words</text></g>
  <text class="small accent" x="20" y="152">Scores differ in scale from Wanxiang and ECDICT.</text>
  <g class="node plain"><rect x="20" y="168" width="300" height="30" rx="4"/><text class="mid" x="170" y="183">One domain prompt boosts 的 and 问题</text></g>
  <text class="small accent" x="20" y="214">The baseline probability is still in the score.</text>

  <text class="caps" x="20" y="278">CALIBRATED PIPELINE</text>
  <g class="node blue"><rect x="20" y="296" width="300" height="32" rx="4"/><text class="mid" x="170" y="312">1. Score the BPE trie (2.03× compression)</text></g>
  <path class="edge" d="M170 328 V342" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="20" y="344" width="300" height="32" rx="4"/><text class="mid" x="170" y="360">2. Fit 100K anchors and restore the variance</text></g>
  <path class="edge" d="M170 376 V390" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="20" y="392" width="300" height="32" rx="4"/><text class="mid" x="170" y="408">3. Use paired prompts for a domain boost</text></g>
  <path class="edge" d="M170 424 V438" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="30" y="440" width="280" height="34" rx="17"/><text class="mid" x="170" y="457">Static dictionaries and .gram</text></g>
</svg>
```

### Sharing Prefixes Across 2.25 Million Entries

Running `Qwen3-14B-Base` separately on 2.255 million Chinese entries would take a lot of compute. But many entries start the same way.

Consider `"注意力"` (“attention”), `"注意力机制"` (“attention mechanism”), `"注意力权重"` (“attention weights”), and `"注意力分数"` (“attention scores”). Up to `"注意力"` the input is always `"日常与百科常见词条：注意力"`. The causal mask in an autoregressive Transformer prevents earlier tokens from seeing later ones. At `"注意力"`, the hidden state and the next-token distribution are **identical** for all four entries.

Before sending anything to the GPU, I merged all the proper prefixes into a **trie of byte-pair encoding (BPE) tokens**.
- Each shared prefix corresponds to a single node. The Transformer only has to score it once.
- At the `"注意力"` node, I run `lm_head` once and read off the probabilities of `"机制"`, `"权重"`, and `"分数"` from the same distribution.
- I send only the paths to leaves to the GPU, grouped by length. Every sequence in a batch is the same length, so no compute goes to `pad` tokens.

The trie reduced 2,254,614 entries to 1,110,808 leaf paths, a compression ratio of $2.03\times$. A single RTX A6000 scored 737 words per second. The maximum absolute error against independent forward passes was `0.040`.

After writing the calibrated weights back to the dictionaries, I removed duplicates across files and the 574,000 zero-weight rows in `easy_en`. The compiled `build/*.bin` files shrank from `296.0 MiB` to `170.4 MiB`, a reduction of $42.4\%$.

```sketch title="The Transformer scores each shared prefix in the BPE trie once" note="The trie reduced 2,254,614 Chinese entries to 1,110,808 maximal proper prefixes (2.03× compression). The maximum absolute error against scoring each word separately was 0.040."
<svg viewBox="0 0 704 220">
  <rect class="panel" x="0" y="0" width="704" height="220" rx="12"/>
  <text class="caps" x="24" y="28">PREFIX-TRIE TEACHER FORCING</text>
  <g class="node blue"><rect x="24" y="92" width="128" height="36" rx="4"/><text class="mid" x="88" y="110">Context C</text></g>
  <path class="edge" d="M152 110 H194" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="198" y="92" width="96" height="36" rx="4"/><text class="mid" x="246" y="110">注意力</text></g>
  <path class="edge" d="M294 110 H324 V58 H356" marker-end="url(#arrow)"/>
  <path class="edge" d="M294 110 H356" marker-end="url(#arrow)"/>
  <path class="edge" d="M294 110 H324 V162 H356" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="360" y="42" width="96" height="32" rx="4"/><text class="mid" x="408" y="58">机制</text></g>
  <g class="node teal"><rect x="360" y="94" width="96" height="32" rx="4"/><text class="mid" x="408" y="110">权重</text></g>
  <g class="node teal"><rect x="360" y="146" width="96" height="32" rx="4"/><text class="mid" x="408" y="162">分数</text></g>
  <rect class="window" x="484" y="38" width="196" height="146" rx="8"/>
  <text class="small b ink" x="500" y="64">Sparse gather on the GPU</text>
  <text class="small mute" x="500" y="88">At 注意力, compute</text>
  <text class="small mute" x="500" y="108">lm_head + logsumexp once</text>
  <text class="small mute" x="500" y="128">for all outgoing edges.</text>
  <text class="small teal b" x="500" y="156">737 words/s on one A6000</text>
  <text class="small mute" x="24" y="198">Batching paths of equal length avoids wasting compute on padding.</text>
</svg>
<svg viewBox="0 0 340 310">
  <rect class="panel" x="0" y="0" width="340" height="310" rx="12"/>
  <text class="caps" x="20" y="26">PREFIX-TRIE SCORING</text>
  <g class="node blue"><rect x="20" y="44" width="124" height="32" rx="4"/><text class="mid" x="82" y="60">Context C</text></g>
  <path class="edge" d="M144 60 H176" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="180" y="44" width="140" height="32" rx="4"/><text class="mid" x="250" y="60">Prefix 注意力</text></g>
  <path class="edge" d="M250 76 V96 H70 V112" marker-end="url(#arrow)"/>
  <path class="edge" d="M250 76 V96 H170 V112" marker-end="url(#arrow)"/>
  <path class="edge" d="M250 76 V96 H270 V112" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="24" y="116" width="92" height="30" rx="4"/><text class="mid" x="70" y="131">机制</text></g>
  <g class="node teal"><rect x="124" y="116" width="92" height="30" rx="4"/><text class="mid" x="170" y="131">权重</text></g>
  <g class="node teal"><rect x="224" y="116" width="92" height="30" rx="4"/><text class="mid" x="270" y="131">分数</text></g>
  <rect class="window" x="20" y="166" width="300" height="122" rx="8"/>
  <text class="small b ink" x="36" y="190">2.255M words → 1.111M leaf paths</text>
  <text class="small mute" x="36" y="214">One lm_head + logsumexp per shared node</text>
  <text class="small mute" x="36" y="236">Sparse gather on the GPU, no padding</text>
  <text class="small teal b" x="36" y="262">One A6000 · 737 words/s · max error 0.040</text>
</svg>
```

---

## Boosting CS and AI Terms Without Disturbing Everyday Words

With the general frequencies calibrated, I wanted to make one adjustment. I spend a lot of time writing code and technical documentation, so I'd like terms like `"算子融合"` (“operator fusion”), `"推测解码"` (“speculative decoding”), `"前缀树"` (“trie”), and `"幂等性"` (“idempotence”) to rank a little higher.

### Why a Single Domain Prompt Fails

The obvious thing to try is a domain prompt like “In computer science,” written in Chinese.

`"在计算机科学中，"`

Then weight each entry by $\ln P(w \mid \text{“在计算机科学中，”})$.

In practice, the most likely continuations are still common words like `"的"`, `"问题"` (“problem”), `"方法"` (“method”), `"可以"` (“can”), and `"一个"` (“a”). The absolute probability after a single prompt reflects both how relevant a word is to computer science and how common it is in Chinese. Using that probability as a bonus boosts everyday function words too, throwing off ordinary sentences.

### Canceling the Prior With Two Matched Prompts

To isolate the effect of the domain, I wrote two prompts with **the same grammatical structure**.
- Domain context $C_{\text{CS}}$ — `"计算机科学与人工智能术语："` (“Computer science and AI terms”)
- General context $C_{\text{gen}}$ — `"日常与百科常见词条："` (“Common entries from everyday life and encyclopedias”)

I ran the trie once after each prompt and took **the difference between the two log probabilities** for every word. Expand the ratio using Bayes' rule, $P(w \mid C) = P(C \mid w)P(w)/P(C)$, and the word's prior $P(w)$ cancels out.

$$
\Delta_{\text{CS}}(w) = \ln \frac{P(w \mid C_{\text{CS}})}{P(w \mid C_{\text{gen}})} = \ln \frac{P(C_{\text{CS}} \mid w)\,P(w)}{P(C_{\text{gen}} \mid w)\,P(w)} + \text{const} = \ln \frac{P(C_{\text{CS}} \mid w)}{P(C_{\text{gen}} \mid w)} + \text{const}
$$

Subtracting the logs is equivalent to dividing the probabilities. We can now ask **how many times more likely the word becomes when we switch from a general context to computer science**.
- **Everyday words** like `"问题"` and `"方法"` are common in both contexts. The ratio is close to $1$, so $\Delta_{\text{CS}} \approx 0$ and they get no bonus.
- **Popular terms from other domains** like `"原神"` and `"B站"` (Bilibili) are common in the general context but much less likely in a list of computer science terms. The differences were negative, $-3.50$ for `"原神"` and $-2.64$ for `"B站"`. They get no bonus either.
- **CS and AI terms** are relatively rare in the general context and much more likely in the domain context. I measured $+7.56$ for `"算子融合"`, $+6.12$ for `"前缀树"`, $+4.24$ for `"推测解码"`, $+4.21$ for `"幂等性"`, and $+2.57$ for `"零拷贝"` (“zero-copy”).

### A Capped Bonus Above a Threshold

To preserve the ordering of everyday words, I trained the regression model using only features from the general context $C_{\text{gen}}$.

A word gets a bonus only if $\Delta_{\text{CS}}(w) > 1.3\text{ nats}$. In other words, it has to be more than $e^{1.3} \approx 3.7$ times as likely in the CS context. Above that threshold, I add a linear bonus to the $\log_{10}$ of the general weight. I cap it at $+0.54$, or about $3.5$ times the original weight.

$$
\text{tilt}(w) = \text{clip}\!\big((\Delta_{\text{CS}}(w) - 1.3) \times 0.135,\; 0,\; 0.54\big)
$$

That raised `"算子融合"` from `79` to `278`, `"前缀树"` from `51` to `178`, and `"推测解码"` from `48` to `122`. Everyday words, wiki entries, and terms from games and anime with $\Delta_{\text{CS}} \le 1.3$ kept their weights. For instance, `"原神"` stayed at `11,889` and `"朗格汉斯细胞"` at `5`.

I also used $\Delta_{\text{CS}}(w) \ge 2.5$ to pick out `1,463` technical terms from the core dictionaries automatically. I added `523` recent terms for which I'd checked the readings of characters with multiple pronunciations, including `模[mó]型`, `量[liàng]化`, `可重[chóng]入`, `幂[mì]等`, and `栈[zhàn]帧`. Together they make up the `1,986` entries in a separate dictionary, `cs_ai.dict.yaml`.

```sketch title="The log ratio between matched prompts cancels out the word's prior" note="The signed values are differences in log probability measured with Qwen3-14B-Base, in nats."
<svg viewBox="0 0 704 218">
  <rect class="panel" x="0" y="0" width="704" height="218" rx="12"/>
  <text class="caps" x="24" y="28">MATCHED PROMPTS AND THE LOG PROBABILITY RATIO</text>
  <g class="node blue"><rect x="20" y="46" width="268" height="34" rx="4"/><text class="mid" x="154" y="63">CS · 计算机科学与人工智能术语：</text></g>
  <g class="node plain"><rect x="20" y="92" width="268" height="34" rx="4"/><text class="mid" x="154" y="109">General · 日常与百科常见词条：</text></g>
  <path class="edge" d="M288 63 H306 V86 H320" marker-end="url(#arrow)"/>
  <path class="edge" d="M288 109 H306 V86 H320" marker-end="url(#arrow)"/>
  <g class="node orange"><rect x="324" y="66" width="168" height="40" rx="4"/><tex class="mid" x="408" y="86" width="136">\Delta_{\text{CS}} = \ln \frac{P(w \mid C_{\text{CS}})}{P(w \mid C_{\text{gen}})}</tex></g>
  <path class="edge" d="M492 86 H504 V58 H514" marker-end="url(#arrow)"/>
  <path class="edge" d="M492 86 H504 V116 H514" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="518" y="42" width="166" height="32" rx="4"/><text class="mid" x="601" y="58">算子融合 +7.56 → ×3.5</text></g>
  <g class="node plain"><rect x="518" y="100" width="166" height="32" rx="4"/><text class="mid" x="601" y="116">原神 -3.50 → ×1.0</text></g>
  <text class="small mute" x="24" y="162">1,463 terms with a log ratio ≥ 2.5 from the core dictionaries + 523 terms with manually checked readings</text>
  <text class="small mute" x="24" y="184">cs_ai.dict.yaml holds 1,986 terms, including 推测解码, 分页注意力, 双数组字典树, and KV缓存.</text>
</svg>
<svg viewBox="0 0 340 336">
  <rect class="panel" x="0" y="0" width="340" height="336" rx="12"/>
  <text class="caps" x="20" y="26">DOMAIN BOOST</text>
  <g class="node blue"><rect x="20" y="42" width="276" height="30" rx="4"/><text class="mid" x="158" y="57">CS · 计算机科学与人工智能术语：</text></g>
  <g class="node plain"><rect x="20" y="80" width="276" height="30" rx="4"/><text class="mid" x="158" y="95">General · 日常与百科常见词条：</text></g>
  <path class="edge" d="M296 57 H312 V95 H296"/>
  <path class="edge" d="M312 76 H320 V124 H170 V136" marker-end="url(#arrow)"/>
  <g class="node orange"><rect x="20" y="140" width="300" height="40" rx="4"/><tex class="mid" x="170" y="160" width="256">\Delta_{\text{CS}} = \ln P(w\mid C_{\text{CS}}) - \ln P(w\mid C_{\text{gen}})</tex></g>
  <path class="edge" d="M170 180 V194 H92 V206" marker-end="url(#arrow)"/>
  <path class="edge" d="M170 180 V194 H248 V206" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="20" y="210" width="144" height="32" rx="4"/><text class="mid" x="92" y="226">算子融合 +7.56</text></g>
  <g class="node plain"><rect x="176" y="210" width="144" height="32" rx="4"/><text class="mid" x="248" y="226">原神 -3.50</text></g>
  <text class="small teal b" x="58" y="260">Boost ×3.5</text>
  <text class="small mute" x="214" y="260">Same ×1.0</text>
  <text class="small mute" x="20" y="290">1,986 terms from mining and manual review</text>
  <text class="small mute" x="20" y="312">Packaged separately as cs_ai.dict.yaml</text>
</svg>
```

---

## Distilling a `.gram` Model Directly From the Language Model

The new dictionary weights work well when I type one word at a time. For whole sentences, Rime still needs the `.gram` model to decide which words go together.

We want to store pointwise mutual information for each pair $(w_1, w_2)$.

$$
\text{PMI}(w_1, w_2) = \ln P(w_2 \mid w_1) - \ln P(w_2)
$$

A pair counts as a strong collocation if seeing $w_1$ makes $w_2$ much more likely than it is on its own.

### Reading the `lm_head` Output Directly

I could have had the model generate hundreds of millions of characters of text, segmented the text with `jieba`, and run KenLM on the result. That would take a long time and bring back the segmentation bias we saw in the original grammar model.

Feed a context word $w_1$ into `Qwen3-14B-Base`. Take the hidden state $h(w_1)$ at the end of the word, multiply by the output matrix `lm_head`, and apply softmax. **The resulting 151,936-dimensional vector gives the model's conditional probability for every vocabulary token after $w_1$.**

Scoring each possible continuation $w_2$ in a separate forward pass after $w_1$ would take 4.5 billion passes for 50,000 context words and 90,000 continuations. But when I looked at the roughly 90,000 most common entries in my Chinese dictionaries, I found a useful pattern.
- **`16,950` common words are single tokens** in Qwen3's vocabulary. I'll call this set $\mathcal{V}_1$. Examples include `"传播"`, `"机制"`, `"命中"`, and `"分析"`.
- **`65,005` more words consist of exactly two tokens**. I'll call this set $\mathcal{V}_2$. For example, `"解码"` (“decoding”) splits into `["解", "码"]`.

That lets us get PMI for billions of pairs directly from `lm_head` in three steps.

1. **Score 850 million pairs with a single matrix slice for one-token continuations ($w_2 \in \mathcal{V}_1$).**

   I used the `50,000` most frequent core words, including all CS terms, as contexts $w_1$. A forward pass on the GPU gave me a vector of 151,936 log probabilities for each $w_1$.

   Selecting the `16,950` columns for $\mathcal{V}_1$ gave me $\ln P(w_2 \mid w_1)$ for all 16,950 one-token words at once. I then subtracted each word's log prior $\ln P(w_2)$, measured without context. **One RTX A6000 computed PMI for $50{,}000 \times 16{,}950 \approx 8.5 \times 10^8$ pairs in under 2 minutes.** I never had to concatenate the words and rerun the model.

2. **Take one extra step for promising first tokens of two-token continuations ($w_2 = (t_1, t_2) \in \mathcal{V}_2$).**

   For a word made up of two tokens $(t_1, t_2)$, the conditional log probability is $\ln P(t_1 \mid w_1) + \ln P(t_2 \mid w_1, t_1)$.

   We **already have** $\ln P(t_1 \mid w_1)$ from the first step. For each $w_1$, I picked the top few first tokens $t_1$ in $\mathcal{V}_2$ by probability and PMI. I advanced only those $(w_1, t_1)$ pairs by one token. That left just `145,079` short sequences to process. On the A6000, it took about 6 minutes to read off the probabilities of all the corresponding second tokens $t_2$.

3. **Sum punctuation probabilities to get sentence-ending markers (`词$`).**

   From each $w_1$ vector in the first step, I summed the probabilities of `、`, `。`, `！`, `？`, `；`, `\n`, and the end-of-sequence token (EOS). This estimates how naturally the word ends a sentence. I converted the sums into `7,992` entries in Rime's `词$` format.

```sketch title="Reading one- and two-token words and sentence endings from lm_head" note="The full run took 16.6 minutes on one RTX A6000, including 565,000 homophone checks and scores for missing idioms."
<svg viewBox="0 0 704 228">
  <rect class="panel" x="0" y="0" width="704" height="228" rx="12"/>
  <text class="caps" x="24" y="28">DIRECT LOGIT MATRIX &amp; 1-STEP TREE EXPANSION</text>
  <g class="node clay"><rect x="24" y="92" width="136" height="36" rx="18"/><text class="mid" x="92" y="110">50,000 contexts</text></g>
  <path class="edge" d="M160 110 H188" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="192" y="92" width="144" height="36" rx="4"/><text class="mid" x="264" y="110">Next-token scores</text></g>
  <path class="edge" d="M336 110 H366 V54 H396" marker-end="url(#arrow)"/>
  <path class="edge" d="M336 110 H396" marker-end="url(#arrow)"/>
  <path class="edge" d="M336 110 H366 V166 H396" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="400" y="38" width="280" height="32" rx="4"/><text class="mid" x="540" y="54">One token · 850M pairs in 2 minutes</text></g>
  <g class="node plain"><rect x="400" y="94" width="280" height="32" rx="4"/><text class="mid" x="540" y="110">One extra step → two-token words</text></g>
  <g class="node violet"><rect x="400" y="150" width="280" height="32" rx="4"/><text class="mid" x="540" y="166">Sum punctuation → 7,992 endings ($)</text></g>
  <text class="small mute" x="24" y="206">Require cond_lp ≥ -5.65 and PMI ≥ 2.35 so unlikely pairs still incur the -6.0 miss penalty.</text>
</svg>
<svg viewBox="0 0 340 330">
  <rect class="panel" x="0" y="0" width="340" height="330" rx="12"/>
  <text class="caps" x="20" y="26">DIRECT LOGIT EXPANSION</text>
  <g class="node clay"><rect x="20" y="44" width="136" height="32" rx="16"/><text class="mid" x="88" y="60">50,000 contexts</text></g>
  <path class="edge" d="M156 60 H182" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="186" y="44" width="134" height="32" rx="4"/><text class="mid" x="253" y="60">Next-token scores</text></g>
  <path class="edge" d="M253 76 V96 H18 V218"/>
  <path class="edge" d="M18 134 H32" marker-end="url(#arrow)"/>
  <path class="edge" d="M18 176 H32" marker-end="url(#arrow)"/>
  <path class="edge" d="M18 218 H32" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="36" y="118" width="284" height="32" rx="4"/><text class="mid" x="178" y="134">One-token lookup · 850M pairs</text></g>
  <g class="node plain"><rect x="36" y="160" width="284" height="32" rx="4"/><text class="mid" x="178" y="176">1 extra step for two-token words</text></g>
  <g class="node violet"><rect x="36" y="202" width="284" height="32" rx="4"/><text class="mid" x="178" y="218">Sum punctuation → 7,992 endings ($)</text></g>
  <text class="small mute" x="20" y="264">Require cond_lp ≥ -5.65 and PMI ≥ 2.35.</text>
  <text class="small mute" x="20" y="286">Unlikely pairs still incur the -6.0 miss penalty.</text>
  <text class="small teal b" x="20" y="308">16.6 minutes total on one A6000</text>
</svg>
```

### Why This Keeps Idioms and Filters Out Typos

- **Segmentation no longer determines the scale.** We skip `jieba` and the separate multipliers for 1-grams and 3-grams. Whether we're scoring a word pair or a four-character idiom, we map the model's conditional log probabilities and PMI to the same integer range.
- **Homophone errors rarely score highly.** In the `lm_head` distribution from `Qwen3-14B-Base`, the correct forms (`"反向"+"传播"`, `"强"+"连通"`, `"川流不息"`, `"再接再厉"`) have much higher conditional probabilities than their misspellings (`"方向"+"传播"`, `"强"+"联通"`, `"穿流不息"`, `"再接再励"`). That keeps the typos out of the top candidates.
- **Recent technical expressions make it in.** Pairs like `"推测"+"解码"` (“speculative decoding”), `"缓存"+"命中"` (“cache hit”), `"分页"+"注意力"` (“paged attention”), and `"算子"+"融合"` (“operator fusion”) were too rare in the older web corpus. All four have high PMI under the 14B model, so we can extract them directly.

### Why the `-6.0` Miss Penalty Calls for a Strict Cutoff

I now had a bonus for each word pair $(w_1, w_2)$, based mainly on $\text{PMI}$ with a small adjustment for fluency. How should I store it in `.gram`?

The double-array trie in `librime-octagram` uses the concatenated string `w1w2` as its key, for example `"反向传播"` or `"推测解码"`. The value is a positive integer $v = \text{round}\big((14.0 + \text{bonus}) \times 10000\big)$. With the default `collocation_penalty = -14.0`, Rime converts a hit back into a log score at runtime as follows.

$$
s_{\text{hit}} = -14.0 + \frac{v}{10000}
$$

If the pair **is missing from `.gram`**, the lookup returns `-1` and Rime applies a fixed penalty of **`non_collocation_penalty = -6.0`**.

That creates a big gap between a hit and a miss. Suppose I give a pair a modest bonus of $+1.5$, stored as `155,000`. Just getting into the table gives it a **$+7.5$ log-point advantage over a missing pair, equivalent to multiplying its probability by about $1{,}800$**.

In my first experiment I used a fairly loose cutoff, $\ln P(w_2 \mid w_1) \ge -8.0$. Plenty of plausible but uncommon pairs got into the `53.6 MiB` file. Once they cleared the `-6.0` penalty, they could compete with much more natural combinations. Top-1 accuracy on the test set was just `83.80%`.

I tightened the cutoff to **$\ln P(w_2 \mid w_1) \ge -5.65$ and $\text{PMI}(w_1, w_2) \ge 2.35$**. Only strong collocations made it into the table. Everything else still incurred the `-6.0` penalty. The distilled model, `qwen14b-zh-hans.gram`, shrank from `53.6 MiB` to **`11.4 MiB` (`1,031,842` records, `9.4 MiB` compressed)**. Top-1 accuracy rose from `83.80%` to **`90.85%`**.

### The `11.4 MiB` Distilled Model and the `385.5 MiB` Merged Model

I published the `11.4 MiB` distilled `.gram` on GitHub Releases. Building it requires no external corpus. I also wrote a C++ tool, `tools/gram_tool.cc`, to clean up my existing 400.8 MiB `wanxiang-lts-zh-hans.gram` and merge it with the new model.
1. **Look for possible homophone errors.** I scanned the original `.gram` for entries 3–6 characters long with scores $\ge 158{,}000$ that were absent from the core dictionaries. I collapsed the distinctions between retroflex and nonretroflex initials and between nasal endings in *-n* and *-ng*. Matching the resulting pronunciations against the dictionaries turned up `203,796` pairs of homophones or near-homophones.
2. **Compare per-character probabilities under the 14B model.** For each standard spelling and suspected typo, I computed the mean log probability per character, $\frac{1}{|w|} \ln P(w \mid C)$. I wanted to keep classical expressions like 秾纤适宜 that sound similar to other phrases but use entirely different characters. I removed an entry only if it differed by one or two homophones and the model assigned it a much lower probability. That eliminated **`48,178`** errors from the web corpus.
3. **Restore missing idioms and merge the tables.** I used the 14B model to score and restore dictionary idioms lost to 1-gram rounding after `jieba` segmentation. I pruned entries below `140,000` from the original model and streamed the remaining entries through a merge with 1.032 million high-PMI pairs from the 14B model. The result, `wanxiang-qwen14b-zh-hans.gram`, came to `385.5 MiB`, down from `400.8 MiB`.

```sketch title="Counting segmented text, distilling from lm_head, and cleaning the original model" note="The distilled model takes 11.4 MiB, about 1/35 the size of the 400.8 MiB original. The cleaned and merged model takes 385.5 MiB."
<svg viewBox="0 0 704 224">
  <rect class="panel" x="0" y="0" width="344" height="224" rx="12"/>
  <rect class="panel" x="360" y="0" width="344" height="224" rx="12"/>
  <text class="caps" x="24" y="28">CORPUS + JIEBA + KENLM</text>
  <g class="node plain"><rect x="24" y="48" width="296" height="32" rx="4"/><text class="mid" x="172" y="64">48 GB of web text → jieba → KenLM</text></g>
  <text class="small accent" x="24" y="102">1. Four-character idioms round to 0 as 1-grams.</text>
  <text class="small accent" x="24" y="126">2. Homophone errors score highly as 2- or 3-grams.</text>
  <text class="small accent" x="24" y="150">3. Only 6,746 end markers ($). New terms are missing.</text>
  <text class="small mute" x="24" y="192">wanxiang-lts-zh-hans.gram (400.8 MiB)</text>

  <text class="caps" x="384" y="28">LM_HEAD PMI DISTILLATION &amp; AUDIT</text>
  <g class="node blue"><rect x="384" y="48" width="296" height="32" rx="4"/><text class="mid" x="532" y="64">Compute word-pair PMI from lm_head</text></g>
  <path class="edge" d="M532 80 V96" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="384" y="100" width="296" height="32" rx="4"/><text class="mid" x="532" y="116">Distilled · 11.4 MiB (9.4 MiB .gz)</text></g>
  <path class="edge dash" d="M532 132 V148" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="384" y="152" width="296" height="32" rx="4"/><text class="mid" x="532" y="168">Cleaned and merged · 385.5 MiB</text></g>
  <text class="small mute" x="384" y="204">1.032M records · 7,992 end markers ($)</text>
</svg>
<svg viewBox="0 0 340 440">
  <rect class="panel" x="0" y="0" width="340" height="206" rx="12"/>
  <rect class="panel" x="0" y="220" width="340" height="220" rx="12"/>
  <text class="caps" x="20" y="26">CORPUS + JIEBA + KENLM</text>
  <g class="node plain"><rect x="20" y="44" width="300" height="30" rx="4"/><text class="mid" x="170" y="59">Web text → jieba → KenLM</text></g>
  <text class="small accent" x="20" y="98">1. Dictionary idioms round to 0 as 1-grams.</text>
  <text class="small accent" x="20" y="122">2. Homophone errors score highly as 2- or 3-grams.</text>
  <text class="small accent" x="20" y="146">3. Only 6,746 end markers ($). New terms are missing.</text>
  <text class="small mute" x="20" y="182">Original · 400.8 MiB (65.49M keys)</text>

  <text class="caps" x="20" y="246">LM_HEAD PMI DISTILLATION</text>
  <g class="node blue"><rect x="20" y="264" width="300" height="30" rx="4"/><text class="mid" x="170" y="279">Compute PMI from lm_head</text></g>
  <path class="edge" d="M170 294 V310" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="20" y="314" width="300" height="30" rx="4"/><text class="mid" x="170" y="329">Distilled · 11.4 MiB (9.4 MiB .gz)</text></g>
  <path class="edge dash" d="M170 344 V360" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="20" y="364" width="300" height="30" rx="4"/><text class="mid" x="170" y="379">Cleaned and merged · 385.5 MiB</text></g>
  <text class="small mute" x="20" y="416">1.032M records · 7,992 end markers ($)</text>
</svg>
```

---

## Testing Each Change in `librime`

To see how much each change mattered while typing, I wrote a C++ benchmark (`rime-qwen-freq bench`) that links dynamically against my local `librime`, `librime-octagram`, and `librime-lua`. By default it runs in an isolated temporary sandbox with an empty user dictionary (zero `userdb`). It neither reads nor changes my typing history.

The test set (`bench/bench_cases.tsv`) has 142 continuous full-pinyin inputs of at most 25 keystrokes each. I split them into six categories.

- 40 full sentences about CS or AI
- 35 compound technical terms and words with multiple readings
- 20 mixed Chinese–English inputs
- 12 cases that require context to resolve ambiguity
- 18 cases where a wiki entry or homophone competes with the intended word
- 17 everyday expressions as controls

I measured how often the intended text came up first in each of four configurations.

```plot title="How each change affected top-1 accuracy in librime" note="142 cases from bench/bench_cases.tsv, run in isolation with an empty user dictionary. With calibrated dictionaries, the 11.4 MiB distilled .gram beat the original 400.8 MiB corpus model overall."
{
  "cols": 2,
  "xlabel": "Top-1 accuracy (%)",
  "legend": [
    {"label": "Original setup", "color": "var(--stone)", "shape": "dot"},
    {"label": "+ 14B calibration", "color": "var(--blue)", "shape": "dot"},
    {"label": "14B dictionaries + distilled .gram (11.4 MiB)", "color": "var(--teal)", "shape": "dot"},
    {"label": "14B dictionaries + merged .gram", "color": "var(--clay)", "shape": "dot"}
  ],
  "panels": [
    {
      "title": "Overall top-1 accuracy (%)",
      "height": 270,
      "narrowHeight": 230,
      "x": {"domain": [0, 114], "label": null},
      "y": {"label": null, "domain": ["Baseline", "+ Calibration", "+ Distilled .gram", "+ Merged .gram"]},
      "grid": true,
      "marks": [
        {"mark": "barX", "data": [
          {"stage": "Baseline", "acc": 38.03, "c": "base"},
          {"stage": "+ Calibration", "acc": 88.73, "c": "dict"},
          {"stage": "+ Distilled .gram", "acc": 90.85, "c": "pure"},
          {"stage": "+ Merged .gram", "acc": 92.25, "c": "hyb"}
        ], "x": "acc", "y": "stage", "fill": "c", "tip": ["stage", "acc"]},
        {"mark": "text", "data": [
          {"stage": "Baseline", "acc": 38.03, "lbl": "38.0%"},
          {"stage": "+ Calibration", "acc": 88.73, "lbl": "88.7%"},
          {"stage": "+ Distilled .gram", "acc": 90.85, "lbl": "90.9%"},
          {"stage": "+ Merged .gram", "acc": 92.25, "lbl": "92.3%"}
        ], "x": "acc", "y": "stage", "text": "lbl", "dx": 22, "fill": "var(--ink)"}
      ],
      "color": {
        "domain": ["base", "dict", "pure", "hyb"],
        "range": ["var(--stone)", "var(--blue)", "var(--teal)", "var(--clay)"]
      }
    },
    {
      "title": "Top-1 accuracy by category (%)",
      "height": 270,
      "narrowHeight": 240,
      "x": {"domain": [0, 108], "label": null},
      "y": {"label": null, "domain": ["CS sentences", "CS terms", "Mixed input", "Context", "Homophones", "Everyday"]},
      "grid": true,
      "marks": [
        {"mark": "link", "data": [
          {"cat": "CS sentences", "x1": 22.5, "x2": 95.0},
          {"cat": "CS terms", "x1": 40.0, "x2": 100.0},
          {"cat": "Mixed input", "x1": 5.0, "x2": 100.0},
          {"cat": "Context", "x1": 41.7, "x2": 83.3},
          {"cat": "Homophones", "x1": 44.4, "x2": 77.8},
          {"cat": "Everyday", "x1": 100.0, "x2": 100.0}
        ], "x1": "x1", "x2": "x2", "y1": "cat", "y2": "cat", "stroke": "var(--line)", "strokeWidth": 2},
        {"mark": "dot", "data": [
          {"cat": "CS sentences", "v": 22.5},
          {"cat": "CS terms", "v": 40.0},
          {"cat": "Mixed input", "v": 5.0},
          {"cat": "Context", "v": 41.7},
          {"cat": "Homophones", "v": 44.4},
          {"cat": "Everyday", "v": 100.0}
        ], "x": "v", "y": "cat", "fill": "var(--stone)", "r": 4.5, "tip": ["cat", "v"]},
        {"mark": "dot", "data": [
          {"cat": "CS sentences", "v": 85.0},
          {"cat": "CS terms", "v": 100.0},
          {"cat": "Mixed input", "v": 100.0},
          {"cat": "Context", "v": 83.3},
          {"cat": "Homophones", "v": 77.8},
          {"cat": "Everyday", "v": 94.1}
        ], "x": "v", "y": "cat", "dy": -3.2, "fill": "var(--teal)", "r": 4.2, "tip": ["cat", "v"]},
        {"mark": "dot", "data": [
          {"cat": "CS sentences", "v": 95.0},
          {"cat": "CS terms", "v": 100.0},
          {"cat": "Mixed input", "v": 100.0},
          {"cat": "Context", "v": 83.3},
          {"cat": "Homophones", "v": 61.1},
          {"cat": "Everyday", "v": 100.0}
        ], "x": "v", "y": "cat", "dy": 3.2, "fill": "var(--clay)", "r": 4.5, "tip": ["cat", "v"]}
      ]
    }
  ]
}
```

1. **Calibration and the CS/AI boost raised top-1 accuracy from `38.03%` to `88.73%`.** I put 2.255 million extra and mixed-language entries on Wanxiang's scale and applied the `cs_ai` bonus. All 35 CS terms and 20 mixed Chinese–English inputs came up first (`100.0%`). Accuracy on full CS sentences rose from `22.5%` (9/40) to `82.5%` (33/40).

2. **The `11.4 MiB` distilled `.gram` beat the `400.8 MiB` corpus model, `90.85%` to `88.73%`.** I extracted `qwen14b-zh-hans.gram` directly from the output layer of `Qwen3-14B-Base`, with no external corpus. At $1/35$ the size of the original, it did better on homophones (`77.8%` vs. `66.7%`), contextual disambiguation (`83.3%` vs. `75.0%`), and full CS sentences (`85.0%` vs. `82.5%`). It missed one everyday expression, scoring `16/17` in that category.

3. **The distilled and merged models have different strengths, with overall scores of `90.85%` and `92.25%`.** The merged model retains the large corpus's coverage of everyday phrases. It reached `95.0%` on full CS sentences (38/40), got back to `100.0%` on everyday expressions (17/17), and achieved `97.79%` character accuracy. On homophones, though, it scored `61.1%` (11/18), below the distilled model's `77.8%` (14/18).

   The cleanup only removed misspellings outside the dictionaries. Errors made of valid words survived in the original trie because they're common on the web. One example is `"说话直接了当"`, where the idiom should be `"直截了当"` (“straightforward”). Another is `"损失已经熟练了"`, where `"熟练"` (“proficient”) takes the place of the similar-sounding `"收敛"` (“converged”). The distilled 14B model avoided these errors.

### Downloads and Reproduction

The code, benchmark, dictionaries, and standalone grammar model I built with `Qwen3-14B-Base` are at [mizorewww/rime-qwen-freq](https://github.com/mizorewww/rime-qwen-freq). To use them without running the model, download the files you need from [Releases](https://github.com/mizorewww/rime-qwen-freq/releases/latest), such as `qwen14b-zh-hans.gram.gz`, `cs_ai.dict.yaml.gz`, and `zhwiki.dict.yaml.gz`. Unpack them in your Rime directory and redeploy.

To run the pipeline on your own dictionaries, use the commands below. To target another field, just change `--domain-prompt`.

```bash
git clone https://github.com/mizorewww/rime-qwen-freq.git
cd rime-qwen-freq
pip install -e ".[score]"
c++ -O3 -std=c++17 tools/gram_tool.cc -o gram_tool

# 1. Inspect and calibrate Rime dictionaries. Set the field with --domain-prompt.
rime-qwen-freq inspect
rime-qwen-freq run --model Qwen/Qwen3-14B-Base \
  --domain-prompt "计算机科学与人工智能术语：" \
  --general-prompt "日常与百科常见词条：" --deploy

# 2. Distill and compile a standalone .gram model.
rime-qwen-freq distill-ngram -o ngrams.tsv.gz --model Qwen/Qwen3-14B-Base
gunzip -k ngrams.tsv.gz && ./gram_tool build ngrams.tsv qwen14b-zh-hans.gram

# 3. Benchmark librime in a sandbox with an empty userdb.
rime-qwen-freq bench --rime-dir ~/Library/Rime --schema rime_mint
```
