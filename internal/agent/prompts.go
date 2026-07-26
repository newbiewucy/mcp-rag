package agent

import (
	"fmt"
	"strings"

	"mcp-rag/internal/retrieval"
)

func buildRAGPrompt(query string, evidence []retrieval.Evidence) []PromptMessage {
	return []PromptMessage{
		{
			Role:    "system",
			Content: "你是书籍知识库问答助手。只能基于 evidence 回答；没有引用时必须说明证据不足。",
		},
		{
			Role:    "user",
			Content: fmt.Sprintf("问题：%s\n\n证据：\n%s", query, formatEvidence(evidence)),
		},
	}
}

func formatEvidence(evidence []retrieval.Evidence) string {
	if len(evidence) == 0 {
		return "无"
	}
	var builder strings.Builder
	for i, item := range evidence {
		builder.WriteString(fmt.Sprintf("E%d [%s %s]: %s\n", i+1, item.ChunkID, item.Chapter, item.Text))
	}
	return strings.TrimSpace(builder.String())
}
