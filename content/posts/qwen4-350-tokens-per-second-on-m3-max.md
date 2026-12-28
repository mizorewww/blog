---
title: "在 M3 Max 上把 Qwen4 的解码速度跑到 350 tok/s"
subtitle: "“追狗”两个字，换个人来写，得多算几遍？"
description: "Making Qwen4 Decode at 350 Tokens/s on an M3 Max. 从一个六字词表推导投机解码，算算什么时候该把两次验证合成一次，再看一份只改了两行的测试脚本。"
date: 2026-12-28
tag: "技术"
tags:
  - "llm"
  - "Qwen4"
  - "Apple Silicon"
  - "投机解码"
draft: true
---

把“猫追狗”三个字输入一个语言模型，让它续写一个“跑”字，模型只要算一遍。

现在我只输入一个“猫”字。假设模型恰好接着写出了“追狗跑”三个字。按通常的生成方法，算“追”要一遍，算“狗”要一遍，算“跑”还要一遍。

两次写到“跑”的时候，模型看到的前文都是“猫追狗”。**中间“追狗”两个字，换了个人来写，怎么就多算了两遍？**

再往下想一步。假如我事先把“追狗”两个字蒙了出来，又不许改变模型原本会写出来的任何一个字，有没有办法把这两遍省掉？

这就是我最近在自己的 MacBook Pro 上跑大模型写代码时，反复在琢磨的问题。有一次，模型接连写了两遍 42 行的测试脚本。我把两份脚本对了一下，只有两行不一样。第二遍刚写了个开头，后面几百个字就已经有了个相当不错的猜法。

从这三个字到这四十二行代码，中间有四个问题要算清楚。

1. **能不能一次猜好几个字？** 猜错了一个，前后各有哪些计算还能用？
2. **把三个字放在一起算，到底省了什么？** 待会儿把乘法展开来数一数，一次都没少。
3. **事先怎么知道模型会写什么？** 碰到大段能照抄的代码，一次多猜一倍就能快一倍吗？
4. **标题里的 350 是怎么算出来的？** 等模型把整个程序改好，实际又要花多长时间？

## 一、把“猫追狗”这三个字展开

### 1. 语言模型每次算出了什么

先做一个小到能在纸上算完的语言模型。

它的字典里只有六个字，猫、追、狗、鼠、跑、叫。给它一段前文，它给这六个字各打一个分，再把分数换算成六个加起来等于 1 的概率。哪个字的分数越高，它排在下一个位置的概率就越大。

打分的方法是从大量文字里学出来的。比如拿“猫追狗跑”这句话训练，看到“猫”就让模型猜“追”，看到“猫追”就让它猜“狗”。一开始它会猜得很差。我们根据它给原文里下一个字打的分数，反复调整模型里的参数，让它在这些例子上给实际出现的字更高的概率。

下面假设模型已经训练好了。把它在四种前文下的预测结果列成一张表。

```data title="六个字的语言模型" note="手算用的假设值。每行除前两名以外，剩下四个字各占 5%，六个字的概率之和为 100%。"
已经写到 | 第一名 | 第二名 | 其余各字
猫 | 追 60% | 叫 20% | 5%
猫追 | 狗 70% | 鼠 10% | 5%
猫追狗 | 跑 50% | 叫 30% | 5%
猫追鼠 | 跑 60% | 叫 20% | 5%
```

比如表里第二行，已知前面写的是“猫追”，下一个字有 70% 的概率是“狗”。用条件概率的记号来写，就是

$$
P(\text{狗}\mid\text{猫追})=0.7
$$

竖线右边是已知的前文，左边是我们要预测的那个字。

如果每次按概率抽签，从“猫”开始，恰好抽到“追狗跑”的概率是多少？按顺序把三次的条件概率乘起来，就是 $0.6\times0.7\times0.5=0.21$。

本文里我把抽签这一步去掉了，每次只挑概率最大的那个字。这样，同一张表、同一个开头，每次都会给出相同的结果。这个选法叫**贪心解码**。

从“猫”开始，把表走一遍。

- 第一次，前文是“猫”，第一名是“追”。把“追”接回去。
- 第二次，前文变成“猫追”，选“狗”。再把“狗”接回去。
- 第三次，前文变成“猫追狗”，选“跑”。

这里有一个容易忽略的地方。我为了方便手算，把四行概率事先都写出来了。真正的模型只存了一大堆参数。**你得先告诉它竖线右边是什么，它才能把对应的那一行概率算出来。**

算第一行之前，我不知道第二行该问“猫追”还是“猫叫”。算第二行之前，又不知道第三行该问“猫追狗”还是“猫追鼠”。每次把自己刚刚写出来的字当成下一次的输入，这就是语言模型的**自回归生成**。

### 2. 把“猫追鼠”三个字一次送进去

现在我猜错了一个字。我猜模型接下来想写的是“追鼠”。

有了这份猜测，三次要问的问题倒是可以先写下来了。第一行问“猫”后面接什么，第二行问“猫追”后面接什么，第三行问“猫追鼠”后面接什么。

