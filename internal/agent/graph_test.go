package agent

import (
	"context"
	"testing"

	"mcp-rag/internal/ingest"
	"mcp-rag/internal/storage"
)

func TestSearchGraphRunsDeterministicRAGFlow(t *testing.T) {
	store := newTestStore(t)
	result, err := store.AddDocument(ingest.Document{
		Title:  "Graph Book",
		Format: "md",
		Path:   "C:/books/graph.md",
		Chapters: []ingest.Chapter{
			{Title: "第一章 RAG", Order: 1, Text: "RAG 使用外部证据回答问题。"},
			{Title: "第二章 图谱", Order: 2, Text: "知识图谱适合表达实体关系和推导链路。"},
		},
	}, false)
	if err != nil {
		t.Fatalf("add document: %v", err)
	}

	graph, err := NewSearchGraph(context.Background(), store)
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	out, err := graph.Run(context.Background(), SearchInput{
		BookID: result.Book.ID,
		Query:  "实体关系 图谱",
		TopK:   3,
	})
	if err != nil {
		t.Fatalf("run graph: %v", err)
	}

	if out.BookID != result.Book.ID {
		t.Fatalf("unexpected book id: %q", out.BookID)
	}
	if len(out.Answer.Citations) == 0 {
		t.Fatalf("expected citations: %+v", out.Answer)
	}
	if !out.SelfCheck.Passed || out.SelfCheck.Risk != "low" {
		t.Fatalf("unexpected self check: %+v", out.SelfCheck)
	}
	if len(out.Trace.Nodes) < 8 {
		t.Fatalf("expected full graph trace, got %+v", out.Trace.Nodes)
	}
}

func TestSearchGraphSafeRefusalPassesSelfCheck(t *testing.T) {
	store := newTestStore(t)
	result, err := store.AddDocument(ingest.Document{
		Title:    "RAG Book",
		Format:   "md",
		Path:     "C:/books/rag.md",
		Chapters: []ingest.Chapter{{Title: "全文", Order: 1, Text: "只有 RAG 内容。"}},
	}, false)
	if err != nil {
		t.Fatalf("add document: %v", err)
	}

	graph, err := NewSearchGraph(context.Background(), store)
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	out, err := graph.Run(context.Background(), SearchInput{
		BookID: result.Book.ID,
		Query:  "完全不存在的量子香蕉",
	})
	if err != nil {
		t.Fatalf("run graph: %v", err)
	}

	if len(out.Answer.Citations) != 0 {
		t.Fatalf("expected no citations: %+v", out.Answer.Citations)
	}
	if !out.SelfCheck.Passed {
		t.Fatalf("safe refusal should pass: %+v", out.SelfCheck)
	}
}

func newTestStore(t *testing.T) *storage.JSONStore {
	t.Helper()

	store, err := storage.OpenJSONStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return store
}
