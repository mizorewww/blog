---
title: "在 M3 Max 上让 Qwen4 跑到 350 tok/s"
subtitle: "多算胜，少算不胜"
subtitle_source: "孙武《孙子兵法·始计篇》"
subtitle_url: "https://zh.wikisource.org/zh-hans/%E5%AD%AB%E5%AD%90%E5%85%B5%E6%B3%95#%E5%A7%8B%E8%A8%88%E7%AC%AC%E4%B8%80"
description: "面向本地编程智能体的全栈投机解码设计：从因果掩码与稀疏 MoE 算术强度建立总吞吐方程，用 AST/JSON 环境候选与 TypeScript 编译器实现零成本语义起草，推导 DFlash2 连续前缀奖励梯度与 RoPE 缓存原地旋转重定位，最后在 Apple Silicon Metal 上打通 32 行递归状态验证与 MoE 线程组内存优化，将 Qwen4-35B-A3B 单次代码重构从 215 提至 378 tok/s，三轮真实 Pi 任务合并达 352 tok/s。"
date: 2026-12-30
tag: "技术"
tags:
  - "llm"
  - "Qwen4"
  - "Apple Silicon"
  - "投机解码"
  - "agent"
---

在本地 Apple Silicon 上用大模型驱动编程智能体（Coding Agent）时，最直观的瓶颈是单请求解码吞吐。

