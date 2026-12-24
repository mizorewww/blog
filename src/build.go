package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Options are the choices of one build.
type Options struct {
	URL    string // overrides the site.json URL, e.g. for a local preview
	Drafts bool   // also builds posts marked "draft": true
}

// edition is one language's posts and the indexes built from them.
type edition struct {
	lang             *Lang
	posts, notes     []*Post
	categories, tags []*Term
}

// published reports whether the edition gets pages: the root one always does,
// the others once they have a post.
func (e *edition) published() bool { return e.lang.Base == "" || len(e.posts)+len(e.notes) > 0 }

// builder renders the site into a staging directory, which replaces public/
// only after every file has been written.
type builder struct {
	Options
	site     Site
	prefix   string // URL path of the site root; "" at a domain root
	version  string // content hash of static/, the versioned asset directory
	stage    string
	pages    map[string]*template.Template // the layout with each kind's "main", by Page.Kind
	fonts    *fontSubsetter
	images   imagePipeline
	widgets  widgetPublisher
	figures  figureDrawer
	editions []*edition
	feeds    map[string]Feed
	sitemap  Sitemap
}

func build(opts Options) error {
	b := &builder{Options: opts, feeds: map[string]Feed{}, sitemap: Sitemap{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}}
	if err := b.loadSite(); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(".", ".build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	b.stage = stage
	if err = b.prepare(); err != nil {
		return err
	}
	err = b.readEditions()
	if closeErr := b.figures.close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	b.linkTranslations()
	for _, e := range b.editions {
		if e.published() {
			if err = b.indexTerms(e); err != nil {
				return err
			}
		}
	}
	b.linkTerms()
	for _, e := range b.editions {
		if !e.published() {
			continue
		}
		if err = b.writeEdition(e); err != nil {
			return err
		}
	}
	steps := []func() error{
		b.writeFeeds,
		b.writeSitemap,
		func() error {
			return b.write("robots.txt", []byte("User-agent: *\nAllow: /\nSitemap: "+b.site.URL+"/sitemap.xml\n"))
		},
		func() error { return writeRedirects(b.site, b.prefix, b.allPosts(), b.write) },
		func() error { return copyAssets(b.stage, b.version) },
		b.writeHeaders,
		func() error { return checkLinks(b.stage, b.site.URL, b.prefix) },
		b.publish,
	}
	for _, step := range steps {
		if err = step(); err != nil {
			return err
		}
	}
	notes := 0
	for _, e := range b.editions {
		notes += len(e.notes)
	}
	fmt.Printf("Built %d posts, %d notes → public/\n", len(b.allPosts()), notes)
	return nil
}

// loadSite reads site.json and checks the URL the pages will link to.
func (b *builder) loadSite() error {
	data, err := os.ReadFile("site.json")
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, &b.site); err != nil {
		return fmt.Errorf("site.json: %w", err)
	}
	origURL := strings.TrimRight(b.site.URL, "/")
	if b.URL != "" {
		b.site.URL = b.URL
	}
	b.site.URL = strings.TrimRight(b.site.URL, "/")
	if origURL != "" && strings.HasPrefix(b.site.About, origURL+"/") {
		b.site.About = b.site.URL + strings.TrimPrefix(b.site.About, origURL)
	}
	u, err := url.Parse(b.site.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("site URL must be an absolute HTTP(S) URL without query or fragment")
	}
	b.prefix = strings.TrimRight(u.Path, "/")
	// Each build gets its own copy of the editions, so nothing global changes.
	for _, lang := range languages {
		if lang.Base == "" {
			lang.UI.Title = b.site.Title
			lang.UI.Description = b.site.Description
		}
		b.editions = append(b.editions, &edition{lang: &lang})
	}
	return nil
}

