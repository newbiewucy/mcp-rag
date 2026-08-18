package agent

import (
	"time"

	"mcp-rag/internal/llm"
	"mcp-rag/internal/retrieval"
	"mcp-rag/internal/storage"
)

type SearchInput struct {
	SessionID string
	BookID    string
	Query     string
	TopK      int
}

type SearchResult struct {
	BookID    string           `json:"book_id" jsonschema:"searched book id"`
	Answer    retrieval.Answer `json:"answer" jsonschema:"grounded answer with citations"`
	SelfCheck SelfCheckResult  `json:"self_check" jsonschema:"deterministic and optional semantic self-rag check result"`
	Trace     GraphTrace       `json:"trace" jsonschema:"agent graph trace"`
}

type SearchState struct {
	RequestID string
	SessionID string
	ToolName  string
	BookID    string
	Book      storage.BookMeta

	RawQuery        string
	NormalizedQuery string
	TopK            int
	Intent          QueryIntent
	RouteDecision   string

	Docs               []retrieval.Document
	BM25Hits           []retrieval.Evidence
	VectorHits         []retrieval.Evidence
	RetrievalHits      []retrieval.Evidence
	GraphHits          []GraphEvidence
	Evidence           []retrieval.Evidence
	Prompts            []PromptMessage
	ClaimedCitationIDs []string
	GenerationMode     string
	GenerationModel    string
	RepairTarget       string
	RetryCount         int
	MaxRepairCount     int

	Answer    retrieval.Answer
	SelfCheck SelfCheckResult
	Trace     GraphTrace

	startedAt time.Time
}

type PromptMessage = llm.Message

type QueryIntent string

const (
	IntentDefinition QueryIntent = "definition"
	IntentLookup     QueryIntent = "lookup"
	IntentExplain    QueryIntent = "explain"
	IntentCompare    QueryIntent = "compare"
	IntentRelation   QueryIntent = "relation"
	IntentSystem     QueryIntent = "system"
	IntentHybrid     QueryIntent = "hybrid"
)

const (
	RouteText   = "text"
	RouteGraph  = "graph"
	RouteHybrid = "hybrid"
)

type GraphEvidence struct {
	BookID          string   `json:"book_id"`
	EvidenceChunkID string   `json:"evidence_chunk_id"`
	Chapter         string   `json:"chapter"`
	Text            string   `json:"text"`
	Path            []string `json:"path,omitempty"`
	Score           float64  `json:"score"`
}

type SelfCheckResult struct {
	Passed      bool     `json:"passed" jsonschema:"whether the answer passed self check"`
	Risk        string   `json:"risk" jsonschema:"low, medium, or high"`
	Issues      []string `json:"issues" jsonschema:"detected grounding issues"`
	RepairQuery string   `json:"repair_query,omitempty" jsonschema:"optional query for repair retrieval"`
}

type GraphTrace struct {
	RequestID      string      `json:"request_id" jsonschema:"request trace id"`
	GraphName      string      `json:"graph_name" jsonschema:"eino graph name"`
	Source         string      `json:"source" jsonschema:"retrieval source"`
	SessionID      string      `json:"session_id" jsonschema:"search session id"`
	Intent         QueryIntent `json:"intent" jsonschema:"classified query intent"`
	Route          string      `json:"route" jsonschema:"selected retrieval route"`
	TopK           int         `json:"top_k" jsonschema:"effective top k"`
	RetrievedCount int         `json:"retrieved_count" jsonschema:"number of retrieved chunks"`
	GraphHitCount  int         `json:"graph_hit_count" jsonschema:"number of graph evidence hits"`
	RetryCount     int         `json:"retry_count" jsonschema:"number of repair attempts"`
	Degradations   []string    `json:"degradations" jsonschema:"capabilities that degraded to fallbacks"`
	GenerationMode string      `json:"generation_mode" jsonschema:"api or extractive fallback"`
	Model          string      `json:"model,omitempty" jsonschema:"LLM model used for generation"`
	CacheHit       bool        `json:"cache_hit" jsonschema:"whether the result came from Redis query cache"`
	DurationMS     int64       `json:"duration_ms" jsonschema:"total graph duration in milliseconds"`
	Nodes          []NodeTrace `json:"nodes" jsonschema:"ordered node traces"`
}

type NodeTrace struct {
	Name          string `json:"name" jsonschema:"node name"`
	Status        string `json:"status" jsonschema:"node status"`
	DurationMS    int64  `json:"duration_ms" jsonschema:"node duration in milliseconds"`
	ErrorCode     string `json:"error_code,omitempty" jsonschema:"stable error code"`
	InputSummary  string `json:"input_summary,omitempty" jsonschema:"safe input summary"`
	OutputSummary string `json:"output_summary,omitempty" jsonschema:"safe output summary"`
	Summary       string `json:"summary,omitempty" jsonschema:"brief node output summary"`
}
