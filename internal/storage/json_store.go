package storage

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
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

type IngestResult struct {
	Book         BookMeta `json:"book" jsonschema:"stored book metadata"`
	ChapterCount int      `json:"chapter_count" jsonschema:"parsed chapter count"`
	ChunkCount   int      `json:"chunk_count" jsonschema:"generated chunk count"`
}

type JSONStore struct {
	mu   sync.RWMutex
	path string
	data metadata
}

type metadata struct {
	Books    []BookMeta      `json:"books"`
	Chapters []ChapterRecord `json:"chapters"`
	Chunks   []ChunkRecord   `json:"chunks"`
}

func OpenJSONStore(dataDir string) (*JSONStore, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}

	store := &JSONStore{path: filepath.Join(dataDir, "metadata.json")}
	content, err := os.ReadFile(store.path)
	if err != nil {
		if os.IsNotExist(err) {
			if err := store.saveLocked(); err != nil {
				return nil, err
			}
			return store, nil
		}
		return nil, err
	}
	if len(content) == 0 {
		return store, nil
	}
	if err := json.Unmarshal(content, &store.data); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *JSONStore) AddDocument(doc ingest.Document, forceReindex bool) (IngestResult, error) {
	if strings.TrimSpace(doc.Path) == "" {
		return IngestResult{}, errors.New("document path is required")
	}
	if strings.TrimSpace(doc.Title) == "" {
		return IngestResult{}, errors.New("document title is required")
	}

	bookID := stableID("book", doc.Path, doc.Title)
	now := time.Now().UTC()
	chunks := ingest.ChunkDocument(bookID, doc.Chapters, ingest.DefaultChunkSize, ingest.DefaultChunkOverlap)

	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, ok := s.findBookLocked(bookID); ok && !forceReindex {
		return IngestResult{}, fmt.Errorf("book already indexed as %q; pass force_reindex to rebuild", existing.ID)
	}

	createdAt := now
	if existing, ok := s.findBookLocked(bookID); ok {
		createdAt = existing.CreatedAt
	}

	book := BookMeta{
		ID:           bookID,
		Title:        doc.Title,
		Format:       doc.Format,
		Path:         doc.Path,
		Status:       "indexed",
		ChapterCount: len(doc.Chapters),
		ChunkCount:   len(chunks),
		CreatedAt:    createdAt,
		UpdatedAt:    now,
	}

	s.removeBookDataLocked(bookID)
	s.data.Books = append(s.data.Books, book)
	s.data.Chapters = append(s.data.Chapters, toChapterRecords(bookID, doc.Chapters, chunks)...)
	s.data.Chunks = append(s.data.Chunks, toChunkRecords(chunks)...)
	s.sortLocked()

	if err := s.saveLocked(); err != nil {
		return IngestResult{}, err
	}
	return IngestResult{Book: book, ChapterCount: len(doc.Chapters), ChunkCount: len(chunks)}, nil
}

func (s *JSONStore) ListBooks() []BookMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()

	books := make([]BookMeta, len(s.data.Books))
	copy(books, s.data.Books)
	return books
}

func (s *JSONStore) GetBook(bookID string) (BookMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	book, ok := s.findBookLocked(strings.TrimSpace(bookID))
	if !ok {
		return BookMeta{}, fmt.Errorf("book %q not found", bookID)
	}
	return book, nil
}

func (s *JSONStore) ResolveBookID(bookID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	bookID = strings.TrimSpace(bookID)
	if bookID != "" {
		if _, ok := s.findBookLocked(bookID); !ok {
			return "", fmt.Errorf("book %q not found", bookID)
		}
		return bookID, nil
	}
	switch len(s.data.Books) {
	case 0:
		return "", errors.New("no books indexed")
	case 1:
		return s.data.Books[0].ID, nil
	default:
		return "", errors.New("multiple books indexed; pass book_id")
	}
}

func (s *JSONStore) GetChapter(bookID string, title string) (ChapterRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	title = strings.TrimSpace(title)
	for _, chapter := range s.data.Chapters {
		if chapter.BookID == bookID && strings.EqualFold(chapter.Title, title) {
			return chapter, nil
		}
	}
	return ChapterRecord{}, fmt.Errorf("chapter %q not found in book %q", title, bookID)
}

func (s *JSONStore) ListChunks(bookID string) []ChunkRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var chunks []ChunkRecord
	for _, chunk := range s.data.Chunks {
		if chunk.BookID == bookID {
			chunks = append(chunks, chunk)
		}
	}
	return chunks
}

