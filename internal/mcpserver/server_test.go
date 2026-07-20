package mcpserver

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-rag/internal/config"
	"mcp-rag/internal/storage"
)

func TestServerListsStage0Tools(t *testing.T) {
	ctx := context.Background()
	store, err := storage.OpenJSONStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		ServerName:    "mcp-rag-test",
		ServerVersion: "test",
		DataDir:       t.TempDir(),
		LogLevel:      slog.LevelInfo,
	}

	server := New(cfg, store, logger)
	client := mcp.NewClient(&mcp.Implementation{Name: "stage0-test-client", Version: "test"}, nil)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()

	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	defer serverSession.Close()

	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	defer clientSession.Close()

	result, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}

	var names []string
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
	}
	for _, want := range []string{"load_book", "list_books", "search_book", "get_chapter"} {
		if !slices.Contains(names, want) {
			t.Fatalf("tool %q not registered; got %v", want, names)
		}
	}
}
