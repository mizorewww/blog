package main

import (
	"encoding/xml"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// feedFigure matches the drawing of a ```chart, ```echarts, ```mermaid,
// ```sketch or ```plot figure, and an ECharts option after it. Their colors are var(--token)
// and classes from style.css, which feed readers do not load, so fills turn
// black: a heatmap or a diagram would be a black block. The feed keeps the
// figure's title and note and links to the post instead.
var (
	feedFigure     = regexp.MustCompile(`(?s)<div class="figure-plot" role="img" aria-label="[^"]*">.*?</div>(<script type="application/json">.*?</script>)?|<div class="plot"[^>]*>.*?</div>|(<ul class="plot-legend">.*?</ul>)?<div class="plot-grid".*?<!--/plot-grid-->`)
	feedMathBlock  = regexp.MustCompile(`(?s)<div class="math"[^>]*>\s*<svg class="math-svg"[^>]*\saria-label="([^"]*)"[^>]*>.*?</svg>\s*</div>`)
	feedMathInline = regexp.MustCompile(`(?s)<span class="math-inline"><svg class="math-svg"[^>]*\saria-label="([^"]*)"[^>]*>.*?</svg></span>`)
	feedWidgetHint = regexp.MustCompile(`(?s)<p class="widget-hint">.*?</p>`)
	feedCards      = regexp.MustCompile(`(?s)<details class="cards-deck"[^>]*>.*?</details><!--/cards-deck-->\s*`)
	feedURLAttr    = regexp.MustCompile(` (href|src)="([^"]*)"`)
)

// feedContent is a post's HTML as the feed carries it.
func feedContent(content, siteURL, link string, ui UI) string {
	content = feedCards.ReplaceAllString(content, "")
	out := feedFigure.ReplaceAllString(content, `<p><a href="`+html.EscapeString(link)+`">`+html.EscapeString(ui.FigureInPost)+`</a></p>`)
	out = feedMathBlock.ReplaceAllStringFunc(out, func(m string) string {
		return `<p><code>$$` + feedMathBlock.FindStringSubmatch(m)[1] + `$$</code></p>`
	})
	out = feedMathInline.ReplaceAllStringFunc(out, func(m string) string {
		return `<code>$` + feedMathInline.FindStringSubmatch(m)[1] + `$</code>`
	})
	out = feedWidgetHint.ReplaceAllString(out, "")
	// Readers may resolve links against the feed itself. Use the entry's
	// permalink for relative URLs, including headings and citation backlinks.
	base, err := url.Parse(link)
	if err != nil {
		return out
	}
	site, err := url.Parse(siteURL)
	if err != nil {
		return out
	}
	prefix := strings.TrimRight(site.Path, "/")
	return feedURLAttr.ReplaceAllStringFunc(out, func(m string) string {
		parts := feedURLAttr.FindStringSubmatch(m)
		u, err := url.Parse(html.UnescapeString(parts[2]))
		if err != nil || u.IsAbs() {
			return m
		}
		if prefix != "" && u.Host == "" && strings.HasPrefix(u.Path, "/") && u.Path != prefix && !strings.HasPrefix(u.Path, prefix+"/") {
			u.Path = prefix + u.Path
		}
		return " " + parts[1] + `="` + html.EscapeString(base.ResolveReference(u).String()) + `"`
	})
}

// newestOf is the latest edit among posts. Dates come from content, not the
// clock, so unchanged content builds identical files.
func newestOf(posts []*Post) string {
	newest := ""
	for _, p := range posts {
		newest = max(newest, p.Modified())
	}
	return newest
}

// feed queues a full-text RSS feed at path.
func (b *builder) feed(lang *Lang, path, title, description string, posts []*Post) {
	f := Feed{Version: "2.0", Channel: Channel{Title: title, Link: b.site.URL + escapePath(strings.TrimSuffix(path, "feed.xml")), Description: description, Language: lang.HTML,
		Self: AtomLink{Href: b.site.URL + escapePath(path), Rel: "self", Type: "application/rss+xml"}}}
	if newest := newestOf(posts); newest != "" {
		updated, _ := time.Parse(time.DateOnly, newest)
		f.Channel.BuildDate = updated.Format(time.RFC1123Z)
	}
	for _, p := range posts {
		date, _ := time.Parse(time.DateOnly, p.Date)
		link := b.site.URL + p.Path
		guid := link
		if len(p.Aliases) > 0 {
			guid = b.site.URL + escapePath(p.Aliases[0]) // keeps feed readers from re-announcing moved posts
		}
		f.Channel.Items = append(f.Channel.Items, Item{Title: p.Title, Link: link, Description: feedContent(string(p.Content), b.site.URL, link, lang.UI), Category: p.Tag, Date: date.Format(time.RFC1123Z), GUID: guid})
	}
	b.feeds[strings.TrimPrefix(path, "/")] = f
}

func (b *builder) writeFeeds() error {
	for name, f := range b.feeds {
		if err := b.writeXML(name, f); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) writeSitemap() error { return b.writeXML("sitemap.xml", b.sitemap) }

func (b *builder) writeXML(name string, v any) error {
	data, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return b.write(name, append([]byte(xml.Header), data...))
}

type Feed struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	Channel Channel  `xml:"channel"`
}

type Channel struct {
	Title       string   `xml:"title"`
	Link        string   `xml:"link"`
	Self        AtomLink `xml:"http://www.w3.org/2005/Atom link"`
	Description string   `xml:"description"`
	Language    string   `xml:"language"`
	BuildDate   string   `xml:"lastBuildDate,omitempty"`
	Items       []Item   `xml:"item"`
}

type AtomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type Item struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	Category    string `xml:"category,omitempty"`
	Date        string `xml:"pubDate"`
	GUID        string `xml:"guid"`
}

type Sitemap struct {
	XMLName xml.Name   `xml:"urlset"`
	NS      string     `xml:"xmlns,attr"`
	URLs    []Location `xml:"url"`
}

type Location struct {
	URL     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}
