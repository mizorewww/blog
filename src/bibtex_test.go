package main

import (
	"strings"
	"testing"
)

func TestBibTeX(t *testing.T) {
	for i, tc := range []struct{ author, code string }{{"Zexuan Gao", "zh"}, {"Zexuan Gao", "en"}} {
		p := &Post{PostMetadata: PostMetadata{Title: `AI + R&D_#1 at 90% {x} $ \ ^ ~`, Date: "2026-11-18", Updated: "2027-03-31"}, Slug: "glance", Lang: &languages[i]}
		p.Path = p.Lang.Base + "/posts/glance/"
		got := bibTeX(Site{URL: "https://mizore.blog/sub", Author: "mizorewww"}, p)
		for _, want := range []string{"@misc{gao2026-glance-" + tc.code + ",", "author       = {" + tc.author + "}", `{{AI + R\&D\_\#1 at 90\% \{x\} \$ \textbackslash{} \textasciicircum{} \textasciitilde{}}}`, "year         = {2026}", "month        = nov", `\url{https://mizore.blog/sub` + p.Path + "}"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in %s", want, got)
			}
		}
	}
}

func TestEnglishCitationTitle(t *testing.T) {
	site := Site{CitationTitles: map[string]string{"rime-setup": "Rime Setup"}}
	p := &Post{Lang: &languages[0], Slug: "rime-setup", PostMetadata: PostMetadata{Title: "配置 Rime"}}
	if got := citationTitle(site, p); got != "Rime Setup" {
		t.Fatal(got)
	}
	if got := citationTitle(Site{}, p); got != "rime setup" {
		t.Fatal(got)
	}
	p.Translation = &Post{Lang: &languages[1], PostMetadata: PostMetadata{Title: "Setting Up Rime"}}
	if got := citationTitle(site, p); got != "Setting Up Rime" {
		t.Fatal(got)
	}
}

func TestBibTeXHeading(t *testing.T) {
	html, _, err := render([]byte("## BibTeX\n"), nil)
	if err != nil || !strings.Contains(string(html), `id="bibtex-1"`) {
		t.Fatalf("a heading must leave #bibtex to the citation: %s, %v", html, err)
	}
}