// prepare parses the template and sets up the font and image pipelines.
func (b *builder) prepare() error {
	var err error
	if b.version, err = assetVersion("static"); err != nil {
		return err
	}
	css, err := pageCSS(b.prefix + "/static/" + b.version)
	if err != nil {
		return err
	}
	scripts, err := loadScripts(b.prefix + "/static/" + b.version + "/" + echartsFile)
	if err != nil {
		return err
	}
	layout, err := template.New("page.html").Funcs(template.FuncMap{
		"css":         func() template.CSS { return css },
		"local":       func(p string) string { return b.prefix + p },
		"jsonld":      structuredData,
		"join":        strings.Join,
		"asset":       func(p string) string { return b.prefix + "/static/" + b.version + "/" + p },
		"noteContent": b.noteContent,
		"anchors":     withAnchors,
		"profile":     profileName,
		"bare":        func(u string) string { return strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://") },
		"script":      scripts.For,
		"escape":      escapePath,
	}).ParseFiles("templates/page.html")
	if err != nil {
		return err
	}
	// Each kind of page fills the layout's "main" from templates/pages/<kind>.html.
	files, err := filepath.Glob(filepath.Join("templates", "pages", "*.html"))
	if err != nil {
		return err
	}
	b.pages = map[string]*template.Template{}
	for _, file := range files {
		page, err := layout.Clone()
		if err != nil {
			return err
		}
		if b.pages[strings.TrimSuffix(filepath.Base(file), ".html")], err = page.ParseFiles(file); err != nil {
			return err
		}
	}
	b.fonts, err = newFontSubsetter(filepath.Join(b.stage, "static", b.version, "fonts"), b.prefix+"/static/"+b.version+"/fonts")
	b.images = imagePipeline{stage: b.stage, base: b.site.URL}
	b.widgets = widgetPublisher{stage: b.stage, prefix: b.prefix}
	return err
}

// readEditions uses the same rendering pipeline for both forms of writing.
func (b *builder) readEditions() error {
	for _, e := range b.editions {
		var err error
		if e.posts, err = b.readCollection(e.lang, "posts", readPost); err != nil {
			return err
		}
		if e.notes, err = b.readCollection(e.lang, "notes", readNote); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) readCollection(lang *Lang, folder string, parse func(string) (Post, error)) ([]*Post, error) {
	dir := filepath.Join("content", folder)
	if lang.Base != "" {
		dir = filepath.Join(dir, lang.Code)
	}
	names, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	var posts []*Post
	for _, name := range names {
		p, err := parse(name)
		if err != nil {
			return nil, err
		}
		// Draft assets and empty new notes never enter the public build.
		if p.Draft && !b.Drafts || p.NoteNumber > 0 && len(bytes.TrimSpace(p.body)) == 0 {
			continue
		}
		p.File, p.Lang, p.Path = name, lang, lang.Base+p.Path
		if err = p.render(contentHooks{image: b.images.hook(name), figure: b.figures.draw, widget: b.widgets.hook(name, &p.scripted)}); err != nil {
			return nil, err
		}
		if p.NoteNumber > 0 {
			p.noteSummary()
		} else if p.History = gitHistory(name); len(p.History) > 0 && b.site.Repo != "" {
			p.Source = b.site.Repo + "/blob/main/" + filepath.ToSlash(name)
		}
		posts = append(posts, &p)
	}
	sort.Slice(posts, func(i, j int) bool {
		if posts[i].Date != posts[j].Date {
			return posts[i].Date > posts[j].Date
		}
		if posts[i].NoteNumber != posts[j].NoteNumber {
			return posts[i].NoteNumber > posts[j].NoteNumber
		}
		return posts[i].Slug < posts[j].Slug
	})
	return posts, nil
}

// linkTranslations pairs posts with the same slug in different editions.
func (b *builder) linkTranslations() {
	bySlug := map[string][]*Post{}
	for _, e := range b.editions {
		for _, p := range slices.Concat(e.posts, e.notes) {
			key := strings.TrimPrefix(p.Path, e.lang.Base)
			bySlug[key] = append(bySlug[key], p)
		}
	}
	for _, versions := range bySlug {
		for _, p := range versions {
			for _, q := range versions {
				if q.Lang != p.Lang {
					p.Translation = q
				}
			}
		}
	}
}

func (b *builder) allPosts() []*Post {
	var all []*Post
	for _, e := range b.editions {
		all = append(all, e.posts...)
	}
	return all
}

// switchTo links the same page in the first other published edition.
func (b *builder) switchTo(from *edition, path string) *Link {
	for _, e := range b.editions {
		if e != from && e.published() {
			return &Link{e.lang.HTML, e.lang.Base + path, from.lang.UI.Switch}
		}
	}
	return nil
}

// writeEdition writes every page and feed of one language.
func (b *builder) writeEdition(e *edition) error {
	steps := []func(*edition) error{b.writeHome, b.writeResume, b.writePosts, b.writeNotes, b.writeTerms, b.writeSearch, b.writeNotFound}
	for _, step := range steps {
		if err := step(e); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) writeHome(e *edition) error {
	home := e.lang.Base + "/"
	ui := e.lang.UI
	if err := b.page(home, Page{Lang: e.lang, Title: ui.Title, Description: ui.Description, Kind: "home", Posts: e.posts, Switch: b.switchTo(e, "/")}, ""); err != nil {
		return err
	}
	b.sitemap.URLs = append(b.sitemap.URLs, Location{b.site.URL + escapePath(home), newestOf(e.posts)})
	b.feed(e.lang, e.lang.Base+"/feed.xml", ui.Title, ui.Description, e.posts)
	return nil
}

func (b *builder) writePosts(e *edition) error {
	for i, p := range e.posts {
		var previous, next *Post
		if i+1 < len(e.posts) {
			previous = e.posts[i+1]
		}
		if i > 0 {
			next = e.posts[i-1]
		}
		var sw *Link
		if p.Translation != nil {
			sw = &Link{p.Translation.Lang.HTML, p.Translation.Path, e.lang.UI.Switch}
		}
		bib := bibTeX(b.site.URL, p)
		if err := b.write(strings.TrimPrefix(p.Path, "/")+"cite.bib", []byte(bib)); err != nil {
			return err
		}
		if err := b.page(p.Path, Page{BibTeX: bib, Lang: e.lang, Title: p.Title + " — " + e.lang.UI.Title, Description: p.Description, Kind: "post", Post: p, Previous: previous, Next: next, Switch: sw}, p.scripted); err != nil {
			return err
		}
		b.sitemap.URLs = append(b.sitemap.URLs, Location{b.site.URL + escapePath(p.Path), p.Modified()})
	}
	return nil
}

// writeTerms writes the tag overview and a page and feed per category and tag.
func (b *builder) writeTerms(e *edition) error {
	ui := e.lang.UI
	tagsPath := e.lang.Base + "/tags/"
	names := []string{ui.TagsTitle}
	for _, c := range e.categories {
		names = append(names, c.Name)
	}
	if err := b.page(tagsPath, Page{Lang: e.lang, Title: ui.TagsTitle + " — " + ui.Title, Description: strings.Join(names, " · "), Kind: "tags", Categories: e.categories, Tags: e.tags, Switch: b.switchTo(e, "/tags/")}, ""); err != nil {
		return err
	}
	b.sitemap.URLs = append(b.sitemap.URLs, Location{b.site.URL + escapePath(tagsPath), newestOf(e.posts)})
	for _, group := range []struct {
		kind  string
		terms []*Term
	}{{ui.Category, e.categories}, {ui.Tag, e.tags}} {
		for _, t := range group.terms {
			titles := []string{t.Name}
			for _, p := range t.Posts[:min(2, len(t.Posts))] {
				titles = append(titles, p.Title)
			}
			description := strings.Join(titles, " · ")
			sw := b.switchTo(e, "/tags/")
			if t.Translation != nil {
				sw = &Link{t.Translation.Lang.HTML, t.Translation.Path, e.lang.UI.Switch}
			}
			if err := b.page(t.Path, Page{Lang: e.lang, Title: t.Name + " — " + ui.Title, Description: description, Kind: "term", TermKind: group.kind, Term: t, Posts: t.Posts, Switch: sw}, ""); err != nil {
				return err
			}
			b.feed(e.lang, t.Path+"feed.xml", t.Name+" — "+ui.Title, description, t.Posts)
			b.sitemap.URLs = append(b.sitemap.URLs, Location{b.site.URL + escapePath(t.Path), newestOf(t.Posts)})
		}
	}
	return nil
}

// writeNotFound writes the edition's 404.html; Cloudflare Pages serves the nearest one.
func (b *builder) writeNotFound(e *edition) error {
	return b.page(e.lang.Base+"/404.html", Page{Lang: e.lang, Title: e.lang.UI.NotFoundTitle + " — " + e.lang.UI.Title, Description: e.lang.UI.NotFoundTitle, Kind: "404", Switch: b.switchTo(e, "/")}, "")
}

func (b *builder) write(name string, body []byte) error {
	target := filepath.Join(b.stage, name)
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	return os.WriteFile(target, body, 0644)
}

// page renders one HTML page at path, a directory URL like /posts/x/ or a file
// like /404.html, with the fonts its text needs. extra is text the page shows
// only after a script runs.
func (b *builder) page(path string, p Page, extra string) error {
	p.Site, p.UI = b.site, p.Lang.UI
	if p.Lang.Base != "" && p.Site.About == p.Site.URL+"/resume/" {
		p.Site.About = p.Site.URL + p.Lang.Base + "/resume/"
	}
	name := strings.TrimPrefix(path, "/")
	if strings.HasSuffix(path, "/") {
		p.Path = path
		name += "index.html"
	}
	if p.Switch != nil && p.Path != "" && (p.Term == nil || p.Term.Translation != nil) {
		p.Alternates = []Link{{p.Lang.HTML, p.Path, ""}, {p.Lang.UI.SwitchLang, p.Switch.Path, ""}}
	}
	tmpl := b.pages[p.Kind]
	if tmpl == nil {
		return fmt.Errorf("%s: no templates/pages/%s.html", name, p.Kind)
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, p); err != nil {
		return err
	}
	rendered := hoistMathDefs(out.String())
	faces, err := b.fonts.css(rendered, extra)
	if err != nil {
		return fmt.Errorf("%s: fonts: %w", name, err)
	}
	return b.write(name, []byte(strings.Replace(rendered, pageFontsMarker, faces, 1)))
}

// writeHeaders writes Cloudflare Pages cache rules: documents revalidate,
// content-hashed assets are immutable. Routes come from what the build wrote,
// so a new top-level section is never left to the host's default caching.
func (b *builder) writeHeaders() error {
	entries, err := os.ReadDir(b.stage)
	if err != nil {
		return err
	}
	routes := []string{"/"}
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case name == "static":
			staticEntries, err := os.ReadDir(filepath.Join(b.stage, "static"))
			if err != nil {
				return err
			}
			for _, sub := range staticEntries {
				switch {
				case sub.Name() == b.version:
				case sub.IsDir():
					routes = append(routes, "/static/"+sub.Name()+"/*")
				default:
					routes = append(routes, "/static/"+sub.Name())
				}
			}
		case name == "images" || name == "widgets" || name == "404.html" || strings.HasPrefix(name, "_"):
		case entry.IsDir():
			routes = append(routes, "/"+name+"/*")
		case slices.Contains([]string{".html", ".xml", ".json", ".txt", ".ico", ".png"}, filepath.Ext(name)):
			routes = append(routes, "/"+name)
		}
	}
	var headers strings.Builder
	for _, route := range routes {
		fmt.Fprintf(&headers, "%s%s\n  Cache-Control: no-cache\n", b.prefix, route)
	}
	fmt.Fprintf(&headers, "%s/404.html\n  Cache-Control: no-store\n%s/static/%s/*\n  Cache-Control: public, max-age=31536000, immutable\n%s/images/*\n  Cache-Control: public, max-age=31536000, immutable\n%s/widgets/*\n  Cache-Control: public, max-age=31536000, immutable\n", b.prefix, b.prefix, b.version, b.prefix, b.prefix)
	return b.write("_headers", []byte(headers.String()))
}

// publish swaps the finished stage in for public/. Until now the last
// successful output stays untouched.
func (b *builder) publish() error {
	if err := os.RemoveAll("public"); err != nil {
		return err
	}
	return os.Rename(b.stage, "public")
}