```sketch title="同一份输入，三行分别在回答哪一个问题" note="灰格表示这个位置看不见后面的字。第三行看到了“鼠”，前两行都没看到它。"
<svg viewBox="0 0 704 210">
<rect class="panel" x="0" y="0" width="704" height="210" rx="10"/>
<text class="mute" x="24" y="25">位置</text>
<text class="mid mute" x="273.5" y="25">能看到的字</text>
<text class="mid mute" x="592" y="25">预测下一字</text>
<text x="24" y="64">第 1 行</text>
<g class="node blue">
<rect x="139" y="48" width="86" height="31" rx="5"/>
<text class="mid" x="182" y="63.5">猫</text>
</g>
<rect x="230" y="48" width="86" height="31" rx="5" fill="var(--grid)"/>
<rect x="321" y="48" width="86" height="31" rx="5" fill="var(--grid)"/>
<path class="edge" d="M415 64 H499" marker-end="url(#arrow)"/>
<g class="node plain">
<rect x="504" y="48" width="176" height="31" rx="5"/>
<text class="mid" x="592" y="63.5">追 60%</text>
</g>
<text x="24" y="115">第 2 行</text>
<g class="node blue">
<rect x="139" y="99" width="86" height="31" rx="5"/>
<text class="mid" x="182" y="114.5">猫</text>
</g>
<g class="node teal">
<rect x="230" y="99" width="86" height="31" rx="5"/>
<text class="mid" x="273" y="114.5">追</text>
</g>
<rect x="321" y="99" width="86" height="31" rx="5" fill="var(--grid)"/>
<path class="edge" d="M415 115 H499" marker-end="url(#arrow)"/>
<g class="node plain">
<rect x="504" y="99" width="176" height="31" rx="5"/>
<text class="mid" x="592" y="114.5">狗 70%</text>
</g>
<text x="24" y="166">第 3 行</text>
<g class="node blue">
<rect x="139" y="150" width="86" height="31" rx="5"/>
<text class="mid" x="182" y="165.5">猫</text>
</g>
<g class="node teal">
<rect x="230" y="150" width="86" height="31" rx="5"/>
<text class="mid" x="273" y="165.5">追</text>
</g>
<g class="node clay">
<rect x="321" y="150" width="86" height="31" rx="5"/>
<text class="mid" x="364" y="165.5">鼠</text>
</g>
<path class="edge" d="M415 166 H499" marker-end="url(#arrow)"/>
<g class="node clay">
<rect x="504" y="150" width="176" height="31" rx="5"/>
<text class="mid" x="592" y="165.5">跑 60%</text>
</g>
</svg>
<svg viewBox="0 0 324 210">
<rect class="panel" x="0" y="0" width="324" height="210" rx="10"/>
<text class="mute" x="13" y="25">位置</text>
<text class="mid mute" x="123.5" y="25">能看到的字</text>
<text class="mid mute" x="271" y="25">预测下一字</text>
<text x="13" y="64">第 1 行</text>
<g class="node blue">
<rect x="61" y="48" width="38" height="31" rx="5"/>
<text class="mid" x="80" y="63.5">猫</text>
</g>
<rect x="104" y="48" width="38" height="31" rx="5" fill="var(--grid)"/>
<rect x="147" y="48" width="38" height="31" rx="5" fill="var(--grid)"/>
<path class="edge" d="M193 64 H226" marker-end="url(#arrow)"/>
<g class="node plain">
<rect x="231" y="48" width="80" height="31" rx="5"/>
<text class="mid" x="271" y="63.5">追 60%</text>
</g>
<text x="13" y="115">第 2 行</text>
<g class="node blue">
<rect x="61" y="99" width="38" height="31" rx="5"/>
<text class="mid" x="80" y="114.5">猫</text>
</g>
<g class="node teal">
<rect x="104" y="99" width="38" height="31" rx="5"/>
<text class="mid" x="123" y="114.5">追</text>
</g>
<rect x="147" y="99" width="38" height="31" rx="5" fill="var(--grid)"/>
<path class="edge" d="M193 115 H226" marker-end="url(#arrow)"/>
<g class="node plain">
<rect x="231" y="99" width="80" height="31" rx="5"/>
<text class="mid" x="271" y="114.5">狗 70%</text>
</g>
<text x="13" y="166">第 3 行</text>
<g class="node blue">
<rect x="61" y="150" width="38" height="31" rx="5"/>
<text class="mid" x="80" y="165.5">猫</text>
</g>
<g class="node teal">
<rect x="104" y="150" width="38" height="31" rx="5"/>
<text class="mid" x="123" y="165.5">追</text>
</g>
<g class="node clay">
<rect x="147" y="150" width="38" height="31" rx="5"/>
<text class="mid" x="166" y="165.5">鼠</text>
</g>
<path class="edge" d="M193 166 H226" marker-end="url(#arrow)"/>
<g class="node clay">
<rect x="231" y="150" width="80" height="31" rx="5"/>
<text class="mid" x="271" y="165.5">跑 60%</text>
</g>
</svg>
```

这里有两个疑问。

**第一个疑问，三个字一起送进去，模型怎么没看到答案？**

一开始，模型把每个字换成一排数，三个字就是三行。每经过一层网络，这三行数就更新一次。

先看最常用的一种做法。模型要把“猫”和“追”两个字的信息汇总到第二行，就从上一层取第一、二行来算。第三行虽然就在旁边，给它的权重却是零。第一行只能用上一层的第一行，第三行才可以用全部三行。

模型把一行行信息按权重加起来的这一步，叫作**注意力计算**。为什么要把右边几格的权重设成零？回头看看训练时的填空题。要让“猫追”这一行预测“鼠”，却又许它去读第三行的“鼠”，它照抄答案就行了，哪还用得着学怎么预测？

把这条限制画出来，能看的位置正好落在一个三角形里。在常见的 Transformer 网络里，这种遮住未来位置的办法就叫**因果掩码**。

注意刚才说的是**上一层**。这一层的第二行，根本用不着等这一层的第一行算完。到了下一层，前两行依然读不到“鼠”。一层一层算到最后，不管第三个字填“鼠”还是填“狗”，前两行的答案都不受影响。

所以只要三个输入的字已经有了，三行就能一起从第一层算到最后一层。我们把这个过程叫作跑一遍模型，或者做一次前向计算。

**第二个疑问，图里从上往下读出来正好就是“追狗跑”。是不是可以把三个字都收下了？**

我们从头对一遍。

第一行拿“猫”预测出“追”，和我猜的一样。第二行的前文“猫追”也就成立了。

第二行拿“猫追”预测出“狗”。我猜的是“鼠”，猜错了。不过这一行已经把正确的“狗”给我了。到这里，确定能写出来的是“猫追狗”。

第三行恰好也预测出了“跑”。可惜这一行得扔掉。

它算的是 $P(\text{跑}\mid\text{猫追鼠})$。现在我需要的是 $P(\text{跑}\mid\text{猫追狗})$。

我们可以做个小实验。把最开始那张表里“猫追狗”这一行的“跑”和“叫”两个概率互换一下。刚才喂进“猫追鼠”，算出来的三行结果会有变化吗？

一行都不会变。但照着模型逐个往下写，这次第三个字就该写“叫”了。

所以，只要中间有一个字猜错，后面所有的问题，竖线右边的已知条件就都变了。

### 3. 如果猜对了呢

把刚才互换过的两个概率换回来，再算一遍。这次我猜“追狗”，送进去的是“猫追狗”。

第一行选“追”，对了。第二行选“狗”，也对了。这时候第三行拿到的前文正好就是“猫追狗”。它选的“跑”，我也能放心收下了。

