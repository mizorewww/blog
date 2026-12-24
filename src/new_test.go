package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewNote(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	const title = "今天: \"下雨\""
	const first = "content/notes/2026-12-24.md"
	for _, tc := range []struct {
		args        []string
		want, title string
	}{
		{nil, first, ""},
		{[]string{title}, "content/notes/2026-12-24-2.md", title},
		{[]string{"-en"}, "content/notes/en/2026-12-24.md", ""},
	} {
		out.Reset()
		if err := newNote(append([]string{"-date", "2026-12-24"}, tc.args...), &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != tc.want+"\n" {
			t.Fatalf("unexpected path %q", out.String())
		}
		p, err := readNote(tc.want)
		if err != nil || p.Title != tc.title || len(bytes.TrimSpace(p.body)) > 0 {
			t.Fatalf("invalid note %q: %v", p.Title, err)
		}
		if tc.want == first {
			if err := os.WriteFile(first, []byte("原文"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if body, err := os.ReadFile(first); err != nil || string(body) != "原文" {
		t.Fatal("overwrote first note")
	}
	for _, args := range [][]string{{"-date", "2026-02-29"}, {"one", "two"}, {"-subtitle-url", "https://example.org/"}} {
		if err := newNote(args, &out); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestNewQuotedNote(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	args := []string{"-date", "2026-12-24", "-subtitle", "  A line.  ", "-subtitle-source", "A, Film", "-subtitle-url", "https://example.org/film"}
	if err := newNote(args, &out); err != nil {
		t.Fatal(err)
	}
	p, err := readNote(strings.TrimSpace(out.String()))
	if err != nil || p.Title != "" || p.Subtitle != "A line." || p.SubtitleSource != "A, Film" || p.SubtitleURL != "https://example.org/film" {
		t.Fatalf("bad quoted note: %+v, %v", p.PostMetadata, err)
	}
}

func TestNewPost(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, "templates"), os.DirFS("templates")); err != nil {
		t.Fatal(err)
	}
	cwd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	var out bytes.Buffer
	args := []string{"-slug", "hello-world", "-description", "摘要包含\"引号\"与\n换行", "-tag", "随笔", "-date", "2026-10-02", "你好，世界"}
	if err := newPost(args, &out); err != nil {
		t.Fatal(err)
	}
	path := "content/posts/hello-world.md"
	post, err := readPost(path)
	if err == nil {
		err = post.render(contentHooks{})
	}
	if err != nil || post.Title != "你好，世界" || len(post.TOC) != 3 {
		t.Fatalf("invalid generated article: %+v, %v", post, err)
	}
	before, _ := os.ReadFile(path)
	if !bytes.HasPrefix(before, []byte("---\n")) || bytes.Contains(before, []byte(`{"title"`)) {
		t.Fatalf("new post must use YAML front matter:\n%s", before)
	}
	if err = newPost(args, &out); err == nil {
		t.Fatal("must refuse overwrites")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("existing article changed")
	}
	for _, args := range [][]string{{}, {"-slug", "../escape", "标题"}, {"-date", "2026-02-30", "标题"}, {"-description", " ", "标题"}, {"one", "two"}, {"-title", "one", "two"}} {
		if err = newPost(args, &out); err == nil {
			t.Fatalf("accepted invalid arguments: %v", args)
		}
	}
	if err = newPost([]string{"Hello, Go!"}, &out); err != nil {
		t.Fatal(err)
	}
	if _, err = readPost("content/posts/hello-go.md"); err != nil {
		t.Fatal(err)
	}
	if err = newPost([]string{"纯中文标题"}, &out); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob("content/posts/post-*.md")
	if len(matches) != 1 {
		t.Fatalf("expected timestamp slug, got %v", matches)
	}
	if err = newPost([]string{"-h"}, &out); err != nil || !strings.Contains(out.String(), "Usage:") {
		t.Fatal("help failed")
	}
}
