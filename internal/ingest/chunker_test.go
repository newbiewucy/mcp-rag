package ingest

import "testing"

func TestChunkDocumentCarriesChapterMetadata(t *testing.T) {
	chapters := []Chapter{{Title: "第一章", Order: 1, Text: "段落一\n\n段落二"}}
	chunks := ChunkDocument("book1", chapters, 20, 4)
	if len(chunks) == 0 {
		t.Fatal("expected chunks")
	}
	if chunks[0].BookID != "book1" || chunks[0].ChapterTitle != "第一章" || chunks[0].ChapterID == "" {
		t.Fatalf("chunk metadata not populated: %+v", chunks[0])
	}
}

func TestChunkTextSplitsLongParagraphWithOverlap(t *testing.T) {
	text := ""
	for i := 0; i < 80; i++ {
		text += "知"
	}
	chunks := chunkText(text, 30, 5)
	if len(chunks) < 3 {
		t.Fatalf("expected at least 3 chunks, got %d", len(chunks))
	}
}