```sketch title="同样算三行，可能写出一个、两个或三个字" note="“猫”已经写好了。左边是我猜的两个字，右边只画新写出来的字。绿色是猜对的，蓝色是模型自己补的。"
<svg viewBox="0 0 704 203">
<rect class="panel" x="0" y="0" width="704" height="203" rx="10"/>
<text class="mid mute" x="134" y="24">我猜的</text>
<text class="mid mute" x="520.5" y="24">确定能写出的</text>
<g class="node clay">
<rect x="61" y="46" width="67" height="31" rx="5"/>
<text class="mid" x="94.5" y="61.5">叫</text>
</g>
<g class="node plain">
<rect x="136" y="46" width="67" height="31" rx="5"/>
<text class="mid" x="169.5" y="61.5">狗</text>
</g>
<path class="edge" d="M220 61 H400" marker-end="url(#arrow)"/>
<g class="node blue">
<rect x="410" y="46" width="67" height="31" rx="5"/>
<text class="mid" x="443.5" y="61.5">追</text>
</g>
<g class="node plain">
<rect x="61" y="97" width="67" height="31" rx="5"/>
<text class="mid" x="94.5" y="112.5">追</text>
</g>
<g class="node clay">
<rect x="136" y="97" width="67" height="31" rx="5"/>
<text class="mid" x="169.5" y="112.5">鼠</text>
</g>
<path class="edge" d="M220 112 H400" marker-end="url(#arrow)"/>
<g class="node teal">
<rect x="410" y="97" width="67" height="31" rx="5"/>
<text class="mid" x="443.5" y="112.5">追</text>
</g>
<g class="node blue">
<rect x="485" y="97" width="67" height="31" rx="5"/>
<text class="mid" x="518.5" y="112.5">狗</text>
</g>
<g class="node plain">
<rect x="61" y="148" width="67" height="31" rx="5"/>
<text class="mid" x="94.5" y="163.5">追</text>
</g>
<g class="node plain">
<rect x="136" y="148" width="67" height="31" rx="5"/>
<text class="mid" x="169.5" y="163.5">狗</text>
</g>
<path class="edge" d="M220 163 H400" marker-end="url(#arrow)"/>
<g class="node teal">
<rect x="410" y="148" width="67" height="31" rx="5"/>
<text class="mid" x="443.5" y="163.5">追</text>
</g>
<g class="node teal">
<rect x="485" y="148" width="67" height="31" rx="5"/>
<text class="mid" x="518.5" y="163.5">狗</text>
</g>
<g class="node blue">
<rect x="560" y="148" width="67" height="31" rx="5"/>
<text class="mid" x="593.5" y="163.5">跑</text>
</g>
</svg>
<svg viewBox="0 0 324 203">
<rect class="panel" x="0" y="0" width="324" height="203" rx="10"/>
<text class="mid mute" x="58" y="24">我猜的</text>
<text class="mid mute" x="232" y="24">确定能写出的</text>
<g class="node clay">
<rect x="22" y="46" width="34" height="31" rx="5"/>
<text class="mid" x="39" y="61.5">叫</text>
</g>
<g class="node plain">
<rect x="60" y="46" width="34" height="31" rx="5"/>
<text class="mid" x="77" y="61.5">狗</text>
</g>
<path class="edge" d="M107 61 H167" marker-end="url(#arrow)"/>
<g class="node blue">
<rect x="177" y="46" width="34" height="31" rx="5"/>
<text class="mid" x="194" y="61.5">追</text>
</g>
<g class="node plain">
<rect x="22" y="97" width="34" height="31" rx="5"/>
<text class="mid" x="39" y="112.5">追</text>
</g>
<g class="node clay">
<rect x="60" y="97" width="34" height="31" rx="5"/>
<text class="mid" x="77" y="112.5">鼠</text>
</g>
<path class="edge" d="M107 112 H167" marker-end="url(#arrow)"/>
<g class="node teal">
<rect x="177" y="97" width="34" height="31" rx="5"/>
<text class="mid" x="194" y="112.5">追</text>
</g>
<g class="node blue">
<rect x="215" y="97" width="34" height="31" rx="5"/>
<text class="mid" x="232" y="112.5">狗</text>
</g>
<g class="node plain">
<rect x="22" y="148" width="34" height="31" rx="5"/>
<text class="mid" x="39" y="163.5">追</text>
</g>
<g class="node plain">
<rect x="60" y="148" width="34" height="31" rx="5"/>
<text class="mid" x="77" y="163.5">狗</text>
</g>
<path class="edge" d="M107 163 H167" marker-end="url(#arrow)"/>
<g class="node teal">
<rect x="177" y="148" width="34" height="31" rx="5"/>
<text class="mid" x="194" y="163.5">追</text>
</g>
<g class="node teal">
<rect x="215" y="148" width="34" height="31" rx="5"/>
<text class="mid" x="232" y="163.5">狗</text>
</g>
<g class="node blue">
<rect x="253" y="148" width="34" height="31" rx="5"/>
<text class="mid" x="270" y="163.5">跑</text>
</g>
</svg>
```

我事先只猜了两个字，为什么一步能写出三个？

因为模型每一行都在预测**下一个**字。前两行用来检查我猜的两个字，最后一行还可以白送我一个。哪怕我第一个字就猜错，第一行用的也是货真价实的前文，至少能拿到一个正确的字。

实际的模型读文字之前，会把文字切成一小段一小段，各自编个号。这种小段叫**词元（token）**。它可以是一个字，也可以是半个英文单词，或者几个连在一起的标点。上面这个模型的一个字，正好是一个词元。

要是前文已经有一万多个词元了，也要从第一行重新算吗？

回想一下那个三角形。后面添上几个字，前面各行看不见它们，算出来的结果也就不会变。引擎把前文算过、以后还用得着的中间结果留着，这叫作**缓存**。比如算完“猫”，刚选出“追”，“猫”算出的结果已经存好了，“追”还没送回模型。下一次就从“追”这一行开始。

把刚才的做法推广到 $n$ 行。已经选好、正要送回去的那个词元占第一行，叫作**锚点**。猜出来的 $n-1$ 个词元各占一行。如果从头开始连续猜对了 $k$ 个，在没有遇到结束符或长度限制时，

$$
\text{这一步新写出的词元数}=k+1
$$

猜“追鼠”，$k=1$，一步写出两个词元。猜“追狗”，$k=2$，一步写出三个。

这种事先猜出一段、让原来的模型一次检查、只保留能确定的结果的办法，叫作**投机解码**（Speculative Decoding）。猜的那一段通常叫**草稿**。

开头的问题答了一半。现在我们知道，猜对了两个字，的确可以把三遍变成一遍。可这一遍要算三行。它比原来一行一行算三遍，便宜在哪里？

## 二、从向量乘矩阵到矩阵乘矩阵

### 1. 乘法一次也没少

回到刚才的三行。为了看清楚中间到底省了哪一步，假设模型在某一层里，每个字只用两个数表示。

这一层有一项很普通的计算。拿每个字的两个数，和同一张固定的数表相乘。表里放的是模型训练好的参数，叫作权重矩阵。我们把它记作 $W$。

$$
W=\begin{bmatrix}1&2\\3&4\end{bmatrix}
$$

假设“猫”这一行的两个数是 $[1,0]$。按照矩阵乘法的规则，拿这一行分别和两列对应相乘，再把每列的两个乘积加起来，就得到两个新的数。

$$
\begin{aligned}
1\times 1+0\times 3&=1\\
1\times 2+0\times 4&=2
\end{aligned}
$$

再假设“追”这一行是 $[0,1]$，“狗”这一行是 $[1,1]$。要是三个输入都已经知道了，把它们摞起来，一次算完。

$$
\begin{bmatrix}1&0\\0&1\\1&1\end{bmatrix}
\begin{bmatrix}1&2\\3&4\end{bmatrix}
=
\begin{bmatrix}1&2\\3&4\\4&6\end{bmatrix}
$$

从形状上看，分开算是三次 $1\times2$ 的行向量乘 $2\times2$ 的矩阵。合在一起是一次 $3\times2$ 的矩阵乘 $2\times2$ 的矩阵。每行四次乘法，三行一共十二次，合起来还是十二次。答案也完全一样。

顺带一提，[以前那篇讲 Transformer 矩阵流转的文章](/posts/from-transformer-matrices-to-muon/)用的也是“猫追狗”。这里重新假设了词表、概率和中间的数值，方便单独把这一次乘法拿出来看。

### 2. 同一份权重得读几遍

像 $W$ 这样只有四个数的小矩阵，当然看不出差别。我们另举一个好算的例子。假设有一层的权重矩阵是 $4096\times4096$，每个数占 2 个字节。这一张表就有

$$
4096^2\times 2\ \mathrm{B}=32\ \mathrm{MiB}
$$

MiB 是容量单位，1 MiB 等于 $1024\times1024$ 个字节。上面用的是为了算着方便而假设的尺寸和精度。

在我的 Mac 上，大批量做这些乘法的是图形处理器（GPU）。它里面读起来最快的存储空间很小，放不下整个模型。平时权重放在容量大得多的内存里。做乘法之前，先得把要用的那一小块权重读过来。

现在假设，等整个模型从第一层跑到最后一层，回头再算下一个字的时候，这张表已经被别的权重挤掉了。

