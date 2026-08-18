package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-rag/internal/config"
	"mcp-rag/internal/llm"
	"mcp-rag/internal/storage"
)

type promptAwareLLM struct{}

func (promptAwareLLM) Generate(_ context.Context, request llm.Request) (llm.Response, error) {
	pattern := regexp.MustCompile(`E1 \[([^ ]+)`)
	for _, message := range request.Messages {
		match := pattern.FindStringSubmatch(message.Content)
		if len(match) == 2 {
			return llm.Response{
				Content:  `{"conclusion":"API 生成答案","reasoning":["基于检索证据"],"citation_ids":["` + match[1] + `"]}`,
				Model:    "mcp-test-model",
				Provider: llm.ProviderOpenAIResponses,
			}, nil
		}
	}
	return llm.Response{}, io.EOF
}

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
	for _, want := range []string{"load_book", "list_books", "search_book", "get_chapter", "delete_book", "list_ingest_jobs", "system_status"} {
		if !slices.Contains(names, want) {
			t.Fatalf("tool %q not registered; got %v", want, names)
		}
	}
}

func TestIngestStatusAndDeleteBookThroughMCP(t *testing.T) {
	ctx, clientSession, cleanup := connectTestServer(t)
	defer cleanup()

	bookPath := filepath.Join(t.TempDir(), "delete.md")
	if err := os.WriteFile(bookPath, []byte("# 第一章\n待删除内容。"), 0o644); err != nil {
		t.Fatalf("write test book: %v", err)
	}
	bookID := loadTestBook(t, ctx, clientSession, bookPath)

	jobsResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "list_ingest_jobs", Arguments: map[string]any{"limit": 5}})
	if err != nil {
		t.Fatalf("list_ingest_jobs: %v", err)
	}
	var jobs struct {
		Data ListIngestJobsData `json:"data"`
	}
	mustStructuredContent(t, jobsResult.StructuredContent, &jobs)
	if len(jobs.Data.Jobs) != 1 || jobs.Data.Jobs[0].BookID != bookID || jobs.Data.Jobs[0].Status != "indexed" {
		t.Fatalf("unexpected ingest jobs: %+v", jobs.Data.Jobs)
	}

	deleteResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "delete_book", Arguments: map[string]any{"book_id": bookID}})
	if err != nil {
		t.Fatalf("delete_book: %v", err)
	}
	var deleted struct {
		Data DeleteBookData `json:"data"`
	}
	mustStructuredContent(t, deleteResult.StructuredContent, &deleted)
	if deleted.Data.BookID != bookID || deleted.Data.Status != "deleted" {
		t.Fatalf("unexpected delete result: %+v", deleted.Data)
	}

	listResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "list_books", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("list_books: %v", err)
	}
	var books struct {
		Data ListBooksData `json:"data"`
	}
	mustStructuredContent(t, listResult.StructuredContent, &books)
	if len(books.Data.Books) != 0 {
		t.Fatalf("book was not deleted: %+v", books.Data.Books)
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

func TestSearchBookReturnsCitationsThroughMCP(t *testing.T) {
	ctx, clientSession, cleanup := connectTestServer(t)
	defer cleanup()

	bookPath := filepath.Join(t.TempDir(), "rag.md")
	content := "# 第一章 RAG\nRAG 使用外部证据回答问题。\n\n# 第二章 图谱\n知识图谱表达实体关系。"
	if err := os.WriteFile(bookPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write test book: %v", err)
	}
	bookID := loadTestBook(t, ctx, clientSession, bookPath)

	searchResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "search_book",
		Arguments: map[string]any{
			"book_id": bookID,
			"query":   "实体关系 图谱",
			"top_k":   3,
		},
	})
	if err != nil {
		t.Fatalf("search_book: %v", err)
	}
	var search struct {
		Data SearchBookData `json:"data"`
	}
	mustStructuredContent(t, searchResult.StructuredContent, &search)
	if search.Data.BookID != bookID {
		t.Fatalf("unexpected book id: %q", search.Data.BookID)
	}
	if len(search.Data.Answer.Citations) == 0 {
		t.Fatalf("expected citations: %+v", search.Data.Answer)
	}
	if search.Data.Answer.Citations[0].Chapter != "第二章 图谱" {
		t.Fatalf("unexpected top citation: %+v", search.Data.Answer.Citations[0])
	}
	if !search.Data.SelfCheck.Passed {
		t.Fatalf("expected self check to pass: %+v", search.Data.SelfCheck)
	}
	if len(search.Data.Trace.Nodes) == 0 {
		t.Fatalf("expected graph node trace: %+v", search.Data.Trace)
	}
}

