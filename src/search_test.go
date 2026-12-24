package main

import "testing"

func TestSearchPlaceholderFont(t *testing.T) {
	first, _ := pageText(`<input type="search" placeholder="标题、正文、标签">`)
	for _, r := range "标题、正文、标签" {
		if !first[sans400][r] {
			t.Errorf("missing placeholder glyph %q in initial subset", r)
		}
	}
}

func TestSearchText(t *testing.T) {
	const body = `<p>视觉<a href="/link/">定位</a>与<strong>校准</strong>。</p><p class="widget-hint">提示</p><button>复制</button><p>Hello <em>there</em><br>again</p>`
	if text := contentText(body); text != "视觉定位与校准。 Hello there again" {
		t.Fatalf("unexpected search text %q", text)
	}
}
