package storage

import (
	"path/filepath"
	"testing"

	"mcp-rag/internal/ingest"
)

func TestSQLiteStorePersistsAndScopesBookData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "books.db")
	store, err := OpenSQLiteStore(path)
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	first, err := store.AddDocument(testDocument("第一本", "C:/books/first.md", "苹果 检索"), false)
	if err != nil {
		t.Fatalf("add first book: %v", err)
	}
	second, err := store.AddDocument(testDocument("第二本", "C:/books/second.md", "香蕉 图谱"), false)
	if err != nil {
		t.Fatalf("add second book: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close sqlite store: %v", err)
	}

	store, err = OpenSQLiteStore(path)
	if err != nil {
		t.Fatalf("reopen sqlite store: %v", err)
	}
	defer store.Close()
	if got := len(store.ListBooks()); got != 2 {
		t.Fatalf("expected two persisted books, got %d", got)
	}
	for _, doc := range store.RetrievalDocuments(first.Book.ID) {
		if doc.BookID != first.Book.ID {
			t.Fatalf("cross-book chunk leaked: %+v", doc)
		}
	}
	if _, err := store.ResolveBookID(""); err == nil {
		t.Fatal("expected explicit book_id with multiple books")
	}
	if err := store.DeleteBook(second.Book.ID); err != nil {
		t.Fatalf("delete second book: %v", err)
	}
	if len(store.RetrievalDocuments(second.Book.ID)) != 0 {
		t.Fatal("expected cascade deletion of chunks")
	}
	if resolved, err := store.ResolveBookID(""); err != nil || resolved != first.Book.ID {
		t.Fatalf("unexpected remaining book resolution: %q, %v", resolved, err)
	}
}

func TestSQLiteStoreForceReindexAndIngestJobs(t *testing.T) {
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "books.db"))
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer store.Close()
	doc := testDocument("测试书", "C:/books/test.md", "第一版")
	first, err := store.AddDocument(doc, false)
	if err != nil {
		t.Fatalf("initial ingest: %v", err)
	}
	if _, err := store.AddDocument(doc, false); err == nil {
		t.Fatal("expected duplicate ingest rejection")
	}
	doc.Chapters[0].Text = "第二版"
	second, err := store.AddDocument(doc, true)
	if err != nil {
		t.Fatalf("force reindex: %v", err)
	}
	if !second.Book.CreatedAt.Equal(first.Book.CreatedAt) {
		t.Fatalf("force reindex changed created time: %v != %v", second.Book.CreatedAt, first.Book.CreatedAt)
	}
	jobs := store.ListIngestJobs(10)
	if len(jobs) != 2 || jobs[0].Status != "indexed" || jobs[0].BookID != first.Book.ID {
		t.Fatalf("unexpected ingest jobs: %+v", jobs)
	}
	chapter, err := store.GetChapter(first.Book.ID, "全文")
	if err != nil {
		t.Fatalf("get reindexed chapter: %v", err)
	}
	if chapter.Text != "第二版" {
		t.Fatalf("unexpected reindexed content: %q", chapter.Text)
	}
}

func TestSQLiteStoreRecordsFailedIngest(t *testing.T) {
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "books.db"))
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer store.Close()
	job, err := store.RecordIngestFailure("C:/books/missing.md", "缺失书籍", "file not found")
	if err != nil {
		t.Fatalf("record failed ingest: %v", err)
	}
	jobs := store.ListIngestJobs(1)
	if len(jobs) != 1 || jobs[0].ID != job.ID || jobs[0].Status != "failed" || jobs[0].Error != "file not found" {
		t.Fatalf("unexpected failed ingest job: %+v", jobs)
	}
}

func TestSQLiteSchemaVersion(t *testing.T) {
	store, err := OpenSQLiteStore(filepath.Join(t.TempDir(), "books.db"))
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer store.Close()
	var version int
	if err := store.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("read schema version: %v", err)
	}
	if version != sqliteSchemaVersion {
		t.Fatalf("unexpected schema version: %d", version)
	}
}

func TestMigrateJSONToSQLite(t *testing.T) {
	dataDir := t.TempDir()
	legacy, err := OpenJSONStore(dataDir)
	if err != nil {
		t.Fatalf("open JSON store: %v", err)
	}
	legacyResult, err := legacy.AddDocument(testDocument("旧书", "C:/books/legacy.md", "旧存储内容"), false)
	if err != nil {
		t.Fatalf("add legacy book: %v", err)
	}
	target, err := OpenSQLiteStore(filepath.Join(dataDir, "books.db"))
	if err != nil {
		t.Fatalf("open SQLite store: %v", err)
	}
	defer target.Close()
	migrated, err := MigrateJSONToSQLite(dataDir, target)
	if err != nil || migrated != 1 {
		t.Fatalf("migrate JSON: count=%d err=%v", migrated, err)
	}
	book, err := target.GetBook(legacyResult.Book.ID)
	if err != nil || book.Title != "旧书" {
		t.Fatalf("migrated book missing: %+v %v", book, err)
	}
	if migrated, err := MigrateJSONToSQLite(dataDir, target); err != nil || migrated != 0 {
		t.Fatalf("migration was not idempotent: count=%d err=%v", migrated, err)
	}
}

func testDocument(title string, path string, text string) ingest.Document {
	return ingest.Document{
		Title: title, Format: "md", Path: path,
		Chapters: []ingest.Chapter{{Title: "全文", Order: 1, Text: text}},
	}
}
