package ingest

import "testing"

func TestSplitChaptersDetectsMarkdownChineseAndEnglish(t *testing.T) {
	text := "# 第一章 起点\n内容一\n\nChapter 2 Method\ncontent two\n\n第三节 总结\n内容三"
	chapters := SplitChapters(text)
	if len(chapters) != 3 {
		t.Fatalf("expected 3 chapters, got %d", len(chapters))
	}
	if chapters[0].Title != "第一章 起点" {
		t.Fatalf("unexpected first title: %q", chapters[0].Title)
	}
	if chapters[1].Title != "Chapter 2 Method" {
		t.Fatalf("unexpected second title: %q", chapters[1].Title)
	}
}