```sketch title="同一个 32 MiB 的矩阵，读三次还是读一次" note="只算从内存读取权重的量。假设分开计算时每次都要重读，放在一起算时每一小块权重都能复用三次。"
<svg viewBox="0 0 704 226">
<rect class="panel" x="0" y="0" width="704" height="226" rx="10"/>
<text class="b" x="28" y="21">分三次算</text>
<text class="end b" x="676" y="21">96 MiB</text>
<g class="node plain">
<rect x="28" y="37" width="210" height="29" rx="5"/>
<text class="mid" x="133" y="51.5">读一次 W</text>
</g>
<g class="node blue">
<rect x="28" y="73" width="210" height="29" rx="5"/>
<text class="mid" x="133" y="87.5">算“猫”</text>
</g>
<g class="node plain">
<rect x="247" y="37" width="210" height="29" rx="5"/>
<text class="mid" x="352" y="51.5">读一次 W</text>
</g>
<g class="node blue">
<rect x="247" y="73" width="210" height="29" rx="5"/>
<text class="mid" x="352" y="87.5">算“追”</text>
</g>
<g class="node plain">
<rect x="466" y="37" width="210" height="29" rx="5"/>
<text class="mid" x="571" y="51.5">读一次 W</text>
</g>
<g class="node blue">
<rect x="466" y="73" width="210" height="29" rx="5"/>
<text class="mid" x="571" y="87.5">算“狗”</text>
</g>
<text class="b" x="28" y="130">一次算完</text>
<text class="end b" x="676" y="130">32 MiB</text>
<g class="node blue">
<rect x="28" y="182" width="210" height="29" rx="5"/>
<text class="mid" x="133" y="196.5">算“猫”</text>
</g>
<g class="node blue">
<rect x="247" y="182" width="210" height="29" rx="5"/>
<text class="mid" x="352" y="196.5">算“追”</text>
</g>
<g class="node blue">
<rect x="466" y="182" width="210" height="29" rx="5"/>
<text class="mid" x="571" y="196.5">算“狗”</text>
</g>
<g class="node teal">
<rect x="28" y="146" width="648" height="29" rx="5"/>
<text class="mid" x="352" y="160.5">读一次 W，三行共用</text>
</g>
</svg>
<svg viewBox="0 0 324 226">
<rect class="panel" x="0" y="0" width="324" height="226" rx="10"/>
<text class="b" x="18" y="21">分三次算</text>
<text class="end b" x="306" y="21">96 MiB</text>
<g class="node plain">
<rect x="18" y="37" width="90" height="29" rx="5"/>
<text class="mid" x="63" y="51.5">读一次 W</text>
</g>
<g class="node blue">
<rect x="18" y="73" width="90" height="29" rx="5"/>
<text class="mid" x="63" y="87.5">算“猫”</text>
</g>
<g class="node plain">
<rect x="117" y="37" width="90" height="29" rx="5"/>
<text class="mid" x="162" y="51.5">读一次 W</text>
</g>
<g class="node blue">
<rect x="117" y="73" width="90" height="29" rx="5"/>
<text class="mid" x="162" y="87.5">算“追”</text>
</g>
<g class="node plain">
<rect x="216" y="37" width="90" height="29" rx="5"/>
<text class="mid" x="261" y="51.5">读一次 W</text>
</g>
<g class="node blue">
<rect x="216" y="73" width="90" height="29" rx="5"/>
<text class="mid" x="261" y="87.5">算“狗”</text>
</g>
<text class="b" x="18" y="130">一次算完</text>
<text class="end b" x="306" y="130">32 MiB</text>
<g class="node blue">
<rect x="18" y="182" width="90" height="29" rx="5"/>
<text class="mid" x="63" y="196.5">算“猫”</text>
</g>
<g class="node blue">
<rect x="117" y="182" width="90" height="29" rx="5"/>
<text class="mid" x="162" y="196.5">算“追”</text>
</g>
<g class="node blue">
<rect x="216" y="182" width="90" height="29" rx="5"/>
<text class="mid" x="261" y="196.5">算“狗”</text>
</g>
<g class="node teal">
<rect x="18" y="146" width="288" height="29" rx="5"/>
<text class="mid" x="162" y="160.5">读一次 W，三行共用</text>
</g>
</svg>
```

把“猫”“追”“狗”分开算，光是这一个矩阵，就得从内存里读 $3\times32=96$ MiB。要是三行一起来，读到 $W$ 的一小块，顺手给三行各算一遍，再去读下一块。理想情况下只读 32 MiB 就够了。

所以，假如原来算一行，大部分时间都在等权重搬过来，多做两行乘法就很划算。假如有三个人同时在用这个模型，他们每人要写的下一个词元本来也能凑成三行。现在只有我一个人用，没别人的输入可以凑。草稿恰好填上了这两个位置。

那为什么不干脆一次猜一千个字？

