package main

import (
	"strings"
	"testing"
)

func TestBibTeX(t *testing.T) {
	for i, tc := range []struct{ author, code string }{{"{高泽轩}", "zh"}, {"Zexuan Gao", "en"}} {
		p := &Post{PostMetadata: PostMetadata{Title: `AI + R&D_#1 at 90% {x} $ \ ^ ~`, Date: "2026-11-18", Updated: "2027-03-31"}, Slug: "glance", Lang: &languages[i]}
		p.Path = p.Lang.Base + "/posts/glance/"
		got := bibTeX("https://mizore.blog/sub", p)
		for _, want := range []string{"@misc{gao2026-glance-" + tc.code + ",", "author       = {" + tc.author + "}", `{{AI + R\&D\_\#1 at 90\% \{x\} \$ \textbackslash{} \textasciicircum{} \textasciitilde{}}}`, "year         = {2026}", "month        = nov", `\url{https://mizore.blog/sub` + p.Path + "}"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in %s", want, got)
			}
		}
	}
}
