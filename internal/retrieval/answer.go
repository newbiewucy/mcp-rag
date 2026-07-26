package retrieval

import (
	"fmt"
	"strings"
)

func BuildExtractiveAnswer(query string, evidence []Evidence) Answer {
	if len(evidence) == 0 {
		return Answer{
			Conclusion: "未在当前书籍中找到足够相关的原文依据。",
			Reasoning:  []string{"BM25 检索没有返回可用片段，因此不生成事实性结论。"},
			Citations:  []Evidence{},
		}
	}

	citations := make([]Evidence, 0, len(evidence))
	for _, item := range evidence {
		item.Text = trimText(item.Text, 360)
		citations = append(citations, item)
	}

	return Answer{
		Conclusion: fmt.Sprintf("基于当前书籍中检索到的 %d 段原文，问题「%s」最相关的依据集中在「%s」。当前阶段返回抽取式答案，后续阶段会接入 Eino + Ollama 生成综合回答。", len(citations), query, citations[0].Chapter),
		Reasoning: []string{
			"先按当前 book_id 读取该书 chunk，确保不会跨书检索。",
			"使用 BM25 关键词相关性排序，保留章节和 chunk_id 作为引用。",
			"无引用时不输出确定性结论，避免基础阶段产生无依据回答。",
		},
		Citations: citations,
	}
}

func trimText(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "..."
}
