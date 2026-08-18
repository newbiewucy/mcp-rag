package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"mcp-rag/internal/ingest"
	"mcp-rag/internal/retrieval"
)

const sqliteSchemaVersion = 1

type SQLiteStore struct {
	db   *sql.DB
	path string
}

func OpenSQLiteStore(path string) (*SQLiteStore, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("sqlite path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create sqlite directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	store := &SQLiteStore{db: db, path: path}
	if err := store.initialize(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *SQLiteStore) initialize() error {
	for _, statement := range []string{
		`PRAGMA foreign_keys = ON`,
		`PRAGMA journal_mode = WAL`,
		`PRAGMA busy_timeout = 5000`,
	} {
		if _, err := s.db.Exec(statement); err != nil {
			return fmt.Errorf("configure sqlite: %w", err)
		}
	}
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("read sqlite schema version: %w", err)
	}
	if version > sqliteSchemaVersion {
		return fmt.Errorf("sqlite schema version %d is newer than supported version %d", version, sqliteSchemaVersion)
	}
	if version == 0 {
		if err := s.migrateV1(); err != nil {
			return err
		}
	}
	return s.db.Ping()
}

func (s *SQLiteStore) migrateV1() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TABLE IF NOT EXISTS books (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			format TEXT NOT NULL,
			path TEXT NOT NULL,
			status TEXT NOT NULL,
			chapter_count INTEGER NOT NULL,
			chunk_count INTEGER NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS chapters (
			id TEXT PRIMARY KEY,
			book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
			title TEXT NOT NULL,
			chapter_order INTEGER NOT NULL,
			page INTEGER NOT NULL DEFAULT 0,
			text TEXT NOT NULL,
			UNIQUE(book_id, chapter_order)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_chapters_book_title ON chapters(book_id, title)`,
		`CREATE TABLE IF NOT EXISTS chunks (
			id TEXT PRIMARY KEY,
			book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
			chapter_id TEXT NOT NULL REFERENCES chapters(id) ON DELETE CASCADE,
			chapter_title TEXT NOT NULL,
			chunk_index INTEGER NOT NULL,
			text TEXT NOT NULL,
			token_size INTEGER NOT NULL,
			UNIQUE(book_id, chunk_index)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_chunks_book ON chunks(book_id, chunk_index)`,
		`CREATE INDEX IF NOT EXISTS idx_chunks_chapter ON chunks(chapter_id, chunk_index)`,
		`CREATE TABLE IF NOT EXISTS ingest_jobs (
			id TEXT PRIMARY KEY,
			book_id TEXT,
			path TEXT NOT NULL,
			title TEXT NOT NULL,
			status TEXT NOT NULL,
			error TEXT NOT NULL DEFAULT '',
			started_at TEXT NOT NULL,
			completed_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_ingest_jobs_started ON ingest_jobs(started_at DESC)`,
		fmt.Sprintf(`PRAGMA user_version = %d`, sqliteSchemaVersion),
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			return fmt.Errorf("migrate sqlite schema: %w", err)
		}
	}
	return tx.Commit()
}

func (s *SQLiteStore) AddDocument(doc ingest.Document, forceReindex bool) (IngestResult, error) {
	if strings.TrimSpace(doc.Path) == "" {
		return IngestResult{}, errors.New("document path is required")
	}
	if strings.TrimSpace(doc.Title) == "" {
		return IngestResult{}, errors.New("document title is required")
	}
	bookID := stableID("book", doc.Path, doc.Title)
	now := time.Now().UTC()
	chunks := ingest.ChunkDocument(bookID, doc.Chapters, ingest.DefaultChunkSize, ingest.DefaultChunkOverlap)
	chapters := toChapterRecords(bookID, doc.Chapters, chunks)
	chunkRecords := toChunkRecords(chunks)

	tx, err := s.db.Begin()
	if err != nil {
		return IngestResult{}, err
	}
	defer tx.Rollback()

	createdAt := now
	var existingCreated string
	err = tx.QueryRow(`SELECT created_at FROM books WHERE id = ?`, bookID).Scan(&existingCreated)
	switch {
	case err == nil && !forceReindex:
		return IngestResult{}, fmt.Errorf("book already indexed as %q; pass force_reindex to rebuild", bookID)
	case err == nil:
		if parsed, parseErr := time.Parse(time.RFC3339Nano, existingCreated); parseErr == nil {
			createdAt = parsed
		}
	case !errors.Is(err, sql.ErrNoRows):
		return IngestResult{}, err
	}
	if _, err := tx.Exec(`DELETE FROM books WHERE id = ?`, bookID); err != nil {
		return IngestResult{}, err
	}
	book := BookMeta{
		ID: bookID, Title: doc.Title, Format: doc.Format, Path: doc.Path, Status: "indexed",
		ChapterCount: len(chapters), ChunkCount: len(chunkRecords), CreatedAt: createdAt, UpdatedAt: now,
	}
	if _, err := tx.Exec(`INSERT INTO books
		(id, title, format, path, status, chapter_count, chunk_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, book.ID, book.Title, book.Format, book.Path, book.Status,
		book.ChapterCount, book.ChunkCount, formatTime(book.CreatedAt), formatTime(book.UpdatedAt)); err != nil {
		return IngestResult{}, err
	}
	for _, chapter := range chapters {
		if _, err := tx.Exec(`INSERT INTO chapters
			(id, book_id, title, chapter_order, page, text) VALUES (?, ?, ?, ?, ?, ?)`,
			chapter.ID, chapter.BookID, chapter.Title, chapter.Order, chapter.Page, chapter.Text); err != nil {
			return IngestResult{}, err
		}
	}
	for _, chunk := range chunkRecords {
		if _, err := tx.Exec(`INSERT INTO chunks
			(id, book_id, chapter_id, chapter_title, chunk_index, text, token_size)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, chunk.ID, chunk.BookID, chunk.ChapterID,
			chunk.ChapterTitle, chunk.Index, chunk.Text, chunk.TokenSize); err != nil {
			return IngestResult{}, err
		}
	}
	completedAt := now
	job := IngestJob{
		ID: stableID("job", doc.Path, now.Format(time.RFC3339Nano)), BookID: bookID,
		Path: doc.Path, Title: doc.Title, Status: "indexed", StartedAt: now, CompletedAt: &completedAt,
	}
	if _, err := tx.Exec(`INSERT INTO ingest_jobs
		(id, book_id, path, title, status, error, started_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, job.ID, job.BookID, job.Path, job.Title, job.Status,
		job.Error, formatTime(job.StartedAt), formatTime(completedAt)); err != nil {
		return IngestResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	return IngestResult{Book: book, Job: job, ChapterCount: len(chapters), ChunkCount: len(chunkRecords)}, nil
}

func (s *SQLiteStore) ListBooks() []BookMeta {
	rows, err := s.db.Query(`SELECT id, title, format, path, status, chapter_count, chunk_count, created_at, updated_at
		FROM books ORDER BY created_at, id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var books []BookMeta
	for rows.Next() {
		book, err := scanBook(rows)
		if err != nil {
			return nil
		}
		books = append(books, book)
	}
	return books
}

func (s *SQLiteStore) GetBook(bookID string) (BookMeta, error) {
	return scanBook(s.db.QueryRow(`SELECT id, title, format, path, status, chapter_count, chunk_count, created_at, updated_at
		FROM books WHERE id = ?`, strings.TrimSpace(bookID)))
}

func (s *SQLiteStore) ResolveBookID(bookID string) (string, error) {
	bookID = strings.TrimSpace(bookID)
	if bookID != "" {
		if _, err := s.GetBook(bookID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", fmt.Errorf("book %q not found", bookID)
			}
			return "", err
		}
		return bookID, nil
	}
	rows, err := s.db.Query(`SELECT id FROM books ORDER BY created_at, id LIMIT 2`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	switch len(ids) {
	case 0:
		return "", errors.New("no books indexed")
	case 1:
		return ids[0], nil
	default:
		return "", errors.New("multiple books indexed; pass book_id")
	}
}

func (s *SQLiteStore) GetChapter(bookID string, title string) (ChapterRecord, error) {
	var chapter ChapterRecord
	err := s.db.QueryRow(`SELECT id, book_id, title, chapter_order, page, text
		FROM chapters WHERE book_id = ? AND title = ? COLLATE NOCASE`, strings.TrimSpace(bookID), strings.TrimSpace(title)).
		Scan(&chapter.ID, &chapter.BookID, &chapter.Title, &chapter.Order, &chapter.Page, &chapter.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return ChapterRecord{}, fmt.Errorf("chapter %q not found in book %q", title, bookID)
	}
	if err != nil {
		return ChapterRecord{}, err
	}
	rows, err := s.db.Query(`SELECT id FROM chunks WHERE chapter_id = ? ORDER BY chunk_index`, chapter.ID)
	if err != nil {
		return ChapterRecord{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var chunkID string
		if err := rows.Scan(&chunkID); err != nil {
			return ChapterRecord{}, err
		}
		chapter.ChunkIDs = append(chapter.ChunkIDs, chunkID)
	}
	return chapter, rows.Err()
}

func (s *SQLiteStore) RetrievalDocuments(bookID string) []retrieval.Document {
	rows, err := s.db.Query(`SELECT id, book_id, chapter_id, chapter_title, chunk_index, text, token_size
		FROM chunks WHERE book_id = ? ORDER BY chunk_index`, strings.TrimSpace(bookID))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var docs []retrieval.Document
	for rows.Next() {
		var doc retrieval.Document
		if err := rows.Scan(&doc.ID, &doc.BookID, &doc.ChapterID, &doc.ChapterTitle, &doc.Index, &doc.Text, &doc.TokenSize); err != nil {
			return nil
		}
		docs = append(docs, doc)
	}
	return docs
}

func (s *SQLiteStore) DeleteBook(bookID string) error {
	result, err := s.db.Exec(`DELETE FROM books WHERE id = ?`, strings.TrimSpace(bookID))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("book %q not found", bookID)
	}
	return nil
}

func (s *SQLiteStore) ListIngestJobs(limit int) []IngestJob {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(`SELECT id, COALESCE(book_id, ''), path, title, status, error, started_at, completed_at
		FROM ingest_jobs ORDER BY started_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var jobs []IngestJob
	for rows.Next() {
		var job IngestJob
		var started string
		var completed sql.NullString
		if err := rows.Scan(&job.ID, &job.BookID, &job.Path, &job.Title, &job.Status, &job.Error, &started, &completed); err != nil {
			return nil
		}
		job.StartedAt, _ = time.Parse(time.RFC3339Nano, started)
		if completed.Valid {
			value, parseErr := time.Parse(time.RFC3339Nano, completed.String)
			if parseErr == nil {
				job.CompletedAt = &value
			}
		}
		jobs = append(jobs, job)
	}
	return jobs
}

func (s *SQLiteStore) RecordIngestFailure(path string, title string, message string) (IngestJob, error) {
	now := time.Now().UTC()
	job := IngestJob{
		ID: stableID("job", path, now.Format(time.RFC3339Nano)), Path: path, Title: title,
		Status: "failed", Error: message, StartedAt: now, CompletedAt: &now,
	}
	_, err := s.db.Exec(`INSERT INTO ingest_jobs
		(id, book_id, path, title, status, error, started_at, completed_at)
		VALUES (?, NULL, ?, ?, ?, ?, ?, ?)`, job.ID, job.Path, job.Title, job.Status,
		job.Error, formatTime(job.StartedAt), formatTime(now))
	if err != nil {
		return IngestJob{}, err
	}
	return job, nil
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

type rowScanner interface {
	Scan(dest ...any) error
}

func scanBook(row rowScanner) (BookMeta, error) {
	var book BookMeta
	var createdAt, updatedAt string
	if err := row.Scan(&book.ID, &book.Title, &book.Format, &book.Path, &book.Status,
		&book.ChapterCount, &book.ChunkCount, &createdAt, &updatedAt); err != nil {
		return BookMeta{}, err
	}
	var err error
	book.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return BookMeta{}, err
	}
	book.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
	return book, err
}

func formatTime(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }
