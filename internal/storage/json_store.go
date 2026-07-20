package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type BookMeta struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Format    string    `json:"format"`
	Path      string    `json:"path"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type JSONStore struct {
	mu   sync.RWMutex
	path string
	data metadata
}

type metadata struct {
	Books []BookMeta `json:"books"`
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

func (s *JSONStore) ListBooks() []BookMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()

	books := make([]BookMeta, len(s.data.Books))
	copy(books, s.data.Books)
	return books
}

func (s *JSONStore) saveLocked() error {
	content, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, content, 0o644)
}
