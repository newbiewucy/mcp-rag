package storage

import (
	"testing"

	"mcp-rag/internal/ingest"
)

func TestJSONStoreAddDocumentAndGetChapter(t *testing.T) {
	store, err := OpenJSONStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	result, err := store.AddDocument(ingest.Document{
		Title:  "测试书",
		Format: "md",
		Path:   "C:/books/test.md",
		Chapters: []ingest.Chapter{
			{Title: "第一章", Order: 1, Text: "内容一"},
			{Title: "第二章", Order: 2, Text: "内容二"},
		},
	}, false)
	if err != nil {
		t.Fatalf("add document: %v", err)
	}
	if result.ChapterCount != 2 || result.ChunkCount == 0 {
		t.Fatalf("unexpected result: %+v", result)
	}

	bookID, err := store.ResolveBookID("")
	if err != nil {
		t.Fatalf("resolve book: %v", err)
	}
	chapter, err := store.GetChapter(bookID, "第二章")
	if err != nil {
		t.Fatalf("get chapter: %v", err)
	}
	if chapter.Text != "内容二" {
		t.Fatalf("unexpected chapter text: %q", chapter.Text)
	}
}

func TestJSONStoreRequiresExplicitBookWhenMultipleBooksExist(t *testing.T) {
	store, err := OpenJSONStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	for _, path := range []string{"C:/books/a.md", "C:/books/b.md"} {
		_, err := store.AddDocument(ingest.Document{
			Title:    path,
			Format:   "md",
			Path:     path,
			Chapters: []ingest.Chapter{{Title: "全文", Order: 1, Text: "内容"}},
		}, false)
		if err != nil {
			t.Fatalf("add document: %v", err)
		}
	}

	if _, err := store.ResolveBookID(""); err == nil {
		t.Fatal("expected book_id requirement")
	}
}

func TestRetrievalDocumentsAreScopedByBookID(t *testing.T) {
	store, err := OpenJSONStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	first, err := store.AddDocument(ingest.Document{
		Title:    "第一本",
		Format:   "md",
		Path:     "C:/books/first.md",
		Chapters: []ingest.Chapter{{Title: "全文", Order: 1, Text: "苹果 检索"}},
	}, false)
	if err != nil {
		t.Fatalf("add first: %v", err)
	}
	_, err = store.AddDocument(ingest.Document{
		Title:    "第二本",
		Format:   "md",
		Path:     "C:/books/second.md",
		Chapters: []ingest.Chapter{{Title: "全文", Order: 1, Text: "香蕉 图谱"}},
	}, false)
	if err != nil {
		t.Fatalf("add second: %v", err)
	}

	docs := store.RetrievalDocuments(first.Book.ID)
	if len(docs) == 0 {
		t.Fatal("expected scoped docs")
	}
	for _, doc := range docs {
		if doc.BookID != first.Book.ID {
			t.Fatalf("cross-book document leaked: %+v", doc)
		}
	}
}
