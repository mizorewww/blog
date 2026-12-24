package main

import (
	"github.com/yuin/goldmark"
)

// Lang is one language edition of the site. Chinese lives at the root, the
// others under /<code>/; a post in content/posts/<code>/ belongs to that edition
// and is the translation of the root post with the same slug.
type Lang struct {
	Code, Base, HTML, OG string
	UI                   UI
}

type CitationLabels struct {
	Cite, Copy, Copied, Failed, Download string
}

// The full citation interaction stays in English in every edition.
var citationLabels = CitationLabels{"Cite", "Copy", "Copied", "Copy failed", "Download"}

// UI holds the interface text of one edition. Printf verbs take counts.
type UI struct {
	Citation                                                                                      CitationLabels
	Notes, NoNotes, Older, Newer                                                                  string
	Title, Description, Skip, Nav, Resume, Tags, Search, Categories, Read, Updated, TOC           string
	Previous, Next, Adjacent, Elsewhere, Theme, Top, Empty, BackHome                              string
	Category, Tag, TagsTitle, SearchLabel, SearchFound, SearchNone, SearchError, SearchNoJS, Copy string
	Name, ResumeDesc, School, Degree, Print                                                       string
	Fields                                                                                        []string
	ResumeTitle, Bio, Experience, Role, Harness, Latency, HistoryRead                             string
	OpenSource, AuthorRole, Contributor, Laya, Rayon, GPUI, Skills                                string
	Contact, Group, JoinGroup, EmailLabel, ShowKey, HideKey, CopyKey, DownloadKey                 string
	Support, CoffeeLabel, EVMHint, CopyAddr                                                       string
	Copied, CopyFailed, ListSep                                                                   string
	History, Source, License, LicenseText                                                         string
	Switch, SwitchLang                                                                            string
	NotFoundTitle, LiveChart, WidgetStill, Moved, FigureInPost, BackToText                        string
	CardsTitle, CardsMeta, CardsRevealAll, CardsHideAll, CardShowBack, CardExtra                  string
}

// markdowns holds one renderer per edition, keyed by Lang.Code.
var markdowns = map[string]goldmark.Markdown{}

func init() {
	for _, l := range languages {
		markdowns[l.Code] = newMarkdown(l.UI)
	}
}

// markdown is the edition's renderer; a post outside any edition uses the default one.
func (l *Lang) markdown() goldmark.Markdown {
	if l == nil {
		return markdowns[languages[0].Code]
	}
	return markdowns[l.Code]
}

func uiForMarkdown(md goldmark.Markdown) UI {
	for _, l := range languages {
		if markdowns[l.Code] == md {
			return l.UI
		}
	}
	return languages[0].UI
}

const englishName = "Zexuan Gao"

