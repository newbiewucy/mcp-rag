package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"mcp-rag/internal/ingest"
	"mcp-rag/internal/llm"
	"mcp-rag/internal/retrieval"
	"mcp-rag/internal/storage"
)

type fakeLLM struct {
	responses []string
	calls     int
}

type fakeGraphRetriever struct {
	hits []GraphEvidence
}

func (f fakeGraphRetriever) RetrieveGraph(_ context.Context, _ string, _ string, _ int) ([]GraphEvidence, error) {
	return f.hits, nil
}

type fakeVectorRetriever struct {
	hits []retrieval.Evidence
}

func (f fakeVectorRetriever) Retrieve(_ context.Context, _ string, _ string, _ int) ([]retrieval.Evidence, error) {
	return f.hits, nil
}

type passthroughReranker struct{}

func (passthroughReranker) Rerank(_ context.Context, _ string, evidence []retrieval.Evidence, _ int) ([]retrieval.Evidence, error) {
	return evidence, nil
}

func (f *fakeLLM) Generate(_ context.Context, _ llm.Request) (llm.Response, error) {
	if f.calls >= len(f.responses) {
		return llm.Response{}, fmt.Errorf("unexpected LLM call %d", f.calls+1)
	}
	content := f.responses[f.calls]
	f.calls++
	return llm.Response{Content: content, Model: "fake-model", Provider: llm.ProviderOpenAIResponses}, nil
}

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
	if out.Trace.Route != RouteGraph || !traceHasNode(out.Trace, nodeGraphRetrieval) {
		t.Fatalf("expected graph route with fallback: %+v", out.Trace)
	}
	if !containsString(out.Trace.Degradations, "graph_retriever_unavailable") {
		t.Fatalf("expected explicit graph degradation: %+v", out.Trace)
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
	if !traceHasNode(out.Trace, nodeNoEvidenceAnswer) || traceHasNode(out.Trace, nodeLLMAnswer) {
		t.Fatalf("expected no-evidence branch: %+v", out.Trace.Nodes)
	}
}

func TestSearchGraphUsesAPIGenerationAndSemanticSelfCheck(t *testing.T) {
	store := newTestStore(t)
	result, err := store.AddDocument(ingest.Document{
		Title:    "API Book",
		Format:   "md",
		Path:     "C:/books/api.md",
		Chapters: []ingest.Chapter{{Title: "第一章", Order: 1, Text: "RAG 使用检索证据约束模型回答。"}},
	}, false)
	if err != nil {
		t.Fatalf("add document: %v", err)
	}
	chunks := store.RetrievalDocuments(result.Book.ID)
	if len(chunks) == 0 {
		t.Fatal("expected chunks")
	}
	client := &fakeLLM{responses: []string{
		fmt.Sprintf(`{"conclusion":"RAG 使用检索证据约束回答。","reasoning":["原文说明了证据约束"],"citation_ids":[%q]}`, chunks[0].ID),
		`{"passed":true,"risk":"low","issues":[],"repair_query":""}`,
	}}

	graph, err := NewSearchGraphWithLLM(context.Background(), store, client, true)
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	out, err := graph.Run(context.Background(), SearchInput{BookID: result.Book.ID, Query: "RAG 如何约束回答？"})
	if err != nil {
		t.Fatalf("run graph: %v", err)
	}
	if out.Answer.Conclusion != "RAG 使用检索证据约束回答。" || len(out.Answer.Citations) != 1 {
		t.Fatalf("unexpected answer: %+v", out.Answer)
	}
	if !out.SelfCheck.Passed || client.calls != 2 {
		t.Fatalf("unexpected self check/calls: %+v %d", out.SelfCheck, client.calls)
	}
	if out.Trace.GenerationMode != "api" || out.Trace.Model != "fake-model" {
		t.Fatalf("unexpected generation trace: %+v", out.Trace)
	}
}

func TestSearchGraphRejectsUnknownLLMCitation(t *testing.T) {
	store := newTestStore(t)
	result, err := store.AddDocument(ingest.Document{
		Title:    "Citation Book",
		Format:   "md",
		Path:     "C:/books/citation.md",
		Chapters: []ingest.Chapter{{Title: "第一章", Order: 1, Text: "知识图谱表达实体关系。"}},
	}, false)
	if err != nil {
		t.Fatalf("add document: %v", err)
	}
	client := &fakeLLM{responses: []string{
		`{"conclusion":"知识图谱表达关系。","reasoning":["相关原文"],"citation_ids":["invented_chunk"]}`,
		`{"conclusion":"知识图谱仍表达关系。","reasoning":["相关原文"],"citation_ids":["invented_chunk"]}`,
	}}
	graph, err := NewSearchGraphWithLLM(context.Background(), store, client, false)
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	out, err := graph.Run(context.Background(), SearchInput{BookID: result.Book.ID, Query: "知识图谱表达什么？"})
	if err != nil {
		t.Fatalf("run graph: %v", err)
	}
	if !out.SelfCheck.Passed || out.Trace.GenerationMode != "safe_fallback" {
		t.Fatalf("unknown citation should safely fall back after repair: %+v %+v", out.SelfCheck, out.Trace)
	}
	if out.Trace.RetryCount != 1 || !traceHasNode(out.Trace, nodeRepairRoute) || !traceHasNode(out.Trace, nodeSafeFallback) {
		t.Fatalf("expected one repair and safe fallback: %+v", out.Trace)
	}
}

