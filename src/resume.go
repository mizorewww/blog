package main

import (
	"bytes"
	"strings"
)

type Work struct {
	Name, Summary, Code, Model, Article, ArticleLang string
}

// A translated resume can point to the original when a post is only in Chinese.
func (b *builder) selectedWork(e *edition) []Work {
	ui := e.lang.UI
	entries := []Work{
		{Name: "Glance", Summary: ui.Glance, Code: "https://github.com/Vision-Decision/Glance", Model: "https://huggingface.co/Vision-Decision/Glance-4B-preview", Article: "glance-single-prefill-decision-model"},
		{Name: "Rime · Qwen", Summary: ui.Rime, Code: "https://github.com/mizorewww/rime-qwen-freq", Article: "rime-llm-word-frequency"},
		{Name: "gdirect", Summary: ui.Gdirect, Code: "https://github.com/mizorewww/gdirect", Article: "gdirect"},
	}
	for i, w := range entries {
		entries[i].Article = ""
		for _, ed := range []*edition{e, b.editions[0]} {
			for _, p := range ed.posts {
				if p.Slug == w.Article && !p.Draft {
					entries[i].Article = p.Path
					entries[i].ArticleLang = p.Lang.HTML
					break
				}
			}
			if entries[i].Article != "" {
				break
			}
		}
	}
	return entries
}

func (b *builder) writeResume(e *edition) error {
	path := e.lang.Base + "/resume/"
	ui := e.lang.UI
	title := ui.Name + " — " + ui.Resume
	if err := b.page(path, Page{Lang: e.lang, Title: title, Description: ui.ResumeDesc, Kind: "resume", Work: b.selectedWork(e), Switch: b.switchTo(e, "/resume/")}, ""); err != nil {
		return err
	}
	b.sitemap.URLs = append(b.sitemap.URLs, Location{URL: b.site.URL + path})
	// Non-Cloudflare hosts and local previews also need the old profile URL.
	var page bytes.Buffer
	if err := redirectPage.Execute(&page, map[string]any{"Lang": e.lang, "Title": ui.Resume, "To": b.site.URL + path}); err != nil {
		return err
	}
	return b.write(strings.TrimPrefix(e.lang.Base+"/about/index.html", "/"), page.Bytes())
}
