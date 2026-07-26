package agent

import (
	"time"

	"mcp-rag/internal/retrieval"
	"mcp-rag/internal/storage"
)

type SearchInput struct {
	BookID string
	Query  string
	TopK   int
}

type SearchResult struct {
	BookID    string           `json:"book_id" jsonschema:"searched book id"`
	Answer    retrieval.Answer `json:"answer" jsonschema:"grounded answer with citations"`
	SelfCheck SelfCheckResult  `json:"self_check" jsonschema:"deterministic self-rag check result"`
	Trace     GraphTrace       `json:"trace" jsonschema:"agent graph trace"`
}

type SearchState struct {
	RequestID string
	BookID    string
	Book      storage.BookMeta

	RawQuery        string
	NormalizedQuery string
	TopK            int

	Docs     []retrieval.Document
	Evidence []retrieval.Evidence
	Prompts  []PromptMessage

	Answer    retrieval.Answer
	SelfCheck SelfCheckResult
	Trace     GraphTrace

	startedAt time.Time
}

type PromptMessage struct {
	Role    string `json:"role" jsonschema:"message role"`
	Content string `json:"content" jsonschema:"message content"`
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
	TopK           int         `json:"top_k" jsonschema:"effective top k"`
	RetrievedCount int         `json:"retrieved_count" jsonschema:"number of retrieved chunks"`
	DurationMS     int64       `json:"duration_ms" jsonschema:"total graph duration in milliseconds"`
	Nodes          []NodeTrace `json:"nodes" jsonschema:"ordered node traces"`
}

type NodeTrace struct {
	Name       string `json:"name" jsonschema:"node name"`
	Status     string `json:"status" jsonschema:"node status"`
	DurationMS int64  `json:"duration_ms" jsonschema:"node duration in milliseconds"`
	Summary    string `json:"summary,omitempty" jsonschema:"brief node output summary"`
}