func TestSearchBookWithoutEvidenceRefusesAnswerThroughMCP(t *testing.T) {
	ctx, clientSession, cleanup := connectTestServer(t)
	defer cleanup()

	bookPath := filepath.Join(t.TempDir(), "rag.md")
	if err := os.WriteFile(bookPath, []byte("# 第一章\n只有 RAG 内容。"), 0o644); err != nil {
		t.Fatalf("write test book: %v", err)
	}
	bookID := loadTestBook(t, ctx, clientSession, bookPath)

	searchResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "search_book",
		Arguments: map[string]any{
			"book_id": bookID,
			"query":   "完全不存在的量子香蕉",
		},
	})
	if err != nil {
		t.Fatalf("search_book: %v", err)
	}
	var search struct {
		Data SearchBookData `json:"data"`
	}
	mustStructuredContent(t, searchResult.StructuredContent, &search)
	if len(search.Data.Answer.Citations) != 0 {
		t.Fatalf("expected no citations: %+v", search.Data.Answer.Citations)
	}
	if search.Data.Trace.RetrievedCount != 0 {
		t.Fatalf("expected empty retrieval trace: %+v", search.Data.Trace)
	}
	if !search.Data.SelfCheck.Passed {
		t.Fatalf("safe refusal should pass self check: %+v", search.Data.SelfCheck)
	}
}

func TestSearchBookUsesInjectedAPILLMThroughMCP(t *testing.T) {
	ctx, clientSession, cleanup := connectTestServerWithLLM(t, promptAwareLLM{})
	defer cleanup()

	bookPath := filepath.Join(t.TempDir(), "api.md")
	if err := os.WriteFile(bookPath, []byte("# 第一章\nRAG 使用证据回答问题。"), 0o644); err != nil {
		t.Fatalf("write test book: %v", err)
	}
	bookID := loadTestBook(t, ctx, clientSession, bookPath)
	searchResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "search_book",
		Arguments: map[string]any{
			"book_id": bookID,
			"query":   "RAG 如何回答问题？",
		},
	})
	if err != nil {
		t.Fatalf("search_book: %v", err)
	}
	var search struct {
		Data SearchBookData `json:"data"`
	}
	mustStructuredContent(t, searchResult.StructuredContent, &search)
	if search.Data.Answer.Conclusion != "API 生成答案" || search.Data.Trace.GenerationMode != "api" {
		t.Fatalf("unexpected API result: %+v", search.Data)
	}
}

func TestSearchBookRestoresBookFromSessionThroughMCP(t *testing.T) {
	ctx, clientSession, cleanup := connectTestServer(t)
	defer cleanup()

	firstPath := filepath.Join(t.TempDir(), "first.md")
	secondPath := filepath.Join(t.TempDir(), "second.md")
	if err := os.WriteFile(firstPath, []byte("# 第一章\n苹果属于第一本书。"), 0o644); err != nil {
		t.Fatalf("write first book: %v", err)
	}
	if err := os.WriteFile(secondPath, []byte("# 第一章\n香蕉属于第二本书。"), 0o644); err != nil {
		t.Fatalf("write second book: %v", err)
	}
	firstBookID := loadTestBook(t, ctx, clientSession, firstPath)
	_ = loadTestBook(t, ctx, clientSession, secondPath)

	for index, arguments := range []map[string]any{
		{"session_id": "mcp-session", "book_id": firstBookID, "query": "什么是苹果？"},
		{"session_id": "mcp-session", "query": "什么是苹果？"},
	} {
		result, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "search_book", Arguments: arguments})
		if err != nil {
			t.Fatalf("search %d: %v", index+1, err)
		}
		var search struct {
			Data SearchBookData `json:"data"`
		}
		mustStructuredContent(t, result.StructuredContent, &search)
		if search.Data.BookID != firstBookID || search.Data.Trace.SessionID != "mcp-session" {
			t.Fatalf("session search %d selected wrong book: %+v", index+1, search.Data)
		}
	}
}

func connectTestServer(t *testing.T) (context.Context, *mcp.ClientSession, func()) {
	return connectTestServerWithLLM(t, nil)
}

func connectTestServerWithLLM(t *testing.T, llmClient llm.Client) (context.Context, *mcp.ClientSession, func()) {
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

	server := NewWithLLM(cfg, store, llmClient, logger)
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

func loadTestBook(t *testing.T, ctx context.Context, clientSession *mcp.ClientSession, path string) string {
	t.Helper()

	loadResult, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "load_book",
		Arguments: map[string]any{
			"path":  path,
			"title": filepath.Base(path),
		},
	})
	if err != nil {
		t.Fatalf("load_book: %v", err)
	}
	var load struct {
		Data LoadBookData `json:"data"`
	}
	mustStructuredContent(t, loadResult.StructuredContent, &load)
	if load.Data.BookID == "" {
		t.Fatalf("missing book id: %+v", load.Data)
	}
	return load.Data.BookID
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