func (s *JSONStore) RetrievalDocuments(bookID string) []retrieval.Document {
	s.mu.RLock()
	defer s.mu.RUnlock()

	docs := make([]retrieval.Document, 0)
	for _, chunk := range s.data.Chunks {
		if chunk.BookID != bookID {
			continue
		}
		docs = append(docs, retrieval.Document{
			ID:           chunk.ID,
			BookID:       chunk.BookID,
			ChapterID:    chunk.ChapterID,
			ChapterTitle: chunk.ChapterTitle,
			Index:        chunk.Index,
			Text:         chunk.Text,
			TokenSize:    chunk.TokenSize,
		})
	}
	return docs
}

func (s *JSONStore) findBookLocked(bookID string) (BookMeta, bool) {
	for _, book := range s.data.Books {
		if book.ID == bookID {
			return book, true
		}
	}
	return BookMeta{}, false
}

func (s *JSONStore) removeBookDataLocked(bookID string) {
	s.data.Books = filterBooks(s.data.Books, bookID)
	s.data.Chapters = filterChapters(s.data.Chapters, bookID)
	s.data.Chunks = filterChunks(s.data.Chunks, bookID)
}

func (s *JSONStore) sortLocked() {
	sort.Slice(s.data.Books, func(i, j int) bool {
		return s.data.Books[i].CreatedAt.Before(s.data.Books[j].CreatedAt)
	})
	sort.Slice(s.data.Chapters, func(i, j int) bool {
		if s.data.Chapters[i].BookID == s.data.Chapters[j].BookID {
			return s.data.Chapters[i].Order < s.data.Chapters[j].Order
		}
		return s.data.Chapters[i].BookID < s.data.Chapters[j].BookID
	})
	sort.Slice(s.data.Chunks, func(i, j int) bool {
		if s.data.Chunks[i].BookID == s.data.Chunks[j].BookID {
			return s.data.Chunks[i].Index < s.data.Chunks[j].Index
		}
		return s.data.Chunks[i].BookID < s.data.Chunks[j].BookID
	})
}

func (s *JSONStore) saveLocked() error {
	content, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, content, 0o644)
}

func toChapterRecords(bookID string, chapters []ingest.Chapter, chunks []ingest.Chunk) []ChapterRecord {
	chunkIDsByChapter := map[string][]string{}
	for _, chunk := range chunks {
		chunkIDsByChapter[chunk.ChapterID] = append(chunkIDsByChapter[chunk.ChapterID], chunk.ID)
	}

	records := make([]ChapterRecord, 0, len(chapters))
	for _, chapter := range chapters {
		chapterID := stableID(bookID, "chapter", chapter.Title, fmt.Sprint(chapter.Order))
		records = append(records, ChapterRecord{
			ID:       chapterID,
			BookID:   bookID,
			Title:    chapter.Title,
			Order:    chapter.Order,
			Page:     chapter.Page,
			Text:     chapter.Text,
			ChunkIDs: chunkIDsByChapter[chapterID],
		})
	}
	return records
}

func toChunkRecords(chunks []ingest.Chunk) []ChunkRecord {
	records := make([]ChunkRecord, 0, len(chunks))
	for _, chunk := range chunks {
		records = append(records, ChunkRecord{
			ID:           chunk.ID,
			BookID:       chunk.BookID,
			ChapterID:    chunk.ChapterID,
			ChapterTitle: chunk.ChapterTitle,
			Index:        chunk.Index,
			Text:         chunk.Text,
			TokenSize:    chunk.TokenSize,
		})
	}
	return records
}

func filterBooks(books []BookMeta, bookID string) []BookMeta {
	out := books[:0]
	for _, book := range books {
		if book.ID != bookID {
			out = append(out, book)
		}
	}
	return out
}

func filterChapters(chapters []ChapterRecord, bookID string) []ChapterRecord {
	out := chapters[:0]
	for _, chapter := range chapters {
		if chapter.BookID != bookID {
			out = append(out, chapter)
		}
	}
	return out
}

func filterChunks(chunks []ChunkRecord, bookID string) []ChunkRecord {
	out := chunks[:0]
	for _, chunk := range chunks {
		if chunk.BookID != bookID {
			out = append(out, chunk)
		}
	}
	return out
}

func stableID(parts ...string) string {
	sum := sha1.Sum([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:16]
}
