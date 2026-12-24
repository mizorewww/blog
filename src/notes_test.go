package main

import (
	"encoding/xml"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestReadNote(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, body := range map[string]string{
		"2026-12-21.md":    "---\nsubtitle: short\nsubtitle_source: book\n---\ntext",
		"2026-12-20.md":    "---\nsubtitle: " + strings.Repeat("字", 31) + "\n---\ntext",
		"untitled.md":      "text",
		"2026-02-29.md":    "text",
		"2026-12-24-1.md":  "text",
		"2026-12-24-02.md": "text",
		"2026-12-24-x.md":  "text",
		"2026-12-24.md":    "---\ndate: 2026-12-22\n---\ntext",
		"2026-12-23.md":    "---\nupdated: 2026-12-22\n---\ntext",
		"2026-12-22.md":    "---\ndraf: true\n---\ntext",
	} {
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readNote(name); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	p := Post{Slug: "2026-12-24", NoteNumber: 1, body: []byte("见[结论](#end)和公式 $x+y$[@a]。\n\n## End\n\n- [@a] 文献。")}
	if err := p.render(contentHooks{}); err != nil {
		t.Fatal(err)
	}
	p.noteSummary()
	if !p.Untitled || p.Title != "见结论和公式 x+y。" || p.Description != p.Title {
		t.Errorf("unexpected summary: %q / %q", p.Title, p.Description)
	}
}

func TestNotesBuild(t *testing.T) {
	files := map[string]string{
		"content/notes/2026-12-24-10.md": "见[前一天](../2026-12-23/)。",
		"content/notes/2026-12-24-2.md":  "---\ntitle: A & B\nsubtitle: A line.\nsubtitle_source: A & B, Film\nsubtitle_url: https://example.org/film?t=3&l=en\nupdated: 2026-12-25\n---\n第二篇。",
		"content/notes/2026-12-25.md":    "  \n",
		"content/notes/2026-12-26.md":    "---\ndraft: true\n---\n![draft](missing.png)",
		"content/notes/en/2026-12-24.md": "An English note.",
	}
	for i := 18; i <= 24; i++ {
		files[fmt.Sprintf("content/notes/2026-12-%d.md", i)] = "参见[这里](#end)[@a]。\n\n## End\n\n- [@a] 文献。"
	}
	setupSite(t, files)
	if err := build(Options{URL: "https://example.org/base"}); err != nil {
		t.Fatal(err)
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile("public/" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	index, older := read("notes/index.html"), read("notes/page/2/index.html")
	if strings.Count(index, `<article class="note">`) != 7 || strings.Count(older, `<article class="note">`) != 2 || !strings.Contains(older, `rel="prev" href="/base/notes/"`) {
		t.Fatal("incorrect pagination")
	}
	for _, want := range []string{`href="/base/notes/2026-12-23/">前一天`, `href="#n-2026-12-24-ref-a"`, `id="n-2026-12-23-end"`, `rel="next" href="/base/notes/page/2/"`, "A &amp; B"} {
		if !strings.Contains(index, want) {
			t.Errorf("index missing %q", want)
		}
	}
	for _, page := range []string{index, read("notes/2026-12-24-2/index.html")} {
		for _, part := range []string{`class="subtitle"`, `href="https://example.org/film?t=3&amp;l=en"`, `title="A &amp; B, Film"`, `>A line.<span`} {
			if strings.Count(page, part) != 1 {
				t.Errorf("note should have exactly one %q", part)
			}
		}
	}
	note := read("notes/2026-12-24/index.html")
	if strings.Contains(note, `class="subtitle"`) || !strings.Contains(read("search.json"), "A line.") {
		t.Error("an optional subtitle should be searchable and absent on plain notes")
	}
	for _, want := range []string{`hreflang="en" href="https://example.org/base/en/notes/2026-12-24/"`, `class="sr-only">参见这里。`, `id="end"`, "BlogPosting"} {
		if !strings.Contains(note, want) {
			t.Errorf("note missing %q", want)
		}
	}
	if strings.Contains(note, "cite.bib") || strings.Contains(note, "高泽轩") || strings.Contains(read("feed.xml"), "参见") || strings.Contains(read("index.html"), "参见") {
		t.Error("notes must stay separate from the blog and its citations")
	}
	if !strings.Contains(read("search.json"), "/notes/2026-12-18/") || !strings.Contains(read("sitemap.xml"), "/base/notes/page/2/") {
		t.Error("notes must be discoverable")
	}
	var rss Feed
	if err := xml.Unmarshal([]byte(read("notes/feed.xml")), &rss); err != nil {
		t.Fatal(err)
	}
	items := rss.Channel.Items
	if len(items) != 9 || !strings.HasSuffix(items[0].Link, "/2026-12-24-10/") || items[1].Title != "A & B" || items[2].Title != "参见这里。" {
		t.Fatal("draft filtering, titles or same-day ordering failed")
	}
	if !strings.Contains(items[0].Description, `href="https://example.org/base/notes/2026-12-23/"`) || !strings.Contains(items[2].Description, `href="https://example.org/base/notes/2026-12-24/#ref-a"`) {
		t.Error("RSS links need an absolute permalink")
	}
}
