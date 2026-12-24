package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// Use the English edition's title without changing which edition was cited.
func citationTitle(site Site, p *Post) string {
	title := p.Title
	if p.Translation != nil && p.Translation.Lang.Code == "en" {
		title = p.Translation.Title
	} else if override := site.CitationTitles[p.Slug]; p.Lang.Code != "en" && override != "" {
		title = override
	}
	if strings.ContainsFunc(title, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return strings.ReplaceAll(p.Slug, "-", " ")
	}
	return title
}

// Keep the key independent of title edits, aliases and subsequent revisions.
func bibTeX(site Site, p *Post) string {
	published, _ := time.Parse(time.DateOnly, p.Date)
	return fmt.Sprintf(`@misc{gao%d-%s-%s,
  author       = {%s},
  title        = {{%s}},
  year         = {%d},
  month        = %s,
  howpublished = {\url{%s}},
  note         = {%s, %s}
}
`, published.Year(), p.Slug, p.Lang.Code, englishName, texText.Replace(citationTitle(site, p)), published.Year(), strings.ToLower(published.Format("Jan")), site.URL+p.Path, texText.Replace(site.Author), p.Date)
}

// Escape only text fields. The canonical URL is literal inside \url.
var texText = strings.NewReplacer(
	"—", "---", "“", "``", "”", "''", "→", `$\to$`,
	`\`, `\textbackslash{}`, "{", `\{`, "}", `\}`, "$", `\$`, "#", `\#`,
	"%", `\%`, "&", `\&`, "_", `\_`, "^", `\textasciicircum{}`, "~", `\textasciitilde{}`,
)
