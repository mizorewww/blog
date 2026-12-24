package main

import (
	"fmt"
	"html/template"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const notesPerPage = 7

type noteMetadata struct {
	Title            string `yaml:"title,omitempty"`
	SubtitleMetadata `yaml:",inline"`
	Date             string `yaml:"date,omitempty"`
	Updated          string `yaml:"updated,omitempty"`
	Draft            bool   `yaml:"draft,omitempty"`
}

// readNote accepts plain Markdown. The filename remains the permanent URL
// even if a title or an updated date is added later.
func readNote(name string) (Post, error) {
	var p Post
	slug := strings.TrimSuffix(filepath.Base(name), ".md")
	if len(slug) < 10 {
		return p, fmt.Errorf("%s: expected YYYY-MM-DD[-N].md", name)
	}
	day := slug[:10]
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return p, fmt.Errorf("%s: invalid date: %w", name, err)
	}
	n := 1
	if len(slug) > 10 {
		var err error
		n, err = strconv.Atoi(slug[11:])
		if err != nil || n < 2 || slug[10:] != "-"+strconv.Itoa(n) {
			return p, fmt.Errorf("%s: expected a suffix like -2", name)
		}
	}
	var m noteMetadata
	body, err := readMarkdown(name, &m, true)
	if err != nil {
		return p, err
	}
	if err := m.validateSubtitle(); err != nil {
		return p, fmt.Errorf("%s: %w", name, err)
	}
	if m.Date != "" && m.Date != day {
		return p, fmt.Errorf("%s: date must match the filename", name)
	}
	if m.Updated != "" {
		if _, err := time.Parse(time.DateOnly, m.Updated); err != nil || m.Updated < day {
			return p, fmt.Errorf("%s: invalid updated date", name)
		}
	}
	p.PostMetadata = PostMetadata{
		Title: strings.TrimSpace(m.Title), SubtitleMetadata: m.SubtitleMetadata,
		Date: day, Updated: m.Updated, Draft: m.Draft,
	}
	p.Slug, p.Path, p.body, p.NoteNumber = slug, "/notes/"+slug+"/", []byte(body), n
	return p, nil
}

func (p *Post) noteSummary() {
	text := []rune(p.Description)
	if len(text) > 140 {
		text = append(text[:140], '…')
	}
	p.Description = string(text)
	if p.Title == "" {
		p.Untitled = true
		if len(text) > 36 {
			text = append(text[:36], '…')
		}
		p.Title = string(text)
		if p.Title == "" {
			p.Title = p.Slug
		}
	}
	if p.Description == "" {
		p.Description = p.Title
	}
}

// Section links and repeated references must stay local to their own note
// when seven independent Markdown documents share the same page.
func (b *builder) noteContent(p *Post) template.HTML {
	var out strings.Builder
	z := html.NewTokenizer(strings.NewReader(string(p.Content)))
	prefix := "n-" + p.Slug + "-"
	base := &url.URL{Path: b.prefix + p.Path}
	scope := strings.NewReplacer(` id="`, ` id="`+prefix, `href="#`, `href="#`+prefix, "url(#", "url(#"+prefix)
	// Math definitions are shared by the whole page, as are #top and #main.
	shared := strings.NewReplacer(prefix+"MJX-TEX-", "MJX-TEX-", `href="#`+prefix+`top"`, `href="#top"`, `href="#`+prefix+`main"`, `href="#main"`)
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			out.Write(z.Raw())
			continue
		}
		raw := string(z.Raw())
		// Preserve the renderer's SVG casing, entities, quotes and safe HTML.
		if strings.HasPrefix(raw, "<a ") {
			raw = resolveNoteLink(raw, z.Token(), base)
		}
		out.WriteString(shared.Replace(scope.Replace(raw)))
	}
	return template.HTML(out.String())
}

func resolveNoteLink(raw string, token html.Token, base *url.URL) string {
	for _, attr := range token.Attr {
		if attr.Key != "href" || strings.HasPrefix(attr.Val, "#") || strings.HasPrefix(attr.Val, "/") {
			continue
		}
		if u, err := url.Parse(attr.Val); err == nil && u.Scheme == "" {
			link := base.ResolveReference(u).String()
			return strings.Replace(raw, `href="`+html.EscapeString(attr.Val)+`"`, `href="`+html.EscapeString(link)+`"`, 1)
		}
	}
	return raw
}

func notesURL(lang *Lang, page int) string {
	root := lang.Base + "/notes/"
	if page == 1 {
		return root
	}
	return fmt.Sprintf("%spage/%d/", root, page)
}

func (b *builder) writeNotes(e *edition) error {
	ui := e.lang.UI
	title := ui.Notes + " — " + ui.Title
	b.feed(e.lang, notesURL(e.lang, 1)+"feed.xml", title, title, e.notes)
	for _, p := range e.notes {
		page := Page{Lang: e.lang, Title: p.Title + " — " + ui.Title, Description: p.Description, Kind: "note", Post: p}
		if t := p.Translation; t != nil {
			page.Switch = &Link{t.Lang.HTML, t.Path, ui.Switch}
		}
		if err := b.page(p.Path, page, p.scripted); err != nil {
			return err
		}
		b.sitemap.URLs = append(b.sitemap.URLs, Location{b.site.URL + p.Path, p.Modified()})
	}
	for i := 0; ; i++ {
		start, end := i*notesPerPage, min((i+1)*notesPerPage, len(e.notes))
		path := notesURL(e.lang, i+1)
		page := Page{Lang: e.lang, Title: title, Description: title, Kind: "notes", Posts: e.notes[start:end]}
		if i == 0 {
			page.Switch = b.switchTo(e, "/notes/")
		} else {
			page.Newer = notesURL(e.lang, i)
			page.Title = ui.Notes + " · " + strconv.Itoa(i+1) + " — " + ui.Title
		}
		if end < len(e.notes) {
			page.Older = notesURL(e.lang, i+2)
		}
		var text strings.Builder
		for _, p := range page.Posts {
			text.WriteString(p.scripted)
		}
		if err := b.page(path, page, text.String()); err != nil {
			return err
		}
		b.sitemap.URLs = append(b.sitemap.URLs, Location{b.site.URL + path, newestOf(page.Posts)})
		if end == len(e.notes) {
			return nil
		}
	}
}