一方面，算术运算量还在随行数增长，早晚会轮到乘法占去大头。另一方面，这次在我电脑上写代码的语言模型叫 [Qwen4-35B-A3B](https://huggingface.co/Qwen/Qwen4-35B-A3B)。它在一些层里放了好多组权重，叫作**专家**。不同的词元会挑不同的专家。新来一行选中了原来没用过的那组权重，就得多读一份。

还有一笔更大的浪费。猜到第二个字就错了，后面九百多行即便算得再便宜，也没往下多写出一个字。

### 3. 要算的其实是开头能连着猜对几个

假设我拿到一份草稿，和逐个字生成的答案对照，一共 100 个字，只有一处不同。

要是错在第 100 个字，前面 99 个全收下，再加上模型改正的那一个，一步能写出 100 个字。错在第 1 个字，后面 99 个即使全对，也只能写出 1 个字。

两份草稿逐字看的准确率都是 99%。我愿意花在它们身上的计算时间，自然也不一样。

所以，回到开头的 $k+1$。如果一次起草和验证总共用了 $t$ 秒，我们这一步每秒能写出的词元数就是

$$
v=\frac{1+k}{t}
$$

这个速度的单位就是标题里的 tok/s，每秒几个词元。我们都是从已经有了锚点开始算的。实际测速时，模型读完用户输入，已经给出了回复的第一个词元。我把这第一个词元算在读输入的阶段里，只量接下来继续写的速度。

要把这个分数做大，既要想办法让开头连续猜对的那一段足够长，又得赶在猜错之前收手，少花些时间算用不上的东西。

## 三、模型还没写，我从哪里找一份草稿

### 1. 让一个小模型先写

刚才我们只管猜“追狗”，猜错了有原来的模型改。可到底找谁来猜，才能又快又准？

最直接的办法，是找一个小很多、跑起来便宜得多的语言模型。还是给它一个“猫”字，让它自己先往下写“追狗”。Leviathan 等人[@leviathan]和 Chen 等人[@chen]做投机解码时，就用到了这个办法。他们还解决了一个更难的问题。要是每一步按概率抽签，怎样接受或拒绝草稿，才能让最后各种句子出现的概率和原模型一样？这里我们每次只挑第一名，逐个对答案就够了。

可小模型也得先写“追”，再写“狗”。等它慢慢写完一长串，大模型还在闲着。能不能连起草这一步也并行起来？

把手算往前推一步。假如我已经把“猫”交给大模型算过一遍，它刚刚选出了“追”。这一刻我手头有什么？

一个是刚选出来、还没送回去的“追”字。它是下一步的锚点。另一个是算“猫”时，模型中间几层留下来的那一排排数。这些数里有模型读“猫”时得到的信息。

DFlash[@dflash] 把这些现成的数交给小模型，再摆上“追”和几个待填的空。小模型只跑一遍，同时给每个空打分。假如它填的是“狗”和“跑”，接下来就把“追狗跑”三行一起交给大模型，接在先前算好的“猫”后面验证。

可同时填两个空，又会遇到一个老问题。假如第一个空选“狗”，第二个空里“叫”的分数可能很高。第一个空选了“鼠”，它还该给“叫”这么高的分数吗？

我用的[这份 DFlash2](https://huggingface.co/incoai/Qwen4-35B-A3B-DFlash2) 一次猜七个空，[每个空先留十六个备选](https://huggingface.co/RadixArk/Qwen4-35B-A3B-Dflash2)。相邻两个空里的字能搭出好多种组合。它用一个很小的网络，把这些组合的分数也一起算出来[@dflash2]。这样第一个空选定以后，查一下已经算好的搭配分数，就能接着选第二个，不必让整套小模型再跑一遍。

### 2. 已经写过一遍的东西

可是，开头那份测试脚本里，四十行代码就摆在那儿。哪怕小模型只跑一遍，也有些多余。

这两份脚本是这么来的。我在终端里用一个叫 [Pi](https://pi.dev/) 的编程助手。它把我提的要求发给 Qwen，Qwen 写出要执行的命令，Pi 跑完命令，再把结果发回去。

那天我让它改一个跑分程序。原来程序会把几种配置放在一起比较，我想加一个选项，允许我单独跑其中一种。

改完以后，Qwen 先写了一条命令，里面嵌了一整段 Python。它在脚本里造了几条假的计时记录，模拟我从命令行传入参数，看看能不能单独跑。试完还得回头检查一下，原来一起跑的功能有没有被改坏。

于是它又写了一遍。

两条命令各 42 行。只有两处不同。第 38 行传给 `--modes` 的参数变了，第 40 行打印的内容也变了。减号后面是第一份脚本里的内容，加号后面是第二份。

```diff
- 'swe'
+ 'stock', 'swe', 'fusion'

- "single-mode run completed"
+ "multi-mode run completed"
```

只要第二次写出来的开头能跟第一次对上，顺着旧命令取出后面的一小段，就有了一份草稿。到第 38 行，模型原本要写 `stock`，旧命令里却是 `swe`。这和我们拿“猫追鼠”去猜“猫追狗”有什么区别？

我很喜欢 2021 年 Sun 等人做语法纠错的一篇论文[@gec]。改一句英文，原句里大多数字都用不着动。他们干脆拿原句本身当答案，让模型一次查一段。遇到语病，写完改动的那几个词，后文重新和原句对上，就又能接着抄了。

这解释了怎么找一份很好的草稿。可纠错时明知道要改的是哪句话，这里光是对话记录就有上万字，怎么知道该从哪儿抄？

Prompt Lookup Decoding[@lookup] 用了一个很简单的办法。把刚写出来的最后几个词元拿去搜，看看前面哪里也出现过。搜到以后，从上一次出现的位置**往后**取一段。比如模型第二次写到给命令行参数赋值的地方，搜一下刚打出来的 `sys.argv =`，就有机会找到上一段脚本。

```sketch title="写到 sys.argv 时，前一次的命令就能拿来起草" note="用脚本里的短片段示意。查找时只看已经出现的文字，绿色是上一次紧跟在匹配处之后的内容。"
<svg viewBox="0 0 704 161">
<rect class="panel" x="0" y="0" width="704" height="161" rx="10"/>
<text x="24" y="39">上次</text>
<g class="node blue">
<rect x="143" y="23" width="211" height="31" rx="5"/>
<text class="mid" x="248.5" y="38.5">sys.argv =</text>
</g>
<g class="node teal">
<rect x="382" y="23" width="298" height="31" rx="5"/>
<text class="mid" x="531" y="38.5">['fusion_terminal.py'</text>
</g>
<text x="24" y="119">这次</text>
<g class="node blue">
<rect x="143" y="103" width="211" height="31" rx="5"/>
<text class="mid" x="248.5" y="118.5">sys.argv =</text>
</g>
<g class="node orange">
<rect x="382" y="103" width="298" height="31" rx="5"/>
<text class="mid" x="531" y="118.5">先拿来验证</text>
</g>
<path class="edge" d="M531 54 V98" marker-end="url(#arrow)"/>
</svg>
<svg viewBox="0 0 324 161">
<rect class="panel" x="0" y="0" width="324" height="161" rx="10"/>
<text x="13" y="39">上次</text>
<g class="node blue">
<rect x="61" y="23" width="101" height="31" rx="5"/>
<text class="mid" x="111.5" y="38.5">sys.argv =</text>
</g>
<g class="node teal">
<rect x="175" y="23" width="136" height="31" rx="5"/>
<text class="mid" x="243" y="38.5">['fusion_terminal.py'</text>
</g>
<text x="13" y="119">这次</text>
<g class="node blue">
<rect x="61" y="103" width="101" height="31" rx="5"/>
<text class="mid" x="111.5" y="118.5">sys.argv =</text>
</g>
<g class="node orange">
<rect x="175" y="103" width="136" height="31" rx="5"/>
<text class="mid" x="243" y="118.5">先拿来验证</text>
</g>
<path class="edge" d="M243 54 V98" marker-end="url(#arrow)"/>
</svg>
```

### 3. 已经猜得很准了，还能省下什么

我在 Mac 上用 [Splash](https://github.com/incoai/splash) 来跑 Qwen。上面说的“拿模型算一遍”，具体就是这个程序在做。装好我当时用的 1.9.2 版，它已经会用 DFlash2 猜，也会从历史里找[@splash]。要是光靠复制就很有把握填满这一次能验证的位置，连小模型那一遍都可以省掉。

我把一份查得很准的草稿拿给它，它一次能查多长？

**在这个版本里，一条请求最多一次验 16 行。** 换成刚才的手算，就是一个已经知道的词元，再加 15 个猜出来的词元。这里的行是 Qwen 一次处理的矩阵行。DFlash2 给每个空留的十六个备选，是给小模型自己挑草稿用的。

有人给 Splash 提过[一份改动（#1186）](https://github.com/incoai/splash/pull/1186)。既然上一段都抄对了，就记住上次抄到的位置，继续往下取。起初打算往后抄 32 个位置，顺利的话可以逐渐增加到 256 个位置。

可再往下看，真拿给 Qwen 算的时候，每一块依然最多 16 行。前一块查完，确认接下来要写的那个词元也能对上，才送下一块。

我拿七道以复制和局部修改为主的题，在[这份程序](https://github.com/incoai/splash/commit/271d19ef1e5c2fced676f05142a46225fcd92b95)里把这个功能打开、关掉，各跑三轮。每道题写出来的文字都一样。三轮加起来，新办法拿去验的 5,129 个词元里通过了 5,051 个，接受率 **98.48%**。

可把三轮里 Qwen 真正跑了多少趟加起来，关掉时是 $206+207+206=619$ 趟，打开时是 $205+206+206=617$ 趟。贪心解码决定写出哪些词元，怎么分批交给 Qwen 验，Splash 会根据机器上实测的耗时自己选。写出相同的 16 个词元，有时一趟就够，有时得分两趟。

原来那套历史查找也能找到这些容易抄的地方。猜得再准，要是每 16 行都得把模型从头到尾跑一遍，能省下来的趟数也很有限。

那我能不能把前后两块合起来，真的让 GPU 一次把 32 行算完？

## 四、一次算 32 行，还是分两次算 16 行

### 1. 第 16 个词元是怎么验的

我把 Splash 里一条请求能算的行数扩到了 32。

前面算“猫追鼠”的时候，我们轻描淡写地说了一句，最后一行扔掉就好了。真去改程序，花工夫的恰恰是这句话。

第一节讲的那种注意力层，缓存是按行存的。就像在数组末尾多写了几个元素，把有效长度改回去就行。

Qwen 里面还穿插着另一种层。它拿上一个位置留下来的状态和当前输入，算出一份新状态。这里确实有前后依赖。好在整段输入已经知道了，各行要乘的那些大矩阵仍然可以合起来算，只是状态得依次更新。

麻烦在于，循环跑了 32 次，同一个变量的值已经改了 32 遍。这时候才发现只该算到第 5 行，把循环下标改回 5，变量的值可不会自己变回去。

原版 Splash 验 16 行时就有办法。拿一份临时状态逐行往前算，下一行用上一行刚更新的值，缓存里原先那份先留着不动。同时记下每一行更新状态所需的数据。等知道哪几行有效了，下一步只把这些更新作用到原来的状态上。

要是照搬这份代码，把 16 改成 32，暂存这些数据和中间结果用的空间就超过了 GPU 给这一组计算分配的上限。我把 32 行的版本改成顺着记录逐行取，用到哪行读哪行，省掉一份整块暂存的副本。

为了只比较把两次合成一次能省多少时间，我把 #1186 里负责决定从哪里抄、往后抄多远的那部分代码移了过来。这样，在我改过的同一份程序里，拿到同一段草稿，就可以换两种算法来验。

```sketch title="同一份草稿，第 16 个候选有两种用法" note="上面按每次 16 行分开验。只有第一块全对，而且模型多写出的那个词元也猜对了，才去算第二块。下面一次验完 32 行。"
<svg viewBox="0 0 704 198">
<rect class="panel" x="0" y="0" width="704" height="198" rx="10"/>
<text class="b" x="24" y="24">分成两次，每次 16 行</text>
<g class="node blue">
<rect x="24" y="52" width="315" height="36" rx="5"/>
<text class="mid" x="181.5" y="70">已知锚点 + 第 1 到 15 个候选</text>
</g>
<path class="edge" d="M339 70 h21" marker-end="url(#arrow)"/>
<g class="node blue">
<rect x="365" y="52" width="315" height="36" rx="5"/>
<text class="mid" x="522.5" y="70">第 16 个做锚点 + 第 17 到 31 个候选</text>
</g>
<text class="b" x="24" y="111">合成一次，一共 32 行</text>
<g class="node teal">
<rect x="24" y="135" width="630" height="36" rx="5"/>
<text class="mid" x="339" y="153">已知锚点 + 第 1 到 31 个候选</text>
</g>
</svg>
<svg viewBox="0 0 324 221">
<rect class="panel" x="0" y="0" width="324" height="221" rx="10"/>
<text class="b" x="13" y="24">分成两次，每次 16 行</text>
<g class="node blue">
<rect x="13" y="53" width="136" height="36" rx="5"/>
<text class="mid" x="81" y="71">锚点 + 第 1 到 15 个</text>
</g>
<path class="edge" d="M149 71 h21" marker-end="url(#arrow)"/>
<g class="node blue">
<rect x="175" y="53" width="136" height="36" rx="5"/>
<text class="mid" x="243" y="71">16 作锚点 + 17 到 31</text>
</g>
<text class="b" x="13" y="121">合成一次，一共 32 行</text>
<g class="node teal">
<rect x="13" y="149" width="272" height="36" rx="5"/>
<text class="mid" x="149" y="167">已知锚点 + 第 1 到 31 个候选</text>
</g>
</svg>
```

这里第 16 个候选的位置很有意思。

第一块里只有一个锚点和 15 个候选，明明没有把第 16 个候选送进去，为什么已经知道第二块该不该跑？

假如前 15 个全对，套回第一节的 $k+1$，模型这一步会写出 16 个词元。多写出来的那一个，正好该拿来做第二块的锚点。只要和草稿里的第 16 个一比，就知道能不能继续抄了。

### 2. 故意把草稿里的一个字改错

我把一条复制文件的请求固定在同一个位置。前文不动，Qwen 也不动，单独把草稿里一个猜对的词元换成感叹号。每种算法跑两次，第二次把顺序倒过来。下面这两处改动的耗时都取两次的平均值。

先改第 16 个。按刚才的推导，第一块算完，第二块就不用跑了。实测分块花了 **23.90 毫秒**。合成一块的版本，后半截已经算完了，花了 **39.96 毫秒**。

再把这个感叹号往后挪八个位置，改第 24 个。这次两块都得跑，合起来花了 **49.34 毫秒**。一次算完的版本只花了 **39.92 毫秒**。

一个感叹号挪了八个位置，哪一种算法快，结论就反过来了。

那到底在什么条件下值得合并？

我又把感叹号挪到第 1、4、8、12、31 个位置，再加上原封不动的草稿，连同刚才那两种情况，一共八种。每种测两次，第一块算了 16 次，平均用 24.86 毫秒。第二块只在第 24、31 个出错和全对时才算，一共 6 次，平均用 25.19 毫秒。合成一块，16 次平均用 39.11 毫秒。

假设这三个耗时保持不变，第二块需要跑的概率是 $p$。如果一共来了一百份草稿，第一块要算一百次，第二块平均要算 $100p$ 次。摊到每一份上，分块的平均耗时就是 $24.86+25.19p$ 毫秒。

要让合并划算，得有

$$
\begin{aligned}
24.86+25.19p &> 39.11 \\
p &> \frac{39.11-24.86}{25.19} \\
  &\approx 56.6\%
\end{aligned}
$$

这是拿同一段草稿估出来的分界点。换一台机器、换一段输入，三笔用时变了，这个数也就变了。推导到这里，我才知道该让程序去猜什么。

**我想知道的，是眼前这份草稿有没有把握撑过前 16 个位置，让我付第二遍读权重的钱。**

### 3. 回到那两条命令

我把 Pi 当时准备写那两条命令之前的完整对话保存下来，再加上两条改文件的请求，交给刚才的程序重新生成。每个输入测两遍，第二遍把顺序倒过来。这次只让模型把命令写出来，先不执行。

两种宽度新写出来的内容逐个词元相同。我找出 36 个两种算法拿到同一段长草稿的位置。各跑两遍，有 72 次机会能把完整 32 行放在一起验。

有 4 次没能过前半段，4 次都是分块快。余下 68 次，全是合起来快。把这 72 段的时间加起来，从 4,430.86 毫秒降到 3,692.52 毫秒，合并以后省了 **16.66%**。

这回总算能快一截了吧？

算上四条请求两遍的全部解码时间，同样写出 4,024 个词元，分块是每秒 306.38 个，合并是 306.43 个。两边几乎一模一样。

两条长命令的确都快了。可是，另外两条改文件的请求这次慢了，其中一条从头到尾都没有触发过合并。我交换运行顺序，两次整批谁快谁慢也换了。机器的发热情况还不一样。这么几个输入，足够让我看清楚合并在哪些地方占便宜，还算不准整批到底省下多少时间。

## 五、在 M3 Max 上跑一次

### 1. 一口气写出四百多个词元以后

前面为了量清楚两种算法各要花多久，我才把 #1186 的那段代码单独移过来做对照。实际接到 Pi 里用的这套程序，我叫它 EnvDraft。它是在 Splash 上改的，决定什么时候验 32 行，用了一个挺保守的办法。

第二次写测试脚本，按开发时留下的记录，第一步有 DFlash2 参与起草，一个锚点加七个候选，Qwen 验了八行。接下来找到了能抄的地方，连着三步各验 16 行。这四步全部猜对，一共写了 $8+3\times16=56$ 个词元。

到第五步，程序说，已经和前一条命令连续对上 64 个词元了。

刚写了 56 个，哪来的 64 个？

我把这两条回复按当时的分词方式重新拆了一遍。原来，查找的时候，可以一直往前找到回复开始以前。两次输入末尾，标记上一条消息结束、新回复开始的符号和换行，一共七个词元，完全相同。读完输入，模型两次选出的第一个词元也一样，都是表示要调用工具的 `<tool_call>`。

所以在图里的第一步开始之前，就已经有八个相同的词元了。加上新写的 56 个，刚好凑够查找器最多回看的 64 个。

这时候，上一整块都猜对了，往前能对上 64 个，往后还能从老地方拿到 31 个候选，我才舍得让它一次算 32 行。

```sketch title="一条命令的 24 次验证" note="开发时第二次写测试脚本，从读完输入后算起。柱高为每步实际写出的词元数，灰色轮廓是验证行数。第 18 步查了 32 行，只前进两个词元。"
<svg viewBox="0 0 704 233">
<rect class="panel" x="0" y="0" width="704" height="233" rx="10"/>
<text class="end mute" x="28" y="187">0</text>
<rect x="37" y="187" width="641" height="1" rx="0" fill="var(--grid)"/>
<text class="end mute" x="28" y="155">8</text>
<rect x="37" y="155" width="641" height="1" rx="0" fill="var(--grid)"/>
<text class="end mute" x="28" y="123">16</text>
<rect x="37" y="123" width="641" height="1" rx="0" fill="var(--grid)"/>
<text class="end mute" x="28" y="91">24</text>
<rect x="37" y="91" width="641" height="1" rx="0" fill="var(--grid)"/>
<text class="end mute" x="28" y="59">32</text>
<rect x="37" y="59" width="641" height="1" rx="0" fill="var(--grid)"/>
<rect x="39" y="155" width="20" height="32" rx="2" fill="var(--teal)"/>
<text class="mid" x="49" y="206">1</text>
<rect x="66" y="123" width="20" height="64" rx="2" fill="var(--teal)"/>
<rect x="92" y="123" width="20" height="64" rx="2" fill="var(--teal)"/>
<rect x="119" y="123" width="20" height="64" rx="2" fill="var(--teal)"/>
<rect x="146" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<text class="mid" x="156" y="206">5</text>
<rect x="173" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="199" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="226" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="253" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="279" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="306" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="333" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="360" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="386" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="413" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="440" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<rect x="466" y="59" width="20" height="128" rx="2" fill="var(--teal)"/>
<text class="mid" x="476" y="206">17</text>
<rect x="493" y="59" width="20" height="128" rx="2" fill="var(--grid)" stroke="var(--muted)" stroke-width="1.15"/>
<rect x="493" y="179" width="20" height="8" rx="2" fill="var(--clay)"/>
<text class="mid accent b" x="503" y="206">18</text>
<rect x="520" y="155" width="20" height="32" rx="2" fill="var(--teal)"/>
<rect x="546" y="123" width="20" height="64" rx="2" fill="var(--grid)" stroke="var(--muted)" stroke-width="1.15"/>
<rect x="546" y="179" width="20" height="8" rx="2" fill="var(--teal)"/>
<rect x="573" y="155" width="20" height="32" rx="2" fill="var(--grid)" stroke="var(--muted)" stroke-width="1.15"/>
<rect x="573" y="163" width="20" height="24" rx="2" fill="var(--teal)"/>
<rect x="600" y="155" width="20" height="32" rx="2" fill="var(--grid)" stroke="var(--muted)" stroke-width="1.15"/>
<rect x="600" y="163" width="20" height="24" rx="2" fill="var(--teal)"/>
<rect x="627" y="155" width="20" height="32" rx="2" fill="var(--teal)"/>
<rect x="653" y="131" width="20" height="56" rx="2" fill="var(--teal)"/>
<text class="mid" x="663" y="206">24</text>
<text class="mid b" x="318.5" y="24">13 步 × 32 = 416</text>
<path class="edge" d="M146 49 V41 H491 V49"/>
<text class="mid accent b" x="503" y="170">2</text>
</svg>
<svg viewBox="0 0 324 233">
<rect class="panel" x="0" y="0" width="324" height="233" rx="10"/>
<text class="end mute" x="28" y="187">0</text>
<rect x="37" y="187" width="272" height="1" rx="0" fill="var(--grid)"/>
<text class="end mute" x="28" y="155">8</text>
<rect x="37" y="155" width="272" height="1" rx="0" fill="var(--grid)"/>
<text class="end mute" x="28" y="123">16</text>
<rect x="37" y="123" width="272" height="1" rx="0" fill="var(--grid)"/>
<text class="end mute" x="28" y="91">24</text>
<rect x="37" y="91" width="272" height="1" rx="0" fill="var(--grid)"/>
<text class="end mute" x="28" y="59">32</text>
<rect x="37" y="59" width="272" height="1" rx="0" fill="var(--grid)"/>
<rect x="39" y="155" width="8" height="32" rx="2" fill="var(--teal)"/>
<text class="mid" x="43" y="206">1</text>
<rect x="50" y="123" width="8" height="64" rx="2" fill="var(--teal)"/>
<rect x="62" y="123" width="8" height="64" rx="2" fill="var(--teal)"/>
<rect x="73" y="123" width="8" height="64" rx="2" fill="var(--teal)"/>
<rect x="84" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<text class="mid" x="88" y="206">5</text>
<rect x="96" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="107" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="118" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="130" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="141" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="152" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="164" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="175" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="186" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="198" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="209" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="220" y="59" width="8" height="128" rx="2" fill="var(--teal)"/>
<rect x="232" y="59" width="8" height="128" rx="2" fill="var(--grid)" stroke="var(--muted)" stroke-width="1.15"/>
<rect x="232" y="179" width="8" height="8" rx="2" fill="var(--clay)"/>
<text class="mid accent b" x="236" y="206">18</text>
<rect x="243" y="155" width="8" height="32" rx="2" fill="var(--teal)"/>
<rect x="254" y="123" width="8" height="64" rx="2" fill="var(--grid)" stroke="var(--muted)" stroke-width="1.15"/>
<rect x="254" y="179" width="8" height="8" rx="2" fill="var(--teal)"/>
<rect x="266" y="155" width="8" height="32" rx="2" fill="var(--grid)" stroke="var(--muted)" stroke-width="1.15"/>
<rect x="266" y="163" width="8" height="24" rx="2" fill="var(--teal)"/>
<rect x="277" y="155" width="8" height="32" rx="2" fill="var(--grid)" stroke="var(--muted)" stroke-width="1.15"/>
<rect x="277" y="163" width="8" height="24" rx="2" fill="var(--teal)"/>
<rect x="288" y="155" width="8" height="32" rx="2" fill="var(--teal)"/>
<rect x="300" y="131" width="8" height="56" rx="2" fill="var(--teal)"/>
<text class="mid" x="304" y="206">24</text>
<text class="mid b" x="157" y="24">13 步 × 32 = 416</text>
<path class="edge" d="M84 49 V41 H230 V49"/>
<text class="mid accent b" x="236" y="170">2</text>
</svg>
```

接下来 13 步，从历史里拿出来的草稿一次都没猜错。每一步猜对 31 个，Qwen 多给一个，一共写出 $13\times32=416$ 个词元。

第 17 步，46.28 毫秒，写了 32 个。第 18 步，47.16 毫秒，写了两个。

这两个词元是什么？从图里第一步开始数，不算读完输入时已经选好的那个工具标记，前面写了 $56+416=472$ 个。再往后数两个，正好落在脚本的第 38 行。

第 473 个，空格和单引号合在一起，两个脚本相同。第 474 个，原来的 `swe` 被切成了 `s` 和 `we`，草稿猜的是 `s`。这一次 Qwen 选了 `stock`，整个单词只占一个词元。

这里的 `s` 就是第一节的“鼠”，`stock` 就是“狗”。猜对一个，模型纠正一个，$k+1=2$。这一次整块没抄完，下一步就又让 DFlash2 起草，验八行。

这条命令总共走了 24 步，写出 518 个词元，用了 948.35 毫秒。单看它，已经有每秒 546 个词元了。可要是我让 Pi 从头改一个程序，它能碰上几次这样的好事？

### 2. 把每一步放回整个任务里

我用的是一台 128 GB 内存的 M3 Max，跑的是 4 bit 量化的 Qwen4-35B-A3B。第二节为了好算，假设一个权重占两个字节，也就是 16 个二进制位。实测这个版本的主要权重压缩到了每个数 4 位，另有一些辅助数据。始终只有一个 Pi 在提问，一次处理一条请求。

给 Pi 跑题的这一版 EnvDraft（v131），除了沿着对话里已经出现过的字往下抄，还把 Pi 读过的文件按函数等边界切成片段，另建索引。比如我在问题里提到了一个函数名，就可以把含这个名字的那段代码先找出来，备着给模型起草。

对那些没法抄的地方，我拿 Pi 写代码时留下的记录，让 DFlash2 在原来的基础上接着练习给定前文猜后续词元。这叫作微调。Qwen 的参数没动，每一个词元仍旧由它来定。

我从自己写过的 Python 程序里，找了三件已经做过的事。每次把代码退回到修改以前，交给 Pi 重新做。这三道题没有出现在我这次微调草稿模型的任务清单里。不过开发时我反复拿它们调过程序，换到新题上能跑多快还得另测。

1. 把两处共用的逻辑提取成一个函数。
2. 跑分检查失败的时候，让程序返回非零的退出码，同时把失败记录留在 CSV 里。
3. 让跑分程序能单独跑一种配置，还要保留原来多种配置一起比较的功能。开头两份测试脚本就出自这道题。

每道题从启动 Pi 到它退出，给 65 秒。它自己读文件、编辑、跑命令、做测试。退出以后我才把验收用的测试拿进去跑。三题做完算一轮，重启服务，换一下题序，一共三轮。

这九次 Pi 都正常停了下来，跟 Qwen 来回说了 116 趟话。

回到第一节。假如我把“猫追狗”送给模型，读完输入，最后一行就已经给出了“跑”。要继续写下一个字，才需要再把“跑”送回去。计时也是这样分的。每条回复的第一个词元计在读输入的时间里，后面继续往下写的部分才算解码。

三轮总共写出 37,166 个词元，扣掉 116 个开头，还剩 37,050 个。为此一共验了 4,460 步，解码用了 105.245 秒。

把前面速度公式的分子和分母，分别摊到每一步上。

- **每步能写几个？** $37{,}050/4{,}460\approx 8.31$ 个词元。
- **每步用时多久？** $105{,}245/4{,}460\approx 23.60$ 毫秒。

所以标题里写的每秒 350 个词元（tokens per second，tok/s），就是这样来的。

$$
\frac{37{,}050}{105.245}\approx 352.04\ \mathrm{tok/s}
$$

要是从启动 Pi 计到它退出，九次合起来用了 146.19 秒。除了解码，光是读输入、执行命令和其余等待就用了四十来秒。最后验收还得另外算。

有两个数字我觉得应该跟标题里的 350 放在一起看。

一个是 **6/9**。头两题每次都通过。第三题三次都没通过，偏偏它一道题就写了 28,338 个解码词元，占了全部的 **76.5%**。只看通过的那两题，合起来是 268.92 tok/s。

另一个是 **1/3**。最初三轮，每轮的速度分别是 363.52、342.99、349.19 tok/s。后来我从同一份源码重新编译了程序，加载同一份权重，按原来的限时又跑了三轮。这次只有第一轮完整跑完，358.84 tok/s。头两题依然全部通过，第三题有一次正常结束却没通过测试，另两次超过 65 秒，后两轮没有整批速度。

从头到尾都用贪心解码，怎么还会跑出不同的结果？第一节里“同一个开头”这个条件，到了第二次调用工具就未必成立了。比如开发时，我就碰到过两次做到同一道题，Pi 第 16 次调用工具时，返回的临时目录名不一样，接下来写的命令也就不一样。即使代码和模型一样，下一次喂给它的整段对话已经不同。至于复测那两次超时，我没有足够的记录把原因归到某一处。

这轮实跑没有拿原版 Splash 做同题对照。352.04 tok/s 是我这台机器在这批任务上实际跑到过的速度。要说换上这套程序就能快多少倍，或者下次打开终端还会不会有 350，凭这几轮还答不上来。

### 3. 第 27 行

我后来又把开发时那两份 42 行的脚本翻了出来。

前面只顾着看两份脚本哪里不一样，这次我想知道，为什么 Pi 自己测了两遍都通过，换了我的测试就挂了。

两份脚本的第 27 行一模一样。它们给模拟的计时记录都填了个 `"first_token_ms": 20.0`，意思是等到第一个词元用了 20 毫秒。

验收用的那份记录里，恰好没有这个字段。程序直接去取，抛了一个 `KeyError`。

要猜模型第二遍会写什么，我只要找到它上一次写过的那四十行。要找出这次改程序漏掉了什么，倒是得回头去看它两遍都没改的那一行。

## 参考资料

- [@leviathan] Yaniv Leviathan, Matan Kalman, Yossi Matias. [Fast Inference from Transformers via Speculative Decoding](https://proceedings.mlr.press/v202/leviathan23a.html). ICML 2023.
- [@chen] Charlie Chen et al. [Accelerating Large Language Model Decoding with Speculative Sampling](https://arxiv.org/abs/2302.01318). 2023.
- [@dflash] [DFlash: Block Diffusion for Flash Speculative Decoding](https://arxiv.org/abs/2602.06036). 2026.
- [@dflash2] Inco AI. [DFlash 2: Keep Drafting Parallel](https://inco.ai/blog/dflash2/). 2026.
- [@gec] Xin Sun et al. [Instantaneous Grammatical Error Correction with Shallow Aggressive Decoding](https://arxiv.org/abs/2106.04970). 2021.
- [@lookup] Apoorv Saxena. [Prompt Lookup Decoding](https://github.com/apoorvumang/prompt-lookup-decoding).
- [@splash] Splash 1.9.2. [草稿树和历史查找](https://github.com/incoai/splash/blob/1.9.2/docs/models.md#the-tree-of-proposals)、[选择验证行数](https://github.com/incoai/splash/blob/1.9.2/docs/internals.md#L779-L790)、[单条请求行数上限](https://github.com/incoai/splash/blob/1.9.2/runtime/metal/abi/ExecutionGeometry.h#L9-L10)。
