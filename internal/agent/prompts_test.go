package agent

import (
	"testing"
	"unicode/utf8"

	"mcp-rag/internal/retrieval"
)

func TestFormatEvidenceRespectsCharacterBudget(t *testing.T) {
	evidence := []retrieval.Evidence{
		{ChunkID: "chunk-1", Chapter: "第一章", Text: "这是一段很长的证据内容，用于验证上下文裁剪。"},
		{ChunkID: "chunk-2", Chapter: "第二章", Text: "第二段证据不应突破总字符预算。"},
	}
	formatted := formatEvidence(evidence, 40)
	if utf8.RuneCountInString(formatted) > 40 {
		t.Fatalf("evidence exceeds budget: %d %q", utf8.RuneCountInString(formatted), formatted)
	}
	if formatted == "" {
		t.Fatal("expected at least one evidence item")
	}
}
