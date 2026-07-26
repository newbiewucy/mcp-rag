package mcpserver

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-rag/internal/app"
	"mcp-rag/internal/ingest"
	"mcp-rag/internal/retrieval"
	"mcp-rag/internal/storage"
)

type LoadBookInput struct {
	Path         string `json:"path" jsonschema:"local path to the book file"`
	Title        string `json:"title,omitempty" jsonschema:"optional display title"`
	ForceReindex bool   `json:"force_reindex,omitempty" jsonschema:"whether to rebuild existing indexes"`
}

type LoadBookData struct {
	BookID       string `json:"book_id" jsonschema:"stable book id"`
	Title        string `json:"title" jsonschema:"book title"`
	Format       string `json:"format" jsonschema:"source format"`
	ChapterCount int    `json:"chapter_count" jsonschema:"parsed chapter count"`
	ChunkCount   int    `json:"chunk_count" jsonschema:"generated chunk count"`
	Status       string `json:"status" jsonschema:"ingest status"`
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
	BookID string           `json:"book_id" jsonschema:"searched book id"`
	Answer retrieval.Answer `json:"answer" jsonschema:"grounded answer with citations"`
	Trace  SearchTrace      `json:"trace" jsonschema:"retrieval trace"`
}

type SearchTrace struct {
	Source         string `json:"source" jsonschema:"retrieval source"`
	TopK           int    `json:"top_k" jsonschema:"requested top k"`
	RetrievedCount int    `json:"retrieved_count" jsonschema:"number of retrieved chunks"`
}

type GetChapterInput struct {
	BookID  string `json:"book_id,omitempty" jsonschema:"required when multiple books exist"`
	Chapter string `json:"chapter" jsonschema:"chapter title to read"`
}

type GetChapterData struct {
	BookID   string   `json:"book_id" jsonschema:"owning book id"`
	Chapter  string   `json:"chapter" jsonschema:"chapter title"`
	Order    int      `json:"order" jsonschema:"chapter order"`
	Text     string   `json:"text" jsonschema:"chapter text"`
	ChunkIDs []string `json:"chunk_ids" jsonschema:"chunks generated from this chapter"`
}

func registerTools(server *mcp.Server, deps Dependencies) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "load_book",
		Description: "Import a local txt/md/epub book, detect chapters, create chunks, and store metadata.",
	}, deps.loadBook)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_books",
		Description: "List local book metadata from the current metadata store.",
	}, deps.listBooks)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_book",
		Description: "Search the selected book with BM25 and return an extractive answer with citations.",
	}, deps.searchBook)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_chapter",
		Description: "Read a stored chapter by exact title. book_id is optional only when one book is indexed.",
	}, deps.getChapter)
}

func (d Dependencies) loadBook(ctx context.Context, req *mcp.CallToolRequest, input LoadBookInput) (*mcp.CallToolResult, app.ToolResponse[LoadBookData], error) {
	_ = ctx
	_ = req
	if strings.TrimSpace(input.Path) == "" {
		return nil, app.ToolResponse[LoadBookData]{}, app.NewError(app.ErrInvalidArgument, "path is required", true, "pass a local txt/md/epub/pdf path")
	}
	doc, err := ingest.NewFileLoader().Load(input.Path, input.Title)
	if err != nil {
		return nil, app.ToolResponse[LoadBookData]{}, err
	}
	result, err := d.Store.AddDocument(doc, input.ForceReindex)
	if err != nil {
		return nil, app.ToolResponse[LoadBookData]{}, err
	}

	d.Logger.Info("book indexed", "book_id", result.Book.ID, "title", result.Book.Title, "chapters", result.ChapterCount, "chunks", result.ChunkCount)
	return nil, app.OK("book indexed", LoadBookData{
		BookID:       result.Book.ID,
		Title:        result.Book.Title,
		Format:       result.Book.Format,
		ChapterCount: result.ChapterCount,
		ChunkCount:   result.ChunkCount,
		Status:       result.Book.Status,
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
	if input.TopK <= 0 {
		input.TopK = 5
	}
	if input.TopK > 20 {
		input.TopK = 20
	}
	bookID, err := d.Store.ResolveBookID(input.BookID)
	if err != nil {
		return nil, app.ToolResponse[SearchBookData]{}, err
	}

	docs := d.Store.RetrievalDocuments(bookID)
	hits := retrieval.NewBM25().Search(docs, input.Query, input.TopK)
	answer := retrieval.BuildExtractiveAnswer(input.Query, hits)

	d.Logger.Info("book searched", "book_id", bookID, "top_k", input.TopK, "hits", len(hits))
	return nil, app.OK("book searched", SearchBookData{
		BookID: bookID,
		Answer: answer,
		Trace: SearchTrace{
			Source:         "bm25",
			TopK:           input.TopK,
			RetrievedCount: len(hits),
		},
	}), nil
}

func (d Dependencies) getChapter(ctx context.Context, req *mcp.CallToolRequest, input GetChapterInput) (*mcp.CallToolResult, app.ToolResponse[GetChapterData], error) {
	_ = ctx
	_ = req
	if strings.TrimSpace(input.Chapter) == "" {
		return nil, app.ToolResponse[GetChapterData]{}, app.NewError(app.ErrInvalidArgument, "chapter is required", true, "pass the exact chapter title")
	}
	bookID, err := d.Store.ResolveBookID(input.BookID)
	if err != nil {
		return nil, app.ToolResponse[GetChapterData]{}, err
	}
	chapter, err := d.Store.GetChapter(bookID, input.Chapter)
	if err != nil {
		return nil, app.ToolResponse[GetChapterData]{}, err
	}
	d.Logger.Info("chapter loaded", "book_id", bookID, "chapter", chapter.Title)
	return nil, app.OK("chapter loaded", GetChapterData{
		BookID:   bookID,
		Chapter:  chapter.Title,
		Order:    chapter.Order,
		Text:     chapter.Text,
		ChunkIDs: chapter.ChunkIDs,
	}), nil
}
