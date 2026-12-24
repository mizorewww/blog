# 雨夹雪 · mizorewww

用 Go 生成的双语个人网站。首页按日期列出文章，小记在 `/notes/`，关于我和简历共用 `/resume/`，原来的 `/about/` 仍可访问。正文用 Markdown 写，公式、图表和字体子集在构建时生成，关闭 JavaScript 也能阅读。

文章和小记各有全文订阅源 `/feed.xml` 和 `/notes/feed.xml`。搜索覆盖两者。点击文章标题下的 BibTeX 直达文末，可复制或下载英文引用。缺少英文版时，可以在 `site.json` 的 `citationTitles` 中按文章 slug 填写英文题名。关于我和引用使用实名，其他页面使用网名。

文章里能用的组件见 [`.claude/skills/post-components/SKILL.md`](.claude/skills/post-components/SKILL.md)。

## 关于页的 GitHub 数据

GitHub Actions 在部署前和每两小时运行一次 `scripts/github_stats.py`。两个列表各取 Star 最多的三个公开仓库，排除 fork 和已归档仓库。外部项目要求作者有已合并的 PR，查找范围与个人主页 README 相同，最多取 500 个已合并 PR。提交数来自 GitHub 按作者和仓库检索的 commit 数。

定时任务只在数据有变化或缓存失效时部署，不会往 main 写提交。普通构建用 `templates/github.json` 的静态快照，不访问 GitHub。本地需要刷新时，在已登录 `gh` 的环境运行 `uv run --no-project scripts/github_stats.py` 后重新构建。

## 环境

- Go 1.26 或更新版本（见 `go.mod`）。
- [uv](https://docs.astral.sh/uv/)：只有新图片或改动过的图片需要，用来压缩图片。
- Google Chrome（或 `uv run --with playwright==1.64.1 playwright install chromium`）：只有新的或改动过的 ` ```echarts ` / ` ```mermaid ` / ` ```plot ` 图需要，`scripts/render-figures.py` 在无头浏览器里把它们画成 SVG，结果缓存在 `.cache/figures/`。第一次画 Mermaid 或 Plot 图时会下载固定版本、校验过哈希的 mermaid.js 或 d3 + Observable Plot 到 `.cache/vendor/`，它们只在构建时运行，不会发布到页面上。

所有命令都在仓库根目录运行。

## 构建

```sh
go run ./src                                            # 构建到 public/，网址取 site.json 的 url
go run ./src -url https://example.com/blog              # 换成别的网址，支持子路径
go run ./src -url http://localhost:8080 -serve localhost:8080   # 构建并在本机预览
go run ./src -drafts -url http://localhost:8080 -serve localhost:8080   # 预览时包含草稿
```

| 参数 | 作用 |
| --- | --- |
| `-url` | 覆盖 `site.json` 的站点网址，用于 canonical、RSS、sitemap 等绝对地址 |
| `-serve` | 构建完成后在这个地址启动预览服务器；修改内容后重新运行 |
| `-drafts` | 同时构建元数据里有 `draft: true` 的文章和小记 |

构建失败时（元数据、公式、表格、图片或站内链接有错）不会改动上一次的 `public/`。把 `public/` 上传到任意静态托管即可；Cloudflare Pages 会读取其中的 `_headers` 和 `_redirects`。

## 小记

```sh
go run ./src note                          # 新建今天的空白小记，输出路径
go run ./src note "标题"                   # 可选标题
go run ./src note -en -date 2026-12-24     # 指定语言和日期
```

在生成的 `content/notes/YYYY-MM-DD.md` 里直接写 Markdown。同日第二篇起自动加 `-2`、`-3`。英文版在 `content/notes/en/`，与中文同名即可互相切换。没有正文的小记不发布。列表每页显示七篇全文。

小记也可以配一句引文。和文章一样，`-subtitle` 限一行、最多 30 个字符，`-subtitle-source` 和 `-subtitle-url` 填出处和原文链接。直接编辑文件时，对应的 YAML 字段是 `subtitle`、`subtitle_source`、`subtitle_url`。

## 新建文章

```sh
go run ./src new "Hello Go"                     # content/posts/hello-go.md
go run ./src new -slug hello-world -description "一句话摘要。" -tag 随笔 "你好，世界"
go run ./src new -h                             # 全部参数
```

| 参数 | 作用 |
| --- | --- |
| `-title` | 标题，也可以作为最后一个参数直接给出 |
| `-subtitle` | 可选副标题，单行，含标点和空格最多 30 个字符 |
| `-subtitle-source` 和 `-subtitle-url` | 引用原句时填写作者、作品和原文链接，原创副标题省略这两个参数 |
| `-slug` | 文件名和网址，只能用小写字母、数字和连字符；缺省时从英文标题生成，纯中文标题用时间戳 |
| `-description` | 搜索和分享用的摘要，文章标题下只显示副标题 |
| `-tag` | 分类 |
| `-date` | 发布日期 `YYYY-MM-DD`，默认今天 |

参数要放在标题前。同名文件已存在时报错，不会覆盖。生成的文章使用 `---` 包围的 YAML Front Matter，正文模板是 `templates/post.md.tmpl`。

## 测试

```sh
go test ./...                                   # 单元测试和完整构建测试
sh scripts/lighthouse.sh http://localhost:8080  # 在预览运行时测量每篇文章的 Lighthouse 性能分
```
