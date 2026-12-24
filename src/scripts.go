package main

import (
	"html/template"
	"os"
	"path/filepath"
	"strings"
)

// pageScripts are the readable sources in templates/js. A page carries the
// base script plus only the parts its content uses, compacted and inline.
type pageScripts map[string]string

var scriptParts = []string{"base", "copy", "draw", "tip", "plot", "cite", "ticker", "toc", "chart-theme", "echart", "widget", "video", "cards", "search", "resume"}

// loadScripts reads the parts; echarts is the URL echart.js loads ECharts from.
func loadScripts(echarts string) (pageScripts, error) {
	scripts := pageScripts{}
	for _, name := range scriptParts {
		src, err := os.ReadFile(filepath.Join("templates", "js", name+".js"))
		if err != nil {
			return nil, err
		}
		scripts[name] = strings.ReplaceAll(compactScript(string(src)), "{{echarts}}", echarts)
	}
	return scripts, nil
}

// compactScript drops indentation, blank lines and whole-line comments. Line
// breaks stay, so the result means exactly what the source says.
func compactScript(src string) string {
	var lines []string
	for _, line := range strings.Split(src, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "//") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// For is the script of one page, in a block so its names stay local.
func (s pageScripts) For(p Page) template.JS {
	parts := []string{s["base"]}
	var body string
	if p.Post != nil {
		body = string(p.Post.Content)
	} else if p.Kind == "notes" {
		var joined strings.Builder
		for _, note := range p.Posts {
			joined.WriteString(string(note.Content))
		}
		body = joined.String()
	}
	if p.BibTeX != "" || strings.Contains(body, `class="copy"`) {
		copied, failed := strings.ToLower(p.UI.Copied), p.UI.CopyFailed
		if copied == "" {
			copied = "copied"
		}
		if failed == "" {
			failed = "failed"
		}
		parts = append(parts, strings.NewReplacer("{{copied}}", copied, "{{failed}}", failed).Replace(s["copy"]))
	}
	if body != "" {
		if strings.Contains(body, "<strong>") {
			parts = append(parts, s["draw"])
		}
		if strings.Contains(body, ` data-tip="`) {
			parts = append(parts, s["tip"])
		}
		if strings.Contains(body, `<figure class="plotfig"`) && strings.Contains(body, ` data-t="`) {
			parts = append(parts, s["plot"])
		}
		if strings.Contains(body, `<sup class="cite">`) {
			parts = append(parts, s["cite"])
		}
		if strings.Contains(body, `<div class="ticker"`) {
			parts = append(parts, s["ticker"])
		}
		if p.Kind == "post" && len(p.Post.TOC) > 0 {
			parts = append(parts, s["toc"])
		}
		if strings.Contains(body, `<figure class="echart"`) {
			parts = append(parts, s["chart-theme"], s["echart"])
		}
		if strings.Contains(body, `<figure class="widget"`) {
			parts = append(parts, s["widget"])
		}
		if strings.Contains(body, ` data-autoplay>`) {
			parts = append(parts, s["video"])
		}
		if strings.Contains(body, `<details class="cards-deck"`) {
			parts = append(parts, s["cards"])
		}
	}
	if p.Kind == "search" {
		parts = append(parts, s["search"])
	}
	if p.Kind == "resume" {
		parts = append(parts, s["resume"])
	}
	return template.JS("{\n" + strings.Join(parts, "\n") + "\n}")
}
