package storage

import (
	"time"

	"mcp-rag/internal/ingest"
	"mcp-rag/internal/retrieval"
)

type BookMeta struct {
	ID           string    `json:"id" jsonschema:"stable book id"`
	Title        string    `json:"title" jsonschema:"book title"`
	Format       string    `json:"format" jsonschema:"source format"`
	Path         string    `json:"path" jsonschema:"absolute source path"`
	Status       string    `json:"status" jsonschema:"ingest status"`
	ChapterCount int       `json:"chapter_count" jsonschema:"number of parsed chapters"`
	ChunkCount   int       `json:"chunk_count" jsonschema:"number of generated chunks"`
	CreatedAt    time.Time `json:"created_at" jsonschema:"first ingest time"`
	UpdatedAt    time.Time `json:"updated_at" jsonschema:"last ingest time"`
}

type ChapterRecord struct {
	ID       string   `json:"id" jsonschema:"stable chapter id"`
	BookID   string   `json:"book_id" jsonschema:"owning book id"`
	Title    string   `json:"title" jsonschema:"chapter title"`
	Order    int      `json:"order" jsonschema:"chapter order"`
	Page     int      `json:"page,omitempty" jsonschema:"optional source page"`
	Text     string   `json:"text" jsonschema:"chapter text"`
	ChunkIDs []string `json:"chunk_ids" jsonschema:"chunks generated from this chapter"`
}

type ChunkRecord struct {
	ID           string `json:"id" jsonschema:"stable chunk id"`
	BookID       string `json:"book_id" jsonschema:"owning book id"`
	ChapterID    string `json:"chapter_id" jsonschema:"owning chapter id"`
	ChapterTitle string `json:"chapter_title" jsonschema:"chapter title"`
	Index        int    `json:"index" jsonschema:"global chunk order in book"`
	Text         string `json:"text" jsonschema:"chunk text"`
	TokenSize    int    `json:"token_size" jsonschema:"rough token estimate"`
}

type IngestJob struct {
	ID          string     `json:"id" jsonschema:"stable ingest job id"`
	BookID      string     `json:"book_id,omitempty" jsonschema:"indexed book id when completed"`
	Path        string     `json:"path" jsonschema:"source path"`
	Title       string     `json:"title" jsonschema:"requested book title"`
	Status      string     `json:"status" jsonschema:"queued, running, indexed, or failed"`
	Error       string     `json:"error,omitempty" jsonschema:"sanitized failure reason"`
	StartedAt   time.Time  `json:"started_at" jsonschema:"job start time"`
	CompletedAt *time.Time `json:"completed_at,omitempty" jsonschema:"job completion time"`
}

type IngestResult struct {
	Book         BookMeta  `json:"book" jsonschema:"stored book metadata"`
	Job          IngestJob `json:"job" jsonschema:"completed ingest job"`
	ChapterCount int       `json:"chapter_count" jsonschema:"parsed chapter count"`
	ChunkCount   int       `json:"chunk_count" jsonschema:"generated chunk count"`
}

// Store is the persistence boundary used by MCP and the Eino graph.
type Store interface {
	AddDocument(doc ingest.Document, forceReindex bool) (IngestResult, error)
	ListBooks() []BookMeta
	GetBook(bookID string) (BookMeta, error)
	ResolveBookID(bookID string) (string, error)
	GetChapter(bookID string, title string) (ChapterRecord, error)
	RetrievalDocuments(bookID string) []retrieval.Document
	DeleteBook(bookID string) error
	RecordIngestFailure(path string, title string, message string) (IngestJob, error)
	ListIngestJobs(limit int) []IngestJob
	Close() error
}
