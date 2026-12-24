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

// UI holds the interface text of one edition. Printf verbs take counts.
type UI struct {
	Notes, NoNotes, Older, Newer                                                                                string
	Title, Description, Skip, Nav, Resume, Tags, Search, Categories, Read, Updated, TOC                         string
	Previous, Next, Adjacent, Elsewhere, Theme, Top, Empty, BackHome                                            string
	Stats, Count, Category, Tag, TagsTitle, SearchLabel, SearchFound, SearchNone, SearchError, SearchNoJS, Copy string
	Cite, Download, Name, ResumeDesc, School, Degree, Print                                                     string
	Interests, Fields, SelectedWork, Article, Code, Model, Glance, Rime, Gdirect                                string
	Copied, CopyFailed, ListSep                                                                                 string
	History, Commits, Source, License, LicenseText, LicenseNote                                                 string
	Switch, SwitchLang                                                                                          string
	NotFoundTitle, LiveChart, WidgetStill, Moved, FigureInPost, BackToText                                      string
	CardsTitle, CardsMeta, CardsRevealAll, CardsHideAll, CardShowBack, CardExtra                                string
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

var languages = []Lang{
	{"zh", "", "zh-CN", "zh_CN", UI{
		Title: "雨夹雪", Description: "雨夹雪（mizorewww）写的机器学习、开源工具与生活随笔。",
		Notes: "小记", NoNotes: "暂无小记。", Older: "← 更早", Newer: "更新 →", Skip: "跳到正文", Nav: "站点", Tags: "标签", Search: "搜索", Categories: "分类",
		Read: "%d 分钟阅读", Updated: "更新于 %s", TOC: "目录",
		Previous: "← 上一篇", Next: "下一篇 →", Adjacent: "相邻文章", Elsewhere: "其他地方", Theme: "切换深浅色", Top: "回到顶部",
		Empty: "暂无文章。", BackHome: "← 回到首页",
		Stats: "%d 篇文章 · %d 个分类 · %d 个标签 · %s字", Count: "%d 篇", Category: "分类", Tag: "标签", TagsTitle: "分类与标签",
		SearchLabel: "标题、正文、标签", SearchFound: "找到 %d 篇", SearchNone: "没有找到结果", SearchError: "搜索暂不可用，请按回车重试。", SearchNoJS: "搜索需要开启 JavaScript。", Copy: "复制",
		Cite: "引用", Download: "下载", Name: "高泽轩", Resume: "简历", ResumeDesc: "高泽轩（雨夹雪，mizorewww），上海电力大学本科生。研究视觉定位、置信度校准和语言模型蒸馏。", School: "上海电力大学", Degree: "本科生", Print: "打印 / PDF",
		Interests: "研究方向", Fields: "视觉定位、置信度校准、语言模型蒸馏。", SelectedWork: "代表工作", Article: "文章", Code: "代码", Model: "模型",
		Glance:  "参与训练基于 Qwen3.5-4B 的视觉模型。一次前向计算定位多个目标，分别估计目标是否存在、框是否准确。",
		Rime:    "从 Qwen3-14B-Base 离线蒸馏词频和 11.4 MiB 语法模型，输入时只需查表。",
		Gdirect: "用 Rust 实现 Google Drive 命令行工具，支持文件传输、挂载和自动切换端点。",
		Copied:  "已复制", CopyFailed: "复制失败", ListSep: "、",
		History: "修改", Commits: "%d 次提交，最近一次在 %s", Source: "源文件", License: "许可",
		LicenseText: "除另有说明，本文采用 ", LicenseNote: " 许可。转载或改编请署名、非商业使用，并以相同方式共享。",
		Switch: "EN", SwitchLang: "en",
		NotFoundTitle: "页面未找到", LiveChart: "实时图表", WidgetStill: "这是静态截图，开启 JavaScript 后可以操作。", Moved: "已移动", FigureInPost: "（图见原文）", BackToText: "回到引用处",
		CardsTitle: "Anki 复习卡片", CardsMeta: "%d 张卡片 · 点击展开自测", CardsRevealAll: "全部显答", CardsHideAll: "全部遮盖", CardShowBack: "显示答案", CardExtra: "补充解析",
	}},
	{"en", "/en", "en", "en_US", UI{
		Title: "mizorewww", Description: "Writing by mizorewww on machine learning, open-source tools and life.",
		Notes: "Notes", NoNotes: "No notes yet.", Older: "← Older", Newer: "Newer →", Skip: "Skip to content", Nav: "Site", Tags: "Tags", Search: "Search", Categories: "Categories",
		Read: "%d min read", Updated: "Updated %s", TOC: "Contents",
		Previous: "← Previous", Next: "Next →", Adjacent: "More posts", Elsewhere: "Elsewhere", Theme: "Toggle dark mode", Top: "Back to top",
		Empty: "No posts yet.", BackHome: "← Home",
		Stats: "%d posts · %d categories · %d tags · %s words", Count: "%d posts", Category: "Category", Tag: "Tag", TagsTitle: "Categories & tags",
		SearchLabel: "Titles, text, tags", SearchFound: "%d found", SearchNone: "Nothing found", SearchError: "Search unavailable. Press Enter to retry.", SearchNoJS: "Search requires JavaScript.", Copy: "copy",
		Cite: "Cite", Download: "Download", Name: "Zexuan Gao", Resume: "Resume", ResumeDesc: "Zexuan Gao (mizorewww), undergraduate at Shanghai University of Electric Power. Visual grounding, confidence calibration and language model distillation.", School: "Shanghai University of Electric Power", Degree: "Undergraduate", Print: "Print / PDF",
		Interests: "Research interests", Fields: "Visual grounding, confidence calibration and language model distillation.", SelectedWork: "Selected work", Article: "Article", Code: "Code", Model: "Model",
		Glance:  "Helped train a vision model based on Qwen3.5-4B. It answers several grounding queries in one forward pass, estimating target presence and box accuracy separately.",
		Rime:    "Distilled word frequencies and an 11.4 MiB grammar model from Qwen3-14B-Base for the Rime input method. Typing requires only table lookups.",
		Gdirect: "Built a Rust command-line client for browsing, transferring and mounting Google Drive files with automatic endpoint failover.",
		Copied:  "Copied", CopyFailed: "failed", ListSep: ", ",
		History: "History", Commits: "%d commits, latest on %s", Source: "Source", License: "License",
		LicenseText: "Unless noted otherwise, this post is licensed under ", LicenseNote: ". Please attribute, use non-commercially, and share adaptations alike.",
		Switch: "中文", SwitchLang: "zh-CN",
		NotFoundTitle: "Page not found", LiveChart: "Live chart", WidgetStill: "A still picture: turn on JavaScript to use it.", Moved: "Moved", FigureInPost: "(See the figure in the post.)", BackToText: "Back to citation",
		CardsTitle: "Anki Review Cards", CardsMeta: "%d cards · click to review", CardsRevealAll: "Reveal all", CardsHideAll: "Hide all", CardShowBack: "Show answer", CardExtra: "Extra",
	}},
}
