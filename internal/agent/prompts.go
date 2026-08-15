package agent

import (
	"fmt"
	"strings"

	"mcp-rag/internal/retrieval"
)

func buildRAGPrompt(query string, bookTitle string, bookID string, evidence []retrieval.Evidence, maxEvidenceChars int, repair bool) []PromptMessage {
	messages := []PromptMessage{
		{
			Role:    "system",
			Content: fmt.Sprintf("你是书籍知识库问答助手。当前书籍是《%s》，book_id=%s。只能基于当前书籍提供的 evidence 回答，不得补充书外事实或引用其他书籍。", bookTitle, bookID),
		},
		{
			Role:    "developer",
			Content: "只输出合法 JSON，不要使用 Markdown 代码块。输出结构必须是：{\"conclusion\":\"string\",\"reasoning\":[\"string\"],\"citation_ids\":[\"chunk_id\"]}。每个关键结论必须引用 evidence 中真实存在的 chunk_id；证据不足时必须明确说明。",
		},
		{
			Role:    "user",
			Content: fmt.Sprintf("问题：%s\n\n证据：\n%s", query, formatEvidence(evidence, maxEvidenceChars)),
		},
	}
	if repair {
		messages = append(messages, PromptMessage{
			Role:    "developer",
			Content: "这是一次受限修复。上一次答案未通过校验；本次不得引用 evidence 之外的 ID，并必须确保每个关键结论都有引用。",
		})
	}
	return messages
}

func formatEvidence(evidence []retrieval.Evidence, maxChars int) string {
	if len(evidence) == 0 {
		return "无"
	}
	if maxChars <= 0 {
		maxChars = 12000
	}
	var builder strings.Builder
	used := 0
	for i, item := range evidence {
		header := fmt.Sprintf("E%d [%s %s]: ", i+1, item.ChunkID, item.Chapter)
		headerSize := len([]rune(header))
		remaining := maxChars - used - headerSize - 1
		if remaining <= 0 {
			break
		}
		text := []rune(item.Text)
		if len(text) > remaining {
			text = text[:remaining]
		}
		builder.WriteString(header)
		builder.WriteString(string(text))
		builder.WriteByte('\n')
		used += headerSize + len(text) + 1
	}
	return strings.TrimSpace(builder.String())
}