func TestSearchGraphRoutesQueriesToDesignedBranches(t *testing.T) {
	store := newTestStore(t)
	result, err := store.AddDocument(ingest.Document{
		Title:  "Routing Book",
		Format: "md",
		Path:   "C:/books/routing.md",
		Chapters: []ingest.Chapter{
			{Title: "RAG", Order: 1, Text: "RAG 是检索增强生成方法，使用外部证据回答。"},
			{Title: "图谱", Order: 2, Text: "知识图谱表达实体关系。"},
		},
	}, false)
	if err != nil {
		t.Fatalf("add document: %v", err)
	}

	tests := []struct {
		name     string
		query    string
		route    string
		node     string
		notNodes []string
	}{
		{name: "text", query: "什么是 RAG？", route: RouteText, node: nodeTextRetrieval, notNodes: []string{nodeGraphRetrieval, nodeHybridRetrieval}},
		{name: "graph", query: "RAG 和证据是什么关系？", route: RouteGraph, node: nodeGraphRetrieval, notNodes: []string{nodeTextRetrieval, nodeHybridRetrieval}},
		{name: "hybrid", query: "RAG 和知识图谱有什么区别？", route: RouteHybrid, node: nodeHybridRetrieval, notNodes: []string{nodeTextRetrieval, nodeGraphRetrieval}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			graph, err := NewSearchGraph(context.Background(), store)
			if err != nil {
				t.Fatalf("new graph: %v", err)
			}
			out, err := graph.Run(context.Background(), SearchInput{BookID: result.Book.ID, Query: test.query})
			if err != nil {
				t.Fatalf("run graph: %v", err)
			}
			if out.Trace.Route != test.route || !traceHasNode(out.Trace, test.node) {
				t.Fatalf("unexpected route: %+v", out.Trace)
			}
			for _, node := range test.notNodes {
				if traceHasNode(out.Trace, node) {
					t.Fatalf("unexpected branch %s in %+v", node, out.Trace.Nodes)
				}
			}
		})
	}
}

func TestSearchGraphRepairsInvalidCitationOnce(t *testing.T) {
	store := newTestStore(t)
	result, err := store.AddDocument(ingest.Document{
		Title:    "Repair Book",
		Format:   "md",
		Path:     "C:/books/repair.md",
		Chapters: []ingest.Chapter{{Title: "第一章", Order: 1, Text: "RAG 使用证据约束回答。"}},
	}, false)
	if err != nil {
		t.Fatalf("add document: %v", err)
	}
	chunkID := store.RetrievalDocuments(result.Book.ID)[0].ID
	client := &fakeLLM{responses: []string{
		`{"conclusion":"第一次答案","reasoning":["错误引用"],"citation_ids":["invented_chunk"]}`,
		fmt.Sprintf(`{"conclusion":"修复后的答案","reasoning":["使用真实证据"],"citation_ids":[%q]}`, chunkID),
	}}
	graph, err := NewSearchGraphWithLLM(context.Background(), store, client, false)
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	out, err := graph.Run(context.Background(), SearchInput{BookID: result.Book.ID, Query: "RAG 如何约束回答？"})
	if err != nil {
		t.Fatalf("run graph: %v", err)
	}
	if out.Answer.Conclusion != "修复后的答案" || !out.SelfCheck.Passed {
		t.Fatalf("unexpected repaired result: %+v %+v", out.Answer, out.SelfCheck)
	}
	if out.Trace.RetryCount != 1 || client.calls != 2 || !traceHasNode(out.Trace, nodeRepairRoute) {
		t.Fatalf("expected exactly one repair: %+v calls=%d", out.Trace, client.calls)
	}
}

func TestGraphEvidenceIsGroundedBackToBookChunk(t *testing.T) {
	store := newTestStore(t)
	result, err := store.AddDocument(ingest.Document{
		Title:    "Grounding Book",
		Format:   "md",
		Path:     "C:/books/grounding.md",
		Chapters: []ingest.Chapter{{Title: "第一章", Order: 1, Text: "实体 A 会影响实体 B。"}},
	}, false)
	if err != nil {
		t.Fatalf("add document: %v", err)
	}
	chunkID := store.RetrievalDocuments(result.Book.ID)[0].ID
	graph, err := NewSearchGraphWithOptions(context.Background(), store, SearchGraphOptions{
		GraphRetriever: fakeGraphRetriever{
			hits: []GraphEvidence{{
				BookID: result.Book.ID, EvidenceChunkID: chunkID, Score: 0.9, Path: []string{"A", "影响", "B"},
			}},
		},
	})
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	out, err := graph.Run(context.Background(), SearchInput{BookID: result.Book.ID, Query: "实体 A 如何影响实体 B？"})
	if err != nil {
		t.Fatalf("run graph: %v", err)
	}
	if len(out.Answer.Citations) == 0 || out.Answer.Citations[0].ChunkID != chunkID || out.Answer.Citations[0].Source != "graph" {
		t.Fatalf("graph evidence was not grounded: %+v", out.Answer.Citations)
	}
	if out.Trace.Source != "graph" || containsString(out.Trace.Degradations, "graph_retriever_unavailable") {
		t.Fatalf("unexpected graph trace: %+v", out.Trace)
	}
}

