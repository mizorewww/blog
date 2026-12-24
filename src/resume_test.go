package main

import (
	"os"
	"strings"
	"testing"
)

func TestProfileUsesGeneratedProjects(t *testing.T) {
	setupSite(t, map[string]string{
		"content/posts/en/post.md": "---\ntitle: Example\ndescription: Example\ndate: 2026-10-20\n---\nHello",
		"templates/github.json":    `{"personal":[{"repo":"mizorewww/sample","stars":1234}],"contributions":[{"repo":"org/tool","stars":1234567,"commits":42}]}`,
	})
	if err := build(Options{URL: "https://example.org"}); err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{"", "en/"} {
		page, err := os.ReadFile("public/" + base + "resume/index.html")
		if err != nil {
			t.Fatal(err)
		}
		_, body, _ := strings.Cut(string(page), `<article class="resume"`)
		body, _, _ = strings.Cut(body, "</article>")
		for _, want := range []string{
			`href="https://github.com/org/tool"`, `/org/tool/commits/?author=mizorewww">42</a>`,
			`/org/tool/stargazers">1,234,567</a>`, `/mizorewww/sample/stargazers">1,234</a>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %s in %sresume/", want, base)
			}
		}
		if strings.Count(body, "/commits/?") != 1 || strings.Count(body, "/stargazers") != 2 {
			t.Errorf("misattributed contribution or star link in %sresume/", base)
		}
		_, links, _ := strings.Cut(body, `id="s-elsewhere">`)
		links, _, _ = strings.Cut(links, "</div>")
		if strings.Contains(links, "<svg") || strings.Contains(links, "<img") || !strings.Contains(links, "GitHub") || !strings.Contains(links, "Hugging Face") {
			t.Errorf("expected plain text profile links in %sresume/", base)
		}
	}
}
