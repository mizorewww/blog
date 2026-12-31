---
title: "在 M3 Max 上让 Qwen4 跑到 350 tok/s"
subtitle: "多算胜，少算不胜"
subtitle_source: "孙武《孙子兵法·始计篇》"
subtitle_url: "https://zh.wikisource.org/zh-hans/%E5%AD%AB%E5%AD%90%E5%85%B5%E6%B3%95#%E5%A7%8B%E8%A8%88%E7%AC%AC%E4%B8%80"
description: "在 Splash 的基础上改了改投机解码，让 Qwen4 在 M3 Max 上跑 SWE 任务时达到 350 tok/s 左右。"
date: 2026-12-30
tag: "技术"
tags:
  - "llm"
  - "Qwen4"
  - "Apple Silicon"
  - "投机解码"
  - "agent"
---

最近想看看自己的 M3 Max 跑 Qwen4 到底能有多快。

在 Splash 的基础上改了改投机解码，最后在 SWE 相关的任务上跑到了 350 tok/s 左右。

## 一、投机解码

假设要补全一行 Python，Qwen 已经写到了 `return`，接下来要写 `a + b`。为了方便，先把 `a`、`+`、`b` 各算作一个 token。

平时 Qwen 得跑三次。先写出 `a`，读到 `return a` 才写出 `+`，再读到 `return a +`，写出 `b`。

如果有个小模型先猜了一版 `a + c` 呢？

Qwen 可以一次检查三个位置。前两个猜对了，第三个位置 Qwen 自己选的是 `b`，那就留下 `a +`，接上 `b`。同样写出 `a + b`，这次 Qwen 只跑了一遍。

这就是投机解码（speculative decoding）。花一点时间打草稿，换大模型少跑几遍。要是第一个就猜错了，这一轮只写出大模型自己选的那个 token，打草稿的时间就白花了。

### 为什么能一次检查三个位置？

把已经写好的 `return` 和草稿 `a + c` 一起送给 Qwen。输入矩阵里每个 token 占一行，每行都预测下一个 token。图里的 $x_t$ 代表刚写好的 `return`。

```sketch title="猜错第三个，为什么还能写出三个？" note="蓝色为每行在因果掩码下能看见的输入前缀；青色为猜中保留的词；砖红色为首个分歧处的目标模型纠错词；最后一行因读过错误草稿 c 而作废。"
<svg viewBox="0 0 704 252">
  <rect class="panel" x="0" y="0" width="704" height="252" rx="12"/>
  <text class="caps" x="24" y="28">送入行</text>
  <text class="mid caps" x="253" y="28">因果掩码下可见的输入前缀</text>
  <text class="mid caps" x="462" y="28">目标输出</text>
  <text class="caps" x="504" y="28">判定</text>

  <tex class="mid" x="48" y="62">x_t</tex>
  <g class="node blue"><rect x="112" y="46" width="66" height="32" rx="5"/><tex class="mid" x="145" y="62">x_t</tex></g>
  <g class="node"><rect x="184" y="46" width="66" height="32" rx="5"/></g>
  <g class="node"><rect x="256" y="46" width="66" height="32" rx="5"/></g>
  <g class="node"><rect x="328" y="46" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 62 H438" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="442" y="46" width="40" height="32" rx="5"/><tex class="mid" x="462" y="62">a</tex></g>
  <text class="b" x="504" y="62">接受 a</text>

  <tex class="mid" x="48" y="106">a</tex>
  <g class="node blue"><rect x="112" y="90" width="66" height="32" rx="5"/><tex class="mid" x="145" y="106">x_t</tex></g>
  <g class="node blue"><rect x="184" y="90" width="66" height="32" rx="5"/><tex class="mid" x="217" y="106">a</tex></g>
  <g class="node"><rect x="256" y="90" width="66" height="32" rx="5"/></g>
  <g class="node"><rect x="328" y="90" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 106 H438" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="442" y="90" width="40" height="32" rx="5"/><tex class="mid" x="462" y="106">+</tex></g>
  <text class="b" x="504" y="106">接受 +</text>

  <tex class="mid" x="48" y="150">+</tex>
  <g class="node blue"><rect x="112" y="134" width="66" height="32" rx="5"/><tex class="mid" x="145" y="150">x_t</tex></g>
  <g class="node blue"><rect x="184" y="134" width="66" height="32" rx="5"/><tex class="mid" x="217" y="150">a</tex></g>
  <g class="node blue"><rect x="256" y="134" width="66" height="32" rx="5"/><tex class="mid" x="289" y="150">+</tex></g>
  <g class="node"><rect x="328" y="134" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 150 H438" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="442" y="134" width="40" height="32" rx="5"/><tex class="mid" x="462" y="150">b</tex></g>
  <text class="b accent" x="504" y="150">拒绝 c，改用 b</text>

  <tex class="mid" x="48" y="194">c</tex>
  <g class="node plain"><rect x="112" y="178" width="66" height="32" rx="5"/><tex class="mid" x="145" y="194">x_t</tex></g>
  <g class="node plain"><rect x="184" y="178" width="66" height="32" rx="5"/><tex class="mid" x="217" y="194">a</tex></g>
  <g class="node plain"><rect x="256" y="178" width="66" height="32" rx="5"/><tex class="mid" x="289" y="194">+</tex></g>
  <g class="node plain"><rect x="328" y="178" width="66" height="32" rx="5"/><tex class="mid" x="361" y="194">c</tex></g>
  <path class="edge dash" d="M402 194 H438" marker-end="url(#arrow)"/>
  <g class="node"><rect x="442" y="178" width="40" height="32" rx="5"/><tex class="mid" x="462" y="194">\cdots</tex></g>
  <text class="small mute" x="504" y="194">已读到 c，丢弃</text>

  <text class="mid small" x="352" y="232">第三行只能看到 return a +，Qwen 预测的下一个 token 是 b。</text>
</svg>
<svg viewBox="0 0 340 256">
  <rect class="panel" x="0" y="0" width="340" height="256" rx="12"/>
  <text class="caps" x="16" y="26">输入</text>
  <text class="mid caps" x="128" y="26">可见前缀</text>
  <text class="mid caps" x="228" y="26">输出</text>
  <text class="caps" x="262" y="26">判定</text>

  <tex class="mid" x="30" y="60">x_t</tex>
  <g class="node blue"><rect x="60" y="44" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="59">x_t</tex></g>
  <g class="node"><rect x="95" y="44" width="31" height="30" rx="4"/></g>
  <g class="node"><rect x="130" y="44" width="31" height="30" rx="4"/></g>
  <g class="node"><rect x="165" y="44" width="31" height="30" rx="4"/></g>
  <path class="edge" d="M198 59 H209" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="213" y="44" width="30" height="30" rx="4"/><tex class="mid" x="228" y="59">a</tex></g>
  <text class="small b" x="254" y="59">接受 a</text>

  <tex class="mid" x="30" y="102">a</tex>
  <g class="node blue"><rect x="60" y="86" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="101">x_t</tex></g>
  <g class="node blue"><rect x="95" y="86" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="101">a</tex></g>
  <g class="node"><rect x="130" y="86" width="31" height="30" rx="4"/></g>
  <g class="node"><rect x="165" y="86" width="31" height="30" rx="4"/></g>
  <path class="edge" d="M198 101 H209" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="213" y="86" width="30" height="30" rx="4"/><tex class="mid" x="228" y="101">+</tex></g>
  <text class="small b" x="254" y="101">接受 +</text>

  <tex class="mid" x="30" y="144">+</tex>
  <g class="node blue"><rect x="60" y="128" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="143">x_t</tex></g>
  <g class="node blue"><rect x="95" y="128" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="143">a</tex></g>
  <g class="node blue"><rect x="130" y="128" width="31" height="30" rx="4"/><tex class="mid" x="145.5" y="143">+</tex></g>
  <g class="node"><rect x="165" y="128" width="31" height="30" rx="4"/></g>
  <path class="edge" d="M198 143 H209" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="213" y="128" width="30" height="30" rx="4"/><tex class="mid" x="228" y="143">b</tex></g>
  <text class="small b accent" x="254" y="143">改用 b</text>

  <tex class="mid" x="30" y="186">c</tex>
  <g class="node plain"><rect x="60" y="170" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="185">x_t</tex></g>
  <g class="node plain"><rect x="95" y="170" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="185">a</tex></g>
  <g class="node plain"><rect x="130" y="170" width="31" height="30" rx="4"/><tex class="mid" x="145.5" y="185">+</tex></g>
  <g class="node plain"><rect x="165" y="170" width="31" height="30" rx="4"/><tex class="mid" x="180.5" y="185">c</tex></g>
  <path class="edge dash" d="M198 185 H209" marker-end="url(#arrow)"/>
  <g class="node"><rect x="213" y="170" width="30" height="30" rx="4"/><tex class="mid" x="228" y="185">\cdots</tex></g>
  <text class="small mute" x="254" y="185">丢弃</text>

  <text class="mid small" x="170" y="226">第 3 行只看到 return a +，下一个是 b</text>
</svg>
```

第三行要预测加号后面的 token。虽然输入里已经有 `c`，因果掩码只允许这一行看到 `return a +`。所以它给出的 `b`，和 Qwen 自己一步步写到这里选的一样。第四行已经看过错误的 `c`，它的预测就得丢掉。如果三个全猜对，第四行还能多给我们一个 token。

一次验三行也要比只算一行多做些运算，但几行可以共用读进来的权重。只要打草稿加上验证的时间比逐个生成短，就能省下时间。

Yaniv Leviathan 等人[@leviathan]和 Charlie Chen 等人[@chen]分别给出了随机采样时接受和修正草稿的算法，让生成结果服从大模型原来的概率分布。本文用的是贪心解码，每次都选得分最高的 token，所以直接比较两边选的是不是同一个就行。

### 草稿从哪里来？

如果小模型也是逐个写出 `a + c`，它自己就得跑三次。草稿越长，等小模型逐个写完的时间就越不能忽略。

**MTP（Multi-Token Prediction，多 token 预测）** 是让模型在训练时多学一件事。读到 `return`，除了预测下一个 `a`，也练习预测再后面的 `+` 和 `b`。Fabian Gloeckle 等人给不同位置各接了一个预测头，共用同一个主干[@mtp]。DeepSeek-V3 则让后一个预测模块接着前一个的结果往下猜[@v3]。推理时，这些额外预测可以拿来当草稿，仍由大模型检查。

**DFlash** 把起草交给一个单独训练的小网络。Jian Chen、Yesheng Liang 和 Zhijian Liu 让它直接读取大模型算过的中间结果，再给它一排空位，一次把整排填完[@dflash]。这样省掉了小模型逐个生成的等待，但几个位置同时猜，后一个就不知道前一个最终选了什么。

比如写 Python，`return result` 和 `raise ValueError` 都很常见。要是两个位置各挑各的，就可能拼出 `return ValueError`。这行代码能运行，意思却变成了返回一个异常类。

**DSpark** 和 **DFlash2** 在这里做了不同的取舍。

- DeepSeek 的 DSpark[@dspark] 先并行算出各个位置的表示，再用一个轻量模块按顺序处理。这样猜第二个词的时候，就知道前面选了 `return` 还是 `raise`。它还会根据前面一串猜测都能通过的概率和引擎当时的负载，决定送多少个给大模型检查。
- Inco AI 的 DFlash2[@dflash2] 保留了并行起草。每个位置先留 16 个候选，把相邻两处的 $16 \times 16$ 种搭配一起打好分。等第一个位置选了 `raise`，第二个位置直接查 `raise` 对应的那一行，不用再跑一遍网络。

还有些地方，连小模型都用不上。比如文件里已经写过 `return a + b`，再次写到 `return a`，就可以把后面的 `+ b` 拿来试试。这是 Apoorv Saxena 的 **Prompt Lookup**[@lookup] 用的办法。

### 我在 Splash 上改了什么？

