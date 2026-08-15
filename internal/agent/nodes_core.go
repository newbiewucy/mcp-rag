package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mcp-rag/internal/app"
)

const maxQueryChars = 4000

func inputNormalizeNode(maxRepairCount int) func(context.Context, SearchState) (SearchState, error) {
	return func(_ context.Context, state SearchState) (SearchState, error) {
		state.RequestID = newRequestID()
		state.ToolName = "search_book"
		state.NormalizedQuery = normalizeQuery(state.RawQuery)
		if state.NormalizedQuery == "" {
			return state, app.NewError(app.ErrInvalidArgument, "query is required", true, "pass a natural-language question")
		}
		if utf8.RuneCountInString(state.NormalizedQuery) > maxQueryChars {
			return state, app.NewError(app.ErrInvalidArgument, "query is too long", true, fmt.Sprintf("limit the query to %d characters", maxQueryChars))
		}
		if state.TopK <= 0 {
			state.TopK = 5
		}
		if state.TopK > 20 {
			state.TopK = 20
		}
		state.MaxRepairCount = maxRepairCount
		state.Trace = GraphTrace{
			RequestID:    state.RequestID,
			GraphName:    graphName,
			Source:       "hybrid_capable",
			TopK:         state.TopK,
			Degradations: []string{},
		}
		return state, nil
	}
}

func sessionLoadNode(sessionStore SessionStore) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		if strings.TrimSpace(state.SessionID) == "" {
			state.SessionID = "session_" + strings.TrimPrefix(state.RequestID, "req_")
		}
		if strings.TrimSpace(state.BookID) == "" && sessionStore != nil {
			bookID, ok, err := sessionStore.LoadBookID(ctx, state.SessionID)
			if err != nil {
				addDegradation(&state, "session_load_failed")
			} else if ok {
				state.BookID = bookID
			}
		}
		state.Trace.SessionID = state.SessionID
		return state, nil
	}
}

func bookResolveNode(store Store, sessionStore SessionStore) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		bookID, err := store.ResolveBookID(state.BookID)
		if err != nil {
			message := strings.ToLower(err.Error())
			if strings.Contains(message, "multiple books") || strings.Contains(message, "no books") {
				return state, app.NewError(app.ErrBookRequired, err.Error(), true, "pass a valid book_id")
			}
			return state, app.NewError(app.ErrBookNotFound, err.Error(), true, "call list_books and pass an existing book_id")
		}
		book, err := store.GetBook(bookID)
		if err != nil {
			return state, app.NewError(app.ErrBookNotFound, err.Error(), true, "call list_books and pass an existing book_id")
		}
		if book.Status != "indexed" {
			return state, app.NewError(app.ErrBookNotIndexed, "book is not indexed", true, "reindex the selected book")
		}
		state.BookID = bookID
		state.Book = book
		if sessionStore != nil {
			if err := sessionStore.SaveBookID(ctx, state.SessionID, bookID); err != nil {
				addDegradation(&state, "session_save_failed")
			}
		}
		return state, nil
	}
}

func intentRouteNode(_ context.Context, state SearchState) (SearchState, error) {
	query := strings.ToLower(state.NormalizedQuery)
	switch {
	case containsAny(query, "对比", "比较", "区别", "差异", "异同", "compare", "versus", " vs "):
		state.Intent, state.RouteDecision = IntentCompare, RouteHybrid
	case containsAny(query, "体系", "结构", "框架", "全书", "总结", "综述", "脉络", "system", "overview"):
		state.Intent, state.RouteDecision = IntentSystem, RouteHybrid
	case containsAny(query, "关系", "关联", "影响", "依赖", "上下游", "推导", "链路", "路径", "relation", "impact", "depend"):
		state.Intent, state.RouteDecision = IntentRelation, RouteGraph
	case containsAny(query, "定义", "什么是", "何为", "define", "definition"):
		state.Intent, state.RouteDecision = IntentDefinition, RouteText
	case containsAny(query, "原文", "哪一章", "第几章", "哪里", "定位", "lookup", "where"):
		state.Intent, state.RouteDecision = IntentLookup, RouteText
	case containsAny(query, "解释", "为什么", "如何", "怎么", "explain", "why", "how"):
		state.Intent, state.RouteDecision = IntentExplain, RouteText
	default:
		state.Intent, state.RouteDecision = IntentHybrid, RouteHybrid
	}
	state.Trace.Intent = state.Intent
	state.Trace.Route = state.RouteDecision
	return state, nil
}

func traceNode(name string, fn func(context.Context, SearchState) (SearchState, error)) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		start := time.Now()
		degradationsBefore := len(state.Trace.Degradations)
		input := safeInputSummary(state)
		out, err := fn(ctx, state)
		status := "ok"
		errorCode := ""
		if err != nil {
			status = "error"
			var typed app.Error
			if errors.As(err, &typed) {
				errorCode = string(typed.Code)
			}
		} else if len(out.Trace.Degradations) > degradationsBefore {
			status = "degraded"
		}
		summary := nodeSummary(name, out)
		out.Trace.Nodes = append(out.Trace.Nodes, NodeTrace{
			Name:          name,
			Status:        status,
			DurationMS:    time.Since(start).Milliseconds(),
			ErrorCode:     errorCode,
			InputSummary:  input,
			OutputSummary: summary,
			Summary:       summary,
		})
		return out, err
	}
}

func safeInputSummary(state SearchState) string {
	return fmt.Sprintf("book=%s query_chars=%d route=%s retry=%d", state.BookID, utf8.RuneCountInString(state.NormalizedQuery), state.RouteDecision, state.RetryCount)
}

func normalizeQuery(query string) string {
	query = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, query)
	return strings.Join(strings.Fields(query), " ")
}

func containsAny(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if strings.Contains(value, candidate) {
			return true
		}
	}
	return false
}

func addDegradation(state *SearchState, reason string) {
	for _, existing := range state.Trace.Degradations {
		if existing == reason {
			return
		}
	}
	state.Trace.Degradations = append(state.Trace.Degradations, reason)
}
