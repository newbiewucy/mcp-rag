package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"mcp-rag/internal/app"
	"mcp-rag/internal/llm"
	"mcp-rag/internal/retrieval"
)

type generatedAnswer struct {
	Conclusion  string   `json:"conclusion"`
	Reasoning   []string `json:"reasoning"`
	CitationIDs []string `json:"citation_ids"`
}

type semanticCheck struct {
	Passed      bool     `json:"passed"`
	Risk        string   `json:"risk"`
	Issues      []string `json:"issues"`
	RepairQuery string   `json:"repair_query"`
}

func generateAnswerWithLLM(ctx context.Context, client llm.Client, state SearchState) (SearchState, error) {
	response, err := client.Generate(ctx, llm.Request{Messages: state.Prompts})
	if err != nil {
		if errors.Is(err, llm.ErrNotConfigured) {
			state.Answer = retrieval.BuildExtractiveAnswer(state.NormalizedQuery, state.Evidence)
			state.GenerationMode = "extractive"
			return state, nil
		}
		return state, app.NewError(app.ErrLLMUnavailable, "LLM API request failed", true, err.Error())
	}

	var draft generatedAnswer
	if err := decodeJSONPayload(response.Content, &draft); err != nil {
		return state, app.NewError(app.ErrLLMInvalidOutput, "LLM API returned an invalid answer", true, err.Error())
	}
	draft.Conclusion = strings.TrimSpace(draft.Conclusion)
	if draft.Conclusion == "" {
		return state, app.NewError(app.ErrLLMInvalidOutput, "LLM API returned an empty conclusion", true, "retry the request or choose another model")
	}

	state.ClaimedCitationIDs = uniqueStrings(draft.CitationIDs)
	state.Answer = retrieval.Answer{
		Conclusion: draft.Conclusion,
		Reasoning:  nonEmptyStrings(draft.Reasoning),
		Citations:  evidenceForIDs(state.Evidence, state.ClaimedCitationIDs),
	}
	state.GenerationMode = "api"
	state.GenerationModel = response.Model
	state.Trace.GenerationMode = state.GenerationMode
	state.Trace.Model = response.Model
	return state, nil
}

func runSemanticCheck(ctx context.Context, client llm.Client, state SearchState) (SelfCheckResult, error) {
	payload := struct {
		Question string               `json:"question"`
		Answer   retrieval.Answer     `json:"answer"`
		Evidence []retrieval.Evidence `json:"evidence"`
	}{
		Question: state.NormalizedQuery,
		Answer:   state.Answer,
		Evidence: state.Evidence,
	}
	content, err := json.Marshal(payload)
	if err != nil {
		return SelfCheckResult{}, err
	}
	response, err := client.Generate(ctx, llm.Request{
		Messages: []llm.Message{
			{
				Role:    "system",
				Content: "你是 RAG 答案审查器。检查答案是否回答问题、所有断言是否被 evidence 支持、引用是否匹配且没有跨书内容。只输出合法 JSON：{\"passed\":true,\"risk\":\"low|medium|high\",\"issues\":[\"string\"],\"repair_query\":\"string\"}。不要重写答案。",
			},
			{Role: "user", Content: string(content)},
		},
		MaxOutputTokens: 500,
	})
	if err != nil {
		return SelfCheckResult{}, app.NewError(app.ErrLLMUnavailable, "LLM semantic self-check failed", true, err.Error())
	}
	var check semanticCheck
	if err := decodeJSONPayload(response.Content, &check); err != nil {
		return SelfCheckResult{}, app.NewError(app.ErrLLMInvalidOutput, "LLM semantic self-check returned invalid JSON", true, err.Error())
	}
	check.Risk = strings.ToLower(strings.TrimSpace(check.Risk))
	if check.Risk != "low" && check.Risk != "medium" && check.Risk != "high" {
		return SelfCheckResult{}, app.NewError(app.ErrLLMInvalidOutput, "LLM semantic self-check returned an invalid risk level", true, "expected low, medium, or high")
	}
	return SelfCheckResult{
		Passed:      check.Passed,
		Risk:        check.Risk,
		Issues:      nonEmptyStrings(check.Issues),
		RepairQuery: strings.TrimSpace(check.RepairQuery),
	}, nil
}

func decodeJSONPayload(content string, target any) error {
	content = strings.TrimSpace(content)
	if strings.HasPrefix(content, "```") {
		content = strings.TrimPrefix(content, "```json")
		content = strings.TrimPrefix(content, "```JSON")
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSuffix(strings.TrimSpace(content), "```")
		content = strings.TrimSpace(content)
	}
	if err := json.Unmarshal([]byte(content), target); err == nil {
		return nil
	}
	start := strings.IndexByte(content, '{')
	end := strings.LastIndexByte(content, '}')
	if start < 0 || end <= start {
		return fmt.Errorf("response does not contain a JSON object")
	}
	if err := json.Unmarshal([]byte(content[start:end+1]), target); err != nil {
		return fmt.Errorf("decode JSON response: %w", err)
	}
	return nil
}

func evidenceForIDs(evidence []retrieval.Evidence, ids []string) []retrieval.Evidence {
	byID := make(map[string]retrieval.Evidence, len(evidence))
	for _, item := range evidence {
		byID[item.ChunkID] = item
	}
	result := make([]retrieval.Evidence, 0, len(ids))
	for _, id := range ids {
		if item, ok := byID[id]; ok {
			result = append(result, item)
		}
	}
	return result
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func nonEmptyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}
