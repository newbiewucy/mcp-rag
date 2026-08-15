package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/cloudwego/eino/compose"

	"mcp-rag/internal/llm"
	"mcp-rag/internal/retrieval"
	"mcp-rag/internal/storage"
)

const graphName = "book_rag_designed"

const (
	nodeInputNormalize   = "input_normalize"
	nodeSessionLoad      = "session_load"
	nodeBookResolve      = "book_resolve"
	nodeIntentRoute      = "intent_route"
	nodeTextRetrieval    = "text_retrieval"
	nodeGraphRetrieval   = "graph_retrieval"
	nodeHybridRetrieval  = "hybrid_retrieval"
	nodeEvidenceMerge    = "evidence_merge"
	nodeEvidenceFilter   = "evidence_filter"
	nodeNoEvidenceAnswer = "no_evidence_answer"
	nodePromptBuild      = "prompt_build"
	nodeLLMAnswer        = "llm_answer"
	nodeCitationVerify   = "citation_verify"
	nodeSelfCheck        = "self_check"
	nodeRepairRoute      = "repair_route"
	nodeSafeFallback     = "safe_fallback"
	nodeFormatResult     = "format_result"
)

type Store interface {
	ResolveBookID(bookID string) (string, error)
	GetBook(bookID string) (storage.BookMeta, error)
	RetrievalDocuments(bookID string) []retrieval.Document
}

type VectorRetriever interface {
	Retrieve(ctx context.Context, bookID string, query string, topK int) ([]retrieval.Evidence, error)
}

type Reranker interface {
	Rerank(ctx context.Context, query string, evidence []retrieval.Evidence, topK int) ([]retrieval.Evidence, error)
}

type GraphRetriever interface {
	RetrieveGraph(ctx context.Context, bookID string, query string, topK int) ([]GraphEvidence, error)
}

type SearchGraph struct {
	runnable compose.Runnable[SearchState, SearchState]
}

type SearchGraphOptions struct {
	LLMClient         llm.Client
	SessionStore      SessionStore
	VectorRetriever   VectorRetriever
	GraphRetriever    GraphRetriever
	Reranker          Reranker
	SemanticSelfCheck bool
	MaxEvidenceChars  int
	MaxEvidenceCount  int
	MaxRepairCount    int
}

func NewSearchGraph(ctx context.Context, store Store) (*SearchGraph, error) {
	return NewSearchGraphWithOptions(ctx, store, SearchGraphOptions{})
}

func NewSearchGraphWithLLM(ctx context.Context, store Store, client llm.Client, semanticSelfCheck bool) (*SearchGraph, error) {
	return NewSearchGraphWithOptions(ctx, store, SearchGraphOptions{LLMClient: client, SemanticSelfCheck: semanticSelfCheck})
}

func NewSearchGraphWithOptions(ctx context.Context, store Store, options SearchGraphOptions) (*SearchGraph, error) {
	if options.MaxEvidenceCount <= 0 {
		options.MaxEvidenceCount = 12
	}
	if options.MaxRepairCount <= 0 {
		options.MaxRepairCount = 1
	}

	g := compose.NewGraph[SearchState, SearchState]()
	nodes := []struct {
		name string
		fn   func(context.Context, SearchState) (SearchState, error)
	}{
		{nodeInputNormalize, inputNormalizeNode(options.MaxRepairCount)},
		{nodeSessionLoad, sessionLoadNode(options.SessionStore)},
		{nodeBookResolve, bookResolveNode(store, options.SessionStore)},
		{nodeIntentRoute, intentRouteNode},
		{nodeTextRetrieval, textRetrievalNode(store, options.VectorRetriever, options.Reranker)},
		{nodeGraphRetrieval, graphRetrievalNode(store, options.GraphRetriever, options.VectorRetriever, options.Reranker)},
		{nodeHybridRetrieval, hybridRetrievalNode(store, options.VectorRetriever, options.GraphRetriever, options.Reranker)},
		{nodeEvidenceMerge, evidenceMergeNode},
		{nodeEvidenceFilter, evidenceFilterNode(options.MaxEvidenceCount)},
		{nodeNoEvidenceAnswer, noEvidenceAnswerNode},
		{nodePromptBuild, promptBuildNode(options.MaxEvidenceChars)},
		{nodeLLMAnswer, answerGenerateNode(options.LLMClient)},
		{nodeCitationVerify, citationVerifyNode},
		{nodeSelfCheck, selfCheckNode(options.LLMClient, options.SemanticSelfCheck)},
		{nodeRepairRoute, repairRouteNode},
		{nodeSafeFallback, safeFallbackNode},
		{nodeFormatResult, formatResultNode},
	}
	for _, node := range nodes {
		if err := g.AddLambdaNode(node.name, compose.InvokableLambda(traceNode(node.name, node.fn))); err != nil {
			return nil, err
		}
	}

	edges := []struct{ from, to string }{
		{compose.START, nodeInputNormalize},
		{nodeInputNormalize, nodeSessionLoad},
		{nodeSessionLoad, nodeBookResolve},
		{nodeBookResolve, nodeIntentRoute},
		{nodeTextRetrieval, nodeEvidenceMerge},
		{nodeGraphRetrieval, nodeEvidenceMerge},
		{nodeHybridRetrieval, nodeEvidenceMerge},
		{nodeEvidenceMerge, nodeEvidenceFilter},
		{nodeNoEvidenceAnswer, nodeFormatResult},
		{nodePromptBuild, nodeLLMAnswer},
		{nodeLLMAnswer, nodeCitationVerify},
		{nodeCitationVerify, nodeSelfCheck},
		{nodeSafeFallback, nodeFormatResult},
		{nodeFormatResult, compose.END},
	}
	for _, edge := range edges {
		if err := g.AddEdge(edge.from, edge.to); err != nil {
			return nil, err
		}
	}

	if err := g.AddBranch(nodeIntentRoute, compose.NewGraphBranch(intentBranch,
		map[string]bool{nodeTextRetrieval: true, nodeGraphRetrieval: true, nodeHybridRetrieval: true})); err != nil {
		return nil, err
	}
	if err := g.AddBranch(nodeEvidenceFilter, compose.NewGraphBranch(evidenceBranch,
		map[string]bool{nodeNoEvidenceAnswer: true, nodePromptBuild: true})); err != nil {
		return nil, err
	}
	if err := g.AddBranch(nodeSelfCheck, compose.NewGraphBranch(selfCheckBranch,
		map[string]bool{nodeFormatResult: true, nodeRepairRoute: true, nodeSafeFallback: true})); err != nil {
		return nil, err
	}
	if err := g.AddBranch(nodeRepairRoute, compose.NewGraphBranch(repairBranch,
		map[string]bool{nodeHybridRetrieval: true, nodePromptBuild: true, nodeLLMAnswer: true})); err != nil {
		return nil, err
	}

	runnable, err := g.Compile(ctx, compose.WithGraphName(graphName), compose.WithMaxRunSteps(50))
	if err != nil {
		return nil, err
	}
	return &SearchGraph{runnable: runnable}, nil
}

