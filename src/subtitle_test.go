package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestSubtitleValidation(t *testing.T) {
	const work = "作者《篇名》"
	const source = "https://example.org/work#part"
	limit := strings.Repeat("字", 28) + " 。"
	for _, tc := range []struct {
		text, attribution, link string
		valid                   bool
	}{
		{"", "", "", true},
		{limit, "", "", true},
		{limit + "!", "", "", false},
		{"one\ntwo", "", "", false},
		{"原句", work, source, true},
		{"原句", work, "", false},
		{"原句", "", source, false},
		{"", work, source, false},
		{"原句", "作\n者", source, false},
		{"原句", work, "/path", false},
		{"原句", work, "javascript:alert(1)", false},
		{"原句", work, "https://name@example.org/", false},
		{"原句", work, "https://example.org/a b", false},
	} {
		m := SubtitleMetadata{Subtitle: tc.text, SubtitleSource: tc.attribution, SubtitleURL: tc.link}
		if err := m.validateSubtitle(); (err == nil) != tc.valid {
			t.Errorf("subtitle %q, %q, %q: got %v, want valid=%v", tc.text, tc.attribution, tc.link, err, tc.valid)
		}
	}
}

func TestPostSubtitles(t *testing.T) {
	setupSite(t, nil)
	const summary = "A summary for search"
	if err := newPost([]string{"-subtitle", strings.Repeat("a", 31), "Quoted"}, io.Discard); err == nil {
		t.Fatal("accepted an overlong subtitle")
	}
	for _, args := range [][]string{
		{"-subtitle", "  一 & 二  ", "-subtitle-source", "A & B", "-subtitle-url", "https://example.org/book?p=1&c=2", "Quoted"},
		{"-subtitle", "小事一桩。", "Original"},
		{"Plain"},
	} {
		if err := newPost(append([]string{"-description", summary}, args...), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	if err := build(Options{URL: "https://blog.example.org"}); err != nil {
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
	header := func(slug string) string {
		t.Helper()
		page := read("posts/" + slug + "/index.html")
		_, after, ok := strings.Cut(page, `<header class="article-header">`)
		h, _, closed := strings.Cut(after, "</header>")
		if !ok || !closed || strings.Contains(h, summary) || !strings.Contains(page, `<meta name="description" content="`+summary+`">`) {
			t.Fatalf("missing metadata or description leaked into header for %s", slug)
		}
		return h
	}
	quoted := header("quoted")
	for _, part := range []string{`class="subtitle"`, `href="https://example.org/book?p=1&amp;c=2"`, `title="A &amp; B"`, `aria-description="A &amp; B"`, `>一 &amp; 二<span`} {
		if !strings.Contains(quoted, part) {
			t.Errorf("missing %q in %s", part, quoted)
		}
	}
	if !strings.Contains(header("original"), ">小事一桩。</p>") || strings.Contains(header("plain"), `class="subtitle"`) {
		t.Error("unexpected subtitle for an original or empty line")
	}
	if !strings.Contains(read("search.json"), "小事一桩。") || strings.Contains(read("posts/quoted/cite.bib"), "一") {
		t.Error("subtitles belong in search only, outside the citation title")
	}
}
