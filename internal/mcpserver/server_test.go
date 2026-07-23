package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-rag/internal/config"
	"mcp-rag/internal/storage"
)

func TestServerListsStage0Tools(t *testing.T) {
	ctx, clientSession, cleanup := connectTestServer(t)
	defer cleanup()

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

func TestLoadBookAndGetChapterThroughMCP(t *testing.T) {
	ctx, clientSession, cleanup := connectTestServer(t)
	defer cleanup()

	bookPath := filepath.Join(t.TempDir(), "book.md")
	content := "# 第一章 起点\n这是第一章。\n\n# 第二章 方法\n这是第二章。"
	if err := os.WriteFile(bookPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write test book: %v", err)
	}

	loadResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "load_book",
		Arguments: map[string]any{
			"path":  bookPath,
			"title": "测试书",
		},
	})
	if err != nil {
		t.Fatalf("load_book: %v", err)
	}
	var load struct {
		Data LoadBookData `json:"data"`
	}
	mustStructuredContent(t, loadResult.StructuredContent, &load)
	if load.Data.BookID == "" || load.Data.ChapterCount != 2 || load.Data.ChunkCount == 0 {
		t.Fatalf("unexpected load result: %+v", load.Data)
	}

	chapterResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "get_chapter",
		Arguments: map[string]any{
			"book_id": load.Data.BookID,
			"chapter": "第二章 方法",
		},
	})
	if err != nil {
		t.Fatalf("get_chapter: %v", err)
	}
	var chapter struct {
		Data GetChapterData `json:"data"`
	}
	mustStructuredContent(t, chapterResult.StructuredContent, &chapter)
	if chapter.Data.Text != "这是第二章。" {
		t.Fatalf("unexpected chapter text: %q", chapter.Data.Text)
	}
	if len(chapter.Data.ChunkIDs) == 0 {
		t.Fatal("expected chapter chunk ids")
	}
}

func connectTestServer(t *testing.T) (context.Context, *mcp.ClientSession, func()) {
	t.Helper()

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
	client := mcp.NewClient(&mcp.Implementation{Name: "stage-test-client", Version: "test"}, nil)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()

	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		serverSession.Close()
		t.Fatalf("connect client: %v", err)
	}

	return ctx, clientSession, func() {
		clientSession.Close()
		serverSession.Close()
	}
}

func mustStructuredContent(t *testing.T, content any, out any) {
	t.Helper()

	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("unmarshal structured content: %v", err)
	}
}