我用的是 Inco AI 的推理引擎 [Splash](https://github.com/incoai/splash/tree/9b9c018a3c98277a1c245917b24a96858ec18f5a)[@splash]，在配有 128 GB 统一内存的 M3 Max 上跑 4-bit 的 [Qwen4-35B-A3B](https://huggingface.co/mlx-community/Qwen4-35B-A3B-4bit)。Qwen 逐个生成大约是 85 tok/s。原版 Splash 已经用上了 **DFlash2 和前文查找**，有些编辑请求能跑到两百多。MTP 和 DSpark 是另外两种可选思路，本文没有跑它们的对比测试。

我给查找器加了几种能从编辑器里直接拿到的草稿，拿改代码的记录继续训练 DFlash2，再让它用上更早读过的代码。遇到能连续抄几百个 token 的地方，验证又成了瓶颈。我改了 Splash 的 Metal 内核，让 Qwen 一次能检查更多位置。

多猜对几个 token 能省下几次调用，但检查的内容多了，每次也可能更慢。我用下面这个比值比较改动前后的速度，计时包括准备草稿、验证和两者之间的等待。

$$
\mathrm{tok/s} = \frac{\text{平均每步写出的 token 数}}{\text{平均每步耗时（秒）}}
$$

## 二、怎么把读过的代码用起来？

[Pi](https://pi.dev/) 是个在终端里用的编程助手。假设要给一个 Python 函数加上类型标注，模型调用它的 `edit` 工具时，要把修改前后的代码都写进参数里。

```json
{
  "path": "example.py",
  "oldText": "def add(a, b):\n    return a + b",
  "newText": "def add(a: int, b: int) -> int:\n    return a + b"
}
```

Pi 会在 `path` 指定的文件里找到 `oldText`，然后把它替换成 `newText`。

这里的 `oldText` 必须和原文件里的内容完全一致。而模型在改文件之前，通常已经调用过 `read`，把这段代码读进了上下文。连 `newText` 里的 `return a + b` 也可以直接抄。

Xin Sun 等人做语法纠错时，利用了原句和改后句子大段重合的特点[@gec]。我沿用了 Prompt Lookup 的查找办法[@lookup]，拿刚写出的几个 token 去前文找相同的片段，用紧随其后的内容起草。模型读文件时看到的是这样的源码。

```python
def add(a, b):
    return a + b
```

写进 `oldText` 的时候，同一段代码变成了 JSON 字符串。

```json
"def add(a, b):\n    return a + b"
```

换行变成了反斜杠和字母 `n`，如果代码里有双引号，前面也会多一个反斜杠。分词的时候，换行和缩进可能被切在一起，连着几处的 token ID 都对不上了。

我从实际的编辑请求里拿了一条出来。任务是把准备测试环境的代码抽成一个 Python 函数。整条回复有 793 个 token，其中 `oldText` 占了 341 个。直接拿这 341 个 token 去输入里找，最长只能连续匹配 18 个。

我改的是供查找器搜索的那份文本。GPU 还在读提示词的时候，我让 CPU 把刚读过的文件按函数和类切开，参考文件名、提到的标识符和最近的报错，挑两段最可能要改的。按 Pi 的格式填好路径和 `oldText`，转成 JSON，再分词。结果单独放在旁边供查找，不往提示词里加东西。

```sketch title="把源码转成 JSON，341 个 token 就能连起来了" note="上半部分按 Qwen4 真实输出比例绘制 793 个 token 的组成；下半部分对比同一段 oldText 在原始文件 token 流与 CPU 预转义候选库中的最长连续匹配实测值。"
<svg viewBox="0 0 704 250">
  <rect class="panel" x="0" y="0" width="704" height="250" rx="12"/>
  <text class="caps" x="24" y="26">ANATOMY OF ONE EDIT CALL · 793 TOKENS</text>
  <rect x="24" y="42" width="282" height="28" rx="4" fill="var(--blue)"/>
  <rect x="309" y="42" width="328" height="28" rx="4" fill="var(--teal)"/>
  <rect x="640" y="42" width="40" height="28" rx="4" fill="var(--orange)"/>
  <text class="mid small b" x="165" y="86">oldText 原文复述：341 tok (43.0%)</text>
  <text class="mid small b" x="473" y="86">newText 重构结果：397 tok（29 行复用 + 6 行新增）</text>
  <text class="end small" x="680" y="86">协议 55</text>

  <line x1="24" y1="106" x2="680" y2="106" stroke="var(--line)" stroke-dasharray="3 3"/>

  <text class="small b ink" x="24" y="130">原版查找：直接在原始文件 token 流中搜 JSON 字符串</text>
  <text class="end mono b accent" x="680" y="130">18 / 341 tok (5.3%)</text>
  <text class="mono small mute" x="24" y="150">源码: return 前是换行 ↵    JSON: def add(a, b):\n    return a + b</text>
  <rect x="24" y="162" width="656" height="14" rx="3" fill="var(--line)"/>
  <rect x="24" y="162" width="34.6" height="14" rx="3" fill="var(--clay)"/>

  <text class="small b ink" x="24" y="198">CPU 先把代码转成 JSON 再分词，不占用提示词长度</text>
  <text class="end mono b" x="680" y="198" fill="var(--teal-ink)">341 / 341 tok (100%)</text>
  <rect x="24" y="212" width="656" height="14" rx="3" fill="var(--teal)"/>
</svg>
<svg viewBox="0 0 340 288">
  <rect class="panel" x="0" y="0" width="340" height="288" rx="12"/>
  <text class="caps" x="18" y="24">ONE EDIT CALL · 793 TOKENS</text>
  <rect x="18" y="40" width="130" height="24" rx="4" fill="var(--blue)"/>
  <rect x="150" y="40" width="151" height="24" rx="4" fill="var(--teal)"/>
  <rect x="303" y="40" width="19" height="24" rx="4" fill="var(--orange)"/>
  <text class="small b" x="18" y="82">oldText 341 · newText 397 · 协议 55</text>
  <text class="small mute" x="18" y="100">仅新增 6 行（含 2 空行），29 行原文写了两遍</text>

  <line x1="18" y1="116" x2="322" y2="116" stroke="var(--line)" stroke-dasharray="3 3"/>

  <text class="small b ink" x="18" y="140">原版直接查原文</text>
  <text class="end mono b accent" x="322" y="140">18 / 341</text>
  <text class="mono small mute" x="18" y="160">源码里的换行 ↵ 变成 JSON 里的 \n</text>
  <rect x="18" y="172" width="304" height="13" rx="3" fill="var(--line)"/>
  <rect x="18" y="172" width="16.1" height="13" rx="3" fill="var(--clay)"/>

  <text class="small b ink" x="18" y="212">CPU 先把代码转成 JSON</text>
  <text class="end mono b" x="322" y="212" fill="var(--teal-ink)">341 / 341</text>
  <text class="small mute" x="18" y="232">连同工具头尾共 384 tok 一次对齐</text>
  <rect x="18" y="246" width="304" height="13" rx="3" fill="var(--teal)"/>
</svg>
```

在这条抽取函数的请求里，工具名和路径占 37 个 token，原文占 341 个，接下来还有 6 个刚好写到 `newText` 的开引号。合计 384 个，Qwen 全收下了。

我又翻了六道任务里的 110 条回复。对每个位置，我都试着从那里往后抄，看能不能连续抄对至少 8 个 token。只在上文里查找，`edit` 有 42.8% 的位置能做到。把 CPU 备好的草稿也拿来查，这个比例到了 72.1%。

有些命令会把整段脚本夹在 `<<'EOF'` 和 `EOF` 之间交给 Bash 执行，表里叫 Bash heredoc。上一次的命令往往就在对话里，连格式都不用改，所以多做一步转义没什么帮助。

```data title="哪些回复可以从上文抄？" bars="只查上文,加上预处理" mark="Edit 文件编辑" note="统计口径：在每个真实输出锚点仅利用此前可见的消息生成候选，要求自锚点起至少连续命中 8 个正确 token。Edit 回合提升最为显著。"
智能体回合类型 | 回复数 | 计分 token | 只查上文 | 加上预处理
Bash heredoc 脚本 | 28 | 15426 | 55.5% | 55.6%
Edit 文件编辑 | 4 | 2764 | 42.8% | 72.1%
Write 整文件写入 | 11 | 8138 | 33.6% | 33.8%
Bash 运行与调试 | 48 | 23120 | 14.7% | 14.9%
Bash 其他 | 3 | 166 | 7.8% | 18.7%
Read 读文件调用 | 11 | 1832 | 9.3% | 13.4%
纯文本回复 | 5 | 1288 | 8.3% | 8.3%
```

### 顺便让 TypeScript 帮个忙

假设 `writer` 是 `Writer` 的实例，`alarm` 是另一个类的实例。两个类碰巧都有个方法叫 `put`。把 `Writer.put` 改名为 `saveRecord`，调用方该怎么改？

```diff
- writer.put(x)
+ writer.saveRecord(x)
  alarm.put(x)
```

我在一组单独的重命名实验里，用上了编辑器做重命名时调用的 [TypeScript 语言服务](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/router/rename.cjs)。它只看 Pi 这轮会话读过的文件，在内存里把调用方也改好，留着当草稿。

```sketch title="同样叫 put，只有一处该改" note="与预期文件对齐，四个冲突样例的连续匹配长度从 31–54 提高到 143–162 个 token。无冲突的第五个样例，两种方法都匹配了 84 个。"
<svg viewBox="0 0 704 226">
  <rect class="panel" x="0" y="0" width="344" height="226" rx="12"/>
  <text class="caps" x="22" y="26">WHOLE-WORD REPLACE · 整词文本替换</text>
  <g class="node teal"><rect x="18" y="44" width="308" height="32" rx="5"/><text class="mono small" x="28" y="60">writer.saveRecord(item); // ✓ 正确改写</text></g>
  <g class="node clay"><rect x="18" y="86" width="308" height="32" rx="5"/><text class="mono small" x="28" y="102">alarm.saveRecord(alert); // ✗ 误改他类</text></g>
  <g class="node clay"><rect x="18" y="128" width="308" height="32" rx="5"/><text class="mono small" x="28" y="144">log("saveRecord failed"); // ✗ 误改字面量</text></g>
  <text class="small accent b" x="22" y="186">四个冲突样例匹配 31–54 tok</text>
  <text class="small mute" x="22" y="206">候选就绪中位耗时 1.48 ms · 实测 382.34 tok/s</text>

  <rect class="panel" x="360" y="0" width="344" height="226" rx="12"/>
  <text class="caps" x="382" y="26">TS LANGUAGE SERVICE · 编译器语义起草</text>
  <g class="node teal"><rect x="378" y="44" width="308" height="32" rx="5"/><text class="mono small" x="388" y="60">writer.saveRecord(item); // ✓ 绑定命中</text></g>
  <g class="node teal"><rect x="378" y="86" width="308" height="32" rx="5"/><text class="mono small" x="388" y="102">alarm.put(alert);        // ✓ 原样保留</text></g>
  <g class="node teal"><rect x="378" y="128" width="308" height="32" rx="5"/><text class="mono small" x="388" y="144">log("put failed");       // ✓ 原样保留</text></g>
  <text class="small b" x="382" y="186" fill="var(--teal-ink)">四个冲突样例匹配 143–162 tok</text>
  <text class="small mute" x="382" y="206">候选就绪中位耗时 4.09 ms · 实测 401.24 tok/s</text>
</svg>
<svg viewBox="0 0 340 436">
  <rect class="panel" x="0" y="0" width="340" height="208" rx="12"/>
  <text class="caps" x="18" y="24">WHOLE-WORD REPLACE · 整词替换</text>
  <g class="node teal"><rect x="18" y="40" width="304" height="30" rx="5"/><text class="mono small" x="28" y="55">writer.saveRecord(item);  // ✓</text></g>
  <g class="node clay"><rect x="18" y="78" width="304" height="30" rx="5"/><text class="mono small" x="28" y="93">alarm.saveRecord(alert);  // ✗ 误改</text></g>
  <g class="node clay"><rect x="18" y="116" width="304" height="30" rx="5"/><text class="mono small" x="28" y="131">log("saveRecord failed"); // ✗ 误改</text></g>
  <text class="small accent b" x="18" y="168">四个冲突样例匹配 31–54 tok</text>
  <text class="small mute" x="18" y="188">中位耗时 1.48 ms · 解码 382.34 tok/s</text>

  <rect class="panel" x="0" y="222" width="340" height="214" rx="12"/>
  <text class="caps" x="18" y="246">TS COMPILER · 编译器语义起草</text>
  <g class="node teal"><rect x="18" y="262" width="304" height="30" rx="5"/><text class="mono small" x="28" y="277">writer.saveRecord(item);  // ✓ 命中</text></g>
  <g class="node teal"><rect x="18" y="300" width="304" height="30" rx="5"/><text class="mono small" x="28" y="315">alarm.put(alert);         // ✓ 保留</text></g>
  <g class="node teal"><rect x="18" y="338" width="304" height="30" rx="5"/><text class="mono small" x="28" y="353">log("put failed");        // ✓ 保留</text></g>
  <text class="small b" x="18" y="390" fill="var(--teal-ink)">四个冲突样例匹配 143–162 tok</text>
  <text class="small mute" x="18" y="410">中位耗时 4.09 ms · 解码 401.24 tok/s</text>
</svg>
```

把 Splash 自带的查找关掉，光靠它用来猜后续几个 token 的小模型 DFlash2，速度反倒从 358 到了 393 tok/s。原因就出在 `writer.` 后面。查找器从老文件里找到了 `writer.put`，可 Qwen 要写的是 `writer.saveRecord`。

换成 TypeScript 给的草稿能跑到 401 tok/s。准备草稿的耗时中位数是 4.09 毫秒，60 次都赶在解码开始前做完了。

```echarts title="改方法名时，关掉原来的查找反倒更快" note="在 M3 Max 上跑了 60 次，每次验证 8 行。五种做法各生成 1,404 个 token，输出相同。" height="260"
{
  "tooltip": {"trigger": "axis", "valueFormatter": "{value} tok/s"},
  "grid": {"left": 12, "right": 64, "top": 12, "bottom": 36},
  "xAxis": {
    "type": "value",
    "min": 320,
    "max": 420,
    "axisLabel": {"formatter": "{value}"},
    "name": "净解码吞吐 (tok/s)",
    "nameLocation": "middle",
    "nameGap": 24
  },
  "yAxis": {
    "type": "category",
    "inverse": true,
    "data": ["原生前缀查找", "整词文本替换", "固定路由策略", "纯神经草稿", "TS 编译器起草"]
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

编译器能找出哪些调用该改，却不知道 Qwen 打算怎么改。它可能先写两句解释，也可能直接发一条 `sed` 命令。连下一段是 JSON 还是 Shell 命令都还不一定。

所以每一步我都得选一次用谁的草稿。我拿 5,358 步记录训练了一棵回归树，主要看已经对上了多长、后面还有多少可以接着抄、几个来源猜得是否一样，以及最近几次分别猜得怎么样。没把握多猜对几个，就让 Splash 照旧跑。

## 三、猜对了 98%，怎么还是没变快？

Luckycat133 在 Splash 的 [PR #1186](https://github.com/incoai/splash/pull/1186) 里做了一个长复制优化。模型一直在抄前文时，就把准备往后抄的长度从 32 加到 64、128，最多到 256，中间省得再去问小模型。

我把这个分支编出来，选了七道题，有整份文件照抄的，有只改几行的，也有从头写函数的。保持输入和输出相同，分别开关这项长复制功能，各跑了三轮。打开时，它提前准备了 5,129 个候选，Qwen 收下了 5,051 个，接受率 98.48%。

- 关掉，619 次，503.84 tok/s。
- 打开，617 次，496.76 tok/s。

5,051 个候选被接受，Qwen 却只少跑了两次。限制在 Splash 一次能验证的行数上。

```cpp
SPLASH_TARGET_VERIFY_ROWS = 16u
```

这里的 16 行指的是送进 Qwen 的输入矩阵，和源文件有几行没关系。第一行放上一步已经确定的 token，剩下 15 行放草稿。全猜对时，Qwen 还能给出第 16 个 token。

在容易抄的地方，原来的查找器就能填满 15 行了。把备好的草稿加长到 256 个 token，GPU 还是得分 16 次算。

### 把 16 改成 32

我在 M3 Max 上测了一下，算一行要 11.8 毫秒，16 行要 24.9 毫秒。多算 15 行，只多花了 13 毫秒左右。

稠密层从内存里读一次权重，可以给好几行共用。4-bit 的权重一个占半字节，每行做一次乘加，算两次浮点运算。一次算 $m$ 行，每读一个字节就能做 $4m$ 次运算。

Qwen4 用了混合专家模型（MoE）。可以把每个专家看成一小组有自己权重的网络层。每个 token 都经过一个共享专家，还会从 256 个路由专家里选 8 个。两个 token 选中了同一个专家，算这一部分时就有机会共用权重。

```sketch title="几行输入能共用多少权重？" note="紫色代表从统一内存读入的权重块。稠密层中 4 行输入 100% 共用同一块权重；MoE 层中不同候选词可能路由至不同专家，有效算术强度取决于去重后的激活专家数 U(m)。"
<svg viewBox="0 0 704 214">
  <rect class="panel" x="0" y="0" width="344" height="214" rx="12"/>
  <text class="caps" x="22" y="26">DENSE GEMM · 稠密线性层</text>
  <g class="node blue"><rect x="22" y="46" width="52" height="24" rx="4"/><tex class="mid" x="48" y="58">x_1</tex></g>
  <g class="node blue"><rect x="22" y="76" width="52" height="24" rx="4"/><tex class="mid" x="48" y="88">x_2</tex></g>
  <g class="node blue"><rect x="22" y="106" width="52" height="24" rx="4"/><tex class="mid" x="48" y="118">x_3</tex></g>
  <g class="node blue"><rect x="22" y="136" width="52" height="24" rx="4"/><tex class="mid" x="48" y="148">x_4</tex></g>
  <path class="edge" d="M74 58 H114" marker-end="url(#arrow)"/>
  <path class="edge" d="M74 88 H114" marker-end="url(#arrow)"/>
  <path class="edge" d="M74 118 H114" marker-end="url(#arrow)"/>
  <path class="edge" d="M74 148 H114" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="118" y="46" width="112" height="114" rx="6"/><tex class="mid" x="174" y="94">W^\top</tex><text class="mid small" x="174" y="118">读 1 次内存</text></g>
  <path class="edge" d="M230 58 H266" marker-end="url(#arrow)"/>
  <path class="edge" d="M230 88 H266" marker-end="url(#arrow)"/>
  <path class="edge" d="M230 118 H266" marker-end="url(#arrow)"/>
  <path class="edge" d="M230 148 H266" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="270" y="46" width="52" height="114" rx="6"/><tex class="mid" x="296" y="103">Y_{1:4}</tex></g>
  <tex class="mid small" x="172" y="188">I_{\mathrm{dense}}(m) = 4m\;\mathrm{FLOP/Byte}</tex>

  <rect class="panel" x="360" y="0" width="344" height="214" rx="12"/>
  <text class="caps" x="382" y="26">SPARSE MOE · 256 路由专家 + 1 共享</text>
  <g class="node blue"><rect x="382" y="46" width="52" height="24" rx="4"/><tex class="mid" x="408" y="58">x_1</tex></g>
  <g class="node blue"><rect x="382" y="76" width="52" height="24" rx="4"/><tex class="mid" x="408" y="88">x_2</tex></g>
  <g class="node blue"><rect x="382" y="106" width="52" height="24" rx="4"/><tex class="mid" x="408" y="118">x_3</tex></g>
  <g class="node blue"><rect x="382" y="136" width="52" height="24" rx="4"/><tex class="mid" x="408" y="148">x_4</tex></g>
  <path class="edge" d="M434 58 H478" marker-end="url(#arrow)"/>
  <path class="edge" d="M434 88 H460 V62 H478" marker-end="url(#arrow)"/>
  <path class="edge" d="M434 118 H466 V98 H478" marker-end="url(#arrow)"/>
  <path class="edge" d="M434 148 H478" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="482" y="44" width="198" height="32" rx="5"/><text class="mid small b" x="581" y="60">共享专家 + 高频专家（多行 GEMM）</text></g>
  <g class="node plain"><rect x="482" y="86" width="198" height="32" rx="5"/><text class="mid small" x="581" y="102">部分重合专家（2–3 行小块）</text></g>
  <g class="node clay"><rect x="482" y="128" width="198" height="32" rx="5"/><text class="mid small" x="581" y="144">长尾分散专家（仅 1 行 GEMV）</text></g>
  <tex class="mid small" x="532" y="188">I_{\mathrm{MoE}}(m) = \frac{4m(K+1)}{U(m)+1}\;\mathrm{FLOP/Byte}</tex>
</svg>
<svg viewBox="0 0 340 420">
  <rect class="panel" x="0" y="0" width="340" height="202" rx="12"/>
  <text class="caps" x="18" y="24">DENSE GEMM · 稠密线性层</text>
  <g class="node blue"><rect x="18" y="42" width="48" height="108" rx="5"/><tex class="mid" x="42" y="96">X_{1:4}</tex></g>
  <path class="edge" d="M66 96 H104" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="108" y="42" width="120" height="108" rx="6"/><tex class="mid" x="168" y="86">W^\top</tex><text class="mid small" x="168" y="110">读 1 次内存</text></g>
  <path class="edge" d="M228 96 H266" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="270" y="42" width="52" height="108" rx="5"/><tex class="mid" x="296" y="96">Y_{1:4}</tex></g>
  <tex class="mid small" x="170" y="176">I_{\mathrm{dense}}(m) = 4m\;\mathrm{FLOP/Byte}</tex>

  <rect class="panel" x="0" y="216" width="340" height="204" rx="12"/>
  <text class="caps" x="18" y="240">SPARSE MOE · 稀疏专家路由</text>
  <g class="node blue"><rect x="18" y="258" width="48" height="108" rx="5"/><tex class="mid" x="42" y="312">X_{1:4}</tex></g>
  <path class="edge" d="M66 274 H104" marker-end="url(#arrow)"/>
  <path class="edge" d="M66 312 H104" marker-end="url(#arrow)"/>
  <path class="edge" d="M66 350 H104" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="108" y="256" width="214" height="30" rx="5"/><text class="mid small b" x="215" y="271">共享 + 高频专家（多行 GEMM）</text></g>
  <g class="node plain"><rect x="108" y="296" width="214" height="30" rx="5"/><text class="mid small" x="215" y="311">部分重合专家（2–3 行）</text></g>
  <g class="node clay"><rect x="108" y="336" width="214" height="30" rx="5"/><text class="mid small" x="215" y="351">分散长尾专家（单行 GEMV）</text></g>
  <tex class="mid small" x="170" y="394">I_{\mathrm{MoE}}(m) = 4m(K+1) / (U(m)+1)</tex>
</svg>
```

我记了 8,720 次 8 行验证的专家分配。每层一共选 64 次，平均选到 28.23 个不同的路由专家。虽然没法像稠密层那样把权重用足八遍，还是值得试试。

验证草稿的 GPU 程序是用 Metal 写的。我先试着把内核里的 `Rows` 从 16 改成 32。编译就没过。一起干活的一组 GPU 线程可以共用一小块高速内存，M3 Max 每组最多给 32 KiB，原来的写法要用掉 52 KiB 以上。

### 如果第 18 行错了

假设算完 32 行，只能留下前 17 行。普通注意力层会给每个位置各存一对向量。以后要找这段内容，拿 Key 做匹配，从 Value 里取信息。这些向量存放的地方叫 KV Cache。

第 18 行开始都不要了，把写指针退回去，下次从那里覆盖就行。

Qwen4 有四分之三的层用的是 Gated DeltaNet（GDN）。这里每一行都在改同一份状态。比如用 $f_{18}$ 表示读第 18 行时做的更新，那 $S_{18}=f_{18}(S_{17})$。等 32 行都算完，手里只有 $S_{32}$，下一步却得从 $S_{17}$ 接着算。

$$
S_{17} = (f_{17} \circ f_{16} \circ \cdots \circ f_1)(S_0)
$$

我保留了每行更新状态用的数据，放在设备内存里的 `GdnTape`。等知道哪几行被接受了，再按原来的顺序读出来，走到第 17 行就停。这样就能把线程组里那块 `GdnPendingShared` 省掉。

查询矩阵用完以后，我拿它的地方打包下一步的数据。给历史块打分的部分拆成两组，每组各算 16 行。

```sketch title="算完 32 行，怎么回到第 17 行？" note="前 17 行通过验证、后 15 行作废时，GDN 层直接从设备端 GdnTape 按接受掩码重放至 $S_{17}$，避免在线程组 SRAM 中驻留 >52 KiB 的 32 行双缓冲；同时将 8 行串联 MoE 的静态线程组内存压缩 36.3%。"
<svg viewBox="0 0 704 252">
  <rect class="panel" x="0" y="0" width="704" height="252" rx="12"/>
  <text class="caps" x="24" y="24">CHAIN32 VERIFICATION · 一次送入 32 行，第 18 行出现分歧</text>
  <rect x="24" y="38" width="346" height="26" rx="4" fill="var(--teal)"/>
  <rect x="374" y="38" width="306" height="26" rx="4" fill="var(--line)"/>
  <text class="mid small b" x="197" y="51" fill="var(--paper)">保留前 17 行 (1 锚点 + 16 命中)</text>
  <text class="mid small mute" x="527" y="51">丢弃第 18–32 行（15 次多算更新作废）</text>
  <line class="edge hot" x1="372" y1="32" x2="372" y2="74"/>

  <g class="node plain"><rect x="24" y="84" width="66" height="32" rx="5"/><tex class="mid" x="57" y="100">S_0</tex></g>
  <path class="edge" d="M90 100 H332" marker-end="url(#arrow)"/>
  <text class="mid small" x="211" y="89">从设备端 GdnTape 流式重放前 17 步</text>
  <g class="node teal"><rect x="336" y="84" width="72" height="32" rx="5"/><tex class="mid" x="372" y="100">S_{17}</tex></g>
  <path class="edge dash" d="M408 100 H610" marker-end="url(#arrow)"/>
  <g class="node"><rect x="614" y="84" width="66" height="32" rx="5"/><tex class="mid mute" x="647" y="100">S_{32}</tex></g>

  <line x1="24" y1="134" x2="680" y2="134" stroke="var(--line)" stroke-dasharray="3 3"/>
  <text class="caps" x="24" y="156">APPLE SILICON 32 KIB THREADGROUP SRAM · 三项内核内存瘦身</text>

  <g class="node clay"><rect x="24" y="170" width="208" height="58" rx="6"/><text class="mid b" x="128" y="188">朴素翻倍 32 行 GDN</text><text class="mid small" x="128" y="208">&gt; 52 KiB（超出 32 KiB 硬件上限）</text></g>
  <g class="node teal"><rect x="248" y="170" width="208" height="58" rx="6"/><text class="mid b" x="352" y="188">逐行恢复状态，分组打分</text><text class="mid small" x="352" y="208">复用查询矩阵占过的空间</text></g>
  <g class="node blue"><rect x="472" y="170" width="208" height="58" rx="6"/><text class="mid b" x="576" y="188">串联 MoE 精简暂存</text><text class="mid small" x="576" y="208">8,464 → 5,392 B (-36.3% SRAM)</text></g>
</svg>
<svg viewBox="0 0 340 346">
  <rect class="panel" x="0" y="0" width="340" height="346" rx="12"/>
  <text class="caps" x="18" y="24">CHAIN32 · 保留 17 行，回滚后 15 行</text>
  <rect x="18" y="38" width="160" height="24" rx="4" fill="var(--teal)"/>
  <rect x="182" y="38" width="140" height="24" rx="4" fill="var(--line)"/>
  <line class="edge hot" x1="180" y1="32" x2="180" y2="70"/>

  <g class="node plain"><rect x="18" y="80" width="54" height="32" rx="5"/><tex class="mid" x="45" y="96">S_0</tex></g>
  <path class="edge" d="M72 96 H142" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="146" y="80" width="68" height="32" rx="5"/><tex class="mid" x="180" y="96">S_{17}</tex></g>
  <path class="edge dash" d="M214 96 H264" marker-end="url(#arrow)"/>
  <g class="node"><rect x="268" y="80" width="54" height="32" rx="5"/><tex class="mid mute" x="295" y="96">S_{32}</tex></g>
  <text class="mid small mute" x="170" y="130">按接受掩码从 GdnTape 直接恢复第 17 行状态</text>

  <line x1="18" y1="146" x2="322" y2="146" stroke="var(--line)" stroke-dasharray="3 3"/>
  <text class="caps" x="18" y="168">THREADGROUP SRAM · 内存压缩</text>
  <g class="node clay"><rect x="18" y="180" width="304" height="44" rx="5"/><text class="mid b" x="170" y="196">朴素翻倍 32 行 GDN：&gt; 52 KiB</text><text class="mid small" x="170" y="213">超出 Apple Silicon 32 KiB 线程组上限</text></g>
  <g class="node teal"><rect x="18" y="232" width="304" height="44" rx="5"/><text class="mid b" x="170" y="248">逐行读取，复用查询矩阵的空间</text><text class="mid small" x="170" y="265">1–32 行任意截断状态测试全部逐位通过</text></g>
  <g class="node blue"><rect x="18" y="284" width="304" height="44" rx="5"/><text class="mid b" x="170" y="300">MoE 暂存：8,464 → 5,392 B (-36.3%)</text><text class="mid small" x="170" y="317">4,718,592 个投影输出值逐字节一致</text></g>
</svg>
```

我把可能停下来的 32 个位置都试了一遍，确认能从中间接着写。然后用 Splash [PR #1186](https://github.com/incoai/splash/pull/1186) 里那套长复制逻辑准备 31 个候选，加上开头已确定的一个 token，正好 32 行。两边输入完全相同，一边算两次 16 行，一边算一次 32 行。

```data title="同样的 31 个候选，分几次验？" bars="处理同段候选耗时 (ms)" mark="1 × 32 行" note="57 个不同前缀起点 × 4 轮轮换重启 = 228 组严格配对；28 组完整请求输出 token ID 跨臂完全一致。1 × 32 行在全部 228 组中均快于 2 × 16 行。"
物理调用次数 × 行数 | 处理同段候选耗时 (ms) | GPU 纯核耗时 (ms) | 整套题合并吞吐 (tok/s)
4 × 8 行 | 69.16 | 66.88 | 416.67
2 × 16 行 | 50.88 | 49.64 | 504.37
1 × 32 行 | 39.55 | 38.94 | 584.21
```

分两次算要 50.88 毫秒，一次算完要 39.55 毫秒。

### 也有不该一次算完的时候

上面 228 次机会里，有 220 次走完了 32 行。如果第 4 个就错了呢？先算 16 行的那边已经可以停了，我这边还得付完 32 行的钱。

我找了一段原本全对的草稿，往里面塞了个 `!`，分别放在第 1、4、8、12、16、24 和 31 个位置。第 16 个有点特殊。

第一块只有 15 个候选，不过最后一行会给出 Qwen 自己选的第 16 个 token。拿它跟手里的第 16 个候选一比，如果不一样，第二块也省了。

设确实要算第二块的概率是 $p$，第一块和第二块各花 $C_{16}$ 和 $C'_{16}$，一次算完花 $C_{32}$。

$$
\mathbb{E}[T_{\mathrm{split}}] = C_{16} + p\,C'_{16}, \qquad \mathbb{E}[T_{\mathrm{wide}}] = C_{32}
$$

令 $C_{32}<C_{16}+pC'_{16}$，解出需要第二块的概率下限。

$$
\boxed{p > p^* = \frac{C_{32} - C_{16}}{C'_{16}}}
$$

用插入错误的实验测得的毫秒数代入，得到这台 M3 Max 的切换点。

$$
p^* = \frac{39.11 - 24.86}{25.19} \approx 56.6\%
$$

DSpark 也会根据前缀能通过多长来决定验证量[@dspark]。我这里处理的是单请求长复制，用实测耗时比较两种固定宽度。按上面的结果，有六成把握用上后半段就值得一次算完。

实际运行时，我只在三个条件都满足时切到 32 行。上一步已经抄满，刚写过的内容至少有 64 个 token 连续匹配，接下来还能拿出 31 个不含停止符的候选。

下面这段回放里，模型连续写了两份 Python 测试脚本。第一份只测一种配置，第二份要把三种配置放在一起比较。写到脚本第 38 行，传给命令行工具的参数才有了变化。

```diff
- '--modes', 'swe'
+ '--modes', 'stock', 'swe', 'fusion'
```

图里每根柱子是 Qwen 的一次验证。抄第二份脚本的前 37 行时，它连续 13 次都写满了 32 个 token。点第 18 根柱子，刚好轮到改参数，这一步只留下两个 token。

```widget src="../widgets/envdraft/burst.js" title="第 18 步只写了两个 token" note="数据均来自 M3 Max 实机日志（turn19.csv 与 width.csv）。可切换顶部标签分别体验真实轨迹回放与首个错误位置注入。"
../images/envdraft/w-burst.png | 静态图：单条 518-token 回复在 24 个验证步中的验证行数与实际提交长度，第 5–17 步连续 13 次满额提交 32 行（共 416 token，局部 641.5 tok/s），第 18 步在修改行处仅提交 2 个 token 并立即切回 8 行神经草稿
../images/envdraft/w-burst-n.png | 手机版静态截图
```

## 四、剩下的代码怎么办？

Pi 的 `edit` 工具先要一段用来定位的旧代码 `oldText`，再要一段用来替换它的新代码 `newText`。拿抽取测试准备函数的任务来说，CPU 把原文转义好，连同路径和工具参数，一直能抄到这里：

```text
", "newText": "
```

到了右边这个引号后面，新函数叫什么，参数怎么传，原来的调用方怎么改，文件里就没有现成的答案了。

Splash 让 DFlash2 一次猜 7 个 token，再由 Qwen 从头检查，碰到第一个不一样的地方就停。

```sketch title="同样猜对六个，能用上几个？" note="青色为沿正确前缀连续命中并保留的词；砖红色为首个分歧点（由目标模型输出正确词替代）；灰色虽碰巧与参考答案相同，但因前缀已断而全部作废。"
<svg viewBox="0 0 704 198">
  <rect class="panel" x="0" y="0" width="704" height="198" rx="12"/>
  <text class="small b ink" x="28" y="28">草稿甲：第 2 位猜错（后 5 位碰巧吻合也全部作废）</text>
  <text class="end small b accent" x="676" y="28">本步仅推进 2 个 token</text>
  <g class="node teal"><rect x="28" y="42" width="88" height="32" rx="5"/><text class="mid b" x="72" y="58">✓</text></g>
  <g class="node clay"><rect x="121" y="42" width="88" height="32" rx="5"/><text class="mid b" x="165" y="58">✗ 纠错</text></g>
  <g class="node"><rect x="214" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="258" y="58">✓ 丢弃</text></g>
  <g class="node"><rect x="307" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="351" y="58">✓ 丢弃</text></g>
  <g class="node"><rect x="400" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="444" y="58">✓ 丢弃</text></g>
  <g class="node"><rect x="493" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="537" y="58">✓ 丢弃</text></g>
  <g class="node"><rect x="586" y="42" width="88" height="32" rx="5"/><text class="mid mute" x="630" y="58">✓ 丢弃</text></g>

  <text class="small b ink" x="28" y="114">草稿乙：前 6 位连续猜对，第 7 位猜错</text>
  <text class="end small b" x="676" y="114" fill="var(--teal-ink)">本步推进 7 个 token（3.5 倍）</text>
  <g class="node teal"><rect x="28" y="128" width="88" height="32" rx="5"/><text class="mid b" x="72" y="144">✓</text></g>
  <g class="node teal"><rect x="121" y="128" width="88" height="32" rx="5"/><text class="mid b" x="165" y="144">✓</text></g>
  <g class="node teal"><rect x="214" y="128" width="88" height="32" rx="5"/><text class="mid b" x="258" y="144">✓</text></g>
  <g class="node teal"><rect x="307" y="128" width="88" height="32" rx="5"/><text class="mid b" x="351" y="144">✓</text></g>
  <g class="node teal"><rect x="400" y="128" width="88" height="32" rx="5"/><text class="mid b" x="444" y="144">✓</text></g>
  <g class="node teal"><rect x="493" y="128" width="88" height="32" rx="5"/><text class="mid b" x="537" y="144">✓</text></g>
  <g class="node clay"><rect x="586" y="128" width="88" height="32" rx="5"/><text class="mid b" x="630" y="144">✗ 纠错</text></g>
</svg>
<svg viewBox="0 0 340 202">
  <rect class="panel" x="0" y="0" width="340" height="202" rx="12"/>
  <text class="small b ink" x="18" y="26">第 2 位猜错</text>
  <text class="end small b accent" x="322" y="26">推进 2 tok</text>
  <g class="node teal"><rect x="18" y="40" width="40" height="32" rx="4"/><text class="mid" x="38" y="56">✓</text></g>
  <g class="node clay"><rect x="62" y="40" width="40" height="32" rx="4"/><text class="mid" x="82" y="56">✗</text></g>
  <g class="node"><rect x="106" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="126" y="56">✓</text></g>
  <g class="node"><rect x="150" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="170" y="56">✓</text></g>
  <g class="node"><rect x="194" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="214" y="56">✓</text></g>
  <g class="node"><rect x="238" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="258" y="56">✓</text></g>
  <g class="node"><rect x="282" y="40" width="40" height="32" rx="4"/><text class="mid mute" x="302" y="56">✓</text></g>

  <text class="small b ink" x="18" y="114">第 7 位猜错</text>
  <text class="end small b" x="322" y="114" fill="var(--teal-ink)">推进 7 tok</text>
  <g class="node teal"><rect x="18" y="128" width="40" height="32" rx="4"/><text class="mid" x="38" y="144">✓</text></g>
  <g class="node teal"><rect x="62" y="128" width="40" height="32" rx="4"/><text class="mid" x="82" y="144">✓</text></g>
  <g class="node teal"><rect x="106" y="128" width="40" height="32" rx="4"/><text class="mid" x="126" y="144">✓</text></g>
  <g class="node teal"><rect x="150" y="128" width="40" height="32" rx="4"/><text class="mid" x="170" y="144">✓</text></g>
  <g class="node teal"><rect x="194" y="128" width="40" height="32" rx="4"/><text class="mid" x="214" y="144">✓</text></g>
  <g class="node teal"><rect x="238" y="128" width="40" height="32" rx="4"/><text class="mid" x="258" y="144">✓</text></g>
  <g class="node clay"><rect x="282" y="128" width="40" height="32" rx="4"/><text class="mid" x="302" y="144">✗</text></g>
</svg>
```

两份草稿都猜对了六个。第一份错在第二个，后面五个都用不上，算上 Qwen 自己给的一个，只能写出两个。第二份错在最后，一次能写出七个。

### 错在第几个位置

我保留了 Inco AI 的 DFlash2 网络和候选打分方式，改的是微调时的损失函数和训练样本。

DFlash2[@dflash2] 给每个位置留了 16 个候选，再给相邻位置的 $16\times16$ 种搭配打分。前一个词是 $a$ 时，当前词 $b$ 在原来得分 $U_i(b)$ 的基础上，加上这一对词的搭配分。

$$
S_i(a, b) = U_i(b) + \bigl\langle A_a \odot g(h_i),\; B_b \bigr\rangle
$$

$A_a$ 和 $B_b$ 是两个词各自的向量，$g(h_i)$ 让搭配分随上下文变化。要是前面选了 `raise`，这时再去查 `ValueError` 对应的分数就行。

比如草稿第二个位置错了，连续猜对的长度 $A$ 就是 1。用 $p_i$ 表示前面都对的条件下，第 $i$ 个也对的概率。想留下前三个，概率就是 $p_1p_2p_3$。写成一般形式：

$$
P(A \ge j) = \prod_{i=1}^{j} p_i
$$

比如连续猜对三个，就给「至少一个」「至少两个」「至少三个」各贡献一次。把这些概率加起来，就得到了平均能猜对几个。算上 Qwen 自己给的一个，$k$ 个候选每步能写出的长度 $L$ 的期望是：

$$
\mathbb{E}[L] = 1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i
$$

这里 $k=7$。训练时我知道正确答案 $y_i$，可以先看看它和得分最高的错误答案差多少。比如正确的 `raise` 得了 5 分，最高的错误答案 `return` 得了 3 分，分差 $m_i$ 就是 2。下面的 $S_i$ 都用正确的前一个词来算。

$$
m_i = S_i(y_i) - \max_{v \ne y_i} S_i(v)
$$

分差大于零算赢，小于零算输。直接按输赢打分没法求导，我用一条平滑的曲线 $s_i=\sigma(m_i/\tau)$ 代替，$\sigma$ 是 sigmoid，温度 $\tau=0.75$。打平时得 0.5 分，领先越多越接近 1。用这个分数替换 $p_i$，再去掉常数 1，就能拿连续猜对的长度当训练奖励了。

$$
\boxed{R_{\mathrm{prefix}} = \sum_{j=1}^{7} \prod_{i=1}^{j} s_i}
$$

对第 $i$ 个分差求导。前 $i-1$ 项里还没有 $s_i$，从第 $i$ 项开始，后面每一项都有它。

$$
\frac{\partial R_{\mathrm{prefix}}}{\partial m_i} = \sum_{j=i}^{7} \left(\prod_{r \ne i}^{j} s_r\right) \frac{\partial s_i}{\partial m_i} = \frac{1 - s_i}{\tau} \sum_{j=i}^{7} \prod_{r=1}^{j} s_r
$$

假如七个位置都恰好打平，$s_i=1/2$。把最后一位的梯度算作 1，前面各位就是 $2^{8-i}-1$。

**127，63，31，15，7，3，1。**

第一位的分数出现在全部七项连乘里，最后一位只出现一次。即使没有手动加权，打平时第一位的梯度也有最后一位的 127 倍。

```plot title="命中率影响能走多远，位置影响梯度大小" note="第一面板：代入等比级数公式绘出 $k=7$（8 行）、$k=15$（16 行）、$k=31$（32 行）的期望推进长度 $\mathbb{E}[L]$；第二面板：各位置处于 $s_i = 0.5$ 临界点时，$R_{\mathrm{prefix}}$ 对第 $i$ 位置分差 $m_i$ 的相对偏导数 $2^{8-i} - 1$。"
{
  "cols": 2,
  "legend": [
    {"label": "32 行验证 (k=31)", "color": "var(--clay)", "shape": "line"},
    {"label": "16 行验证 (k=15)", "color": "var(--blue)", "shape": "line"},
    {"label": "8 行验证 (k=7)", "color": "var(--teal)", "shape": "line"}
  ],
  "panels": [
    {
      "title": "期望推进长度 $\\mathbb{E}[L]$ 随命中率 $\\alpha$ 的增长",
      "height": 265,
      "narrowHeight": 230,
      "x": {"domain": [0.5, 1.0], "tickFormat": ".0%", "label": "条件命中率 α"},
      "y": {"domain": [0, 33], "label": "每步推进 token 数"},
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
      "title": "$R_{\\mathrm{prefix}}$ 在各草稿槽位的自然梯度比",
      "height": 265,
      "narrowHeight": 230,
      "x": {"label": "草稿预测位置 i", "domain": ["1", "2", "3", "4", "5", "6", "7"]},
      "y": {"domain": [0, 142], "label": "相对梯度 (第 7 位 = 1)"},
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

这也有个麻烦。要是第一个词猜得太差，$s_1$ 接近零，后面六个位置几乎就学不到东西了。还有一种更早就出局的情况，正确答案压根没挤进前 16 名。

所以在 [训练代码](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/tuning/fit.py) 里，我保留了全词表交叉熵和给定正确前一个词时的条件交叉熵。前者管单个词，后者管搭配。再单独罚一下正确答案排不进前 16 的情况，最后减掉上面的奖励。

$$
\mathcal{L} = 0.25\,\mathcal{L}_{\mathrm{vocab}} + 0.65\,\mathcal{L}_{\mathrm{edge}} + 0.10\,\mathcal{L}_{\mathrm{top16}} - 0.25\,R_{\mathrm{prefix}}
$$

### 日志里少了很多起点

训练数据来自 Pi 的对话记录。我把每次调用小模型前的输入当作一道练习题，让它猜接着会写什么。

假设从位置 0 开始，草稿猜对四个，Qwen 再给一个，下一次就从位置 5 开始。日志里有从 0 和 5 起步的两道题。

换了个小模型，万一它多猜对一个呢？它得从第 6 个位置接着猜，训练时却没见过从这里起步的样子。

```sketch title="把两次起草之间跳过的位置补回来" note="蓝色为原版轨迹实际停留过的 9,833 个锚点；紫色与青色为利用已提交草稿 KV 逐位重建出的 33,264 个内部起点，合计 43,097 个训练位置。"
<svg viewBox="0 0 704 222">
  <rect class="panel" x="0" y="0" width="704" height="222" rx="12"/>
  <text class="small b ink" x="28" y="26">只按原版轨迹落点采样：中间位置从未训练过</text>
  <text class="end small mute" x="676" y="26">原版一步跨过 5 格 (0 → 5)</text>
  <path class="edge" d="M52 62 V46 H652 V62" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="28" y="66" width="48" height="30" rx="5"/><text class="mid mono" x="52" y="81">t+0</text></g>
  <g class="node"><rect x="148" y="66" width="48" height="30" rx="5"/><text class="mid mono mute" x="172" y="81">t+1</text></g>
  <g class="node"><rect x="268" y="66" width="48" height="30" rx="5"/><text class="mid mono mute" x="292" y="81">t+2</text></g>
  <g class="node"><rect x="388" y="66" width="48" height="30" rx="5"/><text class="mid mono mute" x="412" y="81">t+3</text></g>
  <g class="node"><rect x="508" y="66" width="48" height="30" rx="5"/><text class="mid mono mute" x="532" y="81">t+4</text></g>
  <g class="node blue"><rect x="628" y="66" width="48" height="30" rx="5"/><text class="mid mono" x="652" y="81">t+5</text></g>

  <text class="small b ink" x="28" y="124">全锚点展开：每个已提交位置独立重放 KV + 7 掩码</text>
  <text class="end small" x="676" y="124" fill="var(--teal-ink)">新模型落在 t+4 也能覆盖</text>
  <path class="edge" d="M52 156 V140 H532 V156" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="28" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="52" y="175">t+0</text></g>
  <g class="node violet"><rect x="148" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="172" y="175">t+1</text></g>
  <g class="node violet"><rect x="268" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="292" y="175">t+2</text></g>
  <g class="node violet"><rect x="388" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="412" y="175">t+3</text></g>
  <g class="node teal"><rect x="508" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="532" y="175">t+4</text></g>
  <g class="node blue"><rect x="628" y="160" width="48" height="30" rx="5"/><text class="mid mono" x="652" y="175">t+5</text></g>
  <text class="mid small b" x="352" y="206">9,833 个原始验证锚点 + 33,264 个展开内部锚点 = 43,097 个训练起点</text>
</svg>
<svg viewBox="0 0 340 230">
  <rect class="panel" x="0" y="0" width="340" height="230" rx="12"/>
  <text class="small b ink" x="18" y="24">原版只记落点 (0 → 5)</text>
  <path class="edge" d="M36 56 V42 H304 V56" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="18" y="60" width="36" height="28" rx="4"/><text class="mid mono" x="36" y="74">0</text></g>
  <g class="node"><rect x="71.6" y="60" width="36" height="28" rx="4"/><text class="mid mono mute" x="89.6" y="74">1</text></g>
  <g class="node"><rect x="125.2" y="60" width="36" height="28" rx="4"/><text class="mid mono mute" x="143.2" y="74">2</text></g>
  <g class="node"><rect x="178.8" y="60" width="36" height="28" rx="4"/><text class="mid mono mute" x="196.8" y="74">3</text></g>
  <g class="node"><rect x="232.4" y="60" width="36" height="28" rx="4"/><text class="mid mono mute" x="250.4" y="74">4</text></g>
  <g class="node blue"><rect x="286" y="60" width="36" height="28" rx="4"/><text class="mid mono" x="304" y="74">5</text></g>

  <text class="small b ink" x="18" y="118">展开全部内部锚点 (新落点 4 亦受训)</text>
  <path class="edge" d="M36 150 V136 H250.4 V150" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="18" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="36" y="168">0</text></g>
  <g class="node violet"><rect x="71.6" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="89.6" y="168">1</text></g>
  <g class="node violet"><rect x="125.2" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="143.2" y="168">2</text></g>
  <g class="node violet"><rect x="178.8" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="196.8" y="168">3</text></g>
  <g class="node teal"><rect x="232.4" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="250.4" y="168">4</text></g>
  <g class="node blue"><rect x="286" y="154" width="36" height="28" rx="4"/><text class="mid mono" x="304" y="168">5</text></g>
  <text class="mid small b" x="170" y="206">9,833 + 33,264 = 43,097 个训练起点</text>
</svg>
```

我把 Pi 写过的回复重新过了一遍。比如从位置 6 开始，就只用到这里为止已经确认的内容，恢复小模型当时能看到的键值缓存（KV Cache）。后面写了什么只拿来当答案。每个位置都这样做一遍，9,833 个起点就变成了 43,097 个。

按 [Splash 的说明](https://github.com/incoai/splash/blob/9b9c018a3c98277a1c245917b24a96858ec18f5a/docs/models.md#L49-L53)，Inco AI 在 RadixArk 发布的 Qwen4 草稿权重上做了微调。我从 [Inco AI 这份权重](https://huggingface.co/incoai/Qwen4-35B-A3B-DFlash2/tree/c5a9152602aa9af9165e518f1df3aa09688217fe) 出发，接着用 Pi 的记录训练。

训练用了一张 RTX A6000。五层草稿网络里，我用 LoRA 给权重学了一份低秩的改动，秩取 64。连同卷积系数和 RMSNorm 的增益，一共训练了 1,223 万个参数。跑在 Mac 上之前就把这份改动合回了草稿权重，Qwen 本身没动。

为了单看这次微调有没有用，我关掉了所有查找，每次固定算 8 行。测试用 Python 标准库 `string` 和 `filecmp` 的 26 段回复，训练时都没见过。

```data title="写完同样的 10,548 个 token，Qwen 跑了几次？" bars="验证步数" mark="全锚点 + 前缀奖励" note="测试集：Python 标准库 string 与 filecmp 上未见过的 26 段回复；关闭全部查找与外部候选，固定每次 8 行验证。"
训练方法 | 验证步数 | 每步平均推进 (tok/步) | 相对原版省步
原版 DFlash2 | 2444 | 4.32 | —
真实工具轨迹 Rank-64 | 2257 | 4.67 | -7.65%
加入实时 Top-16 准入余量 | 2207 | 4.78 | -9.70%
全锚点 + 前缀奖励 | 2154 | 4.90 | -11.87%
```

写完同样的 10,548 个 token，Qwen 少跑了 290 次。

## 五、让小模型也能看到前面读过的代码

假设 Pi 读文件时看到了这样一个函数定义。

```python
def copy_file(source, destination):
    ...
```

隔了十几轮，模型要写 `copy_file(` 后面的参数。第一个该填源路径还是目标路径？Qwen 还能回头看定义，负责猜接下来几个 token 的 DFlash2 却只能看最近的 2,048 个 token。中间跑一次测试，光终端输出就能把函数定义挤出去。

为了省得再读一遍文件，我想直接用小模型读到函数定义时存下的 Key 和 Value。问题是，窗口里位置有限，从前文里挑哪几段？

Qwen 的稀疏注意力层每次验证时，已经把历史按每 4 个 token 一块打过分了。比如写到函数名时，定义所在的那一块如果得分够高，就能用这个分数把它找回来。

去掉当前这个位置，还剩 2,047 个。我留下最近的 515 个，用上一轮最后一个已接受位置的分数，挑出 383 块历史记录，按原来的先后顺序填满剩下的 1,532 个位置。

```sketch title="给前面读过的代码留出 1,532 个位置" note="利用 Qwen4 上一步验证刚算出的稀疏注意力块分数，从最多 16,384 个已提交位置中选出 383 个高相关四词块，与最近 515 个连续词拼满 2,047 历史配额。"
<svg viewBox="0 0 704 228">
  <rect class="panel" x="0" y="0" width="704" height="228" rx="12"/>
  <text class="caps" x="24" y="26">16K COMMITTED DRAFT KV ARCHIVE · 按目标稀疏注意力分数挑块</text>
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
  <g class="node violet"><rect x="24" y="150" width="482" height="38" rx="5"/><text class="mid mono b" x="265" y="169">383 个高分早期块 × 4 = 1,532 tok</text></g>
  <g class="node teal"><rect x="512" y="150" width="168" height="38" rx="5"/><text class="mid mono b" x="596" y="169">最近连续 515 tok</text></g>
  <text class="mid small mute" x="352" y="210">归档占用 80 MiB 统一内存；连续解码每满 128 个新提交词重新选块打包，中间步直接增量追加。</text>
</svg>
<svg viewBox="0 0 340 236">
  <rect class="panel" x="0" y="0" width="340" height="236" rx="12"/>
  <text class="caps" x="18" y="24">16K ARCHIVE · 注意力选块</text>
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

  <text class="caps" x="18" y="124">草稿窗口 · 共 2,047 历史槽位</text>
  <g class="node violet"><rect x="18" y="138" width="218" height="38" rx="5"/><text class="mid mono b" x="127" y="157">383 × 4 = 1,532</text></g>
  <g class="node teal"><rect x="242" y="138" width="80" height="38" rx="5"/><text class="mid mono b" x="282" y="157">515</text></g>
  <text class="mid small mute" x="170" y="204">每提交 128 tok 刷新一次选块，中间增量追加</text>
</svg>
```

我从两个没参与训练的项目里选了 1,198 个位置。每个位置都让小模型猜两遍，一遍只看最近的内容，一遍用检索后的窗口。两边都数 Qwen 从头连续收下了多少个 token。

只看最近的内容，能留下 4,892 个 token。换成检索到的代码，只剩 4,406 个了。少了将近 10%。

### 我只搬了内存里的位置

假设现在写到了第 12,000 个 token，我从第 1,200 个位置搬回来一段代码。虽然把它放在了离当前很近的地方，但这个 Key 写进缓存的时候，已经按第 1,200 个位置做过一次旋转了。

对 DFlash2 来说，它和眼前这个词还隔着 10,800 个位置。这个距离远远超过了它训练时见过的窗口。

这是旋转位置编码（RoPE）[@rope] 留下的位置信息。做注意力计算时，当前位置用一个叫 Query 的向量去匹配缓存里的 Key。两个向量都按各自的位置转过，匹配时就能看出它们隔了多远。

把向量拆成一对一对的维度来看，每一对都是平面上的一次旋转。设这对维度的角频率为 $\omega$。

$$
R_\theta = \begin{bmatrix} \cos\theta & -\sin\theta \\ \sin\theta & \cos\theta \end{bmatrix}
$$

位置 $m$ 的 Query 和位置 $n$ 的 Key 各自转过一次。

$$
\tilde{q}_m = R_{m\omega} q_m, \qquad \tilde{k}_n = R_{n\omega} k_n
$$

两者做内积，角度一减，留下来的正好是相对位置。

$$
\tilde{q}_m^\top \tilde{k}_n = q_m^\top R_{m\omega}^\top R_{n\omega} k_n = q_m^\top R_{(n - m)\omega} k_n
$$

我想把 $n$ 改成 $n'$，手里只有已经转过的 $\tilde{k}_n$。好在旋转可以叠加，差多少补多少就行。

$$
\tilde{k}_{n'} = R_{n'\omega} k_n = R_{n'\omega} R_{n\omega}^{-1} \bigl(R_{n\omega} k_n\bigr) = \boxed{R_{(n' - n)\omega} \tilde{k}_n}
$$

所以拷贝的时候，把 Key 再转 $(n'-n)\omega$。Value 没做过 RoPE，照抄。前面那一万多个 token 一个都不用重算。

```sketch title="Key 补转一次，Value 原样复制" note="紫色为归档中携带旧位置相位的缓存键，经 Metal 内核左乘旋转差矩阵后迁至连续虚拟窗口位置（青色）；Value 无旋转相位，原样复制；目标模型与原始归档均保持不变。"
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

  <g class="node violet"><rect x="318" y="48" width="112" height="38" rx="5"/><text class="mid b" x="374" y="67">归档 Key (位置 n)</text></g>
  <path class="edge" d="M430 67 H548" marker-end="url(#arrow)"/>
  <tex class="mid small" x="489" y="53">\times\;R_{(n'-n)\omega}</tex>
  <g class="node teal"><rect x="552" y="48" width="128" height="38" rx="5"/><text class="mid b" x="616" y="67">窗口 Key (位置 n')</text></g>

  <g class="node violet"><rect x="318" y="110" width="112" height="38" rx="5"/><text class="mid b" x="374" y="129">归档 Value</text></g>
  <path class="edge" d="M430 129 H548" marker-end="url(#arrow)"/>
  <text class="mid small" x="489" y="117">原样直接复制</text>
  <g class="node teal"><rect x="552" y="110" width="128" height="38" rx="5"/><text class="mid b" x="616" y="129">窗口 Value</text></g>

  <text class="mid small mute" x="496" y="182">仅改写 2,047 临时视图 · 121,007 处探针最大误差 0.0079</text>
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

  <g class="node violet"><rect x="18" y="206" width="96" height="34" rx="5"/><text class="mid b" x="66" y="223">归档 Key</text></g>
  <path class="edge" d="M114 223 H216" marker-end="url(#arrow)"/>
  <tex class="mid small" x="165" y="210">R_{(n'-n)\omega}</tex>
  <g class="node teal"><rect x="220" y="206" width="102" height="34" rx="5"/><text class="mid b" x="271" y="223">窗口 Key</text></g>

  <g class="node violet"><rect x="18" y="254" width="96" height="34" rx="5"/><text class="mid b" x="66" y="271">归档 Value</text></g>
  <path class="edge" d="M114 271 H216" marker-end="url(#arrow)"/>
  <text class="mid small" x="165" y="259">原样复制</text>
  <g class="node teal"><rect x="220" y="254" width="102" height="34" rx="5"/><text class="mid b" x="271" y="271">窗口 Value</text></g>
</svg>
```

这次我连选出来的 383 块都没换，只补了这次旋转。能留下的 token 从 4,406 个变成了 5,071 个，终于比原来只看最近内容的 4,892 个多了一些。

如果随机挑 383 块，再做同样的旋转，能留下的 token 比只看最近的内容还少 0.78%。

```echarts title="同一批历史片段，补转前后差了 665 个 token" note="使用相同的微调权重，在留出项目 filedetail 与 templatego 共 22 条长请求（4.3K–17.1K 上下文）的 1,198 个相同锚点上测得。数值为相对最近连续窗口（recent）的保留 token 变化百分比；三组依次对应 raw（保留旧相位）、random（随机选块并旋转）与 virtual（注意力选块并旋转）。" height="330"
{
  "tooltip": {"trigger": "axis", "valueFormatter": "{value}%"},
  "legend": {},
  "grid": {"top": 66, "bottom": 42, "left": 30, "right": 16},
  "xAxis": {
    "type": "category",
    "axisLabel": {"interval": 0},
    "data": ["4–8K\n(678点)", "8–16K\n(374点)", "16K+\n(146点)", "全部\n(1,198点)"]
  },
  "yAxis": {
    "type": "value",
    "min": -15,
    "max": 11,
    "axisLabel": {"formatter": "{value}%"}
  },
  "series": [
    {
      "name": "只检索不旋转",
      "type": "bar",
      "itemStyle": {"color": "var(--stone)"},
      "label": {"show": true, "position": "bottom", "formatter": "{c}%"},
      "data": [-11.87, -7.28, -7.13, -9.93]
    },
    {
      "name": "随机选块+旋转",
      "type": "bar",
      "itemStyle": {"color": "var(--blue)"},
      "data": [-1.12, 0.19, -1.78, -0.78]
    },
    {
      "name": "检索+RoPE旋转",
      "type": "bar",
      "itemStyle": {"color": "var(--clay)"},
      "label": {"show": true, "position": "top", "formatter": "+{c}%"},
      "data": [1.26, 8.06, 3.76, 3.66]
    }
  ]
}
```

## 六、最后到底快了多少？

我把对 Splash 的这些改动放在了 [EnvDraft](https://github.com/mizorewww/envdraft) 里。比如模型要改一段代码，CPU 先把能从文件里抄的部分备好，小模型 DFlash2 也能给出猜测。每一步选一份草稿，再让 Qwen 一起检查里面的 token。

```sketch title="一次编辑请求在 EnvDraft 里怎么走" note="橙色为 CPU 异步构建的结构化环境与语义候选；蓝色为 GPU 五层神经草稿模型与 RoPE 虚拟历史窗口；青色为冻结的 Qwen4-35B-A3B 目标验证器，所有候选均须通过目标模型逐步核验后方可提交。"
<svg viewBox="0 0 704 298">
  <rect class="panel" x="0" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="18" y="24">CPU · 环境与语义候选库</text>
  <g class="node orange"><rect x="18" y="40" width="188" height="44" rx="6"/><text class="mid b" x="112" y="55">按函数切分，再做转义</text><text class="mid small" x="112" y="73">预拼 JSON oldText / Shell 片段</text></g>
  <g class="node orange"><rect x="18" y="94" width="188" height="44" rx="6"/><text class="mid b" x="112" y="109">TypeScript 语言服务实验</text><text class="mid small" x="112" y="127">符号绑定解析与跨作用域重命名</text></g>
  <g class="node plain"><rect x="18" y="148" width="188" height="38" rx="6"/><text class="mid b" x="112" y="167">历史后缀与跨轮检索索引</text></g>
  <path class="edge" d="M112 186 V206" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="18" y="210" width="188" height="66" rx="6"/><text class="mid b" x="112" y="229">用决策树选择草稿</text><text class="mid small" x="112" y="248">匹配长度 · 跨源共识 · 近 8 步反馈</text><text class="mid small" x="112" y="264">与 GPU 预填充并行，零提示词膨胀</text></g>

  <rect class="panel" x="240" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="258" y="24">GPU · 神经起草与虚拟窗口</text>
  <g class="node violet"><rect x="258" y="40" width="188" height="52" rx="6"/><text class="mid b" x="352" y="57">16K 历史选块 + RoPE 重定位</text><tex class="mid small" x="352" y="78">\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n</tex></g>
  <path class="edge" d="M352 92 V110" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="258" y="114" width="188" height="62" rx="6"/><text class="mid b" x="352" y="132">DFlash2 五层并行草稿</text><text class="mid small" x="352" y="150">Rank-64 微调 · 连续前缀奖励损失</text><text class="mid small" x="352" y="166">一次前向输出 7 位置 16×16 转移表</text></g>
  <path class="edge" d="M206 243 H254" marker-end="url(#arrow)"/>
  <path class="edge" d="M352 176 V206" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="258" y="210" width="188" height="66" rx="6"/><text class="mid b" x="352" y="229">动态验证宽度门控</text><text class="mid small" x="352" y="248">新写代码 → 8 行神经候选树</text><text class="mid small" x="352" y="264">64-tok 确认长匹配 → 16 / 32 行直验</text></g>

  <rect class="panel" x="480" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="498" y="24">METAL · 冻结目标模型验证</text>
  <g class="node teal"><rect x="498" y="40" width="188" height="72" rx="6"/><text class="mid b" x="592" y="58">Qwen4-35B-A3B (4-bit)</text><text class="mid small" x="592" y="77">批量验证（8 / 16 / 32 行）</text><text class="mid small" x="592" y="95">重专家优先 · 5.27 KiB 精简线程组</text></g>
  <path class="edge" d="M446 243 H466 V76 H494" marker-end="url(#arrow)"/>
  <path class="edge" d="M592 112 V134" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="498" y="138" width="188" height="58" rx="6"/><text class="mid b" x="592" y="156">精确状态提交与分歧回滚</text><tex class="mid small" x="592" y="178">S_r = (f_r \circ \cdots \circ f_1)(S_0)</tex></g>
  <path class="edge" d="M592 196 V218" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="498" y="222" width="188" height="42" rx="21"/><text class="mid b" x="592" y="243">无损输出 L = 1 + A 个 token</text></g>
  <path class="edge dash" d="M592 264 V286 H232 V66 H254" marker-end="url(#arrow)"/>
</svg>
<svg viewBox="0 0 340 554">
  <rect class="panel" x="0" y="0" width="340" height="170" rx="12"/>
  <text class="caps" x="16" y="24">1 · CPU 环境与语义起草</text>
  <g class="node orange"><rect x="16" y="38" width="148" height="46" rx="6"/><text class="mid b" x="90" y="54">切分代码并转义</text><text class="mid small" x="90" y="72">oldText 候选块</text></g>
  <g class="node orange"><rect x="176" y="38" width="148" height="46" rx="6"/><text class="mid b" x="250" y="54">TS 起草实验</text><text class="mid small" x="250" y="72">作用域符号重命名</text></g>
  <path class="edge" d="M90 84 V102 H170 V108" marker-end="url(#arrow)"/>
  <path class="edge" d="M250 84 V102 H170" />
  <g class="node violet"><rect x="16" y="112" width="308" height="42" rx="6"/><text class="mid b" x="170" y="127">用决策树选择草稿</text><text class="mid small" x="170" y="144">与 GPU 并行构建，不占模型输入长度</text></g>

  <rect class="panel" x="0" y="184" width="340" height="176" rx="12"/>
  <text class="caps" x="16" y="208">2 · GPU 神经起草与宽度门控</text>
  <g class="node violet"><rect x="16" y="222" width="308" height="42" rx="6"/><text class="mid b" x="170" y="237">16K 历史选块 + RoPE 原地旋转重定位</text><tex class="mid small" x="170" y="254">\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n</tex></g>
  <path class="edge" d="M170 264 V276" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="16" y="280" width="148" height="62" rx="6"/><text class="mid b" x="90" y="300">DFlash2</text><text class="mid small" x="90" y="318">前缀奖励微调</text><text class="mid small" x="90" y="333">8 行神经候选树</text></g>
  <g class="node plain"><rect x="176" y="280" width="148" height="62" rx="6"/><text class="mid b" x="250" y="300">动态宽度门控</text><text class="mid small" x="250" y="318">64-tok 确认长匹配</text><text class="mid small" x="250" y="333">直验 16 / 32 行</text></g>

  <rect class="panel" x="0" y="374" width="340" height="180" rx="12"/>
  <text class="caps" x="16" y="398">3 · METAL 冻结目标模型验证</text>
  <g class="node teal"><rect x="16" y="412" width="308" height="48" rx="6"/><text class="mid b" x="170" y="429">Qwen4-35B-A3B · 批量验证</text><text class="mid small" x="170" y="447">GdnTape 递归状态回滚 · 5.27 KiB 精简 MoE 暂存</text></g>
  <path class="edge" d="M170 460 V476" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="16" y="480" width="308" height="36" rx="18"/><text class="mid b" x="170" y="498">无损提交 L = 1 + A 个 token，回写状态与归档</text></g>
  <text class="mid small mute" x="170" y="536">目标权重与输出分布全程保持不变</text>
</svg>
```

### 同一条编辑请求，改之前和改之后

我从 Pi 的记录里取出一条编辑请求。任务是把 Python 测试里准备环境的代码抽成一个函数。固定输入，让原版 Splash 和 EnvDraft 各自生成一遍修改前后的代码。两边写出的 793 个 token 完全一样。

我给每一步加了计时。Qwen 每验证一次草稿，原版 Splash 平均花 23.68 毫秒，改完以后 31.25 毫秒。

每步能验证更多候选，总步数从 149 次降到了 68 次。其中 28 次用上了我在 CPU 上准备的草稿。

```sketch title="两轮回放里，Qwen 一共少检查了 645 个候选" note="两次正反顺序回放合计。灰色包含候选树上未走到的旁支与分歧点之后被丢弃的词。"
<svg viewBox="0 0 704 196">
  <rect class="panel" x="0" y="0" width="704" height="196" rx="12"/>
  <text class="small b ink" x="28" y="28">原版 Splash（单次 149 步 · 23.68 ms/步）</text>
  <text class="end mono small mute" x="676" y="28">总提交候选 2,589</text>
  <g class="node teal"><rect x="28" y="42" width="320" height="34" rx="5"/><text class="mid mono b" x="188" y="59">接受 1,288 (49.7%)</text></g>
  <g class="node"><rect x="352" y="42" width="324" height="34" rx="5"/><text class="mid mono mute" x="514" y="59">未采用 1,301</text></g>

  <text class="small b ink" x="28" y="112">EnvDraft（单次 68 步 · 31.25 ms/步）</text>
  <text class="end mono small" x="676" y="112" fill="var(--teal-ink)">总提交候选 1,944（少验 645 个）</text>
  <g class="node teal"><rect x="28" y="126" width="361" height="34" rx="5"/><text class="mid mono b" x="208.5" y="143">接受 1,450 (74.6%)</text></g>
  <g class="node"><rect x="393" y="126" width="123" height="34" rx="5"/><text class="mid mono mute" x="454.5" y="143">未采用 494</text></g>
</svg>
<svg viewBox="0 0 340 202">
  <rect class="panel" x="0" y="0" width="340" height="202" rx="12"/>
  <text class="small b ink" x="18" y="26">Splash (149 步)</text>
  <text class="end mono small mute" x="322" y="26">候选 2,589</text>
  <g class="node teal"><rect x="18" y="40" width="149" height="32" rx="5"/><text class="mid mono b" x="92.5" y="56">接受 1,288</text></g>
  <g class="node"><rect x="171" y="40" width="151" height="32" rx="5"/><text class="mid mono mute" x="246.5" y="56">弃 1,301</text></g>

  <text class="small b ink" x="18" y="112">EnvDraft (68 步)</text>
  <text class="end mono small" x="322" y="112" fill="var(--teal-ink)">候选 1,944</text>
  <g class="node teal"><rect x="18" y="126" width="168" height="32" rx="5"/><text class="mid mono b" x="102" y="142">接受 1,450</text></g>
  <g class="node"><rect x="190" y="126" width="58" height="32" rx="5"/><text class="mid mono mute" x="219" y="142">494</text></g>
</svg>
```

上图合并了两轮。拆回一轮看，每次验证总会由 Qwen 自己写一个 token，其余的都来自它接受的草稿。

$$
\begin{aligned}
\text{Splash}:\quad 793 &= \underbrace{644}_{\text{草稿命中}} + \underbrace{149}_{\text{目标模型步数}} \\
\text{EnvDraft}:\quad 793 &= \underbrace{725}_{\text{草稿命中}} + \underbrace{68}_{\text{目标模型步数}}
\end{aligned}
$$

同一条回复，草稿多猜对 81 个，Qwen 就少跑 81 次。把步数和每步的耗时乘起来，这组回放快了 1.66 倍。

$$
\frac{\mathrm{TPS}_{\mathrm{EnvDraft}}}{\mathrm{TPS}_{\mathrm{Splash}}} = \underbrace{\frac{149}{68}}_{\text{步数比 } 2.19\times} \times \underbrace{\frac{23.68\;\mathrm{ms}}{31.25\;\mathrm{ms}}}_{\text{单步耗时比 } 0.76\times} \approx 1.66\times
$$

去掉计时用的探针，我又换着顺序跑了四次。两边输出逐字节相同，原来要 **3.68 秒，现在要 2.10 秒**，从 215.23 到 378.17 tok/s。

下面的动画把三种跑法放在一起，进度条按平均速度推进。停在 2.10 秒时，EnvDraft 刚好写完。下面的滑块可以调草稿每个位置猜对的概率，看看猜得没那么准时，一次验 32 行还划不划算。

```widget src="../widgets/envdraft/verify.js" title="同一条编辑请求，2.10 秒时各写了多少？" note="动画按平均速度播放。Splash 和 EnvDraft 的速度取自 v1.0.0 正反两轮回放，步数取自带计时探针的回放。单行解码按 Terminal-Bench 实测的 84.91 tok/s 估算。下方曲线代入 M3 Max 在 8、16、32 行下的实测单步耗时。"
../images/envdraft/w-verify.png | 静态图：单行自回归（85 tok/s）、原版 Splash（215 tok/s，149 步）与 EnvDraft（378 tok/s，68 步）在 2.10 秒时刻的完成度对比，以及 8/16/32 行验证吞吐随命中率变化的曲线
../images/envdraft/w-verify-n.png | 手机版静态截图
```

### 让 Pi 自己跑

固定一条请求，测到的是生成这段回复的速度。要看 Pi 自己能不能把事情做完，还得让它从读文件开始，自己决定改哪里、跑什么命令，遇到报错再怎么改。

我从自己维护的仓库里挑了三处已经做过的改动，把代码退回去，让原版 Pi 1.11.0 再做一次。

- `extract` 要把两处测试共用的环境准备代码抽成一个函数。
- `exit` 要让基准测试失败时返回非零退出码，同时把失败记录留在 CSV 里。
- `single` 要改一个跑基准测试的命令行工具。原来一次比较多个配置，现在还得能单独跑一个。比如 `--modes swe` 只跑一种，`--modes stock swe fusion` 一次跑三种。

每道题放在单核、2 GB 内存的 Linux 容器里，给 65 秒。Pi 退出以后再跑它看不到的测试。三道题为一轮，每轮重启推理服务，换个出题顺序。

```echarts title="Pi 跑三轮仓库任务的解码速度（tok/s）" note="逐个生成和原版 Splash 的速度来自同一台机器上的单题对照；EnvDraft 测的是三道真实维护任务连续三次独立重启的整批净解码吞吐（扣除每条回复由预填充产生的首词，不计工具执行与等待时间）。" height="335"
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
    "data": ["逐个生成", "原版 Splash", "第 1 轮", "第 2 轮", "第 3 轮", "三轮合并"]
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

三轮下来，116 条回复，扣掉每条在预填充时就出来的第一个 token，一共生成了 37,050 个。解码用了 105.245 秒，合起来是 **352.04 tok/s**。

这里没算读输入、等命令执行和跑测试的时间。

```data title="三道题各跑三次，哪道最快？" bars="解码 tok/s" mark="single（单配置运行模式）" note="通过率由容器内后置隐藏测试独立判定。只合并前两道通过测试的任务（8,712 token / 32.40 s），解码速度为 268.92 tok/s。"
仓库维护任务 | 净解码 token | 每步推进 (tok/步) | 解码 tok/s | 隐藏功能测试
extract（抽取公共函数） | 6084 | 6.05 | 283.99 | 3 / 3 通过
exit（保留失败记录与退出码） | 2628 | 4.68 | 239.49 | 3 / 3 通过
single（单配置运行模式） | 28338 | 9.79 | 389.00 | 0 / 3 通过
```

### 写得最快的那道题

让命令行工具支持单独跑一个配置的那道题（`single`），解码速度接近 390 tok/s，三次都没通过隐藏测试。

我翻了一份开发期间的记录。为了确认新旧两种用法都能跑，Qwen 连着写了两份 42 行的 Python 测试脚本。第 18 轮测一个配置，第 19 轮测三个。

两份做个 diff，只有第 38 和第 40 行不一样。

第二次写到第 38 行才需要换参数。在这之前，Qwen 连续 13 次验证，每次都写满 32 个 token。光抄前 37 行的那一小段，速度到了 641.5 tok/s。

```trace title="两份测试脚本的第 27 行" note="取自开发期间的 single 任务第 18–19 轮，节选第 27、38–40 行和判分报错。"
cmd | python3 - <<'EOF'
  # 第 1–26 行：构造模拟计时目录与输入记录
  "timing": {"predicted_n": 10, "predicted_ms": 100.0, "first_token_ms": 20.0},
  # …
  sys.argv = ['fusion_terminal.py', '--id', 'abc', '--save', '/tmp/x.csv', '--modes', 'swe']
  ft.main()
  print("single-mode run completed")
  EOF
note | 第 18 轮：模型首写 42 行自测脚本，第 27 行给模拟数据填上了 first_token_ms
out | single-mode run completed
cmd | python3 - <<'EOF'
  # 第 1–37 行与上一条命令逐字相同（含第 27 行的 "first_token_ms": 20.0）
  sys.argv = ['fusion_terminal.py', '--id', 'abc', '--save', '/tmp/x.csv', '--modes', 'stock', 'swe', 'fusion']
  ft.main()
  print("multi-mode run completed")
  EOF
note | 第 19 轮：前 37 行一字未改，触发连续 13 次 32 行满额验证（局部 641.5 tok/s）
out | multi-mode run completed
error | KeyError: 'first_token_ms'
note | 隐藏测试集里有一条记录不含该可选字段，模型主代码直接用字典下标读取导致崩溃
```

这两份脚本都会造一条假的计时记录。第 27 行的 `"first_token_ms": 20.0` 表示等了 20 毫秒才收到第一个 token。这个字段可以没有，两份脚本却都填了。隐藏测试给了一条缺少这个字段的记录，程序直接按键名去取值，就报了 `KeyError`。

## 附录：几个 Metal 内核的改动

一次验 8 行，每行都会选 8 个路由专家。假如这 8 行全选了同一批专家，就只用读 8 份路由专家的权重。要是完全没有重合，就得读 64 份。下面算算实际能省下多少读取。

### 一份权重用了几次

算术强度衡量从内存里每读一个字节能做几次浮点运算。设一层的输入和输出维度分别是 $D_{\mathrm{in}}$ 和 $D_{\mathrm{out}}$，一次算 $m$ 行。每个权重占 4 bit，每次乘加算两次运算。忽略激活和量化系数，稠密层的算术强度是：

$$
I_{\mathrm{dense}}(m) = \frac{F}{B_W} \approx \frac{2 m D_{\mathrm{in}} D_{\mathrm{out}}}{\frac{1}{2} D_{\mathrm{in}} D_{\mathrm{out}}} = 4m \;\mathrm{FLOP/Byte}
$$

换成 MoE，每行要算 $K=8$ 个路由专家和一个共享专家。设 $m$ 行一共选到 $U(m)$ 个不同的路由专家，理想情况下只要读 $U(m)+1$ 份权重。每个专家的门控、上投影、下投影各有一块矩阵，隐藏维度 $D=2048$，中间维度 $D_{\mathrm{moe}}=512$。

$$
I_{\mathrm{MoE}}(m) = \frac{2 m (K + 1) \cdot 3 D D_{\mathrm{moe}}}{\frac{1}{2}\bigl(U(m) + 1\bigr) \cdot 3 D D_{\mathrm{moe}}} = \frac{4 m (K + 1)}{U(m) + 1} \;\mathrm{FLOP/Byte}
$$

代入 $U(8)=28.23$，每字节约 9.85 次浮点运算。单行是 4 次，8 行稠密层则是 32 次。

```echarts title="一次验 8 行，约一半的路由专家只分到 1 行" note="M3 Max 实测 8,720 次逐层分派（覆盖 Go、中文与真实 Pi 请求，共 246,161 个路由专家计算块；另有 1 个共享专家固定服务全部 8 行）。Splash 对 1–2 行走列向量 GEMV，3 行及以上走分块矩阵乘 GEMM。" height="300"
{
  "tooltip": {"trigger": "axis"},
  "xAxis": {
    "type": "category",
    "data": ["1 行", "2 行", "3 行", "4 行", "5 行", "6 行", "7 行", "8 行"],
    "name": "单个路由专家在同一步内分到的输入行数",
    "nameLocation": "middle",
    "nameGap": 28
  },
  "yAxis": {
    "type": "value",
    "axisLabel": {"formatter": "{value}K"}
  },
  "series": [
    {
      "name": "专家计算块数（千）",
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

### 三处小改动

**先提交行数多的专家。** 只分到一两行的计算块占了 70.6%。我用 GPU 已经算好的前缀和，把共享专家和分到 3 到 8 行的专家排在前面。52 对输出相同的请求里，48 对变快，合起来快了 1.82%。

**直接把量化系数读进寄存器。** 把 4-bit 权重还原成计算用的数值，要用到缩放和偏移系数。我用的量化格式 `AF4G64` 每 64 个输入通道共用一组系数，相邻两次 32 项乘积用的是同一组。省掉线程组暂存和两次同步后，稠密层每组的静态内存从 2,064 字节降到 16 字节。42 对 Pi 请求测到的提升在 1.14% 到 2.63% 之间。

**下投影少留一点空间。** 专家算完中间结果，还要乘一块矩阵，把输出变回模型用的维度。这一步叫下投影。GPU 上一起执行同一条指令的线程组成一个 SIMD 组，原来每组留两块 $32\times32$ 的权重。我改成一块 $32\times32$ 权重和一块 $8\times32$ 输入。编译后每个线程组从 8,464 字节降到 5,392 字节，16 组测试的 4,718,592 个输出值逐字节一致。

最后这处单独跑固定 8 行的测试，快慢还在噪声里。合入前后，完整的三轮 Pi 任务从 326.72 到了 352.04 tok/s。Pi 每次走的路径会变，我没法把这段差额全算在这一个内核上。

## 附录：在本机复现

[EnvDraft](https://github.com/mizorewww/envdraft) 里有补丁、草稿模型的权重增量、回放和脱敏后的计时记录。只想看结果的话，有 Python 3 就够了，不用下载模型。

```sh
git clone -b v1.0.0 --depth 1 https://github.com/mizorewww/envdraft.git
cd envdraft
./envdraft report
```

在 Apple Silicon Mac 上实跑需要 macOS 26.4 或更新版本、带 Metal 4 工具链的 Xcode 和 `uv`。第一次会编译两套引擎，下载约 34 GB 的权重和增量包。

```sh
# 正反两轮 ABBA 对跑原版 Splash 与 EnvDraft（逐字核对编辑参数一致性）
./envdraft replay

# 启动本地推理服务（监听 http://127.0.0.1:18382/v1，模型名 qwen4）
./envdraft serve
```

装了 Docker 和 npm 还可以用 `./envdraft benchmark` 重跑那三道题。想比较同一条回复的速度，用 `./envdraft replay`。

我给 Splash 提了三个 PR，分别是 [检查恢复前缀快照后输出在哪里分叉](https://github.com/incoai/splash/pull/1588)、[补上跨验证块的采样测试](https://github.com/incoai/splash/pull/1589) 和 [用一次完整的文件编辑测速](https://github.com/incoai/splash/pull/1590)。

## 参考资料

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
uuid: 4f8a21c0-7d3b-4c9e-9a12-1e5b8d03f101

## 因果掩码并行验证的无损性与单步推进恒等式

在贪心投机解码中，将上一步已确认的锚点词 $x_t$ 与草稿模型猜出的 $k$ 个候选词拼成 $m = k + 1$ 行送入目标模型做一次前向传播：

1. 若开头连续猜对了 $A$ 个词（$0 \le A \le k$），第 $A + 1$ 行输入在 **{{c1::下三角因果掩码 $M_{\mathrm{causal}}$}}** 保护下仅能看见正确前缀 $(x_{\le t}, \hat{x}_{1:A})$，从未读过错误的第 $A + 1$ 个猜测词，因此该行选出的纠错词与逐词自回归生成严格一致。
2. 单次目标验证实际写出的无损 token 数恒为 **{{c2::$L = 1 + A$}}**；整段净解码长度 $N_{\mathrm{net}}$ 恒等于 **{{c2::草稿接受词数 + 目标模型前向步数}}**。

Extra
因此草稿每多连续填对若干关键位置，减少的不仅是小模型开销，而是直接等额削减目标大模型的完整前向传播次数。

---

type: cloze
tags: ML/LLM ML/MoE ML/Hardware
uuid: 4f8a21c0-7d3b-4c9e-9a12-1e5b8d03f102

## 4-bit 稠密线性层与稀疏 MoE 投机验证的算术强度对比

忽略激活与量化元数据开销，当单次并行验证行数从 $1$ 扩至 $m$ 时：

1. **4-bit 稠密线性层**权重只读一次供 $m$ 行全部复用，理想算术强度 $I_{\mathrm{dense}}(m)$ 为 **{{c1::$4m\;\mathrm{FLOP/Byte}$}}**。
2. **稀疏 MoE 层**（每词激活 $K$ 个路由专家 + $1$ 个共享专家）中，若 $m$ 行共激活 $U(m)$ 个不重复路由专家，则有效算术强度 $I_{\mathrm{MoE}}(m)$ 为 **{{c2::$\dfrac{4m(K+1)}{U(m)+1}\;\mathrm{FLOP/Byte}$}}**。

Extra
在 `Qwen4-35B-A3B`（$K=8$）的 8 行验证实测中，平均激活 $U(8) = 28.23$ 个不同路由专家，其中约 $50.2\%$ 的路由专家块仅服务 1 行。1–2 行的块走 GEMV，3–8 行的块与共享专家走分块 GEMM。

---

type: basic
tags: ML/LLM ML/SpeculativeDecoding ML/Training
uuid: 4f8a21c0-7d3b-4c9e-9a12-1e5b8d03f103

## 连续前缀奖励的位置梯度权重推导

Front
在训练并行草稿模型时，定义 $k = 7$ 个位置的平滑连续前缀奖励 $R_{\mathrm{prefix}} = \sum_{j=1}^7 \prod_{i=1}^j s_i$，其中 $s_i = \sigma(m_i / \tau)$ 为第 $i$ 位分差 $m_i$ 的平滑胜率。
1. 写出 $\frac{\partial R_{\mathrm{prefix}}}{\partial m_i}$ 的表达式；
2. 当 $s_1 = \dots = s_7 = 0.5$ 时，第 $i$ 位相对第 $7$ 位的梯度倍数是多少？为什么不能单独只用 $-R_{\mathrm{prefix}}$ 作损失？

Back
1. 前 $i-1$ 项不含 $s_i$，从第 $i$ 项起每项均含 $s_i$，故：
   $$\frac{\partial R_{\mathrm{prefix}}}{\partial m_i} = \frac{1 - s_i}{\tau} \sum_{j=i}^{7} \prod_{r=1}^{j} s_r$$
2. 代入 $s_r = 1/2$，求和 $\sum_{j=i}^7 2^{-j} = 2^{-7}(2^{8-i} - 1)$，归一化第 7 位为 $1$ 后，第 $i$ 位相对梯度精确为 **$2^{8-i} - 1$**（第 1 位是第 7 位的 **$127$ 倍**）。
3. 若单独使用该奖励，一旦前面某个位置 $s_1 \approx 0$，连乘因子会使后续位置的梯度全部消失；因此需配合全词表交叉熵、Teacher-Forced 候选池条件交叉熵与 Top-16 准入余量损失联合训练。

---

type: cloze
tags: ML/LLM ML/RoPE ML/LongContext
uuid: 4f8a21c0-7d3b-4c9e-9a12-1e5b8d03f104

## 缓存键的原地 RoPE 旋转位置迁移公式

将绝对位置 $n$ 处已编码旋转相位的缓存键 $\tilde{k}_n = R_{n\omega} k_n$ 检索搬入草稿模型的虚拟连续窗口位置 $n'$ 时：

1. 若直接原样拷贝，注意力内积相位仍为 **{{c1::$(n - m)\omega$}}**，远超草稿模型的局部注意力训练窗口导致命中率退步。
2. 利用二维正交旋转群性质 $R_{n'\omega} R_{n\omega}^{-1} = R_{(n'-n)\omega}$，无需重跑前向，只需在拷贝时对 Key 原地左乘 **{{c2::$R_{(n' - n)\omega}$}}**（即 $\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n$），而对缓存 Value **{{c3::原样直接复制}}**。

Extra
在 1,198 个长上下文起草锚点上，相同的 383 个检索块仅靠补上这一步旋转，保留 token 变化就从 $-9.93\%$ 翻转为 $+3.66\%$（8–16K 区间达 $+8.06\%$）。

---

type: basic
tags: ML/LLM ML/Systems ML/AppleSilicon
uuid: 4f8a21c0-7d3b-4c9e-9a12-1e5b8d03f105

## 16 行分块验证与一次 32 行宽验证的硬件盈亏边界

Front
设长复制候选链包含 31 个待验词。方案甲先跑首块 16 行（1 锚点 + 15 候选，耗时 $C_{16}$），仅当首块全中且第 16 行目标输出也吻合第 16 候选时（概率记为 $p$），再花 $C'_{16}$ 跑后半块；方案乙直接一次跑 32 行（耗时 $C_{32}$）。
推导方案乙期望耗时更短的条件，并代入 M3 Max 实测值（$C_{16}=24.86\;\mathrm{ms}, C'_{16}=25.19\;\mathrm{ms}, C_{32}=39.11\;\mathrm{ms}$）求阈值 $p^*$。

Back
比较期望耗时 $\mathbb{E}[T_{\mathrm{split}}] = C_{16} + p\,C'_{16}$ 与 $\mathbb{E}[T_{\mathrm{wide}}] = C_{32}$，一次验证 32 行更快的充要条件为：

$$p > p^* = \frac{C_{32} - C_{16}}{C'_{16}}$$

代入实测值：$p^* = (39.11 - 24.86) / 25.19 \approx \mathbf{56.6\%}$。因此实际部署时仅在确认进入高置信长匹配（上一轮满额命中且连续匹配 $\ge 64$ token）时才开启 32 行物理验证。