func TestSessionRestoresSelectedBookAcrossRuns(t *testing.T) {
	store := newTestStore(t)
	first, err := store.AddDocument(ingest.Document{
		Title: "First", Format: "md", Path: "C:/books/session-first.md",
		Chapters: []ingest.Chapter{{Title: "全文", Order: 1, Text: "苹果属于第一本书。"}},
	}, false)
	if err != nil {
		t.Fatalf("add first book: %v", err)
	}
	_, err = store.AddDocument(ingest.Document{
		Title: "Second", Format: "md", Path: "C:/books/session-second.md",
		Chapters: []ingest.Chapter{{Title: "全文", Order: 1, Text: "香蕉属于第二本书。"}},
	}, false)
	if err != nil {
		t.Fatalf("add second book: %v", err)
	}
	sessions := NewMemorySessionStore()
	graph, err := NewSearchGraphWithOptions(context.Background(), store, SearchGraphOptions{SessionStore: sessions})
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	if _, err := graph.Run(context.Background(), SearchInput{SessionID: "session-test", BookID: first.Book.ID, Query: "什么是苹果？"}); err != nil {
		t.Fatalf("prime session: %v", err)
	}
	out, err := graph.Run(context.Background(), SearchInput{SessionID: "session-test", Query: "什么是苹果？"})
	if err != nil {
		t.Fatalf("restore session: %v", err)
	}
	if out.BookID != first.Book.ID || out.Trace.SessionID != "session-test" {
		t.Fatalf("session did not restore book: %+v", out)
	}
}

func TestTextBranchFusesVectorAndBM25WithReranker(t *testing.T) {
	store := newTestStore(t)
	result, err := store.AddDocument(ingest.Document{
		Title: "Fusion", Format: "md", Path: "C:/books/fusion.md",
		Chapters: []ingest.Chapter{{Title: "全文", Order: 1, Text: "RAG 是检索增强生成。"}},
	}, false)
	if err != nil {
		t.Fatalf("add book: %v", err)
	}
	doc := store.RetrievalDocuments(result.Book.ID)[0]
	vector := fakeVectorRetriever{hits: []retrieval.Evidence{{
		ChunkID: doc.ID, BookID: doc.BookID, Chapter: doc.ChapterTitle, Text: doc.Text, Score: 0.95, Source: "vector",
	}}}
	graph, err := NewSearchGraphWithOptions(context.Background(), store, SearchGraphOptions{
		VectorRetriever: vector,
		Reranker:        passthroughReranker{},
	})
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	out, err := graph.Run(context.Background(), SearchInput{BookID: result.Book.ID, Query: "什么是 RAG？"})
	if err != nil {
		t.Fatalf("run graph: %v", err)
	}
	if out.Trace.Source != "bm25+vector" || containsString(out.Trace.Degradations, "vector_retriever_unavailable") || containsString(out.Trace.Degradations, "reranker_unavailable") {
		t.Fatalf("fusion components were not used: %+v", out.Trace)
	}
	if len(out.Answer.Citations) == 0 || !strings.Contains(out.Answer.Citations[0].Source, "vector") {
		t.Fatalf("expected fused citation: %+v", out.Answer.Citations)
	}
}

func TestSearchGraphReturnsDesignedValidationErrors(t *testing.T) {
	store := newTestStore(t)
	graph, err := NewSearchGraph(context.Background(), store)
	if err != nil {
		t.Fatalf("new graph: %v", err)
	}
	if _, err := graph.Run(context.Background(), SearchInput{Query: "   "}); err == nil || !strings.Contains(err.Error(), "INVALID_ARGUMENT") {
		t.Fatalf("expected INVALID_ARGUMENT, got %v", err)
	}
	if _, err := graph.Run(context.Background(), SearchInput{BookID: "missing", Query: "有效问题"}); err == nil || !strings.Contains(err.Error(), "BOOK_NOT_FOUND") {
		t.Fatalf("expected BOOK_NOT_FOUND, got %v", err)
	}
}

func traceHasNode(trace GraphTrace, name string) bool {
	for _, node := range trace.Nodes {
		if node.Name == name {
			return true
		}
	}
	return false
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func newTestStore(t *testing.T) *storage.JSONStore {
	t.Helper()

	store, err := storage.OpenJSONStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return store
}
