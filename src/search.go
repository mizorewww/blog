package main

import (
	"encoding/json"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// contentText is the readable text of rendered HTML, for the search index.
// Drawings, formulas, buttons and a figure's option are not prose.
func contentText(content string) string {
	var b strings.Builder
	skip := 0
	z := html.NewTokenizer(strings.NewReader(feedWidgetHint.ReplaceAllString(content, "")))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case html.StartTagToken:
			name, _ := z.TagName()
			if skippedSearch(string(name)) {
				skip++
			} else if string(name) == "br" {
				b.WriteByte(' ')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if skip > 0 && skippedSearch(string(name)) {
				skip--
			}
			switch string(name) {
			case "p", "li", "h1", "h2", "h3", "h4", "h5", "h6", "td", "th", "div", "pre", "figcaption":
				b.WriteByte(' ')
			}
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		}
	}
}

func skippedSearch(tag string) bool {
	return tag == "svg" || tag == "math" || tag == "button" || tag == "script"
}

// writeSearch writes the search page and the index its script fetches on first use.
func (b *builder) writeSearch(e *edition) error {
	type entry struct {
		Title string `json:"t"`
		Text  string `json:"x"`
	}
	index := map[string]entry{}
	var corpus strings.Builder
	entries := slices.Concat(e.posts, e.notes)
	slices.SortStableFunc(entries, func(a, b *Post) int { return strings.Compare(b.Date, a.Date) })
	for _, p := range entries {
		words := append([]string{p.Title, p.Subtitle, p.SubtitleSource, p.Description, p.Tag}, p.Tags...)
		text := contentText(string(p.Content))
		index[p.Path] = entry{strings.Join(words, " "), text}
		corpus.WriteString(text)
	}
	corpus.WriteString(e.lang.UI.SearchFound + e.lang.UI.SearchNone + e.lang.UI.SearchError)
	data, err := json.Marshal(index)
	if err != nil {
		return err
	}
	if err = b.write(strings.TrimPrefix(e.lang.Base+"/search.json", "/"), data); err != nil {
		return err
	}
	// Snippets appear only after a search, so their glyphs get a font of their own.
	return b.page(e.lang.Base+"/search/", Page{Lang: e.lang, Title: e.lang.UI.Search + " — " + e.lang.UI.Title, Description: e.lang.UI.SearchLabel, Kind: "search", Posts: entries, Switch: b.switchTo(e, "/search/")}, corpus.String())
}
