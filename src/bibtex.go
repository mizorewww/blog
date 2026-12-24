package main

import (
	"fmt"
	"strings"
	"time"
)

// Keep the key independent of title edits, aliases and subsequent revisions.
func bibTeX(siteURL string, p *Post) string {
	published, _ := time.Parse(time.DateOnly, p.Date)
	author := p.Lang.UI.Name
	if p.Lang.Code == "zh" {
		author = "{" + author + "}"
	}
	return fmt.Sprintf(`@misc{gao%d-%s-%s,
  author       = {%s},
  title        = {{%s}},
  year         = {%d},
  month        = %s,
  howpublished = {\url{%s}},
  note         = {%s, %s}
}
`, published.Year(), p.Slug, p.Lang.Code, author, texText.Replace(p.Title), published.Year(), strings.ToLower(published.Format("Jan")), siteURL+p.Path, texText.Replace(p.Lang.UI.Title), p.Date)
}

// Escape only text fields. The canonical URL is literal inside \url.
var texText = strings.NewReplacer(
	`\`, `\textbackslash{}`, "{", `\{`, "}", `\}`, "$", `\$`, "#", `\#`,
	"%", `\%`, "&", `\&`, "_", `\_`, "^", `\textasciicircum{}`, "~", `\textasciitilde{}`,
)
