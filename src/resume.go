package main

import (
	"bytes"
	"os"
	"strings"
)

func (b *builder) writeResume(e *edition) error {
	path := e.lang.Base + "/resume/"
	ui := e.lang.UI
	key, err := os.ReadFile("static/root/pgp.asc")
	if err != nil {
		return err
	}
	title := ui.Name + " — " + ui.ResumeTitle
	if err := b.page(path, Page{Lang: e.lang, Title: title, Description: ui.ResumeDesc, Kind: "resume", PublicKey: strings.TrimSpace(string(key)), Switch: b.switchTo(e, "/resume/")}, ""); err != nil {
		return err
	}
	b.sitemap.URLs = append(b.sitemap.URLs, Location{URL: b.site.URL + path})
	// Non-Cloudflare hosts and local previews also need the old profile URL.
	var page bytes.Buffer
	if err := redirectPage.Execute(&page, map[string]any{"Lang": e.lang, "Title": ui.Resume, "To": b.site.URL + path}); err != nil {
		return err
	}
	return b.write(strings.TrimPrefix(e.lang.Base+"/about/index.html", "/"), page.Bytes())
}