以一台 128 GB 统一内存的 M3 Max MacBook Pro 为例，运行 4-bit 量化的混合专家模型 [`Qwen4-35B-A3B`](https://huggingface.co/mlx-community/Qwen4-35B-A3B-4bit)（总参数 35B，每词激活约 3B）。如果按传统自回归方式一次只生成一个 token，解码速度只有 **85 tok/s** 左右。

换用已经集成并行块扩散草稿（`DFlash2`）与前缀查找（`Prompt Lookup`）的原生推理引擎 [Splash 1.9.2](https://github.com/incoai/splash/tree/9b9c018a3c98277a1c245917b24a96858ec18f5a)，在终端智能体 [Pi](https://pi.dev/) 的一次 Python 函数抽取请求上，解码速度可以升到 **215～225 tok/s**，生成 793 个 token 需要 3.53 至 3.68 秒。

但拆开智能体的真实运行轨迹就会发现一个明显反差：**模型在动笔之前，它即将写出的大部分内容其实早就摆在软件环境里了。**

无论是替换旧代码时必须原样复述的 `oldText`、按工具协议转义的 JSON 字段、受编译器作用域约束的符号重命名，还是几千个 token 之前读过的函数签名，对于通用投机解码器来说却全是陌生序列：

- 文本查找卡在源码与 JSON 字符串之间的转义分词错位上，341 个旧代码 token 最多只能连上 18 个；
- 神经草稿模型受限于逐位置交叉熵目标与 2,048 长度的局部注意力窗口，看不见早期文件定义；
- 底层 Metal 验证内核每次最多只算 16 行，遇到几百个 token 的确定性长片段也只能切碎成十几轮串行跑大模型。

围绕同一套冻结的 `Qwen4-35B-A3B` 目标权重，我构建了面向编程智能体的投机解码系统 [EnvDraft](https://github.com/mizorewww/envdraft)。在不改动目标模型权重、贪心输出逐字一致的前提下，同一条 Python 重构请求的解码耗时从 3.68 秒降到 **2.10 秒**，吞吐提升至 **378.17 tok/s（1.76 倍）**；在三轮独立重启的多轮真实仓库维护任务上，净解码合并吞吐达到 **352.04 tok/s**。

```stats title="EnvDraft 在 M3 Max 上的实测解码表现" meta="Qwen4-35B-A3B 4-bit · 128 GB M3 Max" note="单次重构取 v1.0.0 公开构建正反两轮 ABBA 对跑（逐字节输出一致）；多轮实跑取裸 Pi 三轮连续重启（共 116 条回复、37,050 净解码 token）。"
## 单次 Python 重构回放（793 token）
解码吞吐 | +75.7% | 215.23 → 378.17 tok/s
单次耗时 | 2.10 s | 原版 Splash 3.68 s
大模型步数 | 68 步 | 原版 149 步（减少 54.4%）
## 多轮真实仓库维护（裸 Pi 三轮）
合并吞吐 | 352.04 tok/s | 三轮 363.52 / 342.99 / 349.19
单步平均推进 | 8.31 tok | 4,460 步共 105.25 秒
单题峰值吞吐 | +401.93 tok/s | 第一轮 single 任务
```

仔细核对底层计时日志，还会看到一个初看反直觉的现象：在配对记录了内部步级计时的那组回放里，大模型平均每跑一步的耗时反而从 **23.68 毫秒涨到了 31.25 毫秒**，整条回复却从 224.77 tok/s 提速到了 373.16 tok/s。

为什么单步算得更慢，总时间反而大幅缩短？全文沿着投机解码的总吞吐方程，分六个递进步骤把这套软硬件协同设计完整推演一遍：

1. **建立基准与总吞吐方程（第一节）**：从因果掩码推导无损并行验证，对比稠密线性层与稀疏 MoE 的硬件算术强度，导出决定投机解码速度的分子分母总方程。
2. **用软件工程环境与编译器做零成本起草（第二节）**：消除源码与工具 JSON 之间的分词错位，将内存驻留的 `TypeScript` 编译器变成作用域感知的语义起草器，并用借鉴 CPU 分支预测的锦标赛决策树完成逐轮路由。
3. **推导神经草稿的前缀对齐损失与全锚点训练（第三节）**：针对没有现成代码可抄的新逻辑，从期望推进长度推导出 $2^{8-i}-1$ 的位置梯度权重，构建四项复合损失并解决草稿变强后的起点分布偏移。
4. **用稀疏注意力选块与 RoPE 原地旋转突破窗口限制（第四节）**：解释为什么直接拼接早期高分历史块反而让命中量退步 $9.93\%$，并从旋转位置编码的正交群性质导出零重算的缓存键重定位公式。
5. **在 Metal 上打通 32 行验证、递归状态回滚与宽度决策边界（第五节）**：解决混合架构 Gated DeltaNet 的中间状态恢复与 Apple Silicon 32 KiB 线程组内存限制，由实测耗时导出 $56.6\%$ 的分块盈亏阈值，并协同优化 MoE 底层内核。
6. **端到端实验闭环、最快失败案例复盘与本机复现（第六节）**：拆解单步耗时与总步数的乘积账本，复盘“写到 389 tok/s 却三次测试未过”的真实轨迹，给出上游开源贡献与三行复现命令。

### 全局鸟瞰：CPU 环境起草、GPU 神经草稿与 Metal 动态验证的分工

在进入局部公式之前，先在一张图上看清 `EnvDraft` 各模块在 Apple Silicon 统一内存架构上的协作位置。

```sketch title="EnvDraft 全局架构：CPU 环境与编译器候选、GPU 神经草稿与 Metal 动态宽度验证闭环" note="橙色为 CPU 异步构建的结构化环境与语义候选；蓝色为 GPU 五层神经草稿模型与 RoPE 虚拟历史窗口；青色为冻结的 Qwen4-35B-A3B 目标验证器，所有候选均须通过目标模型逐步核验后方可提交。"
<svg viewBox="0 0 704 298">
  <rect class="panel" x="0" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="18" y="24">CPU · 环境与语义候选库</text>
  <g class="node orange"><rect x="18" y="40" width="188" height="44" rx="6"/><text class="mid b" x="112" y="55">AST 切片与工具协议转义</text><text class="mid small" x="112" y="73">预拼 JSON oldText / Shell 片段</text></g>
  <g class="node orange"><rect x="18" y="94" width="188" height="44" rx="6"/><text class="mid b" x="112" y="109">TypeScript 语言服务实验</text><text class="mid small" x="112" y="127">符号绑定解析与跨作用域重命名</text></g>
  <g class="node plain"><rect x="18" y="148" width="188" height="38" rx="6"/><text class="mid b" x="112" y="167">历史后缀与跨轮检索索引</text></g>
  <path class="edge" d="M112 186 V206" marker-end="url(#arrow)"/>
  <g class="node violet"><rect x="18" y="210" width="188" height="66" rx="6"/><text class="mid b" x="112" y="229">Fusion 锦标赛决策树路由</text><text class="mid small" x="112" y="248">匹配长度 · 跨源共识 · 近 8 步反馈</text><text class="mid small" x="112" y="264">与 GPU 预填充并行，零提示词膨胀</text></g>

  <rect class="panel" x="240" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="258" y="24">GPU · 神经起草与虚拟窗口</text>
  <g class="node violet"><rect x="258" y="40" width="188" height="52" rx="6"/><text class="mid b" x="352" y="57">16K 历史选块 + RoPE 重定位</text><tex class="mid small" x="352" y="78">\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n</tex></g>
  <path class="edge" d="M352 92 V110" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="258" y="114" width="188" height="62" rx="6"/><text class="mid b" x="352" y="132">DFlash2 v19 五层并行草稿</text><text class="mid small" x="352" y="150">Rank-64 微调 · 连续前缀奖励损失</text><text class="mid small" x="352" y="166">一次前向输出 7 位置 16×16 转移表</text></g>
  <path class="edge" d="M206 243 H254" marker-end="url(#arrow)"/>
  <path class="edge" d="M352 176 V206" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="258" y="210" width="188" height="66" rx="6"/><text class="mid b" x="352" y="229">动态验证宽度门控</text><text class="mid small" x="352" y="248">新写代码 → 8 行神经候选树</text><text class="mid small" x="352" y="264">64-tok 确认长匹配 → 16 / 32 行直验</text></g>

  <rect class="panel" x="480" y="0" width="224" height="298" rx="12"/>
  <text class="caps" x="498" y="24">METAL · 冻结目标模型验证</text>
  <g class="node teal"><rect x="498" y="40" width="188" height="72" rx="6"/><text class="mid b" x="592" y="58">Qwen4-35B-A3B (4-bit)</text><text class="mid small" x="592" y="77">Chain32 宽验证器（8 / 16 / 32 行）</text><text class="mid small" x="592" y="95">重专家优先 · 5.27 KiB 精简线程组</text></g>
  <path class="edge" d="M446 243 H466 V76 H494" marker-end="url(#arrow)"/>
  <path class="edge" d="M592 112 V134" marker-end="url(#arrow)"/>
  <g class="node plain"><rect x="498" y="138" width="188" height="58" rx="6"/><text class="mid b" x="592" y="156">精确状态提交与分歧回滚</text><tex class="mid small" x="592" y="178">S_r = (f_r \circ \cdots \circ f_1)(S_0)</tex></g>
  <path class="edge" d="M592 196 V218" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="498" y="222" width="188" height="42" rx="21"/><text class="mid b" x="592" y="243">无损输出 L = 1 + A 个 token</text></g>
  <path class="edge dash" d="M592 264 V286 H232 V66 H254" marker-end="url(#arrow)"/>
</svg>
<svg viewBox="0 0 340 554">
  <rect class="panel" x="0" y="0" width="340" height="170" rx="12"/>
  <text class="caps" x="16" y="24">1 · CPU 环境与语义起草（第二节）</text>
  <g class="node orange"><rect x="16" y="38" width="148" height="46" rx="6"/><text class="mid b" x="90" y="54">AST / JSON 转义</text><text class="mid small" x="90" y="72">oldText 候选块</text></g>
  <g class="node orange"><rect x="176" y="38" width="148" height="46" rx="6"/><text class="mid b" x="250" y="54">TS 起草实验</text><text class="mid small" x="250" y="72">作用域符号重命名</text></g>
  <path class="edge" d="M90 84 V102 H170 V108" marker-end="url(#arrow)"/>
  <path class="edge" d="M250 84 V102 H170" />
  <g class="node violet"><rect x="16" y="112" width="308" height="42" rx="6"/><text class="mid b" x="170" y="127">Fusion 锦标赛决策树路由</text><text class="mid small" x="170" y="144">与 GPU 并行构建，不占模型输入长度</text></g>

  <rect class="panel" x="0" y="184" width="340" height="176" rx="12"/>
  <text class="caps" x="16" y="208">2 · GPU 神经起草与宽度门控（第三、四节）</text>
  <g class="node violet"><rect x="16" y="222" width="308" height="42" rx="6"/><text class="mid b" x="170" y="237">16K 历史选块 + RoPE 原地旋转重定位</text><tex class="mid small" x="170" y="254">\tilde{k}_{n'} = R_{(n'-n)\omega}\tilde{k}_n</tex></g>
  <path class="edge" d="M170 264 V276" marker-end="url(#arrow)"/>
  <g class="node blue"><rect x="16" y="280" width="148" height="62" rx="6"/><text class="mid b" x="90" y="300">DFlash2 v19</text><text class="mid small" x="90" y="318">前缀奖励微调</text><text class="mid small" x="90" y="333">8 行神经候选树</text></g>
  <g class="node plain"><rect x="176" y="280" width="148" height="62" rx="6"/><text class="mid b" x="250" y="300">动态宽度门控</text><text class="mid small" x="250" y="318">64-tok 确认长匹配</text><text class="mid small" x="250" y="333">直验 16 / 32 行</text></g>

  <rect class="panel" x="0" y="374" width="340" height="180" rx="12"/>
  <text class="caps" x="16" y="398">3 · METAL 冻结目标模型验证（第五节）</text>
  <g class="node teal"><rect x="16" y="412" width="308" height="48" rx="6"/><text class="mid b" x="170" y="429">Qwen4-35B-A3B · Chain32 验证器</text><text class="mid small" x="170" y="447">GdnTape 递归状态回滚 · 5.27 KiB 精简 MoE 暂存</text></g>
  <path class="edge" d="M170 460 V476" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="16" y="480" width="308" height="36" rx="18"/><text class="mid b" x="170" y="498">无损提交 L = 1 + A 个 token，回写状态与归档</text></g>
  <text class="mid small mute" x="170" y="536">目标权重与输出分布全程保持不变</text>
</svg>
```

---

## 一、基准与总方程：自回归模型凭什么并行吐词，速度上限卡在哪？

要把投机解码的每一项工程改动放到同一把尺子下衡量，先要从 Transformer 的前向矩阵运算出发，把**无损并行验证机制**、**稀疏 MoE 的硬件算术强度**以及**总吞吐方程**一次性铺设清楚。

### 1.1 从因果掩码到无损并行验证

在之前[推导矩阵优化器 Muon 的文章](/posts/from-transformer-matrices-to-muon/)里，我们展开过自回归语言模型在训练与推理两个阶段的矩阵形状差异。

给定长度为 $T$ 的词元序列 $x_{1:T}$，模型把整段文本的联合概率精确拆解为条件概率的连乘积：

$$
P_\theta(x_{1:T}) = \prod_{t=1}^{T} P_\theta(x_t \mid x_{<t})
$$

训练阶段之所以不需要写 `for` 循环逐词生成，是因为整段标准答案已知。输入经过 $L$ 层变换得到末端隐藏状态矩阵 $H \in \mathbb{R}^{T \times D}$，右乘词表分类头的转置：

$$
\underbrace{Z}_{T \times V} = \underbrace{H}_{T \times D} \underbrace{W_{\mathrm{head}}^\top}_{D \times V}
$$

矩阵 $Z$ 的第 $r$ 行包含词表全部 $V$ 个候选词的打分，预测的是紧接在第 $r$ 个输入词元后面的位置。之所以把后续词元一并送进网络也不会发生“偷看未来答案”，全靠加在注意力内积上的下三角因果掩码 $M_{\mathrm{causal}}$：

$$
\operatorname{Attention}(Q, K, V_{\mathrm{val}}) = \operatorname{softmax}\!\left(\frac{Q K^\top}{\sqrt{d_k}} + M_{\mathrm{causal}}\right) V_{\mathrm{val}}, \qquad M_{\mathrm{causal}} = \begin{bmatrix} 0 & -\infty & -\infty & -\infty \\ 0 & 0 & -\infty & -\infty \\ 0 & 0 & 0 & -\infty \\ 0 & 0 & 0 & 0 \end{bmatrix}
$$

所有未来位置对应的 $-\infty$ 经 Softmax 后权重严格为零。换句话说，**Transformer 的一次多行前向传播，本质上是在同时批改多道不同前缀长度的下一词填空题**。

推理阶段之所以退化成逐词串行，只是因为手里只有前缀末尾刚刚确定的锚点词 $x_t$，填不满后面的输入行。

现在换一个思路：先找一个计算成本很低的起草器 $q$，顺着前文一口气猜出未来三个候选词 $a, b, c$。把已知锚点 $x_t$ 与这三个猜测拼成四行输入 $[x_t, a, b, c]^\top$，一次性喂给目标大模型 $p$。假设贪心解码下，目标模型在四行输出里选出的最高分词依次是 $a, b, d, e$：

```sketch title="一次前向同时核验四个前缀：因果掩码保证纠错位置与逐词解码严格等价" note="蓝色为每行在因果掩码下能看见的输入前缀；青色为猜中保留的词；砖红色为首个分歧处的目标模型纠错词；最后一行因读过错误草稿 c 而作废。"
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
  <text class="b" x="504" y="62">与草稿吻合，接受 a</text>

  <tex class="mid" x="48" y="106">a</tex>
  <g class="node blue"><rect x="112" y="90" width="66" height="32" rx="5"/><tex class="mid" x="145" y="106">x_t</tex></g>
  <g class="node blue"><rect x="184" y="90" width="66" height="32" rx="5"/><tex class="mid" x="217" y="106">a</tex></g>
  <g class="node"><rect x="256" y="90" width="66" height="32" rx="5"/></g>
  <g class="node"><rect x="328" y="90" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 106 H438" marker-end="url(#arrow)"/>
  <g class="node teal"><rect x="442" y="90" width="40" height="32" rx="5"/><tex class="mid" x="462" y="106">b</tex></g>
  <text class="b" x="504" y="106">与草稿吻合，接受 b</text>

  <tex class="mid" x="48" y="150">b</tex>
  <g class="node blue"><rect x="112" y="134" width="66" height="32" rx="5"/><tex class="mid" x="145" y="150">x_t</tex></g>
  <g class="node blue"><rect x="184" y="134" width="66" height="32" rx="5"/><tex class="mid" x="217" y="150">a</tex></g>
  <g class="node blue"><rect x="256" y="134" width="66" height="32" rx="5"/><tex class="mid" x="289" y="150">b</tex></g>
  <g class="node"><rect x="328" y="134" width="66" height="32" rx="5"/></g>
  <path class="edge" d="M402 150 H438" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="442" y="134" width="40" height="32" rx="5"/><tex class="mid" x="462" y="150">d</tex></g>
  <text class="b accent" x="504" y="150">拒绝 c，纠错改取 d</text>

  <tex class="mid" x="48" y="194">c</tex>
  <g class="node plain"><rect x="112" y="178" width="66" height="32" rx="5"/><tex class="mid" x="145" y="194">x_t</tex></g>
  <g class="node plain"><rect x="184" y="178" width="66" height="32" rx="5"/><tex class="mid" x="217" y="194">a</tex></g>
  <g class="node plain"><rect x="256" y="178" width="66" height="32" rx="5"/><tex class="mid" x="289" y="194">b</tex></g>
  <g class="node plain"><rect x="328" y="178" width="66" height="32" rx="5"/><tex class="mid" x="361" y="194">c</tex></g>
  <path class="edge dash" d="M402 194 H438" marker-end="url(#arrow)"/>
  <g class="node"><rect x="442" y="178" width="40" height="32" rx="5"/><tex class="mid" x="462" y="194">e</tex></g>
  <text class="small mute" x="504" y="194">读过错误词 c，丢弃</text>

  <text class="mid small" x="352" y="232">第三行尚未看见 c，所见前缀与逐词生成至此时分毫不差；单次前向无损写出 a, b, d 共 3 个词。</text>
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
  <g class="node teal"><rect x="213" y="86" width="30" height="30" rx="4"/><tex class="mid" x="228" y="101">b</tex></g>
  <text class="small b" x="254" y="101">接受 b</text>

  <tex class="mid" x="30" y="144">b</tex>
  <g class="node blue"><rect x="60" y="128" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="143">x_t</tex></g>
  <g class="node blue"><rect x="95" y="128" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="143">a</tex></g>
  <g class="node blue"><rect x="130" y="128" width="31" height="30" rx="4"/><tex class="mid" x="145.5" y="143">b</tex></g>
  <g class="node"><rect x="165" y="128" width="31" height="30" rx="4"/></g>
  <path class="edge" d="M198 143 H209" marker-end="url(#arrow)"/>
  <g class="node clay"><rect x="213" y="128" width="30" height="30" rx="4"/><tex class="mid" x="228" y="143">d</tex></g>
  <text class="small b accent" x="254" y="143">纠错改取 d</text>

  <tex class="mid" x="30" y="186">c</tex>
  <g class="node plain"><rect x="60" y="170" width="31" height="30" rx="4"/><tex class="mid" x="75.5" y="185">x_t</tex></g>
  <g class="node plain"><rect x="95" y="170" width="31" height="30" rx="4"/><tex class="mid" x="110.5" y="185">a</tex></g>
  <g class="node plain"><rect x="130" y="170" width="31" height="30" rx="4"/><tex class="mid" x="145.5" y="185">b</tex></g>
  <g class="node plain"><rect x="165" y="170" width="31" height="30" rx="4"/><tex class="mid" x="180.5" y="185">c</tex></g>
  <path class="edge dash" d="M198 185 H209" marker-end="url(#arrow)"/>
  <g class="node"><rect x="213" y="170" width="30" height="30" rx="4"/><tex class="mid" x="228" y="185">e</tex></g>
  <text class="small mute" x="254" y="185">丢弃 e</text>

  <text class="mid small" x="170" y="226">第 3 行未见 c，输出 d 与逐词解码严格一致</text>
</svg>
```

看第三行（输入为 $b$ 的那一行）：在因果掩码保护下，这一行只能看见已被确认无误的前缀 $(x_t, a, b)$，完全没见过错误的猜测 $c$。它选出的 $d$，与按部就班逐词解码到第三步时选出的词一模一样。

至于第四行算出的 $e$，因为它的注意力已经读过了错误的 $c$，不能留用，直接丢弃即可；倘若前三个猜测全部命中，第四行还能再白送一个目标模型自己生成的第 4 词。

这就是投机解码（Speculative Decoding）[@leviathan][@chen]最核心的性质：**不管草稿由神经网络、正则替换还是外部编译器给出，只要目标验证器逐位把关，最终输出的概率分布就与目标模型单独生成严格一致。** 随机采样时按接受率 $\min\!\bigl(1, p(x)/q(x)\bigr)$ 判定，并在拒绝处从残差分布 $(p - q)_+$ 重采样；本文全部实验统一采用确定性的贪心解码。

### 1.2 稠密层与稀疏 MoE 的算术强度推导：多算几行为什么反而省时间？

既然一次送入 $m = k + 1$ 行会让目标模型的浮点乘加次数扩大 $m$ 倍，为什么单次前向的耗时不会跟着扩大 $m$ 倍？

先算一块形状为 $D_{\mathrm{out}} \times D_{\mathrm{in}}$ 的 **4-bit 稠密线性层** $Y = X W^\top$。忽略激活张量与分组量化缩放系数，从统一内存读取整块权重的数据量固定为 $B_W = \frac{1}{2} D_{\mathrm{in}} D_{\mathrm{out}}$ 字节，而 $m$ 行输入的浮点运算量为 $F = 2 m D_{\mathrm{in}} D_{\mathrm{out}}$ FLOPs。两者的比值即算术强度（Arithmetic Intensity）：

$$
I_{\mathrm{dense}}(m) = \frac{F}{B_W} \approx \frac{2 m D_{\mathrm{in}} D_{\mathrm{out}}}{\frac{1}{2} D_{\mathrm{in}} D_{\mathrm{out}}} = 4m \;\mathrm{FLOP/Byte}
$$

当 $m = 1$ 时（普通逐词解码的矩阵乘向量 GEMV），每从内存搬进 1 字节权重只做 4 次浮点运算，GPU 计算单元大部分时间都在空等内存带宽。把输入扩到 $m = 8$ 或 $32$ 行（矩阵乘矩阵 GEMM），权重只读一次就给 $m$ 行共用，算术强度线性放大到 $32$ 或 $128\;\mathrm{FLOP/Byte}$。

但 `Qwen4-35B-A3B` 不是纯稠密模型，而是 **40 层稀疏混合专家（MoE）架构**：每层包含 1 个所有词必经的共享专家，以及 256 个路由专家，每个词元从中激活 $K = 8$ 个（隐藏维 $D = 2048$，专家中间维 $D_{\mathrm{moe}} = 512$，含门控、上投影与下投影三块矩阵）。

在 MoE 层里，$m$ 个候选词未必选到同一批专家。设这 $m$ 行一共激活了 $U(m)$ 个**不重复**的路由专家（满足 $K \le U(m) \le \min(256, mK)$），则每层实际需要从内存读取 $(U(m) + 1)$ 个专家的权重，而总计算量对应 $m(K + 1)$ 次专家前向。由此推导出 **MoE 投机验证的有效算术强度**：

$$
I_{\mathrm{MoE}}(m) = \frac{2 m (K + 1) \cdot 3 D D_{\mathrm{moe}}}{\frac{1}{2}\bigl(U(m) + 1\bigr) \cdot 3 D D_{\mathrm{moe}}} = \frac{4 m (K + 1)}{U(m) + 1} \;\mathrm{FLOP/Byte}
$$

仔细看这个公式的上下界：
- 如果 $m$ 个候选词路由完全重合（$U(m) = K$），则 $I_{\mathrm{MoE}}(m) = 4m$，退化回稠密层的理想线性收益；
- 如果 $m$ 个候选词选到的专家彼此完全错开（$U(m) = mK$），分母同步膨胀，权重复用收益就会大幅衰减。

```sketch title="稠密层整块复用权重与稀疏 MoE 分散激活专家的访存差异" note="紫色代表从统一内存读入的权重块。稠密层中 4 行输入 100% 共用同一块权重；MoE 层中不同候选词可能路由至不同专家，有效算术强度取决于去重后的激活专家数 U(m)。"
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

在 M3 Max 上真实采样 8,720 次 8 行验证的逐层专家分派（共 246,161 个路由专家计算块）后，我们量出了 $U(8)$ 的真实分布：8 行输入理论上最多可激活 $8 \times 8 = 64$ 个路由槽位，实测平均每层激活 **$U(8) = 28.23$ 个不同路由专家**。代入上式，MoE 层的有效算术强度从单行解码的 $4\;\mathrm{FLOP/Byte}$ 提升到了 $4 \times 8 \times 9 / 29.23 \approx 9.85\;\mathrm{FLOP/Byte}$（提升约 $2.46$ 倍），而当扩展到 32 行长代码段时，平均去重专家数仅约 $53.35$～$72.33$ 个，有效算术强度进一步升至 $15.7$～$21.1\;\mathrm{FLOP/Byte}$。

```echarts title="8 行并行验证时，半数路由专家只服务 1 行，但多行块贡献了过半计算量" note="M3 Max 实测 8,720 次逐层分派（覆盖 Go、中文与真实 Pi 请求，共 246,161 个路由专家计算块；另有 1 个共享专家固定服务全部 8 行）。Splash 对 1–2 行走列向量 GEMV，3 行及以上走分块矩阵乘 GEMM。" height="300"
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

这张分布图同时揭示了两个关键事实：
1. **批处理验证在 MoE 上依然显著划算**：在 M3 Max 上，单行解码一步约需 $11.8\;\mathrm{ms}$，而一次验证 8 行约需 $19.5\;\mathrm{ms}$，16 行约 $24.9\;\mathrm{ms}$，32 行也只需约 $39.1\;\mathrm{ms}$（仅为单行 32 次串行耗时的十分之一）。
2. **专家计算块呈现明显的长尾偏斜**：`1–2` 行的轻量 GEMV 块占了块总数的 $70.6\%$，而 `3–8` 行的重负载 GEMM 块（图中砖红色）连同共享专家承担了主要矩阵乘工作。这一特征正是第五节调整 Metal 专家提交顺序的依据。

### 1.3 投机解码总吞吐方程与四条优化路径

现在把“每步能走多远”和“每步花多少时间”合成为统一的数学目标。

设草稿一次提出 $k$ 个候选（连同锚点共送入 $m = k + 1$ 行），记事件 $E_i$ 表示沿正确前缀走到第 $i$ 个候选位置时，草稿与目标模型选择一致，其条件命中率记为 $p_i = P(E_i \mid E_1, \dots, E_{i-1})$。根据条件概率乘法法则，开头至少连续命中 $j$ 个词的概率为：

$$
P(A \ge j) = \prod_{i=1}^{j} p_i
$$

利用非负整数随机变量的尾和恒等式 $A = \sum_{j=1}^k \mathbf{1}[A \ge j]$，两边取期望并加上目标模型必给的 1 个纠错（或奖励）词，得到单步推进长度 $L = 1 + A$ 的精确期望：

$$
\mathbb{E}[L] = 1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i
$$

若将候选组织为一棵包含 $m-1$ 个节点的验证树 $\mathcal{T}$（每个节点靠因果注意力掩码只看自己的祖先路径），每个节点 $v \in \mathcal{T}$ 在从根到它的整条祖先链全部吻合时多贡献 1 个词，上式自然推广为 $\mathbb{E}[L] = 1 + \sum_{v \in \mathcal{T}} \prod_{u \preceq v} p_u$。而在单链且各位置条件命中率近似恒为 $\alpha$ 时，分子化简为等比级数 $\frac{1 - \alpha^{k+1}}{1 - \alpha}$。

将起草耗时 $T_d$、目标模型验证 $m$ 行的耗时 $T_v(m)$ 与同步调度开销 $T_o$ 放入分母，经过 $N$ 步解码后的长期吞吐 $\mathrm{TPS} = \frac{\sum_{n=1}^N L_n}{\sum_{n=1}^N T_n} = \frac{\overline{L}}{\overline{T}}$ 就收敛到本文的**总控制方程**：

$$
\boxed{\mathrm{TPS} = \frac{1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i}{T_d(k) + T_v(m) + T_o}}
$$

接下来四节的所有工作，都严格对应这个分式里的一项：

- **第二节（CPU 环境与编译器起草）**：在代码编辑与工具调用的确定性区段，把起草耗时 $T_d$ 从关键路径上抹零，同时把连续几十到几百个位置的 $p_i$ 推向 $1$；
- **第三节（`DFlash2` 前缀奖励微调）**：在必须从零编写新代码的区段，直接对分子连乘积 $\sum_{j=1}^7 \prod_{i=1}^j p_i$ 求导训练五层草稿网络；
- **第四节（稀疏注意力选块与 RoPE 重定位）**：把 16K 上下文里的早期代码旋转搬回 2,047 槽位的草稿窗口，抬高多轮长对话下的 $p_i$；
- **第五节（Metal 32 行验证器与底层内核协同）**：把单次物理验证上限 $m$ 从 16 扩到 32 行，由硬件成本推导 $16/32$ 行的切换边界，并压缩 $T_v(m)$。

下面的交互组件展示了单行自回归、原版 `Splash` 与 `EnvDraft` 在同一条 793-token 重构请求上的实时解码过程，下方滑块可直接调节 $\alpha$ 与验证行数 $m$ 观察总方程的吞吐变化：

```widget src="../widgets/envdraft/verify.js" title="交互演示：三条解码路径在 793-token 重构请求上的实时竞速与总吞吐方程" note="动画按平均速度播放。Splash 和 EnvDraft 的速度取自 v1.0.0 正反两轮回放，步数取自带计时探针的回放。单行解码按 Terminal-Bench 实测的 84.91 tok/s 估算。下方曲线代入 M3 Max 在 8、16、32 行下的实测单步耗时。"
../images/envdraft/w-verify.png | 静态图：单行自回归（85 tok/s）、原版 Splash（215 tok/s，149 步）与 EnvDraft（378 tok/s，68 步）在 2.10 秒时刻的完成度对比，以及 8/16/32 行验证吞吐随命中率变化的曲线
../images/envdraft/w-verify-n.png | 手机版静态截图
```

---

## 二、优势一：把软件环境与编译器变成零成本起草器

看清了总吞吐方程，最高效的突破口立刻浮出水面：与其让一个几亿参数的神经网络每步重新去猜“刚刚读过的代码长什么样”，不如直接从智能体所处的软件工程环境里提取确定性草稿。

### 2.1 改 6 行代码为什么写了 793 个 token，原版查找又为什么断在第 18 个？

回到开篇那条 `rollout.py` 重构请求。原来的 `run()` 函数既负责搭建临时测试目录，又负责启动子进程；任务要求把环境准备工作抽成一个独立的 `fixture()` 函数供两处复用。

源文件修改前 29 行，修改后 35 行，净增的 6 行里还有 2 行是空行。为什么大模型为了改这 6 行代码，足足解码了 **793 个 token**？

原因在于现代编程智能体的工具协议。Pi 的 `edit` 工具要求模型在一个 JSON 参数对象里同时写出修改前的完整代码块 `oldText`（用于在原文件中精确锚定位置）和修改后的完整代码块 `newText`。按 `Qwen4` 的实际分词边界拆解这 793 个 token：

- `oldText` 占了 **341 个 token**（把刚才 `read` 工具读进上下文的那 29 行原封不动抄一遍）；
- `newText` 占了 **397 个 token**（其中那 29 行旧代码经过拆分保留，又抄了第二遍）；
- 工具名、文件路径与 JSON 结构括号占了剩余 **55 个 token**。

这类重复在智能体轨迹里非常普遍。早在 2021 年语法纠错的激进浅层解码[@gec]与后来的 Prompt Lookup Decoding[@lookup]中，研究者就利用过这一性质：取当前已生成末尾的 $n$ 个 token $x_{t-n+1:t}$，去前文里搜索相同后缀 $x_{j-n+1:j}$，直接把紧随其后的历史片段 $x_{j+1:j+k}$ 拿来当草稿。原版 Splash 已经内置了这套后缀查找器。

既然 29 行原函数刚刚由 `read` 工具完整放进了 3,827 个输入 token 里，原版 Splash 理应一口气把 `oldText` 的 341 个 token 全抄出来。但实测拿 `oldText` 的 token 序列去输入里匹配，**最长连续命中只有 18 个 token**。

问题出在**工具协议的 JSON 字符串转义改变了 BPE 分词边界**：

```python
# read 工具读入上下文的原始文件内容：真实换行符与裸双引号
def run():
    return "test"
```

```json
// edit 工具调用参数里的 JSON 字符串：转义为 \n 与 \"
"def run():\n    return \"test\""
```

在字符层面只多出几个反斜杠，但在 BPE 分词器眼里，真实的换行缩进与字面的 `\n    `、裸引号 `"test"` 与转义引号 `\"test\"` 会被切分成两串完全不同的 token ID。原版查找器在整数 token ID 空间里做精确匹配，一撞上引号或换行就立刻断链。

看破这一点后，修复非常直接。在请求刚到达本地网关、GPU 正在做预填充（Prefill）的空档，CPU 并行把上下文中最近读过的文件按函数与类边界（AST 节点）切开，按文件名、提示词里出现的标识符与近期报错排序，取出最可能被编辑的前两段，**提前完成 JSON 转义并分词**，拼成工具参数放进独立于模型输入的候选索引库（Candidate Bank）。

```sketch title="改 6 行代码写出 793 个 token：消除 JSON 转义分词错位使连续匹配从 18 升至 341" note="上半部分按 Qwen4 真实输出比例绘制 793 个 token 的组成；下半部分对比同一段 oldText 在原始文件 token 流与 CPU 预转义候选库中的最长连续匹配实测值。"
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
  <text class="mono small mute" x="24" y="150">文件原文: def run():  ↵      return "test"   ≠   工具参数: def run():\n    return \"test\"</text>
  <rect x="24" y="162" width="656" height="14" rx="3" fill="var(--line)"/>
  <rect x="24" y="162" width="34.6" height="14" rx="3" fill="var(--clay)"/>

  <text class="small b ink" x="24" y="198">EnvDraft：CPU 按 AST 切片并预做 JSON 转义与分词（不占提示词长度）</text>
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
  <text class="mono small mute" x="18" y="160">↵ 与 "test" ≠ \n 与 \"test\"</text>
  <rect x="18" y="172" width="304" height="13" rx="3" fill="var(--line)"/>
  <rect x="18" y="172" width="16.1" height="13" rx="3" fill="var(--clay)"/>

  <text class="small b ink" x="18" y="212">CPU 预转义 AST 切片</text>
  <text class="end mono b" x="322" y="212" fill="var(--teal-ink)">341 / 341</text>
  <text class="small mute" x="18" y="232">连同工具头尾共 384 tok 一次对齐</text>
  <rect x="18" y="246" width="304" height="13" rx="3" fill="var(--teal)"/>
</svg>
```

在 `rollout.py` 这一轮中，CPU 预先备好的那条候选全长 **384 个 token**（前 37 个写工具头与路径，中间 341 个填满整段 `oldText`，最后 6 个恰好停在 `", "newText": "`），从头到尾分毫不差地命中了大模型的实际输出。

为了衡量这种结构化复用在整个智能体工作流中的覆盖面，我对 6 道评分任务共 **110 条去重后的真实 Pi 回复（52,734 个输出 token）** 做了离线逐位扫描，统计至少能连续猜对 8 个 token 的位置占比：

```data title="110 条真实 Pi 回复（52,734 token）按动作类型的无损复制覆盖率" bars="原生查找,环境候选池" mark="Edit 文件编辑" note="统计口径：在每个真实输出锚点仅利用此前可见的消息生成候选，要求自锚点起至少连续命中 8 个正确 token。Edit 回合提升最为显著。"
智能体回合类型 | 回复数 | 计分 token | 原生查找 | 环境候选池
Bash heredoc 脚本 | 28 | 15426 | 55.5% | 55.6%
Edit 文件编辑 | 4 | 2764 | 42.8% | 72.1%
Write 整文件写入 | 11 | 8138 | 33.6% | 33.8%
Bash 运行与调试 | 48 | 23120 | 14.7% | 14.9%
Bash 其他 | 3 | 166 | 7.8% | 18.7%
Read 读文件调用 | 11 | 1832 | 9.3% | 13.4%
纯文本回复 | 5 | 1288 | 8.3% | 8.3%
```

在 `Bash heredoc` 回合（例如连续改写测试脚本），上下文中已经存有上一条同格式的命令，原生查找就能覆盖 $55.5\%$ 的输出；而在 `Edit` 文件编辑回合，补齐转义与补丁视图的环境候选池把连续可复制比例从 **$42.8\%$ 推高到了 $72.1\%$**。

### 2.2 把编译器变成语义起草器：TypeScript 语言服务 vs 盲目文本替换

既然文件切片和字符串转义都能充当起草器，再往前推一步：**当代码确实发生了非原样拷贝的修改（比如重命名一个方法并同步迁移调用方），谁比小神经网络更懂哪些位置该改、哪些位置绝不能改？**

答案是编程语言自己的编译器前端。

考虑一个典型的跨文件重构：用户将 `Writer.put` 重命名为 `saveRecord`，模型已经读过声明文件与调用方文件，接下来要输出更新后的调用方代码。如果只在 CPU 上做整词正则替换（把所有独立单词 `put` 换成 `saveRecord`），立刻会撞上四类作用域陷阱：

- **同名异构接收者（`mixed`）**：代码里同时调用了 `writer.put(x)` 和无关类 `alarm.put(x)`，整词替换会把后者误改成 `alarm.saveRecord(x)`；
- **局部变量遮蔽（`shadow`）**：某个内部函数定义了同名形参 `put`，遮蔽了外层方法；
- **导入别名与并列方法（`alias`）**：模块通过别名接收器调用；
- **日志字符串字面量（`literal`）**：如 `console.log("put failed")`，里面的 `"put"` 不是语法标识符。

我把替换结果和预期文件逐个 token 对齐。遇到这四类冲突，整词替换开头只对了 31 到 54 个 token。

在这组重命名实验里，我给 `EnvDraft` 在后台常驻了一个基于内存文件系统的 **TypeScript 5.8.3 语言服务进程**（[`router/rename.cjs`](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/router/rename.cjs)，不扫描宿主机磁盘，仅根据当前会话已观测到的 `read` 与声明修改记录即时构建虚拟 AST）。在 GPU 处理预填充的同时，语言服务完成符号引用解析，精准只改写绑定到 `Writer.put` 声明节点的语法位置：

```sketch title="整词文本替换与 TypeScript 编译器语义起草在同名符号与字面量上的分歧" note="与预期文件对齐，四个冲突样例的连续匹配长度从 31–54 提高到 143–162 个 token。无冲突的第五个样例，两种方法都匹配了 84 个。"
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

在涵盖上述五类重构模式加一道简答对照（`brief`，用户只问类名、不需要输出代码）的 60 次 M3 Max 实机受控对跑中（固定 8 行验证宽度，每组各生成完全相同的 1,404 个净解码 token），热驻留 TypeScript 服务的候选就绪中位耗时仅 **4.09 毫秒**，全部赶在首个解码步前就绪（等待与缺失计数均为 0）：

```echarts title="TypeScript 跨作用域重命名受控实测：编译器语义起草突破 401 tok/s" note="M3 Max 实测 60 次冷缓存请求（5 种五臂轮换正反两轮，每臂净解码 1,404 token，输出 token ID 摘要跨臂完全一致）。固定 8 行验证以单独剥离候选源的贡献。" height="260"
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
    "data": ["原生前缀查找", "整词文本替换", "冻结自动路由", "纯神经 v19", "TS 编译器起草"]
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

更有意思的是第一行与第四行的对比：在重命名场景下，原版的前缀查找（`358.26 tok/s`）甚至比关掉查找只跑神经草稿（`392.79 tok/s`）**慢了近 9%**——因为它不断把未经改名的旧方法名塞进验证树占掉宝贵槽位，逼着目标模型反复拒绝；而换成具备作用域语义的 TypeScript 编译器候选后，解码吞吐顺势升至 **401.24 tok/s**，较原生查找提速 $12.0\%$。

### 2.3 借鉴 CPU 分支预测器的锦标赛路由器（`Fusion`）

现在，除了 GPU 上的神经草稿和原版历史查找，CPU 候选库还能同时提供 AST 补丁、JSON 转义片段、TypeScript 编译器改写、Python 语法树、Shell 脚本与跨轮检索等 8 类外部来源。哪怕编译器算出了完全正确的新文件，大模型也可能决定先写两句解释文字，或者改发一条 `sed` 命令。

每一轮验证前，到底该把有限的验证行预算分给谁？

这个问题与现代超标量 CPU 微架构里的**锦标赛分支预测器（McFarling Tournament Predictor / TAGE）**同构：确定性部件负责生成精确候选，而一个轻量的在线学习器根据近期命中反馈动态分配预测权。这也契合 Rich Sutton 在 *The Bitter Lesson* 中的分工原则——不靠手工堆砌 `if is_editing_file()` 的死规则，而是让机器学习模型从真实轨迹的净收益里学出调度策略。

`EnvDraft` 的 `Fusion` 路由器采用两级架构：
1. **异步解耦建库**：网关收到请求后立即放行 GPU 开始预填充；CPU 并行提取最多 96 段、总计不超过 12,288 个 token ID 的候选集写入本地单槽缓冲。在未触发切换的常规请求上，这套 CPU 旁路的额外开销中位数只有 **1.26 毫秒（占请求墙钟的 0.16%）**。
2. **轮级反馈决策树**：在每个验证周期，C++ 原生端用当前末尾三元组检索候选库，提取 28 维状态特征（包括向后匹配长度、向前可续写长度、多个来源对前 7 个词的共识票数，以及各来源在最近 `1、2、4、8` 步内的真实接受率反馈），交由从 5,358 个真实训练轮次拟合导出的零依赖 C++ 回归树（`Fusion.inc`）预测相对原生路径的净匹配增量。

只要预测净增量超过阈值，外部长候选就会接管当前验证步；当两种来源在前 7 个位置给出的猜测完全一致、回归树无法区分高低时，再按工具协议匹配深度挑出能继续往后延伸更长的那一条。在开篇那条 68 步完成的重构回放中，有 **28 步**正是切到了这套外部环境候选上。

---

## 三、优势二：当没有现成代码可抄时，神经草稿应该学什么？

当模型写完 `oldText`、跨过 `", "newText": "`，开始构思新函数的名字、文档字符串或全新的控制流时，环境里不再有现成文本可抄。系统切回 GPU 上的五层神经草稿模型 `DFlash2`。这一节回答：在不扩大草稿模型体积的前提下，怎样改写它的训练目标与数据分布，让它一次猜中更长的连续前缀？

### 3.1 `DFlash2` 的单步并行起草与 $16 \times 16$ 双词条件打分

早期投机解码用一个小自回归模型充当起草器，想凑齐 7 个候选词，小模型自己就得串行跑 7 次前向传播，$T_d$ 很快吃掉验证省下的时间。

`DFlash`[@dflash] 复用了一份现成资产：目标大模型刚刚算完上文，它的中间层隐藏状态已经编码了丰富的语义。把目标模型的隐藏状态连同当前锚点词和 7 个掩码槽位一起喂进轻量的 5 层草稿网络，**只需 1 次前向传播就能同时算出 7 个未来位置的预测分布**。

但一次并行输出 7 个位置会带来一个明显的耦合缺陷：如果第 1 个位置在 `return` 和 `raise` 之间摇摆，第 2 个位置在同时计算时还不知道第 1 个位置最终选了谁，独立取最高分词很容易拼出 `return ValueError` 这样的语法错配。

`DFlash2`[@dflash2] 用一张低秩双线性转移表解决了并行位置间的条件依赖。对第 $i$ 个位置，先按一元打分 $U_i(\cdot)$ 筛出前 16 名候选词；若前一个位置选定了词 $a$，当前候选词 $b$ 的条件得分定义为：

$$
S_i(a, b) = U_i(b) + \bigl\langle A_a \odot g(h_i),\; B_b \bigr\rangle
$$

其中 $A_a, B_b$ 是词表低维嵌入，$g(h_i)$ 是由当前位置草稿隐状态 $h_i$ 生成的上下文门控向量，$\odot$ 为逐元素乘积。相邻位置各取 16 个候选，就在一次前向中并行算出了每一步的 $16 \times 16$ 搭配得分表；生成候选树时从第 1 个位置往后顺藤摸瓜查行即可（如选了 `return` 就偏向 `result`，选了 `raise` 就转向 `ValueError`）。

### 3.2 从连续命中期望推导前缀奖励与 $2^{8-i} - 1$ 梯度分布

既然 `DFlash2` 的结构已经很精巧，原版权重的训练目标还有什么破绽？

对比下面两份长度为 7 的草稿：逐位对照标准答案，它们都是 **7 个位置猜对了 6 个**，单位置准确率同为 $85.7\%$。

```sketch title="逐位准确率同为 6/7 的两份草稿，实际推进长度相差 3.5 倍" note="青色为沿正确前缀连续命中并保留的词；砖红色为首个分歧点（由目标模型输出正确词替代）；灰色虽碰巧与参考答案相同，但因前缀已断而全部作废。"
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

常规语言模型训练把 7 个位置的交叉熵平权相加，对“错在第 2 位”和“错在第 7 位”施加几乎同等的惩罚；但在投机解码里，前者只能前进 2 个词，后者却能前进 7 个词。

能不能直接把第一节总吞吐方程的分子 $\sum_{j=1}^7 \prod_{i=1}^j p_i$ 变成可微的训练奖励？

沿着标准答案前缀，记第 $i$ 个位置在给定正确前驱词时的真实标签为 $y_i$，条件打分简记为 $S_i(v)$。正确词排到第一名的充要条件是它与最强竞争者之间的分差（Margin）大于零：

$$
m_i = S_i(y_i) - \max_{v \ne y_i} S_i(v)
$$

指示函数 $\mathbf{1}[m_i > 0]$ 不可导，我们用温度 $\tau = 0.75$ 的 Sigmoid 函数构造平滑胜出率 $s_i = \sigma(m_i / \tau)$，代入连乘尾和公式，得到单条 7 位置草稿链上的**连续前缀奖励**：

$$
\boxed{R_{\mathrm{prefix}} = \sum_{j=1}^{7} \prod_{i=1}^{j} s_i}
$$

对第 $i$ 个位置的分差 $m_i$ 求偏导，就能看清这项奖励在反向传播时到底做了什么。因为前 $i-1$ 项连乘积 $\prod_{r=1}^j s_r$（$j < i$）根本不含因子 $s_i$，求导时直接归零；而从 $j = i$ 到 $7$ 的每一项都含有 $s_i$，结合 $\frac{\partial s_i}{\partial m_i} = \frac{1}{\tau} s_i(1 - s_i)$，有：

$$
\frac{\partial R_{\mathrm{prefix}}}{\partial m_i} = \sum_{j=i}^{7} \left(\prod_{r \ne i}^{j} s_r\right) \frac{\partial s_i}{\partial m_i} = \frac{1 - s_i}{\tau} \sum_{j=i}^{7} \prod_{r=1}^{j} s_r
$$

考察所有位置恰好与最强竞争者打平的临界点 $s_1 = s_2 = \dots = s_7 = \frac{1}{2}$。此时第 $i$ 个位置的梯度正比于有限等比级数 $\sum_{j=i}^7 2^{-j} = 2^{-7}(2^{8-i} - 1)$。将末尾第 7 位的梯度大小归一化为 $1$，第 $i$ 位的精确相对梯度恰好是 **$2^{8-i} - 1$**（依次为 `127, 63, 31, 15, 7, 3, 1`）：

```plot title="连续命中的超线性收益曲线与前缀奖励 $R_{\mathrm{prefix}}$ 的 127:1 指数梯度权重" note="第一面板：代入等比级数公式绘出 $k=7$（8 行）、$k=15$（16 行）、$k=31$（32 行）的期望推进长度 $\mathbb{E}[L]$；第二面板：各位置处于 $s_i = 0.5$ 临界点时，$R_{\mathrm{prefix}}$ 对第 $i$ 位置分差 $m_i$ 的相对偏导数 $2^{8-i} - 1$。"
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

这两幅面板把投机草稿的数学结构摆得很清楚：

1. **第一面板解释了为什么要区分“写新代码”和“抄旧代码”**：当 $\alpha = 0.70$ 时，哪怕允许草稿无限延长，单步推进上限也只有 $1 / (1 - 0.7) \approx 3.33$ 个词，7 个候选（$3.14$）已经吃到了 $94\%$ 的收益，盲目扩到 32 行毫无意义；只有当环境候选使 $\alpha > 0.95$ 时，32 行红线才会拉开数量级差距。而在 8 行神经起草区间内，把 $\alpha$ 从 $80\%$ 推到 $90\%$，推进长度就能从 $4.16$ 涨到 $5.70$（$+37\%$）。
2. **第二面板同时展示了前缀奖励的威力与隐患**：无需人工凑超参数，连乘结构自动给第 1 位分配了第 7 位 **127 倍**的梯度，优先守住前缀不崩；但反过来，如果训练初期某条样本在第 1 位猜错（$s_1 \approx 0$），连乘因子就会把第 $2 \sim 7$ 位的梯度全部掐死。此外，如果正确词在一元筛选阶段连前 16 名都没进去，后面的 $16 \times 16$ 转移表算得再准也选不到它。

为了兼顾“前缀优先”与“全位置持续受训”，我在 [`tuning/fit.py`](https://github.com/mizorewww/envdraft/blob/9cc6c986230a1c4f6a843f8c6753bd6db8e8ca76/tuning/fit.py) 中设计了四项复合损失函数：

$$
\mathcal{L} = 0.25\,\mathcal{L}_{\mathrm{vocab}} + 0.65\,\mathcal{L}_{\mathrm{edge}} + 0.10\,\mathcal{L}_{\mathrm{top16}} - 0.25\,R_{\mathrm{prefix}}
$$

每一项各司其职：
- **全词表交叉熵 $\mathcal{L}_{\mathrm{vocab}}$**：在 248,320 维完整词表上监督一元打分 $U_i$，保证生僻标识符也能学到梯度；
- **Teacher-Forced 候选池条件交叉熵 $\mathcal{L}_{\mathrm{edge}}$**：以真实前驱词 $y_{i-1}$ 为条件，在正确词与实时前 16 名最强竞争者之间计算条件交叉熵，即使前一位猜错也不中断后续位置的转移表训练；
- **前 16 准入余量惩罚 $\mathcal{L}_{\mathrm{top16}} = \frac{1}{2}\ln\bigl(1 + \exp(2(U_i(r_{16}) - U_i(y_i) + 0.5))\bigr)$**：惩罚正确词得分落后于第 16 名竞争者 $r_{16}$ 的情况，确保正确词稳进候选池；
- **负前缀奖励 $-R_{\mathrm{prefix}}$**：直接拉长从第 1 位开始的连续命中链。

### 3.3 草稿变强后的起点偏移与全锚点展开（9,833 → 43,097）

只改损失函数还不够，多轮训练中很快暴露出第二个问题：**策略偏移（Off-Policy Anchor Shift）**。

采集训练数据时，原版草稿如果在第 $0$ 号位置一次猜中 4 个词、推进到第 $5$ 号位置，日志里记录的下一个起草样本就从第 $5$ 号位置开始。可微调后的新草稿在实战中可能只走了 4 步（落在第 $4$ 号位置），也可能走了 6 步——这些中间位置在原版采集轨迹里**从未作为起草锚点出现过**。

```sketch title="消除策略分布偏移：补齐两次验证落点之间的全部内部起草起点" note="蓝色为原版轨迹实际停留过的 9,833 个锚点；紫色与青色为利用已提交草稿 KV 逐位重建出的 33,264 个内部起点，合计 43,097 个训练位置。"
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

我把自建 Python 维护任务上采集的多轮裸 Pi 轨迹全部按位展开，利用每个位置之前已提交的历史草稿 KV 重建输入（未来 token 绝不进入前向传播，仅作损失标签），在原有 9,833 个落点之外补齐了 **33,264 个内部起点（共 43,097 个位置）**。

在单张 RTX A6000 上，对五层草稿网络的 `Q/O/gate/up/down` 与动态卷积核施加秩为 64 的低秩适配（LoRA，模拟 Splash 加载时的 64 组 4-bit 量化并使用直通梯度），连同卷积系数与 RMSNorm 增益共计 **1,223 万个可训练参数**，导出时直接合并回原 BF16 权重张量，推理侧零额外分支。

为了纯粹检验神经草稿本身的进步，关掉一切历史查找与 CPU 外部候选、固定每次 8 行验证，在完全未参与训练的 Python 标准库 `string` 与 `filecmp` 的 26 段真实回复（共 10,548 个 token）上做在线闭环测试（每步实际走到哪，下一步就从哪继续起草）：

```data title="纯神经起草走完相同 10,548 个留出 token 所需的验证步数" bars="验证步数" mark="v19（全锚点 + 前缀奖励）" note="测试集：Python 标准库 string 与 filecmp 上未见过的 26 段回复；关闭全部查找与外部候选，固定每次 8 行验证。"
草稿权重版本 | 验证步数 | 每步平均推进 (tok/步) | 相对原版省步
原版 DFlash2 | 2444 | 4.32 | —
v5（真实工具轨迹 Rank-64） | 2257 | 4.67 | -7.65%
v16（加入实时 Top-16 准入余量） | 2207 | 4.78 | -9.70%
v19（全锚点 + 前缀奖励） | 2154 | 4.90 | -11.87%
```

走完分毫不差的 10,548 个 token，`v19` 让 35B 目标模型少跑了 **290 次前向传播（减少 $11.87\%$）**。

---

## 四、优势三：突破草稿窗口限制——稀疏注意力选块与 RoPE 原地旋转

微调到 `v19` 之后，单轮局部代码的预测准了不少。但一进入连续十几轮工具调用的真实仓库任务，上下文很快就涨到 8K～16K token 以上，另一处结构性失明浮现出来：**模型在第 2 轮读过的函数签名和参数顺序，到了第 15 轮跨文件编写调用代码时，`DFlash2` 已经看不见了。**

### 4.1 为什么挑出高分历史块塞进窗口，命中量反而跌了 9.93%？

虽然目标模型 `Qwen4-35B-A3B` 读的是完整长上下文，`DFlash2` 自己的直接键值注意力窗口却只有 **2,048 个槽位**（除当前锚点外共 2,047 个历史位置）。把草稿窗口也硬扩到 16K 会拖慢每一步的起草耗时 $T_d$。

更经济的想法是：既然总配额是 2,047 个历史位置，何必全部浪费在最近的连续文本（比如刚滚过屏幕的一堆测试日志）上？

恰好 `Qwen4` 的稀疏注意力层在上一轮目标验证时，已经以 **4 个 token 为一块**给全部历史上下文打过了相关性分数。我直接复用上一轮最后一个已接受节点的目标注意力块分数，把草稿的 2,047 个历史槽位拆成两段：

- **远期高分检索区（$383 \times 4 = 1{,}532$ 个位置）**：从早期已提交的 16K 草稿 KV 归档里挑出得分最高的 383 个四词块，按原始先后顺序排列；
- **近期连续保底区（$515$ 个位置）**：保留离当前生成点最近的 515 个连续 token（$1{,}532 + 515 = 2{,}047$）。

```sketch title="草稿模型 2,047 个历史 KV 槽位的重分配：早期高分四词块 + 近期连续窗口" note="利用 Qwen4 上一步验证刚算出的稀疏注意力块分数，从最多 16,384 个已提交位置中选出 383 个高相关四词块，与最近 515 个连续词拼满 2,047 历史配额。"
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

满怀期待地在两个留出项目共 **1,198 个长上下文起草起点**（上下文长度 $4{,}308 \sim 17{,}109$）上跑了一遍对照，结果却和预想正好相反：

只用最近 2,047 个连续词（`recent`）时，`v19` 总共命中保留了 **4,892 个 token**；换成上面精挑细选出来的高相关历史块（`raw`）后，保留量不升反降，跌到了 **4,406 个（下降 $9.93\%$）**，原版 `DFlash2` 也同样跌了 $8.17\%$。

### 4.2 从 `RoPE` 正交旋转矩阵推导缓存键的原地重定位

为什么把真正相关的早期代码搬进草稿缓存，注意力反而算坏了？

症结在于：**一个 Key 向量在显存数组里排第几格，和草稿模型认为它处在序列的哪个位置，是完全独立的两件事。**

回顾旋转位置编码（RoPE）[@rope]的代数结构。在任意一对二维特征子空间与角频率 $\omega$ 上，平面旋转矩阵为：

$$
R_\theta = \begin{bmatrix} \cos\theta & -\sin\theta \\ \sin\theta & \cos\theta \end{bmatrix}
$$

处在绝对位置 $m$ 的查询向量 $q_m$ 与处在早期位置 $n$ 的键向量 $k_n$ 在写入缓存前，都已经各自乘上了对应位置的旋转矩阵：

$$
\tilde{q}_m = R_{m\omega} q_m, \qquad \tilde{k}_n = R_{n\omega} k_n
$$

做自注意力点积时，利用正交旋转矩阵的转置性质 $R_\alpha^\top R_\beta = R_{\beta - \alpha}$，相对距离 $(n - m)$ 自动进入内积相位：

$$
\tilde{q}_m^\top \tilde{k}_n = q_m^\top R_{m\omega}^\top R_{n\omega} k_n = q_m^\top R_{(n - m)\omega} k_n
$$

问题就出在这里。当对话进行到第 $m = 12{,}000$ 个词，我们把第 $n = 1{,}200$ 个词的缓存键 $\tilde{k}_n$ 直接原样拷贝到草稿缓冲区的槽位中时，它体内焊死的角度仍然是 $1{,}200\,\omega$。点积算出的相对距离 $|n - m| = 10{,}800$，远远超出了 `DFlash2` 训练时见过的 `[0, 2048)` 局部注意力跨度——严重越界的旋转相位直接扰乱了整行的注意力权重。

要想让草稿模型把这块早期历史当成位于虚拟连续窗口位置 $n' \in [m - 2047, m)$ 内的正常上下文来读，又不把几千个早期 token 重新做一遍前向传播，只需利用二维旋转群的乘法封闭性 $R_{n'\omega} = R_{(n' - n)\omega} R_{n\omega}$：

$$
\tilde{k}_{n'} = R_{n'\omega} k_n = R_{n'\omega} R_{n\omega}^{-1} \bigl(R_{n\omega} k_n\bigr) = \boxed{R_{(n' - n)\omega} \tilde{k}_n}
$$

结论非常干净：
- **对缓存中的 Key $\tilde{k}_n$**：在拷贝进草稿临时窗口时，按目标虚拟位置与原始归档位置的差值 $(n' - n)$，对每组频率子空间**原地补转一个角度 $(n' - n)\omega$**；
- **对缓存中的 Value $v_n$**：它本来就不含 RoPE 旋转，原样拷贝即可，且早期位置形成该特征时的上下文语义完好无损。

```sketch title="缓存键的原地 RoPE 位置迁移：无需重跑前向，仅对临时窗口补转位置差角度" note="紫色为归档中携带旧位置相位的缓存键，经 Metal 内核左乘旋转差矩阵后迁至连续虚拟窗口位置（青色）；Value 无旋转相位，原样复制；目标模型与原始归档均保持不变。"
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

### 4.3 “选什么内容”与“放在哪格角度”的 $2 \times 2$ 正交消融

把这套原地旋转写进 Metal 内核后，我们在完全相同的 1,198 个起草起点上设计了一组四路正交对照，把“注意力相关性选块”与“RoPE 角度重定位”两个变量彻底拆开（其中包括固定选出同一批 383 个块只切换是否旋转，以及改用随机种子挑 383 个块并做同样的旋转）：

```echarts title="1,198 个长上下文起草点的四路消融：只检索不旋转退步 9.93%，结合 RoPE 重定位在 8–16K 提升 8.06%" note="草稿权重固定为 v19，在留出项目 filedetail 与 templatego 共 22 条长请求（4.3K–17.1K 上下文）的 1,198 个相同锚点上测得。数值为相对最近连续窗口（recent）的保留 token 变化百分比；三组依次对应 raw（保留旧相位）、random（随机选块并旋转）与 virtual（注意力选块并旋转）。" height="330"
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

四组数字严丝合缝地闭合了逻辑链：
- 选到的 383 个四词块逐字相同，仅仅补上了 $R_{(n'-n)\omega}$ 旋转，`v19` 的保留 token 数就从 `4,406` 跃升至 **`5,071`（净追回 665 个 token，从 $-9.93\%$ 翻转为 $+3.66\%$）**，且在早期代码刚刚滑出 2K 窗口、最需要跨轮回顾的 **8–16K 区间提升达到 $+8.06\%$**（原版 `DFlash2` 在该区间也提升 $+6.48\%$）；
- 反过来，如果只做 RoPE 重定位、却把注意力分数换成随机挑块（`random`），收益立刻归零（$-0.78\%$）。**选对相关代码与摆正相对旋转相位，两者缺一不可。**

---

## 五、优势四：把物理验证扩到 32 行——状态回滚、内存墙与切换边界

到这里，分子上的两类草稿都已经就位：新写代码有 `v19` 加 RoPE 虚拟历史窗口，确定性片段有 CPU 环境候选库动辄三四百个 token 的精确续写。

可回到总吞吐方程，一个物理上限挡在了面前：一段包含 `oldText` 的 384 token 候选 就算草稿一个字都没猜错，每次只验 8 行要跑 48 遍目标模型，验 16 行要跑 24 遍，**如果能一次验 32 行，就只需要跑 12 遍**。为什么上游引擎一直把单次目标验证锁死在 16 行以内？

### 5.1 “计划复制 256 个词”不等于“少跑大模型”：上游 `#1186` 对照实验

在研究长复制期间，Splash 上游恰好出现了一个思路相近的改进（[PR #1186](https://github.com/incoai/splash/pull/1186)）：当检测到模型正在稳定复制前文时，把复制规划窗口从 32 一路自适应放大到 64、128 直至 256 个位置，省去期间对神经草稿的调用。

我把这份上游分支单独编译出来，在涵盖整文件复制、稀疏修改、JSON 转义、heredoc 与从零写函数的 7 道构造题上做了三轮正反交错实测（每组净解码 7,602 个 token，输出哈希逐题一致）：

- 开启该功能后，Burst 规划器一共提出了 `5,129` 个候选，目标模型接受了 `5,051` 个，**候选接受率高达 $98.48\%$**；
- 然而看最终验证步数与墙钟速度：关闭时跑了 **619 步（503.84 tok/s）**，开启后跑了 **617 步（496.76 tok/s）**，整整五千多个高命中候选只省下了 2 次大模型调用。

原因出在底层几何常数 `SPLASH_TARGET_VERIFY_ROWS = 16u` 上：**规划层看多远，和 GPU 一次真正执行多少行验证，是两件独立的事。** 原版查找器本来就能在每步填满 15 个高命中候选并跳过神经草稿；只要单次物理验证上限还是 16 行，规划 256 个词也依然得拆成 16 次大模型前向传播。要真正砍掉一半目标模型步数，必须把 Metal 验证内核扩到 **32 行（`Chain32`）**。

### 5.2 扩宽到 32 行的两道硬槛：Gated DeltaNet 递归回滚与 32 KiB 线程组内存墙

把单次验证从 16 行扩到 32 行，在 `Qwen4-35B-A3B` 上会撞上两道硬障碍。

**第一道障碍是混合架构的中间递归状态恢复。** `Qwen4` 并非所有层都是标准自注意力，其中四分之三的层采用带状态的线性注意力（Gated DeltaNet，简称 GDN）。对于标准 KV Cache，32 行验证如果只接受了前 17 行，把缓存写指针退回第 17 格就完事了；但 GDN 层维护着随词元递推的状态矩阵 $S_t = f_t(S_{t-1})$。当一个 kernel 扫完 32 行得出末端状态 $S_{32}$ 后，如果第 18 行草稿被拒绝，下一步必须从精确的中间状态继续：

$$
S_{17} = (f_{17} \circ f_{16} \circ \cdots \circ f_1)(S_0)
$$

**第二道障碍是 Apple Silicon GPU 的 32 KiB 线程组共享内存硬上限。** Splash 原有的 16 行 GDN 内核为了支持沿接受路径折叠恢复状态，在 `threadgroup` 共享内存里开辟了 `rows` 工作区与 `GdnPendingShared` 待提交暂存区。如果直接把模板参数 `Rows` 从 16 翻倍到 32，单个线程组申请的共享内存会突破 **52 KiB**，直接超出 Apple Silicon 硬件允许的 32 KiB 上限，管线连编译都无法通过。

```sketch title="32 行混合层验证的中间递归状态回滚与 Apple Silicon 32 KiB 线程组内存压缩" note="前 17 行通过验证、后 15 行作废时，GDN 层直接从设备端 GdnTape 按接受掩码重放至 $S_{17}$，避免在线程组 SRAM 中驻留 >52 KiB 的 32 行双缓冲；同时 v131 将 8 行串联 MoE 的静态线程组内存压缩 36.3%。"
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
  <g class="node teal"><rect x="248" y="170" width="208" height="58" rx="6"/><text class="mid b" x="352" y="188">Chain32 流式 GDN + 分块索引</text><text class="mid small" x="352" y="208">省去 pending 块 · 复用查询死区</text></g>
  <g class="node blue"><rect x="472" y="170" width="208" height="58" rx="6"/><text class="mid b" x="576" y="188">v131 串联 MoE 精简暂存</text><text class="mid small" x="576" y="208">8,464 → 5,392 B (-36.3% SRAM)</text></g>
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
  <g class="node teal"><rect x="18" y="232" width="304" height="44" rx="5"/><text class="mid b" x="170" y="248">Chain32 流式读取 + 死区复用</text><text class="mid small" x="170" y="265">1–32 行任意截断状态测试全部逐位通过</text></g>
  <g class="node blue"><rect x="18" y="284" width="304" height="44" rx="5"/><text class="mid b" x="170" y="300">v131 MoE 暂存：8,464 → 5,392 B (-36.3%)</text><text class="mid small" x="170" y="317">4,718,592 个投影输出值逐字节一致</text></g>
</svg>
```

我在 `Chain32` 的 Metal 内核（`scripts/chain32.py`）中做了三处改造跨过了这道墙：
1. **流式磁带回放替代整块共享暂存**：在 `Rows == 32` 分支中裁掉线程组内的 `GdnPendingShared` 大数组，改为按位扫描已接受路径掩码，直接从上一轮落盘在设备内存中的 `GdnTape` 顺次推进 `gdn_advance_row`，保持浮点乘加顺序丝毫不变；
2. **生命周期死区内存复用**：扫描阶段结束后，存放查询矩阵的 `shared.queries` 已经不再使用，立即将它与门控前的设备输出区复用于后续 `Table16` 打包；
3. **稀疏注意力树打分双组切分**：将 `block_indexer_score_tree16` 沿查询行拆成上下两个 16 行的线程组并发执行，两组共享读取完整的 32 行路径键并写回各自局部的祖先掩码。

在单请求场景下将最大批宽从 64 收紧至 32 以满足 1,024 线程上限后，1 至 32 行每一种截断位置的递归状态恢复测试全部一次通过。

### 5.3 从实测耗时推导 $56.6\%$ 宽度决策边界与 MoE 底层内核优化

为了单独测出物理扩宽的真实硬件收益，我把前文 `#1186` 的窗口复制器移植到 `Chain32` 二进制上，固定输入前缀、候选来源与完全相同的 31 个待验候选 ID，只改变每次送进 GPU 的物理行数。在 228 组严格对齐的机会上（每臂净解码 10,136 个完全相同的 token）：

```data title="固定相同 31 个候选词，拆成不同物理宽度验证的实测耗时" bars="处理同段候选耗时 (ms)" mark="1 × 32 行" note="57 个不同前缀起点 × 4 轮轮换重启 = 228 组严格配对；28 组完整请求输出 token ID 跨臂完全一致。1 × 32 行在全部 228 组中均快于 2 × 16 行。"
物理调用次数 × 行数 | 处理同段候选耗时 (ms) | GPU 纯核耗时 (ms) | 整套题合并吞吐 (tok/s)
4 × 8 行 | 69.16 | 66.88 | 416.67
2 × 16 行 | 50.88 | 49.64 | 504.37
1 × 32 行 | 39.55 | 38.94 | 584.21
```

同样验完 31 个候选，一次算 32 行比分两次算 16 行**省掉了 $22.26\%$ 的墙钟时间**（$50.88 \to 39.55\;\mathrm{ms}$），整套题吞吐从 `504.37` 直接推高到 **`584.21 tok/s`**。

但这里藏着一个必须算清的风险：上面 228 次里有 220 次都顺利走完了 32 格；**万一草稿在第 4 个位置就猜错了呢？**

我固定同一段原本全对的 31 个候选，把其中一个位置人工替换成错误的字符 `!`，依次把错误位置放在第 `1, 4, 8, 12, 16, 24, 31` 号候选上测量真实耗时。这里还藏着一个精巧的边界细节：首块 16 行验证包含 **1 个锚点 + 15 个候选**，当这 15 个候选全部通过时，第 16 行本身就会输出目标模型自己选出的**第 16 个词**——拿它和手里的第 16 号候选一比，如果发现不对，连第二块 16 行都不用启动。

设首块 16 行的固定耗时为 $C_{16}$，首块全过且第 16 词也吻合、确实需要启动第二块的概率为 $p$，第二块的增量耗时为 $C'_{16}$，单次直接执行 32 行的耗时为 $C_{32}$。比较分块按需执行与一次宽块执行的期望时间：

$$
\mathbb{E}[T_{\mathrm{split}}] = C_{16} + p\,C'_{16}, \qquad \mathbb{E}[T_{\mathrm{wide}}] = C_{32}
$$

令 $\mathbb{E}[T_{\mathrm{wide}}] < \mathbb{E}[T_{\mathrm{split}}]$，立即导出**一次验证 32 行更划算的充要概率边界**：

$$
\boxed{p > p^* = \frac{C_{32} - C_{16}}{C'_{16}}}
$$

代入这组受控故障注入实验正反两轮重启的实测均值（$C_{16} = 24.86\;\mathrm{ms}$，$C'_{16} = 25.19\;\mathrm{ms}$，$C_{32} = 39.11\;\mathrm{ms}$）：

$$
p^* = \frac{39.11 - 24.86}{25.19} \approx 56.6\%
$$

只要有约六成把握能走到后半段，直接上 32 行就在期望意义上稳赚。因此在最终部署中，我没有无脑全局开 32 行，而是设了一道严格的确认门控：只有**上一步长复制满额命中、当前向后连续匹配至少 64 个 token、且前方拿得出 31 个无停止符候选**时，才切入 32 行模式；一旦遇到编辑分歧点，下一步立即退回 8 行神经起草。

下面的双标签交互组件完整重现了这一机制——第一个标签逐步回放一条 518-token 真实回复的 24 个验证步（含连续 13 步 32 行满额爆发与第 18 步撞上代码修改点的回退），第二个标签可以亲手移动注入错误的位置并拖动概率 $p$ 检验 $56.6\%$ 盈亏交点：

```widget src="../widgets/envdraft/burst.js" title="交互演示：518-token 真实回复的 24 步动态宽度回放与 16/32 行故障注入模拟器" note="数据均来自 M3 Max 实机日志（turn19.csv 与 width.csv）。可切换顶部标签分别体验真实轨迹回放与首个错误位置注入。"
../images/envdraft/w-burst.png | 静态图：单条 518-token 回复在 24 个验证步中的验证行数与实际提交长度，第 5–17 步连续 13 次满额提交 32 行（共 416 token，局部 641.5 tok/s），第 18 步在修改行处仅提交 2 个 token 并立即切回 8 行神经草稿
../images/envdraft/w-burst-n.png | 手机版静态截图
```

在动态宽度之外，为了压低常规 8 行神经验证时的分母 $T_v(8)$，我还针对第一节分析过的 `Qwen4` MoE 与 `AF4G64` 4-bit 量化格式做了三项经过逐位等价校验的 Metal 内核协同优化：

1. **重专家优先提交（`heavy`）**：针对 1.2 节测出的专家行数长尾分布，利用 GPU 端已有的前缀和把服务全部 8 行的共享专家与 `3–8` 行的 GEMM 路由专家排在 `1–2` 行 GEMV 专家之前提交。在 52 对逐 token 等输出测试上，48 对变快，等量解码吞吐稳定提升 **$+1.82\%$**。
2. **寄存器直读分组量化系数（`register-input` / `turbo`）**：`AF4G64` 每 64 个输入通道共享一组缩放与偏移系数。原内核先把系数从全局内存搬进线程组暂存区并插入两次同步屏障；实际上同一跨度内两次 32 项乘积的系数索引 $\lfloor(2u + q)/2\rfloor$ 在 $q \in \{0, 1\}$ 时恒等于 $u$，改为计算线程寄存器直读后，普通稠密管线的每线程组静态内存从 `2,064 B` 降至 `16 B`，42 对等输出 Pi 请求稳定提速 **$+1.14\% \sim +2.63\%$**。
3. **串联专家下投影精简暂存（`v131` `lean-stage` + `register-gate`）**：在 8 行串联 MoE 专家中，门控与上投影走寄存器路径后，下投影原本仍为每个 SIMD 组预留两块完整的 $32 \times 32$ 权重视图（共 `8,192 B`）；将其收紧为一块 $32 \times 32$ 权重加一块 $8 \times 32$ 实时输入（每组 `1,280` 个 half，共 `5,120 B`），使编译后管线的静态线程组内存从 **`8,464 B` 降至 `5,392 B`（减少 $36.3\%$）**，16 组共 **4,718,592 个输出值逐字节一致**。单独在单截断前缀的固定 8 行微基准上测，它与原版在噪声带内持平；但在包含多轮动态宽度切换的完整裸 Pi 三轮验收中，合入该配置后的 `v131` 将整批吞吐从 `v105` 的 `326.72` 推过了 **`352.04 tok/s`**（其中输出步数完全固定的前两道通过题也从 `257.11` 升至 `268.92 tok/s`，提升 $+4.59\%$）。

---

## 六、端到端实测闭环、最快失败案例复盘与本机复现

把 CPU 环境候选、微调后的 `DFlash2 v19`、RoPE 虚拟历史窗口与 `Chain32` Metal 验证器合回同一个推理入口，我们终于可以用精确的数字回答开篇留下的问题，并在真实的隔离容器里检验多轮智能体表现。

### 6.1 解开开篇悖论：单步耗时涨了 32%，为什么整条编辑快了 1.66～1.76 倍？

把开篇那条 `rollout.py` 函数抽取请求在配对步级审计下的两轮运行合并统计（两边均生成分毫不差的 $793 \times 2 = 1{,}586$ 个净解码 token），先看两边一共向 GPU 提交了多少个候选词，又浪费了多少：

```sketch title="两轮回放共写出 1,586 个词：每步验得更宽，总提交候选反而少了 645 个" note="两次正反顺序回放合计。灰色包含候选树上未走到的旁支与分歧点之后被丢弃的词。"
<svg viewBox="0 0 704 196">
  <rect class="panel" x="0" y="0" width="704" height="196" rx="12"/>
  <text class="small b ink" x="28" y="28">原版 Splash（单次 149 步 · 23.68 ms/步）</text>
  <text class="end mono small mute" x="676" y="28">总提交候选 2,589</text>
  <g class="node teal"><rect x="28" y="42" width="320" height="34" rx="5"/><text class="mid mono b" x="188" y="59">接受 1,288 (49.7%)</text></g>
  <g class="node"><rect x="352" y="42" width="324" height="34" rx="5"/><text class="mid mono mute" x="514" y="59">未采用 1,301</text></g>

  <text class="small b ink" x="28" y="112">EnvDraft v131（单次 68 步 · 31.25 ms/步）</text>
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

还原回单次请求（793 个净解码 token），由于每跑一步大模型验证都会由目标模型自己保底产出 1 个 token，所以**净输出长度严格等于“草稿命中词数 + 目标验证步数”**：

$$
\begin{aligned}
\text{Splash}:\quad 793 &= \underbrace{644}_{\text{草稿命中}} + \underbrace{149}_{\text{目标模型步数}} \\
\text{EnvDraft}:\quad 793 &= \underbrace{725}_{\text{草稿命中}} + \underbrace{68}_{\text{目标模型步数}}
\end{aligned}
$$

草稿看似只多填对了 $725 - 644 = 81$ 个位置，但这 81 个位置恰好处在长链连续命中的关口上，直接替 35B 目标模型**省掉了 81 次完整的前向传播（从 149 步砍到 68 步）**。

因为 68 步里包含了多次 16 行与 32 行的宽矩阵验证，单步平均耗时从 `23.68 ms` 上升到了 `31.25 ms`（$+32.0\%$）；但步数减少了一半以上（$-54.4\%$），两边总耗时的比值正好给出实测加速比：

$$
\frac{\mathrm{TPS}_{\mathrm{EnvDraft}}}{\mathrm{TPS}_{\mathrm{Splash}}} = \underbrace{\frac{149}{68}}_{\text{步数比 } 2.19\times} \times \underbrace{\frac{23.68\;\mathrm{ms}}{31.25\;\mathrm{ms}}}_{\text{单步耗时比 } 0.76\times} \approx 1.66\times
$$

而在剥离全部实验期探针的公开 `v1.0.0` 干净构建复测中，同一条请求正反四次运行全部逐字吻合，合并速度从 **215.23 tok/s 进一步升至 378.17 tok/s（1.76 倍，3.68 秒 → 2.10 秒）**。在另一条本身就已经命中大量历史前缀的 Bash 测试脚本请求（`single-18`）上，速度也从原版的 `496.81` 推高到了 `536.95 tok/s`。

### 6.2 三轮真实多轮裸 Pi 维护实验，以及“写得最快的题为什么三次都没过”

单条冷回放不能代替智能体自己读文件、写代码、跑报错的完整循环。我从自己维护的仓库里抽出三道真实的单文件维护任务，把代码回退到修改前，放进单核 2 GB 的隔离 Linux 容器，让未经修改的原生 Pi 1.11.0 独立解题（单题时限 65 秒，Pi 退出后再跑隐藏功能测试）：

1. **`extract`（抽取公共测试夹具）**：将准备测试环境的代码抽为复用函数（开篇单轮回放即采自此题）；
2. **`exit`（失败保留记录并报错退出）**：基准测试失败时保留 CSV 记录行并以非零状态码退出；
3. **`single`（新增单配置独立运行模式）**：支持只跑单一指定配置，同时兼容原有的多配置对比模式。

三道题为一轮，连续跑三轮；每轮重启推理服务并轮换题目出场顺序。从早期基线到最终 `v131` 的演进与三轮分项数据如下：

```echarts title="从单行自回归到 EnvDraft v131：各阶段与三轮真实裸 Pi 净解码吞吐 (tok/s)" note="单行 AR 与原版 Splash 单题来自同机对照；v94、v105、v131 均为三道真实维护任务连续三次独立重启的整批净解码吞吐（扣除每条回复由预填充产生的首词，不计工具执行与等待时间）。" height="335"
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
    "data": ["单行 AR", "原版 Splash", "v94 三轮", "v105 三轮", "v131 第 1 轮", "v131 第 2 轮", "v131 第 3 轮", "v131 合并"]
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

三轮 9 次任务尝试全部正常收到 `stop` 结束，共产生 116 条助手回复，扣除每条回复预填充产出的首个 token 后，**37,050 个净解码 token 共耗时 105.245 秒（4,460 步，平均每步推进 8.31 个 token、耗时 23.60 毫秒），合并吞吐为 352.04 tok/s**。

把这 9 次运行按题目拆开，会看到一个非常有意思的工程现象：

```data title="三轮共九次裸 Pi 独立解题按任务拆解" bars="解码 tok/s" mark="single（单配置运行模式）" note="通过率由容器内后置隐藏测试独立判定。只合并前两道通过测试的任务（8,712 token / 32.40 s），解码速度为 268.92 tok/s。"
仓库维护任务 | 净解码 token | 每步推进 (tok/步) | 解码 tok/s | 隐藏功能测试
extract（抽取公共函数） | 6084 | 6.05 | 283.99 | 3 / 3 通过
exit（保留失败记录与退出码） | 2628 | 4.68 | 239.49 | 3 / 3 通过
single（单配置运行模式） | 28338 | 9.79 | 389.00 | 0 / 3 通过
```

**解码速度飙到将近 390 tok/s（单轮最高 401.93 tok/s）的第三道题，偏偏三次功能测试全挂了。**

翻开容器内的执行轨迹，原因一目了然。为了验证自己改好的命令行工具，`Qwen4` 在第 18 和第 19 轮连续发出了两条 `bash` 命令，每条都用 heredoc 内嵌了一份 42 行的临时 Python 测试脚本：

```trace title="写得最快的两轮测试脚本，把同一个漏测假设也原样抄了过去" note="取自开发版 v105 的 single 任务第 18–19 轮，节选第 27、38–40 行和判分报错。"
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

两份 42 行脚本做 `diff` 只有第 38 行和第 40 行不同，前 37 行连一个标点都没动。对我们的投机解码系统来说，这简直是最完美的加速素材——第五节交互图里那段连续 13 步满额吞下 416 个 token、局部跑出 `641.5 tok/s` 的爆发，正是第 19 轮在飞速复制前 37 行。

遗憾的是，两份脚本的第 27 行都给模拟输入顺手填上了 `"first_token_ms": 20.0`，让模型误以为所有输入记录都必带该字段，最后倒在了隐藏测试的缺省字段用例上。

这个小插曲恰如其分地划清了投机解码的能力边界：**无损投机解码忠实地加速目标模型原本想要输出的一切分布**。当模型决定把刚读过的 29 行函数原样搬进重构参数时，我们希望它抄得越快越好；当模型把带有盲区的测试假设又原封不动抄进第二份脚本时，推理引擎越快，它只是越快地执行完自己的主意。

### 6.3 上游开源贡献与三行命令本机复现

研究过程中沉淀出的通用诊断与评测工具，我已拆成三个独立 PR 回馈给了 Splash 上游仓库：

- [incoai/splash#1588](https://github.com/incoai/splash/pull/1588)：在 `decode-profile` 中新增 `DFlash2` 前缀快照保存与恢复后的输出分叉诊断探针（定位出同一输入在连续预填充与第 2,048 词快照恢复之间可稳定复现的数值分叉）；
- [incoai/splash#1589](https://github.com/incoai/splash/pull/1589)：补齐跨验证块边界（如第 16 号候选恰好在首块锚点输出处被纠错并重新对齐历史查找）的 36 组 Metal 硬件采样正确性测试；
- [incoai/splash#1590](https://github.com/incoai/splash/pull/1590)：新增真实的流式文件编辑基准测试（`read` 完整源码 $\to$ 流式生成 `edit` 参数 $\to$ 实际应用补丁并校验目标文件）。

Python 重构回放、运行时补丁、`v19` 权重增量与脱敏计时记录均已开源在 [mizorewww/envdraft](https://github.com/mizorewww/envdraft)（标签 `v1.0.0`，作为干净覆盖层打在固定版本的 Splash 上）。任何装有 Python 3 的电脑无需下载模型即可离线复算三轮任务和配对回放的统计数字：

```sh
git clone -b v1.0.0 --depth 1 https://github.com/mizorewww/envdraft.git
cd envdraft
./envdraft report
```

在配备 Apple Silicon、macOS 26.4+、带 Metal 4 工具链的 Xcode 以及 `uv` 的 Mac 上（首次运行会自动编译原版与修改版两套引擎并下载约 34 GB 基础权重与增量包，逐文件校验 SHA-256），一条命令即可复现开篇那次正反四轮交叉核对的 Python 函数抽取测速，或启动本地 OpenAI 兼容推理服务接入任意编辑器：

```sh
# 正反两轮 ABBA 对跑原版 Splash 与 EnvDraft（逐字核对编辑参数一致性）
./envdraft replay

# 启动本地推理服务（监听 http://127.0.0.1:18382/v1，模型名 qwen4）
./envdraft serve
```

若本机装有 Docker 与 npm，还可以运行 `./envdraft benchmark` 在一次性隔离容器内重跑完整的三道裸 Pi 代码维护实验（注意多轮自由探索中智能体选择的命令路径会随环境与芯片热状态波动，严格算法对比请以固定输入与输出的 `./envdraft replay` 为准）。

回头看第一节写下的总吞吐公式：

$$
\mathrm{TPS} = \frac{1 + \sum_{j=1}^{k} \prod_{i=1}^{j} p_i}{T_d(k) + T_v(m) + T_o}
$$

整个项目做的事情其实非常单纯：不把编程智能体的输出当成孤立的自然语言字流，而是让文件语法树、JSON 序列化规则与编译器前端替神经网络省掉无谓的猜测（压低 $T_d$、推高 $p_i$），用贴合连乘收益的前缀损失与 RoPE 原地旋转喂饱小草稿模型，最后在 Metal 线程组内存里算清每一行的硬件账本（扩宽 $m$、压实 $T_v$）。当软件环境里的确定性与硬件矩阵算力对齐时，一台笔记本电脑也能让 35B 模型跑出流畅的实时交互速度。

## 参考资料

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
