package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type githubProjects struct {
	Personal, Contributions []repository
}

type repository struct {
	Repo           string
	Stars, Commits int
}

func (r repository) Owner() string {
	owner, _, _ := strings.Cut(r.Repo, "/")
	return owner
}

func (r repository) Name() string {
	_, name, _ := strings.Cut(r.Repo, "/")
	return name
}

func formatCount(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (b *builder) writeResume(e *edition) error {
	path := e.lang.Base + "/resume/"
	ui := e.lang.UI
	key, err := os.ReadFile("static/root/pgp.asc")
	if err != nil {
		return err
	}
	data, err := os.ReadFile("templates/github.json")
	if err != nil {
		return err
	}
	var projects githubProjects
	if err := json.Unmarshal(data, &projects); err != nil {
		return fmt.Errorf("templates/github.json: %w", err)
	}
	title := ui.Name + " — " + ui.ResumeTitle
	if err := b.page(path, Page{Lang: e.lang, Title: title, Description: ui.ResumeDesc, Kind: "resume", Projects: projects, PublicKey: strings.TrimSpace(string(key)), Switch: b.switchTo(e, "/resume/")}, ""); err != nil {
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