var languages = []Lang{
	{"zh", "", "zh-CN", "zh_CN", UI{
		Title: "雨夹雪", Description: "雨夹雪（mizorewww）写的机器学习、开源工具与生活随笔。",
		Notes: "小记", NoNotes: "暂无小记。", Older: "← 更早", Newer: "更新 →", Skip: "跳到正文", Nav: "站点", Tags: "标签", Search: "搜索", Categories: "分类",
		Read: "%d 分钟阅读", Updated: "更新于 %s", TOC: "目录",
		Previous: "← 上一篇", Next: "下一篇 →", Adjacent: "相邻文章", Elsewhere: "其他地方", Theme: "切换深浅色", Top: "回到顶部",
		Empty: "暂无文章。", BackHome: "← 回到首页",
		Category: "分类", Tag: "标签", TagsTitle: "分类与标签",
		SearchLabel: "标题、正文、标签", SearchFound: "找到 %d 篇", SearchNone: "没有找到结果", SearchError: "搜索暂不可用，请按回车重试。", SearchNoJS: "搜索需要开启 JavaScript。", Copy: "复制",
		Citation: citationLabels, Name: "高泽轩", Resume: "关于我", ResumeTitle: "关于我与简历", School: "上海电力大学", Degree: "本科一年级", Print: "打印简历 / PDF",
		ResumeDesc: "高泽轩（雨夹雪，mizorewww），上海电力大学本科生。做 AI 产品和开发工具，曾在 PrismShadow 参与 PenguinHarness 开发，是 Laya-MLX、Laya-CoreML 和 Rayon 的作者。",
		Bio:        "我做 AI 产品和开发工具。初中时，我独立做过一款 SaaS，从写代码、管服务器到向用户收费，都自己来。这里写我做软件时遇到的问题，也写生活。",
		Experience: "实习", Role: "软件工程实习生", Harness: "我负责设计 Agent 对话、工具调用和任务管理界面，也为企业客户独立开发了招聘 Agent。",
		Latency: "在 5,000 个会话的测试中，我把会话列表的首次加载时间从 33 秒降到 1.4 秒。", HistoryRead: "在 30,000 步模拟任务中，服务端重复读取历史记录从 16 秒降到约 50 毫秒。",
		OpenSource: "开源", AuthorRole: "作者", Contributor: "核心贡献者",
		Laya:   "把 Laya 决策模型移植到 Apple Silicon，支持本地推理、批处理和 MCP。在 M3 Max 的短输入测试中，使用神经网络引擎的端到端延迟为 4.98 毫秒。",
		Rayon:  "我把管理服务器时常用的 SSH 终端、文件传输、远程编辑和资源监控做进了一个原生 macOS 应用。监控无需在服务器上另装程序。",
		GPUI:   "参与文本编辑器、交互组件和无障碍功能开发。在一次编辑器重绘测试中，语法高亮提速 39.2 倍，堆分配从 513 次降到 1 次。",
		Skills: "技术", Fields: []string{"Rust", "Python", "TypeScript", "Swift", "React", "GPUI", "MLX", "Core ML", "MCP", "Linux"},
		Contact: "联系", Group: "群组", JoinGroup: "加入 Telegram 群组", EmailLabel: "邮箱",
		ShowKey: "查看公钥", HideKey: "收起公钥", CopyKey: "复制公钥", DownloadKey: "下载公钥",
		Support: "赞赏", CoffeeLabel: "咖啡", EVMHint: "BSC · ETH · ARB · POL 等 EVM 链", CopyAddr: "复制地址",
		Copied: "已复制", CopyFailed: "复制失败", ListSep: "、",
		History: "修改记录", Source: "源文件", License: "许可",
		LicenseText: "除另有说明，采用 ",
		Switch:      "EN", SwitchLang: "en",
		NotFoundTitle: "页面未找到", LiveChart: "实时图表", WidgetStill: "这是静态截图，开启 JavaScript 后可以操作。", Moved: "已移动", FigureInPost: "（图见原文）", BackToText: "回到引用处",
		CardsTitle: "Anki 复习卡片", CardsMeta: "%d 张卡片 · 点击展开自测", CardsRevealAll: "全部显答", CardsHideAll: "全部遮盖", CardShowBack: "显示答案", CardExtra: "补充解析",
	}},
	{"en", "/en", "en", "en_US", UI{
		Title: "mizorewww", Description: "Writing by mizorewww on machine learning, open-source tools and life.",
		Notes: "Notes", NoNotes: "No notes yet.", Older: "← Older", Newer: "Newer →", Skip: "Skip to content", Nav: "Site", Tags: "Tags", Search: "Search", Categories: "Categories",
		Read: "%d min read", Updated: "Updated %s", TOC: "Contents",
		Previous: "← Previous", Next: "Next →", Adjacent: "More posts", Elsewhere: "Elsewhere", Theme: "Toggle dark mode", Top: "Back to top",
		Empty: "No posts yet.", BackHome: "← Home",
		Category: "Category", Tag: "Tag", TagsTitle: "Categories & tags",
		SearchLabel: "Titles, text, tags", SearchFound: "%d found", SearchNone: "Nothing found", SearchError: "Search unavailable. Press Enter to retry.", SearchNoJS: "Search requires JavaScript.", Copy: "copy",
		Citation: citationLabels, Name: englishName, Resume: "About", ResumeTitle: "About & Resume", School: "Shanghai University of Electric Power", Degree: "First-year undergraduate", Print: "Print resume / PDF",
		ResumeDesc: "Zexuan Gao (mizorewww), undergraduate at Shanghai University of Electric Power. Former software engineering intern at PrismShadow and author of Laya-MLX, Laya-CoreML and Rayon.",
		Bio:        "I build AI products and developer tools. In middle school I ran a SaaS business on my own, from writing the code and managing servers to billing customers. I write here about software and life.",
		Experience: "Experience", Role: "Software engineering intern", Harness: "I designed the interfaces for agent conversations, tool calls and task management. I also built a recruiting agent for an enterprise client.",
		Latency: "I cut initial load time for a list of 5,000 sessions from 33 to 1.4 seconds.", HistoryRead: "On a simulated 30,000-step task, I cut repeat reads of task history on the server from 16 seconds to about 50 ms.",
		OpenSource: "Open source", AuthorRole: "Author", Contributor: "Core contributor",
		Laya:   "I ported the Laya decision model to Apple Silicon for local inference, batch processing and MCP. Short inputs took 4.98 ms end to end on the M3 Max Neural Engine.",
		Rayon:  "A native macOS app that brings together the tools I use to manage servers. It includes an SSH terminal, file transfers, remote editing and live monitoring without a remote monitoring agent.",
		GPUI:   "I worked on the text editor, UI components and accessibility. In an editor redraw benchmark, I sped up syntax highlighting 39.2× and reduced heap allocations from 513 to one.",
		Skills: "Tools", Fields: []string{"Rust", "Python", "TypeScript", "Swift", "React", "GPUI", "MLX", "Core ML", "MCP", "Linux"},
		Contact: "Contact", Group: "Group", JoinGroup: "Join my Telegram group", EmailLabel: "Email",
		ShowKey: "Show key", HideKey: "Hide key", CopyKey: "Copy key", DownloadKey: "Download key",
		Support: "Support", CoffeeLabel: "Coffee", EVMHint: "BSC · ETH · ARB · POL and other EVM chains", CopyAddr: "Copy address",
		Copied: "Copied", CopyFailed: "failed", ListSep: ", ",
		History: "History", Source: "Source", License: "License",
		LicenseText: "Unless otherwise noted, ",
		Switch:      "中文", SwitchLang: "zh-CN",
		NotFoundTitle: "Page not found", LiveChart: "Live chart", WidgetStill: "A still picture: turn on JavaScript to use it.", Moved: "Moved", FigureInPost: "(See the figure in the post.)", BackToText: "Back to citation",
		CardsTitle: "Anki Review Cards", CardsMeta: "%d cards · click to review", CardsRevealAll: "Reveal all", CardsHideAll: "Hide all", CardShowBack: "Show answer", CardExtra: "Extra",
	}},
}
