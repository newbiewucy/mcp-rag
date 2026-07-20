package mcpserver

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-rag/internal/app"
	"mcp-rag/internal/storage"
)

type LoadBookInput struct {
	Path         string `json:"path" jsonschema:"local path to the book file"`
	Title        string `json:"title,omitempty" jsonschema:"optional display title"`
	ForceReindex bool   `json:"force_reindex,omitempty" jsonschema:"whether to rebuild existing indexes"`
}

type LoadBookData struct {
	NextStage string `json:"next_stage" jsonschema:"next implementation stage"`
}

type ListBooksInput struct{}

type ListBooksData struct {
	Books []storage.BookMeta `json:"books" jsonschema:"known local book metadata"`
}

type SearchBookInput struct {
	BookID string `json:"book_id,omitempty" jsonschema:"required when multiple books exist"`
	Query  string `json:"query" jsonschema:"question to answer using the selected book"`
	TopK   int    `json:"top_k,omitempty" jsonschema:"number of evidence chunks to retrieve"`
}

type SearchBookData struct {
	RequiredGraph string `json:"required_graph" jsonschema:"planned Eino graph path"`
}

type GetChapterInput struct {
	BookID  string `json:"book_id,omitempty" jsonschema:"required when multiple books exist"`
	Chapter string `json:"chapter" jsonschema:"chapter title to read"`
}

type GetChapterData struct {
	NextStage string `json:"next_stage" jsonschema:"next implementation stage"`
}

func registerTools(server *mcp.Server, deps Dependencies) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "load_book",
		Description: "Stage 0 registered tool: import and index a local book in Stage 1.",
	}, deps.loadBook)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_books",
		Description: "List local book metadata from the Stage 0 metadata store.",
	}, deps.listBooks)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_book",
		Description: "Stage 0 registered tool: answer questions through the Eino RAG graph in later stages.",
	}, deps.searchBook)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_chapter",
		Description: "Stage 0 registered tool: read chapter text after ingest is implemented.",
	}, deps.getChapter)
}

func (d Dependencies) loadBook(ctx context.Context, req *mcp.CallToolRequest, input LoadBookInput) (*mcp.CallToolResult, app.ToolResponse[LoadBookData], error) {
	_ = ctx
	_ = req
	if strings.TrimSpace(input.Path) == "" {
		return nil, app.ToolResponse[LoadBookData]{}, app.NewError(app.ErrInvalidArgument, "path is required", true, "pass a local txt/md/epub/pdf path")
	}
	d.Logger.Info("stage0 load_book called", "path", input.Path, "title", input.Title)
	return nil, app.Planned("load_book is registered; book parsing and indexing are implemented in Stage 1.", LoadBookData{
		NextStage: "Stage 1: BookLoader, chapter detection, chunking, and metadata writes",
	}), nil
}

func (d Dependencies) listBooks(ctx context.Context, req *mcp.CallToolRequest, input ListBooksInput) (*mcp.CallToolResult, app.ToolResponse[ListBooksData], error) {
	_ = ctx
	_ = req
	_ = input
	books := d.Store.ListBooks()
	return nil, app.OK("metadata store is available", ListBooksData{Books: books}), nil
}

func (d Dependencies) searchBook(ctx context.Context, req *mcp.CallToolRequest, input SearchBookInput) (*mcp.CallToolResult, app.ToolResponse[SearchBookData], error) {
	_ = ctx
	_ = req
	if strings.TrimSpace(input.Query) == "" {
		return nil, app.ToolResponse[SearchBookData]{}, app.NewError(app.ErrInvalidArgument, "query is required", true, "pass a natural-language question")
	}
	if input.TopK == 0 {
		input.TopK = 5
	}
	d.Logger.Info("stage0 search_book called", "book_id", input.BookID, "top_k", input.TopK)
	return nil, app.Planned("search_book is registered; Eino RAG graph execution begins in Stage 3 after Stage 1-2 ingest and retrieval.", SearchBookData{
		RequiredGraph: "InputNormalize -> BookResolve -> Retrieval -> Rerank -> PromptBuild -> LLMGenerate -> SelfCheck -> FormatResult",
	}), nil
}

func (d Dependencies) getChapter(ctx context.Context, req *mcp.CallToolRequest, input GetChapterInput) (*mcp.CallToolResult, app.ToolResponse[GetChapterData], error) {
	_ = ctx
	_ = req
	if strings.TrimSpace(input.Chapter) == "" {
		return nil, app.ToolResponse[GetChapterData]{}, app.NewError(app.ErrInvalidArgument, "chapter is required", true, "pass the exact chapter title")
	}
	d.Logger.Info("stage0 get_chapter called", "book_id", input.BookID, "chapter", input.Chapter)
	return nil, app.Planned("get_chapter is registered; chapter storage and lookup are implemented in Stage 1.", GetChapterData{
		NextStage: "Stage 1: chapter-aware parsing and persistent chapter records",
	}), nil
}
