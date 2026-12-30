---
title: "我怎样让 Qwen4 在 M3 Max 上跑到 350 tok/s"
subtitle: "多算胜，少算不胜"
subtitle_source: "孙武《孙子兵法·始计篇》"
subtitle_url: "https://www.gushiwen.cn/guwen/bookv.aspx?id=39"
description: "在 M3 Max 上给 Qwen4-35B-A3B 做面向编程智能体的投机解码。从因果掩码推导验证、草稿微调的连续命中奖励、RoPE 历史重定位和 32 行验证的成本，最后用 Pi 回放和真实代码维护任务检验。附代码、权重增量和复现方法。"
date: 2026-12-30
tag: "技术"
tags:
  - "llm"
  - "Qwen4"
  - "Apple Silicon"
  - "投机解码"
  - "agent"
---

我在自己的 M3 Max 上，把 Qwen4 改一段 Python 代码的速度从 **225 tok/s 提到了 373 tok/s**。

我平时在终端里用 [Pi](https://pi.dev/) 写代码。这次我让它把一个函数中准备测试环境的部分抽出来，方便另外一个地方复用。我把 Pi 发给模型的那条请求存了下来，用原版推理框架跑了两次，再和我改过的版本对跑，第二轮交换顺序。

```data title="同一条 Pi 请求，生成相同的编辑" bars="tok/s" mark="EnvDraft" note="输入 3,827 个 token。每个版本跑两次，解码时间取均值，速度按总量计算。"
推理框架 | 净输出 | 解码耗时 | tok/s
Splash | 793 | 3.53 s | 224.77
EnvDraft | 793 | 2.13 s | 373.16
```

两边传给编辑工具的参数相同，解码长度也一样。我没动 Qwen4 的权重。原来生成这次修改要等 3.53 秒，现在只要 2.13 秒。

我想知道省下来的 1.4 秒花在了哪里，就把每次跑一遍大模型的时间也算了一下。原来平均一步 23.68 毫秒，后来却要 31.25 毫秒。

**每一步算得更慢了，为什么整条回复反而快了这么多？**

我用的是一台 128 GB 内存的 M3 Max MacBook Pro，模型是 [4 bit 的 Qwen4-35B-A3B](https://huggingface.co/mlx-community/Qwen4-35B-A3B-4bit)。我从 [Splash 1.9.2](https://github.com/incoai/splash/tree/9b9c018a3c98277a1c245917b24a96858ec18f5a) 开始改，自己这套实现叫 [EnvDraft](https://github.com/mizorewww/envdraft)。原版已经在用投机解码，一步就能生成好几个 token。

标题里的 **350 tok/s** 来自另一次实验。我让 Pi 自己读文件、改代码、跑命令，三道仓库维护题各做三遍。合起来的解码速度是 352.04 tok/s，功能测试通过了六次。只看做对的两道题，速度是 268.92 tok/s。为什么做得最差的那道题反而写得最快，后面会再讲到。

1. 自回归模型怎么能一次生成多个 token？先从 Transformer 的因果掩码推导投机解码的加速比。
2. 草稿模型应该学什么？从连续猜对的长度出发，推导我微调 DFlash2 用的损失函数。
3. 写代码有什么特殊的地方？拆开上面那次编辑，看看在模型动笔之前，我们已经知道了多少内容。
4. 草稿模型看不见很早以前读过的代码怎么办？从注意力里挑出相关的历史，再用 RoPE 把它们搬到最近的窗口。
5. 一次让 GPU 验证多少个位置最划算？量出执行成本，算出选择 16 行还是 32 行的条件，最后回到 Pi。

## 一、自回归模型为什么能并行生成多个 token？

### 1. 训练能一次算完，推理为什么得逐词生成？

在之前[推导 Muon 的文章](/posts/from-transformer-matrices-to-muon/)里，我用一条三词的句子，把 Transformer 在训练和推理时的矩阵运算展开算了一遍。这里我们接着看输出层。

给定一段长度为 $T$ 的文本，语言模型把整段文本的联合概率分解成一串条件概率。

$$
P_\theta(x_{1:T})=\prod_{t=1}^{T}P_\theta(x_t\mid x_{<t})
$$

训练时，整段文本已经给定了。经过词嵌入和中间各层，我们得到最后一层的隐藏状态 $H\in\mathbb R^{T\times D}$。把它乘上输出层权重的转置。

$$
\underbrace{Z}_{T\times V}
=
\underbrace{H}_{T\times D}
\underbrace{W_{\mathrm{head}}^\top}_{D\times V}
$$

$D$ 是隐藏层维度，$V$ 是词表大小。矩阵 $Z$ 的每一行都有 $V$ 个分数，预测的都是紧跟在这个位置后面的 token。

为什么把后面的答案都送进模型了，前面的位置还可以拿来做预测？看一下四个位置的因果掩码。

$$
M=\begin{bmatrix}
0&-\infty&-\infty&-\infty\\
0&0&-\infty&-\infty\\
0&0&0&-\infty\\
0&0&0&0
\end{bmatrix}
$$

把它加到注意力分数上。

$$
\operatorname{Attention}(Q,K,V)
=\operatorname{softmax}\left(\frac{QK^\top}{\sqrt{d_k}}+M\right)V
$$

经过 softmax，掩码里为 $-\infty$ 的位置权重恰好为零。第二行只能看前两个位置，第三行只能看前三个。**一次前向传播，其实已经同时回答了好几道不同前缀长度的填空题。**

到了推理阶段，我们手里只有前文 $x_{1:t}$。接下来应该放进输入矩阵的 $x_{t+1}$，恰好是现在要求的东西。只好先把它算出来，再接回句尾，去算下一个。

那么，如果我先猜几个填进去呢？

### 2. 把猜到的答案放进输入矩阵

把最终决定输出的模型叫作目标模型 $p$。再找一个计算成本低得多的草稿模型 $q$，让它猜出未来三个 token，记作 $a,b,c$。

上一步已经选出了 $x_t$。把它和三个猜测一起交给目标模型，四行输入就都有了。假设每一行都取分数最高的 token，算出来依次是 $a,b,d,e$。

```sketch title="每一行都在预测它右边的那个词" note="有字的格子是这一行能读到的输入。第三行看不见 c，所以可以用它来检查 c。"
<svg viewBox="0 0 704 255">
<rect class="panel" x="0" y="0" width="704" height="255" rx="12"/>
<text class="caps" x="28" y="29">输入</text><text class="mid caps" x="291" y="29">能看到的前缀</text>
<text class="mid caps" x="511" y="29">预测</text>
<tex class="mid" x="50" y="63" height="16">x_t</tex>
<g class="node blue"><rect  x="141" y="46" width="71" height="32" rx="5"/><tex class="mid" x="176.5" y="62" height="16">x_t</tex></g>
<g class="node "><rect  x="216" y="46" width="71" height="32" rx="5"/></g>
<g class="node "><rect  x="291" y="46" width="71" height="32" rx="5"/></g>
<g class="node "><rect  x="366" y="46" width="71" height="32" rx="5"/></g>
<path class="edge" d="M440 62L490 62" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="494" y="46" width="34" height="32" rx="5"/><tex class="mid" x="511" y="62" height="16">a</tex></g>
<text class="b" x="551" y="62">接受</text>
<tex class="mid" x="50" y="107" height="16">a</tex>
<g class="node blue"><rect  x="141" y="90" width="71" height="32" rx="5"/><tex class="mid" x="176.5" y="106" height="16">x_t</tex></g>
<g class="node blue"><rect  x="216" y="90" width="71" height="32" rx="5"/><tex class="mid" x="251.5" y="106" height="16">a</tex></g>
<g class="node "><rect  x="291" y="90" width="71" height="32" rx="5"/></g>
<g class="node "><rect  x="366" y="90" width="71" height="32" rx="5"/></g>
<path class="edge" d="M440 106L490 106" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="494" y="90" width="34" height="32" rx="5"/><tex class="mid" x="511" y="106" height="16">b</tex></g>
<text class="b" x="551" y="106">接受</text>
<tex class="mid" x="50" y="151" height="16">b</tex>
<g class="node blue"><rect  x="141" y="134" width="71" height="32" rx="5"/><tex class="mid" x="176.5" y="150" height="16">x_t</tex></g>
<g class="node blue"><rect  x="216" y="134" width="71" height="32" rx="5"/><tex class="mid" x="251.5" y="150" height="16">a</tex></g>
<g class="node blue"><rect  x="291" y="134" width="71" height="32" rx="5"/><tex class="mid" x="326.5" y="150" height="16">b</tex></g>
<g class="node "><rect  x="366" y="134" width="71" height="32" rx="5"/></g>
<path class="edge" d="M440 150L490 150" marker-end="url(#arrow)"/>
<g class="node clay"><rect  x="494" y="134" width="34" height="32" rx="5"/><tex class="mid" x="511" y="150" height="16">d</tex></g>
<text class="b" x="551" y="150">纠正 c</text>
<tex class="mid" x="50" y="195" height="16">c</tex>
<g class="node plain"><rect  x="141" y="178" width="71" height="32" rx="5"/><tex class="mid" x="176.5" y="194" height="16">x_t</tex></g>
<g class="node plain"><rect  x="216" y="178" width="71" height="32" rx="5"/><tex class="mid" x="251.5" y="194" height="16">a</tex></g>
<g class="node plain"><rect  x="291" y="178" width="71" height="32" rx="5"/><tex class="mid" x="326.5" y="194" height="16">b</tex></g>
<g class="node plain"><rect  x="366" y="178" width="71" height="32" rx="5"/><tex class="mid" x="401.5" y="194" height="16">c</tex></g>
<path class="edge" d="M440 194L490 194" marker-end="url(#arrow)"/>
<g class="node "><rect  x="494" y="178" width="34" height="32" rx="5"/><tex class="mid" x="511" y="194" height="16">e</tex></g>
<text class="b" x="551" y="194">丢弃</text>
<text class="mid small" x="352" y="231">最后一行读过 c，下一步却要接在 d 后面。</text>
</svg>
<svg viewBox="0 0 340 255">
<rect class="panel" x="0" y="0" width="340" height="255" rx="12"/>
<text class="caps" x="18" y="29">输入</text><text class="mid caps" x="137" y="29">能看到的前缀</text>
<text class="mid caps" x="240" y="29">预测</text>
<tex class="mid" x="34" y="63" height="16">x_t</tex>
<g class="node blue"><rect  x="69" y="46" width="30" height="32" rx="5"/><tex class="mid" x="84" y="62" height="16">x_t</tex></g>
<g class="node "><rect  x="103" y="46" width="30" height="32" rx="5"/></g>
<g class="node "><rect  x="137" y="46" width="30" height="32" rx="5"/></g>
<g class="node "><rect  x="171" y="46" width="30" height="32" rx="5"/></g>
<path class="edge" d="M204 62L219 62" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="223" y="46" width="34" height="32" rx="5"/><tex class="mid" x="240" y="62" height="16">a</tex></g>
<text class="small" x="266" y="62">接受</text>
<tex class="mid" x="34" y="107" height="16">a</tex>
<g class="node blue"><rect  x="69" y="90" width="30" height="32" rx="5"/><tex class="mid" x="84" y="106" height="16">x_t</tex></g>
<g class="node blue"><rect  x="103" y="90" width="30" height="32" rx="5"/><tex class="mid" x="118" y="106" height="16">a</tex></g>
<g class="node "><rect  x="137" y="90" width="30" height="32" rx="5"/></g>
<g class="node "><rect  x="171" y="90" width="30" height="32" rx="5"/></g>
<path class="edge" d="M204 106L219 106" marker-end="url(#arrow)"/>
<g class="node teal"><rect  x="223" y="90" width="34" height="32" rx="5"/><tex class="mid" x="240" y="106" height="16">b</tex></g>
<text class="small" x="266" y="106">接受</text>
<tex class="mid" x="34" y="151" height="16">b</tex>
<g class="node blue"><rect  x="69" y="134" width="30" height="32" rx="5"/><tex class="mid" x="84" y="150" height="16">x_t</tex></g>
<g class="node blue"><rect  x="103" y="134" width="30" height="32" rx="5"/><tex class="mid" x="118" y="150" height="16">a</tex></g>
<g class="node blue"><rect  x="137" y="134" width="30" height="32" rx="5"/><tex class="mid" x="152" y="150" height="16">b</tex></g>
<g class="node "><rect  x="171" y="134" width="30" height="32" rx="5"/></g>
<path class="edge" d="M204 150L219 150" marker-end="url(#arrow)"/>
<g class="node clay"><rect  x="223" y="134" width="34" height="32" rx="5"/><tex class="mid" x="240" y="150" height="16">d</tex></g>
<text class="small" x="266" y="150">纠正 c</text>
<tex class="mid" x="34" y="195" height="16">c</tex>
<g class="node plain"><rect  x="69" y="178" width="30" height="32" rx="5"/><tex class="mid" x="84" y="194" height="16">x_t</tex></g>
<g class="node plain"><rect  x="103" y="178" width="30" height="32" rx="5"/><tex class="mid" x="118" y="194" height="16">a</tex></g>
<g class="node plain"><rect  x="137" y="178" width="30" height="32" rx="5"/><tex class="mid" x="152" y="194" height="16">b</tex></g>
<g class="node plain"><rect  x="171" y="178" width="30" height="32" rx="5"/><tex class="mid" x="186" y="194" height="16">c</tex></g>
<path class="edge" d="M204 194L219 194" marker-end="url(#arrow)"/>
<g class="node "><rect  x="223" y="178" width="34" height="32" rx="5"/><tex class="mid" x="240" y="194" height="16">e</tex></g>
<text class="small" x="266" y="194">丢弃</text>
<text class="mid small" x="170" y="231">最后一行读过 c，下一步却要接在 d 后面。</text>
</svg>
```

前两个位置猜对了。要判断 $c$ 对不对，读的是输入为 $b$ 的那一行。计算这一行时，目标模型还看不见 $c$，看到的前文与逐个生成到这里时完全一样。它选了 $d$。

于是，前面两个猜对的 $a,b$ 可以留下，再写一个 $d$。最后一行虽然也算出了 $e$，它回答的却是接在 $a,b,c$ 后面该填什么。换成 $a,b,d$ 之后，这一行的结果就用不上了。

假如三个位置全猜对，最后一行还能再提供一个新 token。一次前向传播就能写出四个。

这就是投机解码（Speculative Decoding）[@leviathan][@chen]。上面推导的是贪心解码。随机采样时还需要按目标分布和草稿分布的概率比决定是否接受，拒绝时从修正后的分布中采样。下文的实验都采用贪心解码。

### 3. 多做了这么多乘法，为什么还会快？

考虑 Transformer 中一个普通的线性层 $Y=XW^\top$。设权重矩阵 $W$ 的形状是 $D_{\mathrm{out}}\times D_{\mathrm{in}}$。

普通解码一次只送一行输入。这时做的是矩阵向量乘法（GEMV）。假设权重用 4 bit 存储，先只算从内存读权重的开销，忽略量化参数、激活和缓存命中。

$$
\begin{aligned}
B_W&=\tfrac12 D_{\mathrm{in}}D_{\mathrm{out}}\ \mathrm{Bytes}\\
F&\approx 2D_{\mathrm{in}}D_{\mathrm{out}}\ \mathrm{FLOPs}
\end{aligned}
$$

两者相除，得到算术强度 $I=F/B_W$。每读进来一个字节的权重，做了约四次浮点运算。

现在把输入扩成 $m$ 行。乘法和加法都多了 $m$ 倍。对于共享的权重块，理想情况下，读进来一次就能给这 $m$ 行一起用。

```sketch title="同一块权重可以给几行输入共用？" note="图中只考虑一个线性层。紫色表示从内存读入的权重块。"
<svg viewBox="0 0 704 208">
<rect class="panel" x="0" y="0" width="346" height="208" rx="12"/>
<text class="caps" x="22" y="25">GEMV</text><text class="end small" x="319" y="25">分四次算</text>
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
<text class="mid b" x="170" y="184">各读一遍权重</text>
<rect class="panel" x="358" y="0" width="346" height="208" rx="12"/>
<text class="caps" x="380" y="25">GEMM</text><text class="end small" x="677" y="25">合在一起算</text>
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
<text class="mid b" x="528" y="184">四行共用同一块权重</text>
</svg>
<svg viewBox="0 0 340 424">
<rect class="panel" x="0" y="0" width="340" height="208" rx="12"/>
<text class="caps" x="22" y="25">GEMV</text><text class="end small" x="319" y="25">分四次算</text>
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
<text class="mid b" x="170" y="184">各读一遍权重</text>
<rect class="panel" x="0" y="216" width="340" height="208" rx="12"/>
<text class="caps" x="22" y="241">GEMM</text><text class="end small" x="319" y="241">合在一起算</text>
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
<text class="mid b" x="170" y="400">四行共用同一块权重</text>
</svg>
```

$$
I(m)\approx
\frac{2mD_{\mathrm{in}}D_{\mathrm{out}}}
{\tfrac12D_{\mathrm{in}}D_{\mathrm{out}}}
=4m\ \mathrm{FLOP/Byte}
$$

从一行变成八行，理想算术强度从 4 提高到 32 FLOP/Byte。对于受内存带宽限制的算子，顺手多算几行，有时比重新读一遍权重便宜得多。

这个估算有个前提，各行用的是同一份权重。Qwen4-35B-A3B 是个混合专家模型（MoE），不同 token 可能选到不同专家。读历史 KV、更新递归状态也要花时间。后面我们直接在 M3 Max 上量。

### 4. 投机解码究竟能加速多少倍？

设草稿一次提出 $k$ 个候选，开头连续猜对了 $A$ 个。暂时忽略回复结束和长度上限，一次验证实际推进的长度就是

$$
L=1+A
$$

多出来的 1 是目标模型自己选出的那个 token。把生成草稿、目标模型验证、调度和同步的时间分别记作 $T_d,T_v,T_o$。先假设几项计算没有重叠。

$$
T_{\mathrm{cycle}}=T_d(k)+T_v(k+1)+T_o
$$

让它跑 $N$ 步，实际吞吐就是总共写出来的 token 数除以总耗时。分子分母同时除以 $N$，就能把它写成两个平均数的比值。

$$
\mathrm{TPS}
=\frac{\sum_i L_i}{\sum_i T_i}
=\frac{\overline L}{\overline T}
$$

如果普通自回归解码每生成一个 token 需要 $T_1$ 秒，长期的加速比就可以写成

$$
\boxed{S=\frac{(1+\mathbb E[A])T_1}{\mathbb E[T_{\mathrm{cycle}}]}}
$$

实际程序里，起草和验证可以有重叠。我用整个解码区间的墙钟时间作分母。

现在有三件事可以做。让草稿连续猜对更多个 token，让起草本身更便宜，以及让目标模型用更少的时间验证同样多的候选。

先看第一件事。如果把草稿模型的准确率从 80% 提到 90%，生成速度会提高多少？

## 二、草稿模型应该学什么？

### 1. 同样猜对六个，为什么一个能用六个，另一个只能用一个？

设一次猜七个 token。把两份草稿逐位和完整的参考答案比较，都是七个里面对了六个。

```sketch title="两份草稿都猜对了七个里的六个" note="绿色是可接受的前缀，红色处由目标模型纠正。灰色处碰巧猜中也用不上。"
<svg viewBox="0 0 704 207">
<rect class="panel" x="0" y="0" width="704" height="207" rx="12"/>
<text class="b" x="28" y="28">第 2 个猜错</text><text class="end b" x="676" y="28">前进 2 个 token</text>
<g class="node teal"><rect  x="28" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="72.2857" y="64">✓</text></g>
<g class="node clay"><rect  x="120.571" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="164.857" y="64">×</text></g>
<g class="node "><rect  x="213.143" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="257.429" y="64">✓</text></g>
<g class="node "><rect  x="305.714" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="350" y="64">✓</text></g>
<g class="node "><rect  x="398.286" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="442.571" y="64">✓</text></g>
<g class="node "><rect  x="490.857" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="535.143" y="64">✓</text></g>
<g class="node "><rect  x="583.429" y="47" width="88.5714" height="34" rx="5"/><text class="mid" x="627.714" y="64">✓</text></g>
<path class="edge" d="M28 87v4h181.143v-4"/>
<text class="b" x="28" y="118">第 7 个猜错</text><text class="end b" x="676" y="118">前进 7 个 token</text>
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
<text class="b" x="18" y="28">第 2 个猜错</text><text class="end b" x="322" y="28">前进 2 个 token</text>
<g class="node teal"><rect  x="18" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="37.7143" y="64">✓</text></g>
<g class="node clay"><rect  x="61.4286" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="81.1429" y="64">×</text></g>
<g class="node "><rect  x="104.857" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="124.571" y="64">✓</text></g>
<g class="node "><rect  x="148.286" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="168" y="64">✓</text></g>
<g class="node "><rect  x="191.714" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="211.429" y="64">✓</text></g>
<g class="node "><rect  x="235.143" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="254.857" y="64">✓</text></g>
<g class="node "><rect  x="278.571" y="47" width="39.4286" height="34" rx="5"/><text class="mid" x="298.286" y="64">✓</text></g>
<path class="edge" d="M18 87v4h82.8571v-4"/>
<text class="b" x="18" y="118">第 7 个猜错</text><text class="end b" x="322" y="118">前进 7 个 token</text>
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

第一份草稿错在第二个位置。后面五个位置即使碰巧都和参考答案相同，也已经接在了错误的前缀后面。第二份草稿一直到第七个位置才出错。

算上目标模型给出的纠正，两者一次分别前进 2 个和 7 个 token。逐位置准确率都是 $6/7$，实际推进长度却差了 3.5 倍。

### 2. 从连续命中长度推导期望

定义事件 $E_i$，表示沿着正确前缀走到第 $i$ 个位置时，草稿和目标模型选择了一样的 token。记

$$
p_i=P(E_i\mid E_1,\ldots,E_{i-1})
$$

那么，至少连续猜对 $j$ 个 token 的概率是

$$
P(A\ge j)=\prod_{i=1}^{j}p_i
$$

这里用的是条件概率的链式法则，不需要假设各个位置相互独立。

接下来用一个很方便的恒等式。假设这一步连续猜对了三个，那么“至少猜对一个”“至少猜对两个”“至少猜对三个”恰好各算一次。把这些指示变量相加，就还原了 $A$。

$$
A=\sum_{j=1}^{k}\mathbf 1[A\ge j]
$$

两边取期望。

$$
\boxed{\mathbb E[L]=1+\sum_{j=1}^{k}\prod_{i=1}^{j}p_i}
$$

进一步假设每个位置的条件命中率都等于 $\alpha$，就得到了一个等比数列。

$$
\mathbb E[L]=1+\alpha+\cdots+\alpha^k
=\frac{1-\alpha^{k+1}}{1-\alpha}
$$

当 $\alpha=1$ 时直接取 $k+1$。

```sketch title="连续命中的收益随命中率加速上升" note="每个点都是把命中率代入等比数列算出来的。"
<svg viewBox="0 0 704 276">
<rect class="panel" x="0" y="0" width="704" height="276" rx="12"/>
<text class="caps" x="28" y="25">每步前进的 token 数</text>
<text class="end small" x="676" y="25">7 个候选</text>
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
<text class="mid small" x="352" y="258">每个位置的条件命中率</text>
<path fill="none" stroke="var(--teal)" stroke-width="2.4" stroke-linejoin="round" d="M45.00 178.91 L51.32 178.51 L57.64 178.10 L63.96 177.68 L70.28 177.26 L76.60 176.83 L82.92 176.39 L89.24 175.94 L95.56 175.49 L101.88 175.02 L108.20 174.55 L114.52 174.07 L120.84 173.58 L127.16 173.08 L133.48 172.57 L139.80 172.05 L146.12 171.52 L152.44 170.98 L158.76 170.43 L165.08 169.87 L171.40 169.30 L177.72 168.72 L184.04 168.13 L190.36 167.52 L196.68 166.91 L203.00 166.28 L209.32 165.64 L215.64 164.99 L221.96 164.32 L228.28 163.64 L234.60 162.95 L240.92 162.24 L247.24 161.52 L253.56 160.79 L259.88 160.04 L266.20 159.27 L272.52 158.49 L278.84 157.70 L285.16 156.89 L291.48 156.06 L297.80 155.21 L304.12 154.35 L310.44 153.47 L316.76 152.57 L323.08 151.66 L329.40 150.72 L335.72 149.77 L342.04 148.80 L348.36 147.81 L354.68 146.79 L361.00 145.76 L367.32 144.70 L373.64 143.63 L379.96 142.53 L386.28 141.41 L392.60 140.26 L398.92 139.09 L405.24 137.90 L411.56 136.69 L417.88 135.44 L424.20 134.18 L430.52 132.88 L436.84 131.56 L443.16 130.21 L449.48 128.84 L455.80 127.44 L462.12 126.00 L468.44 124.54 L474.76 123.05 L481.08 121.52 L487.40 119.97 L493.72 118.38 L500.04 116.76 L506.36 115.11 L512.68 113.42 L519.00 111.70 L525.32 109.94 L531.64 108.14 L537.96 106.31 L544.28 104.44 L550.60 102.53 L556.92 100.59 L563.24 98.60 L569.56 96.57 L575.88 94.50 L582.20 92.39 L588.52 90.23 L594.84 88.03 L601.16 85.79 L607.48 83.50 L613.80 81.16 L620.12 78.78 L626.44 76.34 L632.76 73.86 L639.08 71.32 L645.40 68.74 L651.72 66.10 L658.04 63.41 L664.36 60.66 L670.68 57.86 L677.00 55.00"/>
<path class="edge dash" d="M424.2 134.177V220"/><circle cx="424.2" cy="134.177" r="4" fill="var(--teal)"/>
<text class="end b" x="415.2" y="120.177">80% · 4.16</text>
<path class="edge dash" d="M550.6 102.534V220"/><circle cx="550.6" cy="102.534" r="4" fill="var(--teal)"/>
<text class="end b" x="541.6" y="81.5339">90% · 5.70</text>
</svg>
<svg viewBox="0 0 340 276">
<rect class="panel" x="0" y="0" width="340" height="276" rx="12"/>
<text class="caps" x="18" y="25">每步前进的 token 数</text>
<text class="end small" x="322" y="25">7 个候选</text>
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
<text class="mid small" x="170" y="258">每个位置的条件命中率</text>
<path fill="none" stroke="var(--teal)" stroke-width="2.4" stroke-linejoin="round" d="M45.00 178.91 L47.68 178.51 L50.36 178.10 L53.04 177.68 L55.72 177.26 L58.40 176.83 L61.08 176.39 L63.76 175.94 L66.44 175.49 L69.12 175.02 L71.80 174.55 L74.48 174.07 L77.16 173.58 L79.84 173.08 L82.52 172.57 L85.20 172.05 L87.88 171.52 L90.56 170.98 L93.24 170.43 L95.92 169.87 L98.60 169.30 L101.28 168.72 L103.96 168.13 L106.64 167.52 L109.32 166.91 L112.00 166.28 L114.68 165.64 L117.36 164.99 L120.04 164.32 L122.72 163.64 L125.40 162.95 L128.08 162.24 L130.76 161.52 L133.44 160.79 L136.12 160.04 L138.80 159.27 L141.48 158.49 L144.16 157.70 L146.84 156.89 L149.52 156.06 L152.20 155.21 L154.88 154.35 L157.56 153.47 L160.24 152.57 L162.92 151.66 L165.60 150.72 L168.28 149.77 L170.96 148.80 L173.64 147.81 L176.32 146.79 L179.00 145.76 L181.68 144.70 L184.36 143.63 L187.04 142.53 L189.72 141.41 L192.40 140.26 L195.08 139.09 L197.76 137.90 L200.44 136.69 L203.12 135.44 L205.80 134.18 L208.48 132.88 L211.16 131.56 L213.84 130.21 L216.52 128.84 L219.20 127.44 L221.88 126.00 L224.56 124.54 L227.24 123.05 L229.92 121.52 L232.60 119.97 L235.28 118.38 L237.96 116.76 L240.64 115.11 L243.32 113.42 L246.00 111.70 L248.68 109.94 L251.36 108.14 L254.04 106.31 L256.72 104.44 L259.40 102.53 L262.08 100.59 L264.76 98.60 L267.44 96.57 L270.12 94.50 L272.80 92.39 L275.48 90.23 L278.16 88.03 L280.84 85.79 L283.52 83.50 L286.20 81.16 L288.88 78.78 L291.56 76.34 L294.24 73.86 L296.92 71.32 L299.60 68.74 L302.28 66.10 L304.96 63.41 L307.64 60.66 L310.32 57.86 L313.00 55.00"/>
<path class="edge dash" d="M205.8 134.177V220"/><circle cx="205.8" cy="134.177" r="4" fill="var(--teal)"/>
<text class="end b" x="196.8" y="120.177">80% · 4.16</text>
<path class="edge dash" d="M259.4 102.534V220"/><circle cx="259.4" cy="102.534" r="4" fill="var(--teal)"/>
<text class="end b" x="250.4" y="81.5339">90% · 5.70</text>
</svg>
```

七个候选位置，条件命中率从 80% 提到 90%，平均推进长度从 4.16 提高到 5.70。假如每步耗时不变，吞吐就能提高约 37%。

反过来，如果 $\alpha=0.7$，就算允许草稿无限长，平均也只能前进 $1/(1-0.7)\approx3.33$ 个 token。七个候选已经能做到 3.14 了。

这就解释了为什么我会把普通代码生成和长段复制分开处理。对于前者，多猜二十几个位置可能只多走零点几个 token。对于后者，多猜的位置可能一个都不浪费。

### 3. DFlash 和 DFlash2 如何降低起草成本？

最早那批投机解码工作里，常见的做法是拿一个小语言模型先写，再交给大模型验。问题在于，小模型自己要串行跑七遍，大模型才能收到七个候选。

DFlash[@dflash] 利用了一份已经算好的信息。目标模型刚刚花了大量计算理解上文，把其中几层的隐藏状态交给草稿模型，再送入刚确定的 token 和几个掩码位置，就可以在一次前向传播里同时预测这些位置。

```sketch title="怎样一次起草七个位置？" note="箭头表示后一个位置要等前一个位置的结果。虚线框里的七个位置同时计算。"
<svg viewBox="0 0 704 231">
<rect class="panel" x="0" y="0" width="704" height="231" rx="12"/>
<text class="b" x="28" y="28">自回归草稿</text><text class="end small" x="676" y="28">7 次前向传播</text>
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
<text class="b" x="28" y="113">DFlash</text><text class="end small" x="676" y="113">目标模型的隐藏状态 + 掩码</text>
<rect class="window" x="23" y="135" width="651" height="54" rx="9"/>
<g class="node teal"><rect  x="29" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="71.7143" y="162" height="16">y_1</tex></g>
<g class="node teal"><rect  x="120.429" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="163.143" y="162" height="16">y_2</tex></g>
<g class="node teal"><rect  x="211.857" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="254.571" y="162" height="16">y_3</tex></g>
<g class="node teal"><rect  x="303.286" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="346" y="162" height="16">y_4</tex></g>
<g class="node teal"><rect  x="394.714" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="437.429" y="162" height="16">y_5</tex></g>
<g class="node teal"><rect  x="486.143" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="528.857" y="162" height="16">y_6</tex></g>
<g class="node teal"><rect  x="577.571" y="146" width="85.4286" height="32" rx="5"/><tex class="mid" x="620.286" y="162" height="16">y_7</tex></g>
<text class="mid b" x="352" y="207">7 个位置共用 1 次前向传播</text>
</svg>
<svg viewBox="0 0 340 231">
<rect class="panel" x="0" y="0" width="340" height="231" rx="12"/>
<text class="b" x="18" y="28">自回归草稿</text><text class="end small" x="322" y="28">7 次前向传播</text>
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
<text class="b" x="18" y="113">DFlash</text><text class="end small" x="322" y="113">目标模型的隐藏状态 + 掩码</text>
<rect class="window" x="13" y="135" width="307" height="54" rx="9"/>
<g class="node teal"><rect  x="19" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="37.1429" y="162" height="16">y_1</tex></g>
<g class="node teal"><rect  x="61.2857" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="79.4286" y="162" height="16">y_2</tex></g>
<g class="node teal"><rect  x="103.571" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="121.714" y="162" height="16">y_3</tex></g>
<g class="node teal"><rect  x="145.857" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="164" y="162" height="16">y_4</tex></g>
<g class="node teal"><rect  x="188.143" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="206.286" y="162" height="16">y_5</tex></g>
<g class="node teal"><rect  x="230.429" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="248.571" y="162" height="16">y_6</tex></g>
<g class="node teal"><rect  x="272.714" y="146" width="36.2857" height="32" rx="5"/><tex class="mid" x="290.857" y="162" height="16">y_7</tex></g>
<text class="mid b" x="170" y="207">7 个位置共用 1 次前向传播</text>
</svg>
```

这样做又有一个问题。第一个位置究竟写 `return` 还是 `raise`，显然会影响第二个位置该接什么。两个位置一起算时，后一个位置还不知道前一个选了谁。

DFlash2[@dflash2] 的做法是提前算出各种搭配的分数。对第 $i$ 个位置，先留下分数最高的 16 个候选。设前一个位置选了 $a$，当前位置的候选是 $b$，它的条件分数可以写成

$$
S_i(a,b)=U_i(b)+\langle A_a\odot g(h_i),B_b\rangle
$$

$U_i(b)$ 表示单独看当前位置时，草稿模型有多喜欢 $b$。$A_a$ 和 $B_b$ 分别是这两个 token 的低维表示。$g(h_i)$ 由当前隐藏状态决定，逐元素乘法 $\odot$ 控制这个上下文里哪些维度更重要。

相邻两个位置各有 16 个候选，就得到一张 $16\times16$ 的分数表。所有位置的表可以同时算好。真正走到某个位置以后，知道前一个 token 是谁，直接查对应的那一行即可。

```sketch title="前一个词会改变下一个词的排序" note="把两个位置的候选都缩减到两个。这里只画搭配关系，实际打分表有 16 行、16 列。"
<svg viewBox="0 0 704 201">
<rect class="panel" x="0" y="0" width="704" height="201" rx="12"/>
<text class="caps" x="28" y="27">前一个词</text><text class="mid caps" x="390.5" y="27">当前位置的两个候选</text>
<text class="mid mono" x="247.75" y="56">result</text>
<text class="mid mono" x="533.25" y="56">ValueError</text>
<g class="node blue"><rect  x="28" y="73" width="66" height="32" rx="5"/><text class="mid mono" x="61" y="89">return</text></g>
<g class="node teal"><rect  x="108" y="73" width="279.5" height="32" rx="5"/><text class="mid" x="247.75" y="89">更合适</text></g>
<g class="node plain"><rect  x="393.5" y="73" width="279.5" height="32" rx="5"/><text class="mid" x="533.25" y="89">·</text></g>
<g class="node blue"><rect  x="28" y="116" width="66" height="32" rx="5"/><text class="mid mono" x="61" y="132">raise</text></g>
<g class="node plain"><rect  x="108" y="116" width="279.5" height="32" rx="5"/><text class="mid" x="247.75" y="132">·</text></g>
<g class="node teal"><rect  x="393.5" y="116" width="279.5" height="32" rx="5"/><text class="mid" x="533.25" y="132">更合适</text></g>
<text class="mid small" x="352" y="176">一旦选了前一个词，只需查对应的行。</text>
</svg>
<svg viewBox="0 0 340 201">
<rect class="panel" x="0" y="0" width="340" height="201" rx="12"/>
<text class="caps" x="18" y="27">前一个词</text><text class="mid caps" x="208.5" y="27">当前位置的两个候选</text>
<text class="mid mono" x="151.75" y="56">result</text>
<text class="mid mono" x="265.25" y="56">ValueError</text>
<g class="node blue"><rect  x="18" y="73" width="66" height="32" rx="5"/><text class="mid mono" x="51" y="89">return</text></g>
<g class="node teal"><rect  x="98" y="73" width="107.5" height="32" rx="5"/><text class="mid" x="151.75" y="89">更合适</text></g>
<g class="node plain"><rect  x="211.5" y="73" width="107.5" height="32" rx="5"/><text class="mid" x="265.25" y="89">·</text></g>
<g class="node blue"><rect  x="18" y="116" width="66" height="32" rx="5"/><text class="mid mono" x="51" y="132">raise</text></g>
<g class="node plain"><rect  x="98" y="116" width="107.5" height="32" rx="5"/><text class="mid" x="151.75" y="132">·</text></g>
<g class="node teal"><rect  x="211.5" y="116" width="107.5" height="32" rx="5"/><text class="mid" x="265.25" y="132">更合适</text></g>
<text class="mid small" x="170" y="176">一旦选了前一个词，只需查对应的行。</text>
</svg>
```

我用的原版 Splash[@splash] 还会把几种猜法组织成一棵树，交给目标模型一起验证。树上每个节点只看自己的祖先，最后只沿目标模型选中的那条路径往下走。若把候选树记作 $\mathcal T$，每个候选节点 $v$ 都在被选中时多贡献一个 token。对单链的推导自然推广成

$$
\mathbb E[L]=1+\sum_{v\in\mathcal T}
P(\text{目标模型走到 }v)
$$

一个节点值不值得占用一行验证预算，要看从根一路走到它的概率。单看它和父节点之间的那一步还不够。

### 4. 我怎样微调 DFlash2？

训练普通语言模型时，我们通常把每个位置的交叉熵加在一起。现在已经知道前面猜错会影响后面整串候选，能不能把连续猜对的长度也写进损失函数？

先考虑一条路径。沿参考答案给出的前文，设正确 token 为 $y_i$，把上面的条件打分简写为 $S_i(v)$。正确 token 和最强竞争者之间的分差是

$$
m_i=S_i(y_i)-\max_{v\ne y_i}S_i(v)
$$

不考虑平局，$m_i>0$ 时正确 token 排在第一名。直接用指示函数 $\mathbf 1[m_i>0]$，几乎处处梯度为零。训练时我用一个平滑近似，温度 $\tau$ 取 0.75。

$$
s_i=\sigma\left(\frac{m_i}{\tau}\right)
$$

把它代入刚才的尾和公式，得到一条七位置路径上的奖励。

$$
\boxed{R_{\mathrm{prefix}}=\sum_{j=1}^{7}\prod_{i=1}^{j}s_i}
$$

$s_i$ 是训练时对胜出的平滑近似。它没有经过真实接受概率的校准，这个奖励也只近似一条路径。部署时仍然用整棵树验证。

这个奖励有一个很有意思的性质。我们对第 $i$ 个位置的分差求导。

$$
\begin{aligned}
\frac{\partial R_{\mathrm{prefix}}}{\partial m_i}
&=\sum_{j=i}^{7}\frac{\partial}{\partial m_i}
\prod_{r=1}^{j}s_r\\
&=\frac{1-s_i}{\tau}
\sum_{j=i}^{7}\prod_{r=1}^{j}s_r
\end{aligned}
$$

求和为什么从 $i$ 开始？前 $i-1$ 项根本没有乘过 $s_i$。从第 $i$ 项开始，每一项里都有它。再用 $\partial s_i/\partial m_i=s_i(1-s_i)/\tau$，就得到了第二行。

假设现在七个位置的正确答案都恰好和最强竞争者打平，也就是每个 $s_i$ 都等于 0.5。把最后一个位置的梯度大小记作 1。

```data title="七个位置打平时，奖励给各位置多大梯度？" bars="相对梯度" note="每个位置的平滑胜率均为 0.5。第七个位置的梯度大小归一化为 1。"
位置 | 相对梯度
1 | 127
2 | 63
3 | 31
4 | 15
5 | 7
6 | 3
7 | 1
```

第一个位置的梯度是最后一个位置的 **127 倍**。训练时我没有手工规定这个比例。它直接来自后面那七个乘积里，第一个位置出现了七次，最后一个位置只出现在最小的那一项里。

这也暴露了单用这个奖励的问题。一旦前几个位置的分数太低，后面的位置几乎就得不到训练了。

所以，最终采用的版本保留了两项交叉熵，还单独处理了一个问题。正确 token 如果连前 16 名都进不了，后面的转移分数再高也没用。

$$
\begin{aligned}
\mathcal L={}&0.25\mathcal L_{\mathrm{vocab}}
+0.65\mathcal L_{\mathrm{edge}}\\
&+0.10\mathcal L_{\mathrm{top16}}
-0.25R_{\mathrm{prefix}}
\end{aligned}
$$

- $\mathcal L_{\mathrm{vocab}}$ 是全词表上的交叉熵。
- $\mathcal L_{\mathrm{edge}}$ 给定前一个正确 token，在正确答案和 16 个竞争者之间计算条件交叉熵。即使前面猜错，这一项仍然继续训练。
- $\mathcal L_{\mathrm{top16}}$ 惩罚正确答案与第 16 个竞争者之间的分差，给进入候选集留出余量。
- $R_{\mathrm{prefix}}$ 奖励连续猜对的长度，所以在损失里取负号。

这里省略了不同预测深度的权重、有效位置掩码和批次平均。具体实现见[训练损失](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/tuning/fit.py#L70-L194)。

### 5. 换了草稿模型，下一次起草的位置也变了

假设原来的草稿一次让我们前进了五个 token。记录轨迹时，下一个训练样本自然就从五个 token 之后开始。

可是如果新模型在这里前进了四个 token 呢？

```sketch title="走了四格以后，原来的训练记录里没有这个起点" note="蓝色是原来记录的位置。展开以后，从第 4 个位置起草的情形也能训练到了。"
<svg viewBox="0 0 704 245">
<rect class="panel" x="0" y="0" width="704" height="245" rx="12"/>
<text class="b" x="28" y="26">只记实际落点</text>
<text class="end small" x="676" y="26">原来前进 5 格</text>
<path class="edge" d="M45 66v-14H659v14" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="28" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="45" y="86">0</text></g>
<g class="node "><rect  x="150.8" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="167.8" y="86">1</text></g>
<g class="node "><rect  x="273.6" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="290.6" y="86">2</text></g>
<g class="node "><rect  x="396.4" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="413.4" y="86">3</text></g>
<g class="node "><rect  x="519.2" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="536.2" y="86">4</text></g>
<g class="node blue"><rect  x="642" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="659" y="86">5</text></g>
<text class="b" x="28" y="127">补齐中间的起点</text>
<text class="end small" x="676" y="127">现在前进 4 格</text>
<path class="edge" d="M45 167v-14H536.2v14" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="28" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="45" y="187">0</text></g>
<g class="node violet"><rect  x="150.8" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="167.8" y="187">1</text></g>
<g class="node violet"><rect  x="273.6" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="290.6" y="187">2</text></g>
<g class="node violet"><rect  x="396.4" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="413.4" y="187">3</text></g>
<g class="node teal"><rect  x="519.2" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="536.2" y="187">4</text></g>
<g class="node blue"><rect  x="642" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="659" y="187">5</text></g>
<text class="mid b" x="352" y="219">9,833 个原始位置 + 33,264 个新增位置</text>
</svg>
<svg viewBox="0 0 340 245">
<rect class="panel" x="0" y="0" width="340" height="245" rx="12"/>
<text class="b" x="18" y="26">只记实际落点</text>
<text class="end small" x="322" y="26">原来前进 5 格</text>
<path class="edge" d="M35 66v-14H305v14" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="18" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="35" y="86">0</text></g>
<g class="node "><rect  x="72" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="89" y="86">1</text></g>
<g class="node "><rect  x="126" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="143" y="86">2</text></g>
<g class="node "><rect  x="180" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="197" y="86">3</text></g>
<g class="node "><rect  x="234" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="251" y="86">4</text></g>
<g class="node blue"><rect  x="288" y="71" width="34" height="30" rx="5"/><text class="mid mono" x="305" y="86">5</text></g>
<text class="b" x="18" y="127">补齐中间的起点</text>
<text class="end small" x="322" y="127">现在前进 4 格</text>
<path class="edge" d="M35 167v-14H251v14" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="18" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="35" y="187">0</text></g>
<g class="node violet"><rect  x="72" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="89" y="187">1</text></g>
<g class="node violet"><rect  x="126" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="143" y="187">2</text></g>
<g class="node violet"><rect  x="180" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="197" y="187">3</text></g>
<g class="node teal"><rect  x="234" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="251" y="187">4</text></g>
<g class="node blue"><rect  x="288" y="172" width="34" height="30" rx="5"/><text class="mid mono" x="305" y="187">5</text></g>
<text class="mid b" x="170" y="219">9,833 个原始位置 + 33,264 个新增位置</text>
</svg>
```

我把相邻两次验证之间的位置也展开，用那个位置之前已经提交的历史 KV、当前位置的 token 和七个掩码重算草稿。未来的正确答案只参与损失计算。

原来的 9,833 个位置之外，又补了 33,264 个起点。最终这一轮在已有微调权重上继续训练，使用 43,097 个位置。五层草稿网络中的部分矩阵做秩为 64 的低秩更新，另外调整部分归一化和卷积参数，合计约 1,223 万个可训练参数。目标模型保持冻结。

为了看看它有没有用，我关掉了所有历史查找和工具候选，固定每次八行验证。在没有参加这轮训练的 Python 标准库 `string` 和 `filecmp` 上，取了 26 段回复。每一步实际走到哪里，下一步就从哪里继续猜。

```data title="走完同样的 10,548 个 token" bars="验证步数" mark="v19" note="26 段留出回复。关闭查找，每步最多推进 8 个 token。"
草稿 | 验证步数 | token / 步
DFlash2 | 2444 | 4.32
v5 | 2257 | 4.67
v16 | 2207 | 4.78
v19 | 2154 | 4.90
```

覆盖的 10,548 个 token 相同，验证次数少了 11.87%。这组回放没有实际运行目标模型，也没有计时。另外，最后一次训练在原来那份很小的开发集上还出现了退步。上表能说明的是这批留出回复需要多少步，不能把 11.87% 直接算作速度收益。

做到这里，我开始考虑另一个问题。小模型一次辛辛苦苦猜七个位置，可我让 Pi 改文件的时候，经常提前就知道它下面几百个 token 要写什么。还需要让它猜一遍吗？

## 三、Coding Agent 的草稿，有时候可以直接从文件里拿

### 1. 多了六行代码，怎么写了 793 个 token？

回到开头的 `rollout.py`。原来的 `run()` 既要准备测试环境，又要负责运行测试。我想把准备工作抽成一个 `fixture()`，这样换个跑法，两处还能共用同一份输入和测试。

修改前 29 行，修改后 35 行。多出来的六行里还有两行是空行。那 793 个 token 都写到哪里去了？

Pi 的 `edit` 工具要求模型同时提供改前和改后的代码。它先拿 `oldText` 在文件里定位，找到以后用 `newText` 替换。我按 Qwen4 实际输出的分词边界数了一下。

```sketch title="多写六行代码，要把原文再写几遍？" note="上图按 token 数分配宽度，剩余 55 个包括工具名、路径和格式。下图每格是一行。"
<svg viewBox="0 0 704 224">
<rect class="panel" x="0" y="0" width="704" height="224" rx="12"/>
<text class="caps" x="28" y="27">一次 edit 调用</text><text class="end b" x="676" y="27">793 tokens</text>
<rect fill="var(--blue)" opacity="1" x="28" y="50" width="276.648" height="27" rx="3"/>
<text class="mid mono" x="167.324" y="95">oldText  341</text>
<rect fill="var(--teal)" opacity="1" x="306.648" y="50" width="322.409" height="27" rx="3"/>
<text class="mid mono" x="468.852" y="95">newText  397</text>
<rect fill="var(--orange)" opacity="1" x="631.057" y="50" width="42.9433" height="27" rx="3"/>
<text class="end mono" x="676" y="95">其余  55</text>
<text class="b" x="28" y="135">新代码的 35 行</text><text class="end small" x="676" y="135">29 行原文 + 6 行新增</text>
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
<text class="mid small" x="352" y="202">按来源分组，新增的 6 行里还有 2 行空行。</text>
</svg>
<svg viewBox="0 0 340 224">
<rect class="panel" x="0" y="0" width="340" height="224" rx="12"/>
<text class="caps" x="18" y="27">一次 edit 调用</text><text class="end b" x="322" y="27">793 tokens</text>
<rect fill="var(--blue)" opacity="1" x="18" y="50" width="128.724" height="27" rx="3"/>
<text class="mid mono" x="83.3619" y="95">oldText  341</text>
<rect fill="var(--teal)" opacity="1" x="148.724" y="50" width="150.192" height="27" rx="3"/>
<text class="mid mono" x="224.82" y="95">newText  397</text>
<rect fill="var(--orange)" opacity="1" x="300.916" y="50" width="19.0845" height="27" rx="3"/>
<text class="end mono" x="322" y="95">55</text>
<text class="b" x="18" y="135">新代码的 35 行</text><text class="end small" x="322" y="135">29 行原文 + 6 行新增</text>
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
<text class="mid small" x="170" y="202">按来源分组，新增的 6 行里还有 2 行空行。</text>
</svg>
```

旧代码占了 341 个 token，新代码又占了 397 个。恰好这次重构保留了原来的全部 29 行。Qwen 才刚读过这些代码，接着又把它写了两遍。

以前[给 Rime 蒸馏词频](/posts/rime-llm-word-frequency/)的时候，我把大量词条的相同前缀合并成一棵树，省掉了重复计算。这里恰好可以倒过来想。拿刚刚生成的一小段，去前文里找上一次出现的位置。它后面跟着的内容，能不能直接拿来当草稿？

### 2. 从语法纠错到 Prompt Lookup Decoding

早在 2021 年，Sun 等人在做英文语法纠错的时候就用过这个办法[@gec]。一句话里可能只有一两个单词写错了，干脆拿原句当草稿，让模型从头检查。纠正那个词以后，等输出跟原句重新对齐，后面就可以接着抄。

后来 Prompt Lookup Decoding[@lookup] 把这个想法用在了通用语言模型上。取当前序列最后的 $n$ 个 token，在前文中找一个更早的位置 $j$，使得

$$
x_{j-n+1:j}=x_{t-n+1:t}
$$

跟在匹配位置后面、已经看过的内容 $x_{j+1:j+k}$，就可以直接拿来起草。

原版 Splash 已经会这样做。找到足够可靠的长段复制候选时，它连 DFlash2 都可以跳过。

照这么说，那 341 个 token 应该特别好找。我拿同一条请求重新运行，保留完整的 token 序列。拿 `oldText` 去刚才读过的 3,827 个输入 token 里搜，最长只能连续对上 **18 个**。

### 3. 同一段 Python，放进 JSON 就不一样了

文件里的代码大概长这样。

```python
def run():
    return "test"
```

同样的内容，写进工具参数的 JSON 字符串里，就变成了

```json
"def run():\n    return \"test\""
```

原来的换行变成了 `\n`，双引号前面要多写一个反斜杠。分词器直接对字符串分词，同一段代码由此变成了两串不同的 token。

我在 CPU 上把原函数转义了一遍，再分词，再搜。**341 个全连上了。**

```sketch title="同一段 oldText，最长能连续匹配多少？" note="代码片段只示意转义。横条来自完整函数在这次请求中的实测值。"
<svg viewBox="0 0 704 226">
<rect class="panel" x="0" y="0" width="704" height="226" rx="12"/>
<text class="b" x="28" y="26">直接查文件</text>
<text class="end mono" x="676" y="26">18 / 341</text>
<text class="mono" x="28" y="57">def run():  ↵      return "test"</text>
<rect fill="var(--line)" opacity="1" x="28" y="78" width="648" height="15" rx="3"/><rect fill="var(--violet)" opacity="1" x="28" y="78" width="34.2053" height="15" rx="3"/>
<text class="b" x="28" y="127">转成 JSON 字符串后再查</text>
<text class="end mono" x="676" y="127">341 / 341</text>
<text class="mono" x="28" y="158">def run():\n    return \"test\"</text>
<rect fill="var(--line)" opacity="1" x="28" y="179" width="648" height="15" rx="3"/><rect fill="var(--teal)" opacity="1" x="28" y="179" width="648" height="15" rx="3"/>
</svg>
<svg viewBox="0 0 340 226">
<rect class="panel" x="0" y="0" width="340" height="226" rx="12"/>
<text class="b" x="18" y="26">直接查文件</text>
<text class="end mono" x="322" y="26">18 / 341</text>
<text class="mono" x="18" y="57">def run():  ↵      return "test"</text>
<rect fill="var(--line)" opacity="1" x="18" y="78" width="304" height="15" rx="3"/><rect fill="var(--violet)" opacity="1" x="18" y="78" width="16.0469" height="15" rx="3"/>
<text class="b" x="18" y="127">转成 JSON 字符串后再查</text>
<text class="end mono" x="322" y="127">341 / 341</text>
<text class="mono" x="18" y="158">def run():\n    return \"test\"</text>
<rect fill="var(--line)" opacity="1" x="18" y="179" width="304" height="15" rx="3"/><rect fill="var(--teal)" opacity="1" x="18" y="179" width="304" height="15" rx="3"/>
</svg>
```

真跑的时候，CPU 事先也不知道 Qwen 想改哪个函数。我就把 Pi 刚刚读过的文件按函数、类等边界切开。根据文件名、问题里提到的标识符和工具反馈排序，拿前两段，提前拼成对应的工具参数。

这些候选放在推理程序自己的索引里，不用往模型输入里加任何 token。等 Qwen 开始写了，拿它已经写好的后缀和这些候选对齐，再把后续内容交给它验证。

```sketch title="在模型开始写之前，CPU 能准备什么？" note="CPU 提供可能的后续内容。只有和已生成文本接得上的部分才交给目标模型检查。"
<svg viewBox="0 0 704 222">
<rect class="panel" x="0" y="0" width="704" height="222" rx="12"/>
<text class="caps" x="28" y="27">CPU 提前切片、转义和分词</text><text class="caps" x="464" y="27">生成时查找</text>
<g class="node plain"><rect  x="28" y="78" width="106" height="56" rx="5"/><text class="mid" x="81" y="106">文件内容</text></g>
<path class="edge" d="M139 106H157V66H174" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="180" y="50" width="100" height="32" rx="5"/><text class="mid" x="230" y="66">函数 A</text></g>
<path class="edge" d="M285 66L307 66" marker-end="url(#arrow)"/><g class="node orange"><rect  x="312" y="50" width="110" height="32" rx="5"/><text class="mid mono" x="367" y="66">oldText A</text></g>
<path class="edge dash" d="M427 66H452V105H480" marker-end="url(#arrow)"/>
<path class="edge" d="M139 106H157V154H174" marker-end="url(#arrow)"/>
<g class="node plain"><rect  x="180" y="138" width="100" height="32" rx="5"/><text class="mid" x="230" y="154">函数 B</text></g>
<path class="edge" d="M285 154L307 154" marker-end="url(#arrow)"/><g class="node orange"><rect  x="312" y="138" width="110" height="32" rx="5"/><text class="mid mono" x="367" y="154">oldText B</text></g>
<path class="edge dash" d="M427 154H452V105H480" marker-end="url(#arrow)"/>
<g class="node blue"><rect  x="486" y="41" width="166" height="32" rx="5"/><text class="mid" x="569" y="57">模型已写的后缀</text></g>
<g class="node violet"><rect  x="486" y="93" width="166" height="32" rx="5"/><text class="mid" x="569" y="109">匹配并续写</text></g><path class="edge" d="M569 77L569 89" marker-end="url(#arrow)"/>
<path class="edge" d="M569 129L569 151" marker-end="url(#arrow)"/><g class="node teal"><rect  x="486" y="157" width="166" height="36" rx="5"/><text class="mid" x="569" y="175">Qwen 验证</text></g>
<text class="small" x="28" y="189">两份候选都留在索引里，不增加输入长度。</text>
</svg>
<svg viewBox="0 0 340 300">
<rect class="panel" x="0" y="0" width="340" height="300" rx="12"/>
<text class="caps" x="18" y="25">CPU 先准备</text><text class="end small" x="322" y="25">不占输入长度</text>
<g class="node plain"><rect  x="18" y="45" width="125" height="30" rx="5"/><text class="mid" x="80.5" y="60">函数 A</text></g><g class="node plain"><rect  x="18" y="85" width="125" height="30" rx="5"/><text class="mid" x="80.5" y="100">函数 B</text></g>
<path class="edge" d="M146 60L181 60" marker-end="url(#arrow)"/><path class="edge" d="M146 100L181 100" marker-end="url(#arrow)"/>
<g class="node orange"><rect  x="186" y="45" width="136" height="30" rx="5"/><text class="mid mono" x="254" y="60">oldText A</text></g><g class="node orange"><rect  x="186" y="85" width="136" height="30" rx="5"/><text class="mid mono" x="254" y="100">oldText B</text></g>
<text class="caps" x="18" y="151">生成时再查</text>
<path class="edge dash" d="M323 60H330V160H254V178" marker-end="url(#arrow)"/><path class="edge dash" d="M323 100H330"/><g class="node blue"><rect  x="18" y="182" width="125" height="36" rx="5"/><text class="mid" x="80.5" y="200">模型已写的后缀</text></g>
<path class="edge" d="M147 200L181 200" marker-end="url(#arrow)"/><g class="node violet"><rect  x="186" y="182" width="136" height="36" rx="5"/><text class="mid" x="254" y="200">匹配并续写</text></g>
<path class="edge" d="M254 222L254 241" marker-end="url(#arrow)"/><g class="node teal"><rect  x="186" y="246" width="136" height="34" rx="5"/><text class="mid" x="254" y="263">Qwen 验证</text></g>
<text class="end small" x="143" y="263">只送入候选</text><path class="edge" d="M148 263L181 263" marker-end="url(#arrow)"/>
</svg>
```

在那次函数提取的记录里，有一份提前准备好的候选，长 384 个 token，从头到尾都与实际输出的开头一致。算上预填充时出来的第一个 token，前面 37 个写工具调用和路径，中间 341 个填旧代码，最后 6 个切换到下一个字段。它恰好停在

```text
", "newText": "
```

新函数应该叫什么，原来的代码应该挪到哪里，CPU 并不替模型决定。Qwen 写到 `newText` 里的函数说明时，原文里已经没多少可以接着抄了，这时再让 DFlash2 起草。

假如原版 Splash 从前文里找到了一个开头，我的索引又找到了另一个，听谁的？我用以前的验证记录训练了一棵决策树。它能看到往回匹配了多少个 token、往前还能接多长、几种来源给出的开头是否一致，以及它们最近几步猜得怎么样。即便某个候选没被选中，等 Qwen 写完这一步，拿它和实际写出的前几个 token 对一下，也就知道这次它猜得好不好了。

两种来源要是连前七个 token 都猜得一样，这棵树就分不出来了。可是我们还想接着往后猜。碰到这种情况，我再按工具类型和匹配长度挑一份能继续用的候选。

最后 68 步里，有 28 步选到了我额外准备的候选。几种办法都能猜中同一段代码，单凭被选中的次数，算不出各自省了多少步。给工具参数构造转义候选也有其他人在做，Splash 上有一个相关的[实现讨论](https://github.com/incoai/splash/pull/1258)。

## 四、怎样让草稿模型看到更早的代码？

### 1. 窗口里应该留下谁？

还有一类情况没解决。模型在前面读过一个函数的定义，几轮工具调用以后，要在另一个文件里调用它。函数名、参数和顺序全都出现过，可是这次要写的代码和原来的定义长得不一样，很难整段复制。

我用的 DFlash2 直接注意力窗口有 2,048 个位置。上下文长到 16K 以后，早期代码仍然可以通过目标模型的隐藏状态影响草稿。不过，草稿模型直接读取的那部分历史 KV 已经集中在最近的窗口里。

把它的窗口也扩到 16K 会增加历史读取量。我更感兴趣的是，既然锚点以外有 2,047 个历史位置，为什么一定要留给最近的 2,047 个 token？

Qwen4 在计算自己的稀疏注意力时，已经给历史内容打过相关性分数。我取上一轮验证中最后一个保留节点的分数，给下一轮草稿挑历史。每四个 token 分成一块，选出 383 个较早的块，按原来的顺序排列。最近 515 个位置连续保留。

```sketch title="把很早以前读过的代码放回草稿窗口" note="上半部分示意挑选和排序。下半部分按实际 token 数画，另留一个位置给当前锚点。"
<svg viewBox="0 0 704 263">
<rect class="panel" x="0" y="0" width="704" height="263" rx="12"/>
<text class="b" x="28" y="28">按原顺序挑选旧块</text><text class="end small" x="676" y="28">最近</text>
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
<text class="caps" x="28" y="181">草稿窗口的实际配额</text><text class="end mono" x="676" y="181">2,047</text>
<g class="node violet"><rect  x="28" y="202" width="481.971" height="36" rx="5"/><text class="mid mono" x="268.986" y="220">383 × 4 = 1,532</text></g><g class="node teal"><rect  x="512.971" y="202" width="163.029" height="36" rx="5"/><text class="mid mono" x="594.486" y="220">515</text></g>
</svg>
<svg viewBox="0 0 340 263">
<rect class="panel" x="0" y="0" width="340" height="263" rx="12"/>
<text class="b" x="18" y="28">按原顺序挑选旧块</text><text class="end small" x="322" y="28">最近</text>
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
<text class="caps" x="18" y="181">草稿窗口的实际配额</text><text class="end mono" x="322" y="181">2,047</text>
<g class="node violet"><rect  x="18" y="202" width="224.517" height="36" rx="5"/><text class="mid mono" x="130.259" y="220">383 × 4 = 1,532</text></g><g class="node teal"><rect  x="245.517" y="202" width="76.4827" height="36" rx="5"/><text class="mid mono" x="283.759" y="220">515</text></g>
</svg>
```

$$
383\times4+515=2047
$$

这办法实际跑出来的结果，和我想的正好相反。

在 1,198 个相同的起草位置上，微调后的 DFlash2 用最近窗口，一共保留了 4,892 个 token。换成检索得到的历史以后，只保留了 4,406 个，下降了 9.93%。

原来，一段历史在缓存里放在哪里，和模型认为它在什么位置，是两件事情。

### 2. 从 RoPE 的旋转矩阵推导位置迁移

先回顾一下旋转位置编码（RoPE）[@rope]。在二维子空间里，旋转矩阵可以写成

$$
R_\theta=\begin{bmatrix}
\cos\theta&-\sin\theta\\
\sin\theta&\cos\theta
\end{bmatrix}
$$

取其中一组频率 $\omega$。位置 $m$ 的 Query 和位置 $n$ 的 Key 分别旋转以后，得到

$$
\tilde q_m=R_{m\omega}q_m,\qquad
\tilde k_n=R_{n\omega}k_n
$$

计算注意力时，两者的内积为

$$
\begin{aligned}
\tilde q_m^\top\tilde k_n
&=q_m^\top R_{m\omega}^\top R_{n\omega}k_n\\
&=q_m^\top R_{(n-m)\omega}k_n
\end{aligned}
$$

相对距离 $n-m$ 就这样进入了注意力分数。

现在把旧位置 $n$ 上的一个 Key 搬到临时窗口中的 $n'$。如果直接复制，里面存的仍然是 $R_{n\omega}k_n$。显存地址变了，相对于 Query 的角度却没变。

能不能直接修正它，不用把原文重新送进网络？

我们想要的是 $R_{n'\omega}k_n$。在中间插入一个单位矩阵，利用旋转矩阵的逆等于反向旋转。

$$
\begin{aligned}
\tilde k_{n'}&=R_{n'\omega}R_{n\omega}^{-1}
               R_{n\omega}k_n\\
&=R_{(n'-n)\omega}\tilde k_n
\end{aligned}
$$

只要对缓存中的 Key **再旋转一个位置差** 就行了。Value 没有参与这次位置旋转，直接复制。

```sketch title="把 Key 搬到新位置，还要转过多少角度？" note="只画一对旋转维度。紫色指向原位置，绿色指向新位置。"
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
<text class="mid small" x="508.5" y="66">旋转位置差</text>
<g class="node violet"><rect  x="341" y="106" width="56" height="36" rx="5"/><text class="mid" x="369" y="124">Value</text></g><g class="node teal"><rect  x="613" y="106" width="63" height="36" rx="5"/><text class="mid" x="644.5" y="124">Value</text></g>
<path class="edge" d="M401 129L607 129" marker-end="url(#arrow)"/>
<text class="mid small" x="508.5" y="115">原样复制</text>
<text class="mid small" x="508.5" y="189">只更新草稿模型的临时窗口</text>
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
<text class="mid small" x="170" y="221">旋转位置差</text>
<g class="node violet"><rect  x="18" y="261" width="56" height="36" rx="5"/><text class="mid" x="46" y="279">Value</text></g><g class="node teal"><rect  x="259" y="261" width="63" height="36" rx="5"/><text class="mid" x="290.5" y="279">Value</text></g>
<path class="edge" d="M78 284L253 284" marker-end="url(#arrow)"/>
<text class="mid small" x="170" y="270">原样复制</text>
</svg>
```

我在 Metal 里把这个过程实现了一遍。每组频率分别计算位置差对应的角度，只写入草稿模型的临时窗口。原始归档和目标模型的 KV 都不动。这样改变的是 Key 的旋转位置，原来形成这条历史时的上下文信息仍然保留着。

### 3. 把选什么和放在哪分开测

我把选中的历史块固定下来，分别按原位置和新位置再算一遍。另外随机挑同样多的块，也做一次位置迁移。

```data title="选同样的历史，换一个位置" bars="保留 token" mark="检索，重定位" note="固定 v19 的 1,198 个起点。最后一列相对只用最近窗口的结果。"
草稿历史 | 保留 token | 变化
最近窗口 | 4892 | —
检索，原位置 | 4406 | −9.93%
检索，重定位 | 5071 | +3.66%
随机，重定位 | 4854 | −0.78%
```

我最关心的是中间两行。选出来的四词块逐项相同，只改了 Key 的位置，保留量就从 4,406 变成了 5,071。随机选块再重定位，又回到了 4,854。

实机上我为已提交的草稿 KV 留了一个最多 16,384 个位置的归档，占 80 MiB。连续解码时，新内容可以增量追加，每累计提交 128 个 token 再重新选块。遇到回滚、切换请求或历史不连续，还得先检查哪些内容能复用。冷启动时也不会凭空拥有完整的 16K 归档。

表里的 3.66% 是固定起点回放时的保留长度增益。检索、排序和旋转本身都要时间，换成 tok/s 得另外测。

## 五、一次到底应该验证多少个 token？

### 1. 准备好 256 个候选，需要跑几遍目标模型？

现在，普通代码有了微调过的 DFlash2。大段复制则可以直接从历史和额外索引中取候选。后者有个特别之处，找到了起点，取 31 个 token 和取 7 个 token 的成本相差很小。

假设一段连续 384 个位置的内容每一步都能猜对。每次验证 8 行，需要 48 步。改成 16 行要 24 步，改成 32 行就只要 12 步。

原版 Splash 在当时的单请求配置下，最多一次算 16 行。[上游 PR #1186](https://github.com/incoai/splash/pull/1186) 做了件很自然的事。发现模型正在稳定地复制前文以后，记住上次抄到了哪里，往后规划更长的复制窗口，最多可以规划到 256 个位置。

我把[这个版本](https://github.com/incoai/splash/commit/271d19ef1e5c2fced676f05142a46225fcd92b95)单独编译出来。自己出了七道题，有复制文件的，有改变量名的，也有从头写函数的。同一个二进制分别打开和关闭这个功能，跑了三轮。

打开以后，Burst 一共提出 5,129 个候选，目标模型接受了 5,051 个。接受率高达 98.5%。

两种配置分别用了多少步？

| 同一份程序 | 验证次数 | 解码速度 |
|---|---:|---:|
| 关闭 Burst | 619 | 503.84 tok/s |
| 开启 Burst | 617 | 496.76 tok/s |

三轮里打开只快了一轮。原来的查找本来就能猜中其中很多内容。更重要的是，**提前规划多长的草稿，和 GPU 一次真正验证多少行，是两个独立的问题。** 这份实现还是每次最多验证 16 行。

### 2. 把 Metal 验证路径扩到 32 行

Qwen4 的一部分层需要维护随序列递推的状态。对于普通注意力，验证失败以后，可以丢弃未接受位置的 KV。递归状态就麻烦一些。

假设状态更新写成 $S_t=f_t(S_{t-1})$。一次算了 32 行，最后只保留前 17 行，下一步需要的是

$$
S_{17}=f_{17}\circ f_{16}\circ\cdots\circ f_1(S_0)
$$

如果只留下 $S_{32}$，这个中间状态就拿不到了。

```sketch title="算到了第 32 行，下一步却要从第 17 行继续" note="灰色的 15 次更新不能进入下一步。只恢复已接受路径上的递归状态。"
<svg viewBox="0 0 704 205">
<rect class="panel" x="0" y="0" width="704" height="205" rx="12"/>
<text class="caps" x="28" y="25">一次验证 32 行</text><text class="end small" x="676" y="25">只保留前 17 行</text>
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
<text class="mid small" x="371.25" y="127">下一步从这里开始</text>
</svg>
<svg viewBox="0 0 340 205">
<rect class="panel" x="0" y="0" width="340" height="205" rx="12"/>
<text class="caps" x="18" y="25">一次验证 32 行</text><text class="end small" x="322" y="25">只保留前 17 行</text>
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
<text class="mid small" x="178.5" y="127">下一步从这里开始</text>
</svg>
```

Splash 已经能记下候选对应的更新，再沿接受路径恢复状态。我要做的是让它在 32 行时照样工作。直接把原来的数组翻倍，又给 Metal 的线程组共享内存带来压力。

我在 32 行路径里做了三处修改。

1. 从上一轮保存的更新记录直接读取接受路径上的行，省掉一份整块暂存。
2. 借用输出区存放门控前的中间结果。查询矩阵用完以后，那块空间也可以复用。
3. 把部分索引计算拆成两组，每组算 16 行，两组都能读到全部键。

我写了一组 Metal 测试，把保留 1 至 32 行的情况逐一跑过，检查递归状态和下一步输出。这份实验构建把最大并发批宽从 64 缩到了 32。我自己的 Pi 一次只有一路请求，接受了这个取舍。

### 3. 故意把候选里的一个 token 改错

我把 PR 里决定从哪里复制、复制多长的部分移植到这份构建上。现在可以固定输入、已经生成的前缀、候选来源和 31 个候选 ID，只改一次验证的行数。

在 228 组能够对齐的机会里，完成同一段验证平均花了这么久。

```data title="同样的 31 个候选，拆成几次验证？" bars="平均耗时 (ms)" mark="1 × 32" note="57 个验证起点各测四次，共 228 组配对。耗时包含处理这段候选所需的各次调用。"
调用次数 × 行数 | 平均耗时 (ms)
4 × 8 | 69.16
2 × 16 | 50.88
1 × 32 | 39.55
```

一次 32 行比分两次 16 行少花了 22.26% 的时间。七道构造题的整体速度从 504.37 提高到了 584.21 tok/s。

不过，228 次里有 220 次完整推进了 32 个位置。如果第三个 token 就猜错了呢？

我挑了一段本来能全部猜对的代码。保持输入和目标模型不变，把某一个候选换成普通的 `!`，然后移动这个错误的位置。

```data title="把同一个错误往后移" note="单位为毫秒。分两块验证时，第一块发现分歧就提前结束。"
首次出错 | 16 + 按需 16 | 一次 32
1 | 24.69 | 38.87
4 | 25.55 | 39.77
8 | 25.87 | 39.32
12 | 25.19 | 38.91
16 | 23.90 | 39.96
24 | 49.34 | 39.92
31 | 49.25 | 38.68
全对 | 50.65 | 37.48
```

把错误从第 16 个位置往后挪八个，快慢就反过来了。

有意思的是，第一次验证 16 行，明明只送了 15 个候选，怎么就知道第 16 个错了？

回想第一节。第一行放的是上一步已确定的锚点。第 15 个猜对以后，它那一行的输出，恰好就是目标模型自己选出的第 16 个 token。拿它和准备好的第 16 个候选比较，就知道还有没有必要再跑下一块。

### 4. 从实测时间推导决策边界

记第一块 16 行的耗时为 $C_{16}$。确实需要执行第二块时，额外花费 $C'_{16}$。把一次执行 32 行的耗时记作 $C_{32}$，第一块结束后还需要继续验证的概率记作 $p$。

假设同一位置的执行成本大致稳定，验证到首次分歧或这段结束为止，两种方案的期望时间分别是

$$
\begin{aligned}
\mathbb E[T_{\mathrm{split}}]&=C_{16}+pC'_{16}\\
\mathbb E[T_{\mathrm{wide}}]&=C_{32}
\end{aligned}
$$

直接执行 32 行更快的条件就是

$$
\boxed{p>\frac{C_{32}-C_{16}}{C'_{16}}}
$$

在刚才那个固定前缀上，综合八种情况、两轮重启，第一块平均 24.86 ms，实际发生的第二块平均 25.19 ms，宽块平均 39.11 ms。

$$
p>\frac{39.11-24.86}{25.19}\approx56.6\%
$$

```sketch title="第二块有多大概率用得上，才值得一起算？" note="紫线是分两块的期望时间，绿线是一次验证 32 行的时间。交点只对应这组前缀和硬件。"
<svg viewBox="0 0 704 276">
<rect class="panel" x="0" y="0" width="704" height="276" rx="12"/>
<text class="caps" x="28" y="25">验证用时 · ms</text>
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
<text class="mid small" x="352" y="258">需要验证第二块的概率</text>
<path fill="none" stroke="var(--teal)" stroke-width="2.3" stroke-linejoin="round" d="M45 121.464H677"/>
<path fill="none" stroke="var(--violet)" stroke-width="2.3" stroke-linejoin="round" d="M45 194.941L677 65.0547"/>
<path class="edge dash" d="M402.523 121.464V220"/><circle cx="402.523" cy="121.464" r="4.5" fill="var(--clay)"/>
<text class="b mid" x="402.523" y="79">56.6%</text>
<text class="b" x="49" y="104.464">一次 32 行</text><text class="end b" x="674" y="34">16 行，按需再验 16 行</text>
<text class="mid small" x="203" y="202">分开更快</text><text class="mid small" x="550.6" y="202">合并更快</text>
</svg>
<svg viewBox="0 0 340 276">
<rect class="panel" x="0" y="0" width="340" height="276" rx="12"/>
<text class="caps" x="18" y="25">验证用时 · ms</text>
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
<text class="mid small" x="170" y="258">需要验证第二块的概率</text>
<path fill="none" stroke="var(--teal)" stroke-width="2.3" stroke-linejoin="round" d="M45 121.464H313"/>
<path fill="none" stroke="var(--violet)" stroke-width="2.3" stroke-linejoin="round" d="M45 194.941L313 65.0547"/>
<path class="edge dash" d="M196.608 121.464V220"/><circle cx="196.608" cy="121.464" r="4.5" fill="var(--clay)"/>
<text class="b mid" x="196.608" y="79">56.6%</text>
<text class="b" x="49" y="104.464">一次 32 行</text><text class="end b" x="310" y="34">16 行，按需再验 16 行</text>
<text class="mid small" x="112" y="202">分开更快</text><text class="mid small" x="259.4" y="202">合并更快</text>
</svg>
```

在这个位置，有六成把握用得上后半段，我就愿意把它一起算了。换个上下文长度，三笔时间得重新量。这个实验故意改变了错误发生的位置，不能用它来估计真实请求中猜错的概率。

部署时用的是一个比较保守的近似规则。上一次长复制要整段命中，往回至少有 64 个 token 连续匹配，往后还要拿得出对齐的 31 个候选。满足剩余预算等条件，才尝试一次验 32 行。写新内容时，经常又回到 8 行。

```sketch title="同一条回复里，哪一步最浪费？" note="开发版本 v105 的第 19 条回复。每根柱子是一步，灰色部分是算过却没用上的行。第 18 步只走了两个 token。"
<svg viewBox="0 0 704 272">
<rect class="panel" x="0" y="0" width="704" height="272" rx="12"/>
<text class="caps" x="28" y="24">每步写出的 token 数</text><text class="end b" x="676" y="24">共 518</text>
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
<text class="mid small" x="352" y="252">验证步数</text>
</svg>
<svg viewBox="0 0 340 272">
<rect class="panel" x="0" y="0" width="340" height="272" rx="12"/>
<text class="caps" x="18" y="24">每步写出的 token 数</text><text class="end b" x="322" y="24">共 518</text>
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
<text class="mid small" x="170" y="252">验证步数</text>
</svg>
```

第 5 步到第 17 步，连续 13 次完整命中，一共写了 416 个 token。平均每步 49.88 毫秒，局部速度约为 $32/0.04988=641.5$ tok/s。

第 18 步也验了 32 行。花了 47.16 毫秒，却只前进两个 token，只有 $2/0.04716\approx42.4$ tok/s。

同一台机器、同一条回复里相邻的两步，吞吐能差十几倍。

### 5. 局部省下来的时间，整条请求还在吗？

从 Pi 轨迹里再取四条真实请求。固定原版 DFlash2，关掉额外的 CPU 候选，唯一改变的是长复制时允许的物理宽度。

72 次配对机会里有 68 次确实需要后半段。这些位置的累计时间从 4.43 秒降到 3.69 秒。把四条请求从头到尾算完呢？

16 行是 306.38 tok/s，32 行是 306.43 tok/s。

把尾部凑不满 32 行的步骤也算上，复制路径一共省了 757.53 毫秒。其余解码时间多了 755.30 毫秒。连一条没有触发长复制的请求，两组速度也分别是 207 和 179 tok/s。只测了两轮，我还不能确定多出来的时间有多少和改行数有关。

底层算子也碰到过类似的情况。我把八行 MoE 专家计算用的线程组暂存区从 8 KiB 缩到了 5 KiB。编译后的 Metal 管线也确认静态内存少了 3 KiB。固定输入和输出，轮换六种执行顺序，原来跑 112.73 tok/s，改完是 111.42 tok/s，没有测到稳定的提速。

所以我们回头解释开头的 66% 时，还得把整套系统实际做了多少工作算一遍。

## 六、最后是怎么跑到 350 tok/s 的？

### 1. 793 个 token，少跑了 81 步

把开头那条函数提取请求的两轮日志加起来。两个版本各生成 1,586 个净解码 token，提出了多少候选？又用了多少？

```sketch title="每步猜得更多，总共却少验了 645 个候选" note="两次回放合计。未使用的候选也包括树上没有走到的分支。"
<svg viewBox="0 0 704 210">
<rect class="panel" x="0" y="0" width="704" height="210" rx="12"/>
<text class="b" x="28" y="26">Splash</text><text class="end small" x="676" y="26">候选 2,589</text>
<g class="node teal"><rect  x="28" y="45" width="320.373" height="34" rx="5"/><text class="mid mono" x="188.187" y="62">1,288</text></g><g class="node "><rect  x="350.373" y="45" width="325.627" height="34" rx="5"/><text class="mid mono" x="513.187" y="62">1,301</text></g>
<text class="mid small" x="189.187" y="93">接受</text><text class="mid small" x="513.187" y="93">未使用</text>
<text class="b" x="28" y="118">EnvDraft</text><text class="end small" x="676" y="118">候选 1,944</text>
<g class="node teal"><rect  x="28" y="137" width="360.92" height="34" rx="5"/><text class="mid mono" x="208.46" y="154">1,450</text></g><g class="node "><rect  x="390.92" y="137" width="123.643" height="34" rx="5"/><text class="mid mono" x="452.742" y="154">494</text></g>
</svg>
<svg viewBox="0 0 340 210">
<rect class="panel" x="0" y="0" width="340" height="210" rx="12"/>
<text class="b" x="18" y="26">Splash</text><text class="end small" x="322" y="26">候选 2,589</text>
<g class="node teal"><rect  x="18" y="45" width="149.237" height="34" rx="5"/><text class="mid mono" x="92.6184" y="62">1,288</text></g><g class="node "><rect  x="169.237" y="45" width="152.763" height="34" rx="5"/><text class="mid mono" x="245.618" y="62">1,301</text></g>
<text class="mid small" x="93.6184" y="93">接受</text><text class="mid small" x="245.618" y="93">未使用</text>
<text class="b" x="18" y="118">EnvDraft</text><text class="end small" x="322" y="118">候选 1,944</text>
<g class="node teal"><rect  x="18" y="137" width="168.259" height="34" rx="5"/><text class="mid mono" x="102.129" y="154">1,450</text></g><g class="node "><rect  x="188.259" y="137" width="58.0054" height="34" rx="5"/><text class="mid mono" x="217.261" y="154">494</text></g>
</svg>
```

每一步交给 GPU 的候选更多了。可写完整条回复，两个回合加起来，反而少验了 645 个候选，多用了 162 个。

拆回单次运行，原版 793 个位置里有 644 个来自接受的草稿，另外 149 个是每一步目标模型自己选出的。改完以后，两个数字变成了 725 和 68。

$$
\begin{aligned}
793&=644+149\\
793&=725+68
\end{aligned}
$$

草稿只多填了 81 个位置，就让大模型少跑了 81 遍。

```data title="把一次编辑拆到每个验证步骤" note="每步推进的 token 数包含目标模型自己给出的一个。"
每次回放 | Splash | EnvDraft
验证步数 | 149 | 68
候选 / 步 | 8.69 | 14.29
接受 / 步 | 4.32 | 10.66
推进 / 步 | 5.32 | 11.66
毫秒 / 步 | 23.68 | 31.25
```

对于相同长度的输出，加速比就是两边总耗时的比值。

$$
\frac{\mathrm{TPS}_{\mathrm{new}}}{\mathrm{TPS}_{\mathrm{old}}}
=\underbrace{\frac{149}{68}}_{\text{验证步数}}
\times\underbrace{\frac{23.68}{31.25}}_{\text{单步耗时}}
\approx1.66
$$

平均每一步多花约 32% 的时间，步数却少了约 54%。这就是开头那 1.4 秒的去向。

另一条用 Bash 写测试脚本的请求，原版已经有 496.81 tok/s，我这里是 536.95 tok/s。两条都只跑了两轮。还有两条回放的输出不一致，没用来算等输出提速。

这里对齐的是工具名、文本和参数、输出长度和停止原因。贪心解码保证每次选当前分数最高的 token。它不能保证不同形状的浮点计算永远把同一个 token 排在第一位。我没有定位所有分歧，也不能排除实现上的错误。

这组对跑同时改变了草稿权重、候选来源、历史窗口和验证策略。它回答了整套实现快多少，不能从里面分出哪项独自贡献了多少。

### 2. 让 Pi 自己读文件、改代码、跑测试

平时我当然不会等 Pi 写完一条命令，就把它关掉。于是我从自己维护的项目里，挑了三次真实的代码修改，把文件退回去，让 Pi 重新做一遍。

1. 抽出准备测试环境的公共函数。开头改的就是它。
2. 跑分失败时，把失败记录留在 CSV 里，让程序以非零退出码结束。
3. 让跑分程序能单独跑一种配置，同时保留原来多种配置一起比较的功能。

这些题没拿来微调草稿，不过调程序时我反复跑过。每题给 Pi 65 秒，它自己决定读什么、改什么、执行什么命令。Pi 退出以后再跑我准备好的功能测试。三题一轮，每轮重启推理服务，轮换题目顺序。

```data title="让 Pi 独立跑三轮" mark="合计" note="每轮都包含三道题。耗时只统计解码，合计用未取整的时间。"
轮次 | 净输出 | 秒 | 步数 | tok/s
1 | 12817 | 35.258 | 1504 | 363.52
2 | 11380 | 33.179 | 1439 | 342.99
3 | 12853 | 36.808 | 1517 | 349.19
合计 | 37050 | 105.245 | 4460 | 352.04
```

116 条助手回复。每条的首个 token 由预填充产生，逐条扣掉以后，净解码量是 37,050 个 token。这里用总量除以总时间，读输入、执行工具和等待的时间都不计入。

$$
\mathrm{TPS}=\frac{37050}{105.244997}
\approx352.04
$$

这 4,460 步平均每步走了 8.31 个 token，花了 23.60 毫秒。标题里的 350 就是这么来的。三轮都用 EnvDraft，没有拿完整的 Pi 任务与原版对跑。

### 3. 写得最快的那道题，三次都没做对

```data title="把同样的九次运行按题目拆开" bars="tok/s" note="通过列统计独立功能测试的结果。"
任务 | token / 步 | tok/s | 通过
提取函数 | 6.05 | 283.99 | 3/3
退出码 | 4.68 | 239.49 | 3/3
单配置 | 9.79 | 389.00 | 0/3
```

第三道题占了 28,338 个 token，也就是全部输出的 76.5%。单算前两道通过的题，速度是

$$
\frac{8712}{32.396138}\approx268.92\ \mathrm{tok/s}
$$

后来我从相同源码重新构建运行时，装回同一份权重再跑。第一轮是 358.84 tok/s，后两轮都在第三道题上超时。这次没能复现连续三轮超过 340 tok/s。

发布前，我把代码整理成了一个可以直接打在 Splash 上的补丁，又在同一台 Mac 上跑了三轮。第一轮 292.19 tok/s，第二轮第三道题超时，第三轮 276.51 tok/s。九次里仍然有六次通过测试。第二轮没有跑完，这一组就没有合并速度。你可以在[复测记录](https://github.com/mizorewww/envdraft/blob/v1.0.0/evidence/release.csv)里逐题看结果。

为什么第三道题能写得这么快？我去翻了一下开发时的记录。

为了验证自己改出来的程序，Qwen 连着写了两条 Bash 命令。里面各有一份 42 行的 Python 测试脚本。做了一次 diff，只有第 38 和第 40 行不一样。前 37 行连一个逗号都没改。

对于刚才这套起草方法，还有比这更容易猜的内容吗？

两条命令都能跑完，怎么一跑我的测试就挂了？我往前翻了十来行。两份脚本的第 27 行都给模拟的计时记录填了同一个字段。

```python
"first_token_ms": 20.0
```

我的测试数据里恰好有一条记录没有这个字段。程序直接去取，抛了一个 `KeyError`。

## 七、在自己的机器上跑一遍

我把用于复现的代码放在 [EnvDraft](https://github.com/mizorewww/envdraft)。它在指定版本的 Splash 上应用补丁，用公开的 Qwen4 和 DFlash2 权重，在本地合并我训练的增量。原始 Pi 对话不用下载。

```sh
git clone -b v1.0.0 --depth 1 \
  https://github.com/mizorewww/envdraft
cd envdraft
./envdraft report
```

接下来需要 Apple Silicon、macOS 26.4 或更高版本、带 Metal 4 工具链的新版 Xcode 和 `uv`。第一次运行会编译 Splash 并下载约 34 GB 的模型文件。建议先用 `replay` 把开头那条提取函数的请求跑一遍。它会先跑原版再跑修改版，第二轮交换顺序，同时检查输入长度和两边的输出。

```sh
./envdraft replay
```

要跑完整的三轮，还需要 Docker 和 npm。Pi 会在一次性的容器里读写题目文件、运行命令。每轮的记录都保存在 `.local/` 里。

```sh
./envdraft benchmark
```

发布前，我用上面的命令又跑了一次开头的实验。四次都是 3,827 个输入 token，净解码 793 个 token，传给编辑工具的参数逐字相同。这次原版是 207.62 tok/s，修改版是 342.78 tok/s。和开头相比，两边都慢了一些，速度比依旧有 1.65 倍。

没有 Mac 也可以先核算文章里的数据。仓库附了去掉请求正文的计时记录，包含后面那次超时的复测。跑自己的模型时，先看工具调用有没有完成，再看每步推进长度和每步成本。

回到最开始推出来的式子，单条草稿路径、固定宽度、忽略计算重叠时，我们优化的就是

$$
\boxed{\mathrm{TPS}\approx
\frac{1+\sum_{j=1}^k\prod_{i=1}^jp_i}
{T_d+T_v+T_o}}
$$

微调草稿和重排历史，想提高连续猜对的概率。把源代码提前转成工具参数，既能减少起草成本，又能拿到长得多的候选。候选足够长以后，再由实际的硬件成本决定一次值得验证多少行。

我觉得这也是 Coding Agent 适合做投机解码的地方。一个函数的原文，字符串处理就能给出来。重命名一个符号会改到哪些引用，编译器知道得更准确。剩下的内容，还可以让小模型去猜。它们都能共用同一个目标模型做验证。

接下来我最想研究的是，能不能让系统自己学会，在当前这个位置，该向谁要草稿，又值得花多少时间去验它。

当然，开头抽函数的时候，Qwen 把原来的 29 行又写了一遍，我巴不得它每一行都照抄。到了那两份测试脚本，我倒希望它第二次写到第 27 行的时候，能把这一行删了试试。

## 参考资料

- [@leviathan] Leviathan, Y., Kalman, M., & Matias, Y. (2023). [Fast Inference from Transformers via Speculative Decoding](https://proceedings.mlr.press/v202/leviathan23a.html). _ICML_.
- [@chen] Chen, C., et al. (2023). [Accelerating Large Language Model Decoding with Speculative Sampling](https://arxiv.org/abs/2302.01318).
- [@dflash] Chen, J., et al. (2026). [DFlash: Block Diffusion for Flash Speculative Decoding](https://arxiv.org/abs/2602.06036).
- [@dflash2] Inco AI. [DFlash2](https://inco.ai/blog/dflash2/). [Qwen4-35B-A3B-DFlash2](https://huggingface.co/incoai/Qwen4-35B-A3B-DFlash2).
- [@splash] Inco AI. [Splash 1.9.2, The tree of proposals](https://github.com/incoai/splash/blob/9b9c018a3c98277a1c245917b24a96858ec18f5a/docs/models.md#the-tree-of-proposals).
- [@gec] Sun, X., et al. (2021). [Instantaneous Grammatical Error Correction with Shallow Aggressive Decoding](https://arxiv.org/abs/2106.04970).
- [@lookup] Saxena, A. [Prompt Lookup Decoding](https://github.com/apoorvumang/prompt-lookup-decoding).
- [@rope] Su, J., et al. (2021). [RoFormer: Enhanced Transformer with Rotary Position Embedding](https://arxiv.org/abs/2104.09864).