func (g *SearchGraph) Run(ctx context.Context, input SearchInput) (SearchResult, error) {
	state := SearchState{
		SessionID: input.SessionID,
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

func intentBranch(_ context.Context, state SearchState) (string, error) {
	switch state.RouteDecision {
	case RouteText:
		return nodeTextRetrieval, nil
	case RouteGraph:
		return nodeGraphRetrieval, nil
	default:
		return nodeHybridRetrieval, nil
	}
}

func evidenceBranch(_ context.Context, state SearchState) (string, error) {
	if len(state.Evidence) == 0 {
		return nodeNoEvidenceAnswer, nil
	}
	return nodePromptBuild, nil
}

func selfCheckBranch(_ context.Context, state SearchState) (string, error) {
	if state.SelfCheck.Passed {
		return nodeFormatResult, nil
	}
	if state.RetryCount < state.MaxRepairCount {
		return nodeRepairRoute, nil
	}
	return nodeSafeFallback, nil
}

func repairBranch(_ context.Context, state SearchState) (string, error) {
	switch state.RepairTarget {
	case nodeHybridRetrieval:
		return nodeHybridRetrieval, nil
	case nodeLLMAnswer:
		return nodeLLMAnswer, nil
	default:
		return nodePromptBuild, nil
	}
}

func formatResultNode(_ context.Context, state SearchState) (SearchState, error) {
	state.Trace.DurationMS = time.Since(state.startedAt).Milliseconds()
	state.Trace.RetryCount = state.RetryCount
	state.Trace.RetrievedCount = len(state.Evidence)
	state.Trace.GraphHitCount = len(state.GraphHits)
	return state, nil
}

func nodeSummary(name string, state SearchState) string {
	switch name {
	case nodeSessionLoad:
		return "session=" + state.SessionID
	case nodeBookResolve:
		return "book=" + state.BookID
	case nodeIntentRoute:
		return fmt.Sprintf("intent=%s route=%s", state.Intent, state.RouteDecision)
	case nodeTextRetrieval, nodeGraphRetrieval, nodeHybridRetrieval:
		return fmt.Sprintf("text_hits=%d graph_hits=%d", len(state.RetrievalHits), len(state.GraphHits))
	case nodeEvidenceMerge, nodeEvidenceFilter:
		return fmt.Sprintf("evidence=%d", len(state.Evidence))
	case nodePromptBuild:
		return fmt.Sprintf("messages=%d", len(state.Prompts))
	case nodeLLMAnswer:
		return fmt.Sprintf("mode=%s model=%s", state.GenerationMode, state.GenerationModel)
	case nodeSelfCheck:
		return fmt.Sprintf("passed=%t risk=%s", state.SelfCheck.Passed, state.SelfCheck.Risk)
	case nodeRepairRoute:
		return fmt.Sprintf("retry=%d target=%s", state.RetryCount, state.RepairTarget)
	default:
		return ""
	}
}
