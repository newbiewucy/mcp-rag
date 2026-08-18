package cache

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mcp-rag/internal/agent"
)

type failingSessionStore struct{}

func (failingSessionStore) LoadBookID(context.Context, string) (string, bool, error) {
	return "", false, errors.New("redis unavailable")
}

func (failingSessionStore) SaveBookID(context.Context, string, string) error {
	return errors.New("redis unavailable")
}

func TestFallbackSessionStoreUsesMemoryWhenRedisFails(t *testing.T) {
	fallback := agent.NewMemorySessionStore()
	store := FallbackSessionStore{Primary: failingSessionStore{}, Fallback: fallback}
	if err := store.SaveBookID(context.Background(), "session", "book-1"); err != nil {
		t.Fatalf("save fallback session: %v", err)
	}
	bookID, found, err := store.LoadBookID(context.Background(), "session")
	if err != nil || !found || bookID != "book-1" {
		t.Fatalf("unexpected fallback session: %q %t %v", bookID, found, err)
	}
}

func TestSearchKeyIsBookScopedAndStable(t *testing.T) {
	first := searchKey("book-1", " 什么是 RAG？ ", 5, "model")
	second := searchKey("book-1", "什么是 RAG？", 5, "model")
	other := searchKey("book-2", "什么是 RAG？", 5, "model")
	if first != second {
		t.Fatalf("expected normalized stable key: %q != %q", first, second)
	}
	if first == other || !strings.Contains(first, "book-1") {
		t.Fatalf("expected book-scoped key: %q / %q", first, other)
	}
}
