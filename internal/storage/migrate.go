package storage

import (
	"fmt"
	"os"
	"path/filepath"

	"mcp-rag/internal/ingest"
)

// MigrateJSONToSQLite imports the legacy metadata.json once when SQLite is empty.
func MigrateJSONToSQLite(dataDir string, target *SQLiteStore) (int, error) {
	legacyPath := filepath.Join(dataDir, "metadata.json")
	if _, err := os.Stat(legacyPath); err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	if len(target.ListBooks()) > 0 {
		return 0, nil
	}
	legacy, err := OpenJSONStore(dataDir)
	if err != nil {
		return 0, fmt.Errorf("open legacy JSON store: %w", err)
	}
	legacy.mu.RLock()
	defer legacy.mu.RUnlock()

	chaptersByBook := make(map[string][]ingest.Chapter)
	for _, chapter := range legacy.data.Chapters {
		chaptersByBook[chapter.BookID] = append(chaptersByBook[chapter.BookID], ingest.Chapter{
			Title: chapter.Title, Order: chapter.Order, Page: chapter.Page, Text: chapter.Text,
		})
	}
	migrated := 0
	for _, book := range legacy.data.Books {
		doc := ingest.Document{
			Title: book.Title, Format: book.Format, Path: book.Path, Chapters: chaptersByBook[book.ID],
		}
		if _, err := target.AddDocument(doc, false); err != nil {
			return migrated, fmt.Errorf("migrate book %q: %w", book.ID, err)
		}
		migrated++
	}
	return migrated, nil
}
