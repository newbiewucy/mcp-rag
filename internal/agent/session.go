package agent

import (
	"context"
	"sync"
)

type SessionStore interface {
	LoadBookID(ctx context.Context, sessionID string) (string, bool, error)
	SaveBookID(ctx context.Context, sessionID string, bookID string) error
}

type MemorySessionStore struct {
	mu      sync.RWMutex
	bookIDs map[string]string
}

func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{bookIDs: map[string]string{}}
}

func (s *MemorySessionStore) LoadBookID(_ context.Context, sessionID string) (string, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	bookID, ok := s.bookIDs[sessionID]
	return bookID, ok, nil
}

func (s *MemorySessionStore) SaveBookID(_ context.Context, sessionID string, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bookIDs[sessionID] = bookID
	return nil
}
