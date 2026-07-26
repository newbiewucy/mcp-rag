package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/compose"

	"mcp-rag/internal/retrieval"
	"mcp-rag/internal/storage"
)

const graphName = "book_rag_stage3"

type Store interface {
	ResolveBookID(bookID string) (string, error)
	GetBook(bookID string) (storage.BookMeta, error)
	RetrievalDocuments(bookID string) []retrieval.Document
}

type SearchGraph struct {
	runnable compose.Runnable[SearchState, SearchState]
}

func NewSearchGraph(ctx context.Context, store Store) (*SearchGraph, error) {
	g := compose.NewGraph[SearchState, SearchState]()

	nodes := []struct {
		name string
		fn   func(context.Context, SearchState) (SearchState, error)
	}{
		{"input_normalize", normalizeInputNode},
		{"book_resolve", bookResolveNode(store)},
		{"retrieval", retrievalNode(store)},
		{"prompt_build", promptBuildNode},
		{"answer_generate", answerGenerateNode},
		{"citation_verify", citationVerifyNode},
		{"self_check", selfCheckNode},
		{"format_result", formatResultNode},
	}
	for _, node := range nodes {
		if err := g.AddLambdaNode(node.name, compose.InvokableLambda(traceNode(node.name, node.fn))); err != nil {
			return nil, err
		}
	}

	edges := []struct{ from, to string }{
		{compose.START, "input_normalize"},
		{"input_normalize", "book_resolve"},
		{"book_resolve", "retrieval"},
		{"retrieval", "prompt_build"},
		{"prompt_build", "answer_generate"},
		{"answer_generate", "citation_verify"},
		{"citation_verify", "self_check"},
		{"self_check", "format_result"},
		{"format_result", compose.END},
	}
	for _, edge := range edges {
		if err := g.AddEdge(edge.from, edge.to); err != nil {
			return nil, err
		}
	}

	runnable, err := g.Compile(ctx, compose.WithGraphName(graphName), compose.WithMaxRunSteps(20))
	if err != nil {
		return nil, err
	}
	return &SearchGraph{runnable: runnable}, nil
}

func (g *SearchGraph) Run(ctx context.Context, input SearchInput) (SearchResult, error) {
	state := SearchState{
		BookID:    input.BookID,
		RawQuery:  input.Query,
		TopK:      input.TopK,
		startedAt: time.Now(),
	}
	out, err := g.runnable.Invoke(ctx, state)
	if err != nil {
		return SearchResult{}, err
	}
	return SearchResult{
		BookID:    out.BookID,
		Answer:    out.Answer,
		SelfCheck: out.SelfCheck,
		Trace:     out.Trace,
	}, nil
}

func normalizeInputNode(_ context.Context, state SearchState) (SearchState, error) {
	state.NormalizedQuery = strings.TrimSpace(state.RawQuery)
	if state.NormalizedQuery == "" {
		return state, fmt.Errorf("query is required")
	}
	if state.TopK <= 0 {
		state.TopK = 5
	}
	if state.TopK > 20 {
		state.TopK = 20
	}
	state.RequestID = newRequestID()
	state.Trace = GraphTrace{
		RequestID: state.RequestID,
		GraphName: graphName,
		Source:    "bm25",
		TopK:      state.TopK,
	}
	return state, nil
}

func bookResolveNode(store Store) func(context.Context, SearchState) (SearchState, error) {
	return func(_ context.Context, state SearchState) (SearchState, error) {
		bookID, err := store.ResolveBookID(state.BookID)
		if err != nil {
			return state, err
		}
		book, err := store.GetBook(bookID)
		if err != nil {
			return state, err
		}
		state.BookID = bookID
		state.Book = book
		return state, nil
	}
}

func retrievalNode(store Store) func(context.Context, SearchState) (SearchState, error) {
	return func(_ context.Context, state SearchState) (SearchState, error) {
		state.Docs = store.RetrievalDocuments(state.BookID)
		state.Evidence = retrieval.NewBM25().Search(state.Docs, state.NormalizedQuery, state.TopK)
		state.Trace.RetrievedCount = len(state.Evidence)
		return state, nil
	}
}

func promptBuildNode(_ context.Context, state SearchState) (SearchState, error) {
	state.Prompts = buildRAGPrompt(state.NormalizedQuery, state.Evidence)
	return state, nil
}

func answerGenerateNode(_ context.Context, state SearchState) (SearchState, error) {
	// Stage 3 keeps generation extractive; Ollama replaces this node in Stage 4.
	state.Answer = retrieval.BuildExtractiveAnswer(state.NormalizedQuery, state.Evidence)
	return state, nil
}

func citationVerifyNode(_ context.Context, state SearchState) (SearchState, error) {
	valid := map[string]bool{}
	for _, item := range state.Evidence {
		valid[item.ChunkID] = true
	}
	for _, citation := range state.Answer.Citations {
		if citation.BookID != state.BookID || !valid[citation.ChunkID] {
			state.SelfCheck.Issues = append(state.SelfCheck.Issues, "citation does not belong to current evidence")
		}
	}
	return state, nil
}

func selfCheckNode(_ context.Context, state SearchState) (SearchState, error) {
	if len(state.Evidence) == 0 {
		state.SelfCheck = SelfCheckResult{
			Passed: true,
			Risk:   "low",
			Issues: []string{"no evidence retrieved; answer is a safe refusal"},
		}
		return state, nil
	}
	if len(state.Answer.Citations) == 0 {
		state.SelfCheck.Passed = false
		state.SelfCheck.Risk = "high"
		state.SelfCheck.Issues = append(state.SelfCheck.Issues, "answer has evidence but no citations")
		state.SelfCheck.RepairQuery = state.NormalizedQuery
		return state, nil
	}
	if len(state.SelfCheck.Issues) > 0 {
		state.SelfCheck.Passed = false
		state.SelfCheck.Risk = "high"
		return state, nil
	}
	state.SelfCheck = SelfCheckResult{Passed: true, Risk: "low", Issues: []string{}}
	return state, nil
}

func formatResultNode(_ context.Context, state SearchState) (SearchState, error) {
	state.Trace.DurationMS = time.Since(state.startedAt).Milliseconds()
	return state, nil
}

func traceNode(name string, fn func(context.Context, SearchState) (SearchState, error)) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		start := time.Now()
		out, err := fn(ctx, state)
		status := "ok"
		if err != nil {
			status = "error"
		}
		out.Trace.Nodes = append(out.Trace.Nodes, NodeTrace{
			Name:       name,
			Status:     status,
			DurationMS: time.Since(start).Milliseconds(),
			Summary:    nodeSummary(name, out),
		})
		return out, err
	}
}

func nodeSummary(name string, state SearchState) string {
	switch name {
	case "book_resolve":
		return state.BookID
	case "retrieval":
		return fmt.Sprintf("%d hits", len(state.Evidence))
	case "prompt_build":
		return fmt.Sprintf("%d messages", len(state.Prompts))
	case "self_check":
		return fmt.Sprintf("passed=%t risk=%s", state.SelfCheck.Passed, state.SelfCheck.Risk)
	default:
		return ""
	}
}
