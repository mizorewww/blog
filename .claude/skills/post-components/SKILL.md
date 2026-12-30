---
name: post-components
description: Reference for the Markdown components this blog framework supports in content/posts/*.md and content/notes/*.md (including both en/ directories) — metadata, images, formulas, code and source quotes, citations and reference lists, data tables, charts, ECharts figures, Observable Plot figures (log axes, small multiples, bands, dot strips), Mermaid diagrams, hand-drawn SVG sketches with embedded pictures, video clips, frame strips with model boxes, case cards, annotated agent traces, interactive widgets a post scripts itself, stat cards and ticker cards — and the house style for charts and diagrams. Use when writing or editing a post, adding a chart or diagram, or when you need a component's exact syntax or options.
---

# 文章组件

文章是 `content/posts/<slug>.md`（英文版 `content/posts/en/<slug>.md`，同名即互为翻译）。下面每个组件写错时构建都会失败并指出文件和原因。

## 小记

小记写在 `content/notes/YYYY-MM-DD.md`，英文版在 `content/notes/en/`，同名互为翻译。同日第二篇起加 `-2`、`-3`。日期和链接由文件名决定。

可以直接写 Markdown 正文。可选的 YAML 字段有 `title`、`subtitle`、`subtitle_source`、`subtitle_url`、`draft`、`updated` 和与文件名一致的 `date`。小记沿用下表的副标题规则，列表和单篇都显示同一句引文，点击可读出处。即使没有标题也可以配引文。搜索和 RSS 会用正文首段的开头补足缺省标题。

空文件不发布。小记沿用下文的正文组件，有独立的 RSS，不生成文章的 BibTeX。

## 元数据

文件以单独一行 `---` 开头，随后是 YAML 元数据，再用单独一行 `---` 结束，最后接 Markdown 正文。

```markdown
---
title: "给旧笔记本装 Linux"
subtitle: "小扣柴扉久不开"
subtitle_source: "叶绍翁《游园不值》"
subtitle_url: "https://zh.wikisource.org/zh-hans/遊園不值"
description: "排查笔记本在 Linux 下合盖后无法休眠的原因。"
date: 2026-10-24
tag: "折腾"
tags:
  - "Linux"
  - "Laptop"
---
正文。
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `title` | 是 | 页面 h1；正文里不要再写 `# 标题` |
| `subtitle` | 文章必填 | 标题下的一句名言或经典原文。中英文各限 30 个字符，含标点和空格，出处与网址另计 |
| `subtitle_source` | 有副标题必填 | 作者和作品、论文或演讲名。中文用 `作者《篇名》`，英文用 `Author, Title` |
| `subtitle_url` | 有副标题必填 | 可公开核对原句的 HTTPS 原文链接，点击副标题即可访问 |
| `description` | 是 | 供搜索引擎、分享预览和站内搜索使用的摘要，标题下不显示。RSS 沿用正文 |
| `date` | 是 | 发布日期 `YYYY-MM-DD` |
| `updated` | 否 | 实质修改日期，不早于 `date` |
| `tag` | 否 | 分类，只有一个，生成 `/categories/<名字>/` |
| `tags` | 否 | 标签列表，生成 `/tags/<名字>/` |
| `draft` | 否 | `true` 时正式构建跳过，`-drafts` 才构建 |
| `aliases` | 否 | 旧地址列表，如 `["/zh/折腾/x/"]`；生成 301 跳转，第一项也是 RSS guid |

中英文文章各自填齐上面三个引文字段，都用单行纯文本。诗词、文学作品和计算机科学、物理、数学等学科的经典原句都可以。小记的副标题可选，使用时同样填齐三项。选句和核对出处的方法见 `post-writing`。

其他字段会让构建失败。YAML 中包含冒号、井号等可能引起歧义的文本要加引号，最稳妥的方式是字符串统一使用双引号。slug（文件名）只能用小写字母、数字和单个连字符。

文章标题下的 BibTeX 链接跳到文末的 `#bibtex`，可复制或下载英文引用。中英文都用 Zexuan Gao 署名和英文版标题。仅有中文版时，英文题名可填在 `site.json` 的 `citationTitles` 中，键为 slug，未填时取 slug 的单词。构建时以各自版本的首发日期和规范网址生成 `/posts/<slug>/cite.bib`（英文版带 `/en` 前缀）。无需另填元数据。引用键取自首发年份、slug 和语言，修改标题或 `updated` 不影响它。正文中的 `[@key]` 仍按下方「参考资料」处理。

## 标题与目录

正文从 `##` 开始。`##` 和 `###` 自动进入目录并得到锚点，中文保留原文：`## 问题一：屏幕花屏` → `#问题一屏幕花屏`。

## Markdown

GFM：段落、列表、引用、链接、表格（`---:` 右对齐）、删除线、任务列表。原始 HTML 和 `javascript:` 链接会被丢弃。不支持脚注（用下面的参考资料）、提示块（`[!NOTE]`）、MDX/JSX 和 Obsidian 嵌入。

## 参考资料

正文里写 `[@key]` 引用一条文献，渲染成上标 `[n]`，点击跳到文献，鼠标悬停或键盘聚焦时预览全文；以 `[@key]` 开头的列表项定义这条文献，前面加上回到引用处的 ↑（被引用多次时是 ↑ 1 2）。

```markdown
一项元分析[@mccomb2023]发现……经典的角色榜样实验[@lockwood1997]又发现……

## 参考资料

### 比较与自我价值

- [@mccomb2023] McComb, C. A., … (2023). [A Meta-Analysis of …](https://doi.org/10.1080/15213269.2023.2180647). _Media Psychology, 26_(5), 612–635.
- [@lockwood1997] Lockwood, P., & Kunda, Z. (1997). [Superstars and Me](https://doi.org/10.1037/0022-3514.73.1.91). _JPSP, 73_(1), 91–103.
```

- 编号按定义的先后，从 1 开始，跨标题分组的多个列表连续编号（上例下一组从 3 开始）。按正文第一次引用的顺序排列定义，编号就从前往后递增。
- key 只用字母、数字、`-` 和 `_`，以字母或数字开头，如 `flynn2008`。文献条目本身是普通 Markdown，格式自己写（建议 APA，标题链到 DOI）。
- 引用了没定义的 key、同一个 key 定义两次、文献列表里混进不以 `[@key]` 开头的项，构建都会失败。定义了但没被引用的文献可以留着，只是没有 ↑。
- 后面紧跟 `(` 或 `[` 的 `[@name](url)` 仍是普通链接，比如链到 GitHub 用户。
- 同一处引用多条就连着写：`[@a][@b]` 渲染成 `[1][2]`。

## 图片

```markdown
![替代文字](../images/photo.jpg)
```

- 路径相对于 Markdown 文件，原图放在 `content/images/`；也可以写 `/static/…`。
- JPEG、PNG、WebP、静态 GIF、AVIF 在构建时转成更小的 WebP（最宽 1600 px，宽图另有 720 px 版本给手机），自动补上宽高。SVG 和动图原样发布。
- 第一张图优先加载，其余懒加载。`http(s)://` 远程图片原样引用。

## 公式

行内 `$E = mc^2$`；独立公式把 `$$` 各放一行：

```markdown
$$
\frac{a}{b}
$$
```

构建时经 MathJax `tex2svg` 转为矢量 SVG（页面内共享字形 `<defs>`，零客户端脚本与字体请求）。`$` 后是空格、结束的 `$` 前是空格或后面紧跟数字时不算公式，所以 `$5 和 $10` 保持原样；需要字面 `$` 时写 `\$`。未知或拼写错误的 LaTeX 命令会让构建失败。

## 代码

````markdown
```go
func main() {}
```
````

标明语言时构建时高亮，角落显示语言名和复制按钮；不标或语言未知时为纯文本。

引用 GitHub 源码时加 `src`（必须是带 commit 哈希的 blob 永久链接），可选 `title`；显示文件路径、真实行号和提交：

````markdown
```go src="https://github.com/owner/repo/blob/ad8012c1a0926822307f56454bd26be9ef9dd2dc/main.go#L76-L103" title="入口"
…
```
````

## 数据表格 `data`

````markdown
```data title="12 档 delta 的 Sharpe 对比" bars="BTC,ETH" mark="Δ0.35" note="周频收益 × √52 年化。"
Delta | BTC  | ETH
Δ0.05 | 4.40 | 1.18
Δ0.35 | 3.43 | 2.19
```
````

| 属性 | 说明 |
| --- | --- |
| `title` | 表格标题 |
| `note` | 表下注释 |
| `bars` | 画横条的列名，逗号分隔；横条从 0 开始，负值另一种颜色 |
| `scale` | `shared`（默认，所有横条共用比例）或 `column`（每列各自缩放） |
| `mark` | 强调的行，按第一列的值匹配，逗号分隔 |

第一行是表头，`|` 分隔，成对的首尾外框 `|` 和 `---` 分隔行可有可无。单元格支持纯文本与行内 `$…$` 公式；单元格里的第一个数字决定横条长度（`+1.2 BTC`、`−3.4%`、`$64,395` 都能识别）。除第一列外，全是数字的列自动右对齐；不画横条的数字列中，末尾的括号附注（`(…)` 或 `（…）`）自动拆到下一行小字。

## 图表 `chart`

和 `data` 一样的表格写法：第一列是 x（`YYYY-MM-DD` 日期、数字或分类），其余每列是一条序列。构建时画成静态 SVG，悬停显示数值。默认的三条序列依次使用蓝色、粉色和灰色，随深浅色模式切换。

````markdown
```chart line title="累计 PnL" note="每周五入场。"
周五 | BTC | ETH
2022-09-02 | -0.001 | -0.006
2022-09-09 | 0.004 | 0.002
```
````

| 类型 | 说明 |
| --- | --- |
| `line` | 折线；x 是日期时末端标出数值 |
| `area` | 面积 |
| `bar` | 柱状；单序列正负两色，多序列并排 |
| `scatter` | 散点，三列：标签 \| x \| y |

| 属性 | 说明 |
| --- | --- |
| `title`、`note` | 标题、图下注释 |
| `panels="true"` | 每条序列一格，各自 y 轴，共用 x 轴 |
| `mirror="true"` | 两条柱状序列背对背，第二条向下 |
| `diag="true"` | 散点加 y = x 参考线 |
| `mark` | 要标注的散点标签，逗号分隔 |
| `ref` | 竖直参考线的 x 值，逗号分隔 |
| `xfmt`、`yfmt` | printf 格式，如 `yfmt="%.0f%%"` |
| `xscale` | x 先乘以它再按 `xfmt` 格式化，如 `xfmt="$%.0fk" xscale="0.001"` |

## 动态图表 `echarts`

需要动画、悬停、图例开关，或者 `chart` 画不了的类型时用。主题已经配好颜色的类型：折线、柱状、散点、饼/环、热力图（含日历热力图）、桑基、树图、漏斗、雷达、箱线、K 线、仪表盘。其他类型或组件（如旭日图、`dataZoom`）还没有配色，构建会报“colors not from a var(--token)”，要先在 `templates/js/chart-theme.js` 里给它们设好 token 颜色。正文是一个 [ECharts 6](https://echarts.apache.org/zh/option.html) 的 option，必须是合法 JSON：

````markdown
```echarts title="每周模型调用，按模型" note="截至 11 月 1 日。" height="320"
{
  "tooltip": {"trigger": "axis"},
  "legend": {},
  "xAxis": {"type": "category", "data": ["08-07", "08-14", "08-21"]},
  "yAxis": {"type": "value"},
  "series": [
    {"name": "DeepSeek", "type": "bar", "stack": "all", "data": [3154, 7664, 6590]},
    {"name": "Gemini", "type": "bar", "stack": "all", "data": [0, 0, 3223]}
  ]
}
```
````

| 属性 | 说明 |
| --- | --- |
| `title` | 必填，图上方的标题，也是读屏文字；图号 FIGURE n 自动编 |
| `note` | 图下的注释：数据来源、时间范围、口径 |
| `height` | 像素，160–720，默认 360；宽度跟随正文 |

- 构建时在无头 Chrome 里画成静态 SVG，没有 JS 时也看得到（按正文宽度画好再缩放，手机上字会很小；RSS 阅读器不认 `var(--…)`，颜色会丢）。页面上图滚进视口时 ECharts 接管，图表动画画出，可悬停、可点图例。
- 只能写 JSON，不能写函数：`formatter` 用字符串模板，如 `"{value}%"`、`"{b}: {c}"`；`tooltip.valueFormatter` 也写成模板 `"{value}%"`，页面会把它变成函数。其他只接受函数的选项不能用。
- 系列类型写错（如 `"barz"`）、`series` 为空、或者某个系列画不出来，构建都会失败。
- **颜色只能写 `var(--名字)`**：写 `#hex`、`rgb()`、`red` 这样的颜色名会构建失败，这样深浅色都对。颜色键（`color`、`borderColor`、`inRange.color` …）里还可以写 `transparent`、`none`、`inherit`、`auto`、`gradient`、`source`、`target`、`series`、`data` 等关键字。可用：`clay`（强调）、`clay-wash`、`clay-ink`、`stone`（对照的中性色）、`sky`、`olive`、`kraft`、`fig`，语义角色色 `blue`、`teal`、`orange`、`violet` 及其 `-wash`、`-ink`，示意图底色与线条 `panel`、`node`、`node-line`、`edge`，以及中性层级 `ink`、`body`、`muted`、`faint`、`line`、`grid`、`card`、`paper`、`wash`。
- 主题（`templates/js/chart-theme.js`）已经设好字体、坐标轴、网格、提示框、动画和系列配色，option 里不要再写这些样式。
- 不要写 ECharts 的 `title` 组件，标题用 `title` 属性。`grid`、`legend` 位置一般不用改。

## 科研数据图 `plot`

对数坐标、多面板小图、拟合线加置信带、蜂群/点阵、斜率图、阈值线这类“论文里的图”用它。正文是 JSON，描述一个或几个 [Observable Plot](https://observablehq.com/plot/) 面板；构建时在无头 Chrome 里用 Plot 0.6.17 画成静态 SVG，**页面不加载任何库**。每个面板画两遍：正文栏里的宽度和 390 px 手机上的宽度，所以手机上刻度字仍是 11px，不会跟着缩小。带 `tip` 的点悬停时显示数值（`templates/js/plot.js`，约 1 KB）。

````markdown
```plot title="最优模型大小随算力增长" note="点：抛物线最低点；带：90% 区间（200 次重采样）。"
{
  "cols": 2,
  "xlabel": "训练算力（FLOPs）",
  "legend": [
    {"label": "抛物线最低点", "color": "var(--ink)", "shape": "dot"},
    {"label": "公式", "color": "var(--teal)", "shape": "line"},
    {"label": "外推", "color": "var(--teal)", "shape": "dash"}
  ],
  "data": {
    "pts": [{"c": 3.6e18, "n": 1.1e8}, {"c": 4.6e20, "n": 1.25e9}],
    "fit": [{"c": 3.6e18, "n": 1.1e8, "lo": 1.0e8, "hi": 1.2e8, "seg": "fit"}, {"c": 1e21, "n": 1.9e9, "lo": 1.7e9, "hi": 2.1e9, "seg": "ext"}]
  },
  "panels": [
    {"title": "最优参数量 N*",
     "x": {"type": "log", "label": null, "tickFormat": "sci"},
     "y": {"type": "log", "label": null, "tickFormat": "si"},
     "grid": true,
     "marks": [
       {"mark": "areaY", "data": "fit", "x": "c", "y1": "lo", "y2": "hi", "fill": "var(--teal)", "fillOpacity": 0.15},
       {"mark": "line", "data": "fit", "filter": {"seg": "ext"}, "x": "c", "y": "n", "stroke": "var(--teal)", "strokeDasharray": "5 4"},
       {"mark": "dot", "data": "pts", "x": "c", "y": "n", "fill": "var(--ink)", "r": 4, "tip": ["c", "n"]}
     ]},
    {"title": "…第二个面板…", "marks": […]}
  ]
}
```
````

**整张图**（顶层）：

| 键 | 说明 |
| --- | --- |
| `panels` | 面板列表，1–16 个；只有一个面板时可以不写 `panels`，把面板的键直接写在顶层 |
| `cols` | 桌面上每行几个面板，1–5，默认 1 |
| `narrowCols` | 手机上每行几个，1 或 2，默认 1 |
| `data` | 命名数据集 `{"名字": [行, …]}`，mark 用 `"data": "名字"` 引用；几个面板共用一份数据时写在这里 |
| `legend` | 图例，画在标题下面：`{"label", "color": "var(--token)", "shape"}`，`shape` 是 `dot`、`line`、`dash`、`band`（浅色带）、`ramp`（同色深浅，表示一组有序的量） |
| `xlabel` | 几个面板共用的 x 轴名字，在整张图下面写一次 |

**面板**：Plot 的 `Plot.plot` 选项，只收这些键：`title`（面板小标题）、`height`（桌面高度，100–720，默认 1 列 320、2 列 260、3 列 220、4–5 列 200）、`narrowHeight`（手机高度，默认 240，两列 180）、`marks`，以及 Plot 的 `x y fx fy color opacity r symbol length grid inset* margin* facet clip`。宽度由列数决定，不能写。Plot 自己的 `title`、`caption`、`legend`、`style` 不能用：标题、图例由图本身画，字体和颜色跟随页面。

**mark**：`{"mark": 名字, …Plot 的 mark 选项}`，再加几个本组件的键：

| 键 | 说明 |
| --- | --- |
| `mark` | `dot line lineY areaY ruleX ruleY text barX barY rect cell tickX tickY link arrow frame linearRegressionY boxX density …`（Plot 的 mark 名） |
| `data` | 行的列表，或顶层 `data` 里的名字；`ruleY` 这类可以直接写数值列表 `[1e8]`；`frame` 可以不写 |
| `filter` | 只取这些行：`{"字段": 值}` 或 `{"字段": [值, …]}`，各条件同时成立 |
| `transform`、`with` | Plot 的变换和它的选项，如 `"transform": "dodgeY", "with": {"anchor": "middle"}`（蜂群图）、`normalizeY`、`windowY`、`binX`、`groupX`、`stackY` |
| `tip` | `true`（这一行的全部字段）或字段名列表：悬停时显示“字段 值”，每行一个 |

- JSON 不能写函数，所以通道只能写字段名或常量；派生量（百分比、归一化）先算好放进数据里。
- 刻度格式 `tickFormat` 是 [d3-format](https://d3js.org/d3-format) 字符串（`".0%"`、`"~s"`），另有两个简写：`"sci"` 写成 `1e19`，`"si"` 写成 `200M`、`2B`（十亿写 B，不写 d3 的 G）。对数轴默认的 SI 写法会出现 `10E`、`1Z`，算力这种量用 `"sci"`。
- 坐标轴默认不画刻度线（`tickSize: 0`），要网格写 `"grid": true`；y 轴名字由 Plot 横着画在左上角（`"label": null` 去掉）。
- Plot 按刻度字的长度估计边距；构建时会用页面字体量一遍，标签伸出去就自动加宽边距重画，一般不用写 `margin*`。
- **颜色**：`fill`、`stroke` 写 `var(--token)`（`figureTokens` 全部可用：`clay stone sky olive kraft fig teal blue orange violet` 及其 `-wash`/`-ink`，`ink body muted faint line grid card paper wash panel node node-line edge`）或字段名；按字段上色时，用 `"color": {"domain": [...], "range": ["var(--clay)", "var(--stone)"]}` 给每个值指定 token。`scheme`、`interpolate`、写死的颜色都会构建失败。有序的一组量用同一个 token 加 `strokeOpacity`/`fillOpacity`，配 `ramp` 图例：写常量最简单；写字段时 Plot 会把它再过一遍 opacity 比例尺，要原样使用字段里的 0–1 值就加 `"opacity": {"type": "identity"}`。`"white"`、`"red"` 这类颜色名，或者数据里带的颜色，画出来不是 token 时构建失败。
- 读屏器读的是图标题、面板小标题和 `note`，图本身对读屏器隐藏，所以结论要写进标题和 `note`。
- 常用写法：对数轴 `"x": {"type": "log"}`；斜率图 `"x": {"type": "point", "inset": 40}` 加 `line`（`z` 分组）、`dot`、终点的 `text`；阈值线 `ruleX`/`ruleY` 加一个 `text` 标签（`"frameAnchor": "left", "dy": -8`）；面板内分行 `fy`。
- 写错 mark 或变换名、引用不存在的数据集、Plot 画不出来（字段不存在通常不报错，只是画空，要自己看），构建都会失败并给出原因。
- 图要在 1280 和 390 两种宽度、深浅两种配色下都看过；没有 JS 和 RSS 里看到的是同样的静态图（RSS 里换成指向原文的链接）。

## 示意图 `mermaid`

流程、时序、状态、结构关系用 [Mermaid](https://mermaid.js.org/)，不要画 ASCII 图：

````markdown
```mermaid title="要不要接话" note="被点名不经过判断模型。"
flowchart TD
  M[群友消息] --> Q{被点名?}
  Q -- 是 --> A[主模型]
  Q -- 否 --> D[判断模型] -- 够格 --> A
```
````

属性只有 `title`（必填）和 `note`。构建时画成 SVG，配色跟随深浅色，页面上不加载任何脚本，节点一般不需要单独上色；要强调某个节点时，`style`/`classDef` 只能写 token，如 `style A fill:var(--clay-wash),stroke:var(--clay)`。语法错误会让构建失败并给出 Mermaid 的报错。正文栏约 700 px 宽，手机上约 324 px：比 520 px 宽的图在手机上横向滚动。流程图优先 `TD`（从上到下），一行写不下的节点文字会自动换行，节点控制在十个左右。

## 手绘示意图 `sketch`

Mermaid 自动排版不够用时（要并排对比、按比例画、画容器的层层嵌套、在一条色带上标位置），直接写 SVG。什么时候该画、怎么画得好，见 `post-diagrams` skill。样子学 Anthropic 工程博客的示意图：暖灰底板、细描边的节点、按角色上色的标签、细灰线加开口箭头、大量留白。

````markdown
```sketch title="前缀只追加，缓存才接得上" note="上：正确的投影；下：错误做法。"
<svg viewBox="0 0 704 180">
  <rect class="panel" x="0" y="0" width="704" height="180" rx="12"/>
  <text class="caps" x="24" y="30">只追加</text>
  <g class="node blue"><rect x="112" y="52" width="72" height="34" rx="4"/><text class="mid" x="148" y="69">system</text></g>
  <g class="node plain"><rect x="188" y="52" width="236" height="34" rx="4"/><text class="mid" x="306" y="69">历史消息</text></g>
  <path class="edge" d="M424 69 H470" marker-end="url(#arrow)"/>
</svg>
```
````

属性只有 `title`（必填）和 `note`。构建时只检查、不渲染，不需要 Chrome。

- **画布**：`viewBox="0 0 宽 高"`，宽一般就是 704（正文栏），高按内容定；`<svg>` 上不写 `width`/`height`/`class`/颜色，页面会自适应。
- **手机版**：手机正文栏只有约 324 px，704 宽的图会整体缩小到一半，小字看不清，并排的对比也挤成一团。所以稍复杂的图都在同一个代码块里再写第二个 `<svg>`：宽不超过 400 且比第一个窄（一般 340），把并排的东西改成上下排、把长标签换行。页面在 640 px 以下显示第二个，以上显示第一个。只有一个 `<svg>` 时，手机上整体缩小显示。
- **只能用画图元素**：`g rect circle ellipse line path polyline polygon text tspan tex defs marker use symbol clipPath title desc image`。`script`、`style` 属性、手写的 `foreignObject`、渐变、事件属性、外部链接都会让构建失败。
- **图内公式 `<tex>`**：示意图里遇到上下标、根号、分式、范数、转置矩阵（如 $Q = X W_q^\top$、$\hat{m}_t / \sqrt{\hat{v}_t}$）时，不要用缩微 Unicode 字符拼凑，改用 `<tex class="mid" x="172" y="70">Q = X W_q^\top</tex>`。`x`、`y` 必填且与 `<text>` 坐标语义一致（默认左对齐并垂直居中，`mid` 水平垂直双居中，`end` 右对齐；可选 `width`、`height` 指定最大边界框自动等比缩入；可选 `small`、`mute`、`accent`、`blue`、`teal`、`orange`、`violet`、`clay`、`display`，也自动继承外层 `.node.blue` 等角色色）。构建时经 MathJax `tex2svg` 编译为纯矢量 SVG 直接嵌在画布内（无 `foreignObject`）。此外，`sketch` / `plot` / `echarts` / `mermaid` / `data` 的 `title`、`note`，以及 `plot` 的面板 `title`、`legend.label`、`xlabel`（JSON 字符串里反斜杠需双写如 `$\\varphi(\\sigma)$`）和 `data` 的单元格也支持行内 `$…$` 公式。
- **颜色用 class**，需要时 `fill`/`stroke` 写 `var(--token)`（同 echarts 的 token 表，另有 `panel node node-line edge` 和 `blue teal orange violet` 及其 `-wash`、`-ink`、`clay-ink`），写死的颜色会构建失败。
- **图片**：`<image href="../images/x.jpg" x y width height/>` 嵌一张本地图片（路径和 Markdown 图片一样，相对于文章；`width`、`height` 必填，可加 `preserveAspectRatio="xMidYMid slice"` 裁切填满）。图片走普通图片流水线转成 WebP，标签、箭头、框全用矢量画在图片外面或上面，不要烤进图片里；样本网格先合成一张图再嵌进来。远程地址和 `data:` 会构建失败。手机版的 `<svg>` 可以再嵌同一张图。
- **id 会自动加上图的前缀**，`url(#id)` 和 `href="#id"` 跟着改；`marker-end="url(#arrow)"` 是现成的开口箭头，不用自己定义。

| class | 用在 | 样子 |
| --- | --- | --- |
| `panel` | 背景 `rect` | 暖灰底板，不描边；左右对比就画两块 |
| `window` | `rect` | 虚线圆角框：上下文窗口、沙箱、一组东西的边界 |
| `node` | 包住 `rect`+`text` 的 `g` | 暖灰填充、深灰细描边的节点 |
| `node plain` / `blue` / `teal` / `orange` / `violet` / `clay` | 同上 | 白底；或按角色上色：blue=system prompt/指令，teal=文档/产出/好的结果，orange=工具，violet=记忆/附注，clay=输入输出（配 `rx` 画成胶囊） |
| `edge`、`edge dash`、`edge hot` | `path`/`line` | 1.25px 灰线；虚线=可选/并行；clay=出问题的地方 |
| `caps` | `text` | 等宽小号、自动转大写，只用于板块标题，如“preprocessing” → PREPROCESSING；用户名、路径、参数这类区分大小写的名字不要放进去，用 `small` |
| `small`、`b`、`mid`、`end`、`ink`、`mute`、`accent` | `text` | 11px 灰色说明、加粗、居中、右对齐、正文墨色、次要灰、clay 强调色 |
| `mono` | `text` | 11.5px 等宽，用来画请求原文、代码、哈希这类“原样”的内容 |
| `glyph` | `circle` | 模型图标的小圆点（几个点排成网格） |

画法：
- 先定网格：行高 34、节点间距 4–24、板块内边距 24；同一行的节点底边对齐，文字 `y` 取节点中线（`text` 已经垂直居中）。
- 中文 13px 一个字约 13px 宽，英文和数字约 8px；先算好文字宽度再定节点宽度，留 12px 以上左右余量。
- 连线用直角折线 `M x y H x2 V y2`，箭头指向节点边缘外 2–4px。
- 一张图讲一件事：对比就并排两块 `panel`，流程就一条主线，层级就嵌套 `window`。
- 写完一定在浏览器里看：深浅两种配色、1280 和 390 两种宽度（390 时看到的是手机版），文字不出框、不压线。

## 视频片段 `video`

动起来才看得懂的过程（曲面被一个平面扫过、训练中的样本一步步变清楚）用一段静音短片，不要用 GIF：

````markdown
```video title="iso-FLOP 平面扫过损失曲面" note="渲染：Blender；3.4e18 → 1e21 FLOPs。" autoplay="true"
../images/scaling/surface.mp4 | 一个蓝色平面沿算力轴扫过橙色的损失曲面，最优点连成一条脊线
../images/scaling/surface-poster.jpg
```
````

- 第一行 `片段 | 它演示了什么`（必填，读屏器读的就是这句），`.mp4`（H.264，兼容最好）或 `.webm`；第二行是海报图，走普通图片流水线，也决定播放器的宽高比，所以页面不跳。片段原样发布到 `/images/<哈希>.mp4`，不能超过 25 MB（Cloudflare Pages 的上限），一般压到 1–3 MB。
- 片段在读者点播放之前一个字节都不下载（`preload="none"`），页面只多一张海报图。
- `autoplay="true"`：静音循环，滚到一半在屏幕上时自动播放、离开时暂停（`templates/js/video.js`）；读者设了“减少动态效果”时不自动播；读者自己按了暂停就不再自动播。不写时是普通的点播视频。没有 JS 时浏览器自带的控件照样能播。
- 属性：`title`（必填，图号自动编）、`note`、`autoplay`。片段不要有声音，不要有烤进画面的字幕；说明写在 `note` 和正文里。

## 帧条 `frames`

一排视频帧或照片，每张下面写模型给的 P(present)（数字加一条细横条），P 不低于阈值的帧在图上画出模型的框，低于阈值的帧变灰、不画框。纯 HTML/CSS，框按百分比定位，任何宽度都压在图上；图片走和普通图片一样的流水线（WebP、宽高、`srcset`、懒加载）。

````markdown
```frames title="同一个问题，问 6 帧" q="问：the big white rabbit" note="Glance-4B-preview，MPS fp32。帧来自 Big Buck Bunny（© Blender Foundation，CC BY 3.0）。" cols="6"
../images/glance/bbb-0042.jpg | 0:42 | 0.99 | 212,88,520,402 | 兔子
../images/glance/bbb-0100.jpg | 1:40 | 0.03 | | 不在
```
````

每行 `图片 | 标签 | P | x1,y1,x2,y2 | 说明`：图片路径和普通图片一样（相对于 Markdown 文件）；标签一般是时间；P 是 0–1 的数；框是图片像素坐标（模型的原始输出），可以空着；说明可省略。

| 属性 | 说明 |
| --- | --- |
| `title` | 必填，图上方的标题；图号 FIGURE n 自动编 |
| `q` | 标题下的一行小字，写问的是什么 |
| `note` | 图下注释：模型、采样方式、**素材来源和许可** |
| `cols` | 每行几张，1–8，默认全部排一行；手机上最多 3 张 |
| `threshold` | 画框的阈值，开区间 `(0, 1)`，默认 0.5 |
| `size` | 框所在的像素尺寸，如 `size="854x480"`；默认是图片文件自己的尺寸（构建时最宽 1600 px，原图更宽时要写） |

- 图片的替代文字由标签、P 和说明拼成。
- 只放有再发布许可的素材，在 `note` 里署名；评测集里只许用于评测的视频不要截帧。
- 每帧的数字必须是模型真实输出，`note` 写清模型、设备和采样间隔。

## 案例卡片 `cases`

把统计结论落到具体题目上：每张卡片是一道题、标准答案和各个模型的回答，答对的绿色加 ✓，答错的红色加 ✗，附注灰色加 ·（没有 CSS 的 RSS 阅读器里也分得清）。纯 HTML/CSS。

````markdown
```cases title="看到了，但看错了" note="来源：video/analysis/trace_labels.json。"
## ALLVB_2121 电影 · 感知
tag: 看错了
q: What colour is the man's shirt?
答案 | ok | (E) purple
Claude Opus 5.5 | bad | (C) red
备注 | note | 9/21 个 agent 选了 red
```
````

- `## ` 开始一张卡片，第一个词用等宽字（题号），其余是灰色说明。
- `tag:` 右上角的红色标签（错误类型）；`q:` 题目，加粗；`image:` 左侧 112 px 的方形缩略图（手机上 72 px），走普通图片流水线。三者都可省略，图片只放有再发布许可的素材。
- 其余每行 `谁 | ok/bad/note | 回答`，每张卡片至少一行。
- 属性只有 `title`（必填，图号自动编）和 `note`。

## 轨迹节选 `trace`

agent 运行记录的一段节选，关键的几行旁边写批注。等宽的“终端”面板，按类型上色，长输出自动折叠，`<details>` 折叠，不需要 JS。

````markdown
```trace title="评测框架报错时，答案已经写好了" note="GPT-6-Astra 在 Video-Index v1.1 Video-MME_2411 上的运行，节选。"
user | Which of the following …
cmd | ffmpeg -i video.mp4 -vf fps=1/8 sheet.jpg
fold | 中间 6 次工具调用
out | …
end
ans | {"answer_letter": "A"}
note | 答案已经写在最后一条消息里，而且是对的
error | technical_error: unfinished tool activity at turn completion
```
````

- 每行 `类型 | 文本`，只按第一个 `|` 切分，所以命令里的管道符原样保留。类型：`user`（题目）、`cmd`（命令，显示 `$`）、`out`（输出，灰色）、`tool`、`say`（agent 说的话）、`ans`（答案，绿色）、`error`（红色）。
- 以两个空格开头的行接在上一条后面（多行输出）；超过 6 行的条目只显示前 3 行，其余点开看。
- `note | 批注` 写在它批注的那一条后面，每条最多一个；有批注的行整行浅色高亮，批注在右侧（手机上在下面）。
- `fold | 摘要` 到单独一行 `end` 之间的条目折叠起来，只显示摘要；不能嵌套。
- 文本必须是原始记录（可以截断，用 `…` 标出），`note` 写清模型、题目和来源。属性只有 `title`（必填，图号自动编）和 `note`。

## 图表风格

图的样子参考 Anthropic 博客的图：安静、只强调一件事、数字直接写在图上。

- **一张图只说一个结论**，标题写成那个结论或者它回答的问题，`note` 写来源、时间范围和口径。数据必须是真实的，换算或假设要在 `note` 里说明。
- **只强调一个系列**：要读者看的那个用 `var(--clay)`，对照组用 `var(--stone)`；多个系列地位相同时才用默认配色。柱子突出单根时，在那根数据上写 `{"value": 25, "itemStyle": {"color": "var(--clay)"}}`，其余设为 `stone`。
- **直接标注，少用图例**：柱状图加 `"label": {"show": true, "position": "top"}`（横向用 `"right"`）；折线加 `"endLabel": {"show": true, "formatter": "{a}"}`，并把 `grid.right` 调大到能放下名字。只有两三个系列且没有直接标注时才用 `legend`。
- 阈值、事件用 `markLine` / `markArea` 标在图上，标签写清是什么（如“压缩阈值 110K”）。
- 坐标轴带单位（`"axisLabel": {"formatter": "{value}K"}`、`"name"`），大数换成千或百万。
- 手机上正文栏只有约 324 px：分类标签要短（“命中 85%”而不是“缓存命中率 85%（实测）”），细节放进 `note`；横向柱状图的分类名尤其要短，不然柱子会被挤得很窄。
- 数据来自某个快照或时间段时，`note` 写明截止时间；同一篇里和别的表口径不同时，说清差在哪里。
- 不要 3D、渐变、阴影、圆角大柱子，不要双 y 轴硬凑两个无关的量（两组量纲不同的数据用两个 `grid` 上下排）。

选组件：要读精确数值、或者行数多 → `data`；对数轴、多面板、拟合加置信带、蜂群点阵、斜率图这类科研数据图 → `plot`；图片加标注 → `sketch` 里放 `<image>`；动起来才看得懂的过程 → `video`；模型对一组图片或视频帧的判断 → `frames`；具体的失败案例 → `cases`；agent 运行记录 → `trace`；几个关键数字 → `stats`；要动画、交互或其他图形 → `echarts`；`echarts` 也做不到、需要读者自己操作的 → `widget`；简单的静态线/柱且不想加载脚本 → `chart`；普通的关系和流程 → `mermaid`；要讲清一个结构（对比、比例、嵌套、色带上的位置）→ `sketch`。

## 交互图 `widget`

别的组件都做不到、非得让读者自己拖、点、切换才看得懂的图（滑块调阈值、时间轴拖动、切换几种设置看结果怎么变），用这篇文章自己的脚本画。脚本只做增强：构建时放一张静态图，没有 JS、RSS 阅读器和首屏看到的都是它。

````markdown
```widget src="../widgets/glance/hero.js" title="拖动阈值，看框出现和消失" note="数据来源、模型、素材许可。"
../images/glance/hero.png | 静态图的替代文字：图上画了什么
../images/glance/hero-narrow.png
```
````

| 属性 | 说明 |
| --- | --- |
| `src` | 必填，相对于 Markdown 文件的 ES module，必须在 `content/` 下某个文件夹里，一般是 `content/widgets/<名字>/xxx.js` |
| `title` | 必填，图上方的标题；图号 FIGURE n 自动编 |
| `note` | 图下注释 |

- 正文第一行写 `图片 | 替代文字`（省略替代文字时默认用 `title`），可选的第二行写 640 px 及以下显示的手机版图片路径（`<picture>` 共用第一行的替代文字）。静态图走普通图片流水线，下面自动加一行“这是静态截图，开启 JavaScript 后可以操作。”（交互图画出来后隐藏）；最好就是交互图默认状态的截图（浅色、正文宽度 704 px 和 390 px 各截一张），这样换成交互图时页面不跳。
- 构建把 `src` 所在的**整个文件夹**发布到 `/widgets/<文件夹名>-<内容哈希>/`（以 `.` 开头的文件除外）。文件夹里只能放 `.js .json .css .webp .png .jpg .jpeg .svg .woff2`，不能有符号链接，否则构建失败，原始输出和生成脚本放在别处。模块可以用相对地址 `import`、`fetch` 同文件夹里的其他文件（数据 JSON、精灵图）；任何文件变了网址就变，可以永久缓存。同一个文件夹可以给几张图共用，每张图一个入口模块。
- 静态图以低优先级加载，不和正文、字体抢网络。页面 load 之后、浏览器空闲时，图快滚进视口（提前 600 px）时，`templates/js/widget.js` 先加载同文件夹的 `style.css`（构建发现文件夹里有它，才让页面去取），再 `import()` 模块，调用它的默认导出：`export default async (stage, { figure, base }) => { … }`。`stage` 是一个空的 `div`，模块往里画；`base` 是文件夹的网址。返回（或 resolve）之后静态图隐藏、交互图显示；抛出异常就保留静态图。
- 文件夹里 `.js`、`.json` 的文字会并进这篇文章的字体子集，所以脚本里写的中文用的还是正文字体。
- 模块自己负责：颜色只用 `var(--token)`（深浅色跟着切换，主题切换时不用重画）；`prefers-reduced-motion` 时不做动画；键盘能操作（`button`、`input type=range`）；390 px 宽也成立；不请求任何第三方网址，用到的库放进文件夹里并核对许可。
- 数据必须是真实输出，预先算好放进 JSON；页面上只做筛选和插值，不跑模型。

## 指标卡 `stats`

````markdown
```stats title="周末卖方策略" meta="Deribit · 208 周" note="单利，币本位。"
## BTC 单利币本位
总收益 | +1.166 | +116.6%
胜率 | 81.25% | 169 / 39 周
```
````

`## ` 开始一组（带括号时括号前加粗，中文或大写代号后接说明时首段加粗，纯英文词组整行加粗）；每组按条目数自动排成 1–4 列。其余每行是 `标签 | 数值 | 说明`（说明可省略）；以 `+` 开头的数值用强调色。属性：`title`、`meta`（标题右侧的小字）、`note`。

指标卡使用纯文本，可以直接写美元金额（如 `费用 | $1.43 | 预算 $1.00–$1.50`）。要在单元格里显示竖线，用 `\|`。

## 行情卡

单独一段写：

```markdown
::tv BINANCE:BTCUSDT 比特币 interval=W height=480
```

或只写 `$BTC`、`$NASDAQ:AAPL`。常见币种（BTC、ETH、SOL……）自动对应 Binance 的 USDT 交易对。生成一张带 TradingView 链接的卡片，读者点击按钮后才加载实时图表。`interval` 默认 `D`，`height` 默认 420。

## Anki 复习卡片 `# Cards`

文章末尾（如 `## 参考资料` 之后）可放一个一级标题 `# Cards`，按 `anki-card-authoring`（v1.0.0）契约书写复习卡片，多张卡之间用单独一行 `---` 分隔。Obsidian 中由 `obsidian-anki-sync` 同步至 Anki；博客构建时自动渲染为末尾**默认折叠**的自测卡片区（不污染正文目录、不计入预计阅读时长、不进入 RSS 全文）。

````markdown
# Cards

type: cloze
tags: ML/Optimizer
uuid: 11111111-2222-4333-8444-555555555555

## RMSNorm 径向正交性

对任意输入 $x \in \mathbb{R}^D$，`RMSNorm` 的反向梯度恒满足 **$x^\top \nabla_x L = 0$**，原因是前向具有 **{{c1::正标量尺度不变性}}**，且回传梯度自带 **{{c2::$1 / r(x)$}}** 阻尼因子。

Extra
因此 `RMSNorm` 的缩放参数 $\gamma$ 通常设 `weight_decay = 0.0`。

---

type: basic
tags: ML/Optimizer
uuid: 66666666-7777-4888-8999-aaaaaaaaaaaa

## 耦合 L2 与 AdamW 解耦衰减

Front
为什么在 `Adam` 中把 $\lambda \theta$ 加进梯度不等价于等比例权重衰减？

Back
预条件矩阵 $P_t = \mathrm{diag}(\sqrt{\hat{v}_t}) + \epsilon I$ 非标量单位阵，耦合惩罚项实际变成 $\theta^\top P_t^{-1} \theta$，导致历史梯度越大的坐标衰减越弱。
````

- 支持 `cloze`（点击 `[c1]` 切换同卡同编号全部挖空，全部揭晓后展开 `Extra`）与 `basic` / `reversed`（点击展开 `Back` 答案），顶部带“全部显答 / 全部遮盖”工具条；无 JS 时自动展开全部答案。
- 避免 Dataview 行内字段冲突：非代码块行中不要把 `{{c1::...}}` 放在半角括号 `(...)` 或 `[...]` 内（中文用全角 `（...）`），也不要用反引号直接包裹 `{{c1::...}}`。

