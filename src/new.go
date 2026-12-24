package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"
)

func (m *SubtitleMetadata) registerFlags(flags *flag.FlagSet) {
	flags.StringVar(&m.Subtitle, "subtitle", "", "optional subtitle, up to 30 characters")
	flags.StringVar(&m.SubtitleSource, "subtitle-source", "", "author and work for a quoted subtitle")
	flags.StringVar(&m.SubtitleURL, "subtitle-url", "", "link to the original passage")
}

// newPost scaffolds an article without building the site or replacing files.
func newPost(args []string, out io.Writer) error {
	now := time.Now()
	flags := flag.NewFlagSet("new", flag.ContinueOnError)
	flags.SetOutput(out)
	title := flags.String("title", "", "article title (or use one positional argument)")
	var subtitle SubtitleMetadata
	subtitle.registerFlags(flags)
	slug := flags.String("slug", "", "URL slug: lowercase letters, numbers and hyphens")
	description := flags.String("description", "在这里填写文章摘要。", "article summary")
	tag := flags.String("tag", "", "optional category")
	date := flags.String("date", now.Format(time.DateOnly), "publication date: YYYY-MM-DD")
	flags.Usage = func() {
		fmt.Fprintln(out, "Usage: go run ./src new [flags] \"文章标题\"\n\nFlags must precede the title. Edit templates/post.md.tmpl to customize the body.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 1 || (flags.NArg() == 1 && *title != "") {
		return fmt.Errorf("provide exactly one title, either -title or a quoted argument")
	}
	if flags.NArg() == 1 {
		*title = flags.Arg(0)
	}
	meta := PostMetadata{
		Title: strings.TrimSpace(*title), Description: strings.TrimSpace(*description),
		SubtitleMetadata: subtitle,
		Date:             *date, Tag: strings.TrimSpace(*tag),
	}
	if err := meta.validateSubtitle(); err != nil {
		return err
	}
	if meta.Title == "" || meta.Description == "" {
		return fmt.Errorf("title and description must not be empty")
	}
	if _, err := time.Parse(time.DateOnly, meta.Date); err != nil {
		return fmt.Errorf("invalid date: %w", err)
	}
	if *slug == "" {
		var words strings.Builder
		for _, r := range strings.ToLower(meta.Title) {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				words.WriteRune(r)
			} else {
				words.WriteByte(' ')
			}
		}
		*slug = strings.Join(strings.Fields(words.String()), "-")
		if *slug == "" {
			*slug = "post-" + now.Format("20060102-150405")
		}
	}
	if !slugPattern.MatchString(*slug) {
		return fmt.Errorf("invalid slug %q: use lowercase letters, numbers and single hyphens", *slug)
	}
	tmpl, err := template.ParseFiles("templates/post.md.tmpl")
	if err != nil {
		return err
	}
	metadata, err := yaml.Marshal(meta)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	if err = tmpl.Execute(&body, struct {
		Metadata string
		PostMetadata
	}{string(metadata), meta}); err != nil {
		return err
	}
	dir := filepath.Join("content", "posts")
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, *slug+".md")
	err = createMarkdown(path, body.Bytes())
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists; choose a different -slug", path)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Created %s\nEdit the summary and body, then run go run ./src to build.\n", path)
	return nil
}

// newNote prints just the filename so an editor can open it directly.
func newNote(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("note", flag.ContinueOnError)
	flags.SetOutput(out)
	day := flags.String("date", time.Now().Format(time.DateOnly), "publication date: YYYY-MM-DD")
	english := flags.Bool("en", false, "write to content/notes/en/")
	var m noteMetadata
	m.registerFlags(flags)
	flags.Usage = func() {
		fmt.Fprintln(out, "Usage: go run ./src note [flags] [title]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if _, err := time.Parse(time.DateOnly, *day); err != nil {
		return fmt.Errorf("invalid date: %w", err)
	}
	if flags.NArg() > 1 {
		return fmt.Errorf("provide at most one quoted title")
	}
	if err := m.validateSubtitle(); err != nil {
		return err
	}
	m.Title = strings.TrimSpace(flags.Arg(0))
	var body []byte
	if m.Title != "" || m.Subtitle != "" {
		meta, err := yaml.Marshal(m)
		if err != nil {
			return err
		}
		body = fmt.Appendf(nil, "---\n%s---\n\n", meta)
	}
	dir := filepath.Join("content", "notes")
	if *english {
		dir = filepath.Join(dir, "en")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	for n := 1; ; n++ {
		slug := *day
		if n > 1 {
			slug += fmt.Sprintf("-%d", n)
		}
		path := filepath.Join(dir, slug+".md")
		if err := createMarkdown(path, body); errors.Is(err, os.ErrExist) {
			continue
		} else if err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, path)
		return err
	}
}

func createMarkdown(path string, body []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(body)
	closeErr := f.Close()
	if err = errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}
