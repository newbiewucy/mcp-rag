package agent

import (
	"context"
	"strings"

	"mcp-rag/internal/llm"
	"mcp-rag/internal/retrieval"
)

func noEvidenceAnswerNode(_ context.Context, state SearchState) (SearchState, error) {
	state.Answer = retrieval.BuildExtractiveAnswer(state.NormalizedQuery, nil)
	state.GenerationMode = "safe_refusal"
	state.Trace.GenerationMode = state.GenerationMode
	state.SelfCheck = SelfCheckResult{
		Passed: true,
		Risk:   "low",
		Issues: []string{"no evidence retrieved; answer is a safe refusal"},
	}
	return state, nil
}

func promptBuildNode(maxEvidenceChars int) func(context.Context, SearchState) (SearchState, error) {
	return func(_ context.Context, state SearchState) (SearchState, error) {
		state.Prompts = buildRAGPrompt(
			state.NormalizedQuery,
			state.Book.Title,
			state.BookID,
			state.Evidence,
			maxEvidenceChars,
			state.RetryCount > 0,
		)
		return state, nil
	}
}

func answerGenerateNode(client llm.Client) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		if len(state.Evidence) == 0 || client == nil {
			state.Answer = retrieval.BuildExtractiveAnswer(state.NormalizedQuery, state.Evidence)
			state.GenerationMode = "extractive"
			state.Trace.GenerationMode = state.GenerationMode
			return state, nil
		}
		return generateAnswerWithLLM(ctx, client, state)
	}
}

func citationVerifyNode(_ context.Context, state SearchState) (SearchState, error) {
	valid := map[string]bool{}
	for _, item := range state.Evidence {
		if item.BookID == state.BookID {
			valid[item.ChunkID] = true
		}
	}
	for _, citation := range state.Answer.Citations {
		if citation.BookID != state.BookID || !valid[citation.ChunkID] {
			state.SelfCheck.Issues = append(state.SelfCheck.Issues, "citation does not belong to current evidence")
		}
	}
	for _, citationID := range state.ClaimedCitationIDs {
		if !valid[citationID] {
			state.SelfCheck.Issues = append(state.SelfCheck.Issues, "LLM claimed an unknown citation: "+citationID)
		}
	}
	return state, nil
}

func selfCheckNode(client llm.Client, semanticSelfCheck bool) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		if len(state.Evidence) == 0 {
			state.SelfCheck = SelfCheckResult{Passed: true, Risk: "low", Issues: []string{"no evidence retrieved; answer is a safe refusal"}}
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
		if client != nil && semanticSelfCheck && state.GenerationMode == "api" {
			check, err := runSemanticCheck(ctx, client, state)
			if err != nil {
				return state, err
			}
			state.SelfCheck = check
			return state, nil
		}
		state.SelfCheck = SelfCheckResult{Passed: true, Risk: "low", Issues: []string{}}
		return state, nil
	}
}

func repairRouteNode(_ context.Context, state SearchState) (SearchState, error) {
	issues := strings.ToLower(strings.Join(state.SelfCheck.Issues, "; "))
	repairQuery := strings.TrimSpace(state.SelfCheck.RepairQuery)
	state.RetryCount++
	state.Trace.RetryCount = state.RetryCount

	switch {
	case containsAny(issues, "citation", "引用", "chunk"):
		state.RepairTarget = nodePromptBuild
	case repairQuery != "":
		state.NormalizedQuery = repairQuery
		state.RepairTarget = nodeHybridRetrieval
	case containsAny(issues, "evidence", "证据", "retrieval"):
		state.RepairTarget = nodeHybridRetrieval
	default:
		state.RepairTarget = nodeLLMAnswer
		state.Prompts = append(state.Prompts, PromptMessage{
			Role:    "developer",
			Content: "上一次答案未通过语义自检。请重新回答原问题，严格使用现有 evidence 和真实 citation_id，并保持要求的 JSON 结构。自检问题：" + issues,
		})
	}

	state.Answer = retrieval.Answer{}
	state.SelfCheck = SelfCheckResult{}
	state.ClaimedCitationIDs = nil
	return state, nil
}

func safeFallbackNode(_ context.Context, state SearchState) (SearchState, error) {
	state.Answer = retrieval.Answer{
		Conclusion: "答案在引用或语义自检中未通过，无法基于当前证据可靠回答。",
		Reasoning:  []string{"系统已完成一次受限修复，但结果仍未满足证据约束，因此返回安全降级答案。"},
		Citations:  []retrieval.Evidence{},
	}
	state.GenerationMode = "safe_fallback"
	state.Trace.GenerationMode = state.GenerationMode
	state.SelfCheck = SelfCheckResult{
		Passed: true,
		Risk:   "low",
		Issues: []string{"generated answer failed self-check after the maximum repair count"},
	}
	return state, nil
}
