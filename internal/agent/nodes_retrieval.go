package agent

import (
	"context"
	"sort"
	"strings"

	"mcp-rag/internal/retrieval"
)

func textRetrievalNode(store Store, vector VectorRetriever, reranker Reranker) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		state.Docs = store.RetrievalDocuments(state.BookID)
		state.GraphHits = nil
		state = executeTextRetrieval(ctx, state, vector, reranker)
		state.Trace.Source = sourceForText(state)
		return state, nil
	}
}

func graphRetrievalNode(store Store, graph GraphRetriever, vector VectorRetriever, reranker Reranker) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		state.Docs = store.RetrievalDocuments(state.BookID)
		state.RetrievalHits = nil
		state.GraphHits = nil
		if graph == nil {
			addDegradation(&state, "graph_retriever_unavailable")
			state = executeTextRetrieval(ctx, state, vector, reranker)
			state.Trace.Source = "bm25_graph_fallback"
			return state, nil
		}
		hits, err := graph.RetrieveGraph(ctx, state.BookID, state.NormalizedQuery, state.TopK)
		if err != nil {
			addDegradation(&state, "graph_retrieval_failed")
			state = executeTextRetrieval(ctx, state, vector, reranker)
			state.Trace.Source = "bm25_graph_fallback"
			return state, nil
		}
		state.GraphHits = validGraphHits(hits, state.BookID)
		if len(state.GraphHits) == 0 {
			addDegradation(&state, "graph_retrieval_empty")
			state = executeTextRetrieval(ctx, state, vector, reranker)
			state.Trace.Source = "bm25_graph_fallback"
			return state, nil
		}
		state.Trace.Source = "graph"
		return state, nil
	}
}

func hybridRetrievalNode(store Store, vector VectorRetriever, graph GraphRetriever, reranker Reranker) func(context.Context, SearchState) (SearchState, error) {
	return func(ctx context.Context, state SearchState) (SearchState, error) {
		state.Docs = store.RetrievalDocuments(state.BookID)
		state.GraphHits = nil
		textResults := make(chan SearchState, 1)
		go func() {
			textResults <- executeTextRetrieval(ctx, state, vector, reranker)
		}()
		if graph == nil {
			state = <-textResults
			addDegradation(&state, "graph_retriever_unavailable")
		} else {
			type graphResult struct {
				hits []GraphEvidence
				err  error
			}
			graphResults := make(chan graphResult, 1)
			go func() {
				hits, err := graph.RetrieveGraph(ctx, state.BookID, state.NormalizedQuery, state.TopK)
				graphResults <- graphResult{hits: hits, err: err}
			}()
			state = <-textResults
			result := <-graphResults
			if result.err != nil {
				addDegradation(&state, "graph_retrieval_failed")
			} else {
				state.GraphHits = validGraphHits(result.hits, state.BookID)
				if len(state.GraphHits) == 0 {
					addDegradation(&state, "graph_retrieval_empty")
				}
			}
		}
		state.Trace.Source = "hybrid"
		return state, nil
	}
}

func executeTextRetrieval(ctx context.Context, state SearchState, vector VectorRetriever, reranker Reranker) SearchState {
	bm25Results := make(chan []retrieval.Evidence, 1)
	go func() {
		bm25Results <- retrieval.NewBM25().Search(state.Docs, state.NormalizedQuery, state.TopK)
	}()

	state.VectorHits = nil
	if vector == nil {
		addDegradation(&state, "vector_retriever_unavailable")
		state.BM25Hits = <-bm25Results
	} else {
		type vectorResult struct {
			hits []retrieval.Evidence
			err  error
		}
		vectorResults := make(chan vectorResult, 1)
		go func() {
			hits, err := vector.Retrieve(ctx, state.BookID, state.NormalizedQuery, state.TopK)
			vectorResults <- vectorResult{hits: hits, err: err}
		}()
		state.BM25Hits = <-bm25Results
		result := <-vectorResults
		hits, err := result.hits, result.err
		if err != nil {
			addDegradation(&state, "vector_retrieval_failed")
		} else {
			state.VectorHits = validEvidence(hits, state.BookID)
		}
	}
	state.RetrievalHits = fuseEvidence(state.BM25Hits, state.VectorHits, state.TopK)
	if reranker == nil {
		addDegradation(&state, "reranker_unavailable")
	} else if hits, err := reranker.Rerank(ctx, state.NormalizedQuery, state.RetrievalHits, state.TopK); err != nil {
		addDegradation(&state, "reranker_failed")
	} else {
		state.RetrievalHits = validEvidence(hits, state.BookID)
	}
	state.RetrievalHits = expandAdjacentChunks(state.Docs, state.RetrievalHits, state.TopK*2)
	return state
}

func evidenceMergeNode(_ context.Context, state SearchState) (SearchState, error) {
	byChunk := map[string]retrieval.Evidence{}
	for _, item := range validEvidence(state.RetrievalHits, state.BookID) {
		mergeEvidence(byChunk, item)
	}

	docs := make(map[string]retrieval.Document, len(state.Docs))
	for _, doc := range state.Docs {
		if doc.BookID == state.BookID {
			docs[doc.ID] = doc
		}
	}
	for _, item := range state.GraphHits {
		doc, ok := docs[item.EvidenceChunkID]
		if !ok {
			addDegradation(&state, "graph_evidence_ungrounded")
			continue
		}
		score := item.Score
		if score <= 0 {
			score = 1
		}
		mergeEvidence(byChunk, retrieval.Evidence{
			ChunkID: doc.ID,
			BookID:  doc.BookID,
			Chapter: doc.ChapterTitle,
			Text:    doc.Text,
			Score:   score,
			Source:  "graph",
		})
	}

	state.Evidence = make([]retrieval.Evidence, 0, len(byChunk))
	for _, item := range byChunk {
		state.Evidence = append(state.Evidence, item)
	}
	sortEvidence(state.Evidence)
	return state, nil
}

func evidenceFilterNode(maxCount int) func(context.Context, SearchState) (SearchState, error) {
	return func(_ context.Context, state SearchState) (SearchState, error) {
		if maxCount <= 0 {
			maxCount = 12
		}
		valid := make([]retrieval.Evidence, 0, len(state.Evidence))
		for _, item := range state.Evidence {
			if item.BookID == state.BookID && item.ChunkID != "" && strings.TrimSpace(item.Text) != "" && item.Score > 0 {
				valid = append(valid, item)
			}
		}
		sortEvidence(valid)

		selected := make([]retrieval.Evidence, 0, min(maxCount, len(valid)))
		deferred := make([]retrieval.Evidence, 0)
		chapterCounts := map[string]int{}
		for _, item := range valid {
			if chapterCounts[item.Chapter] >= 3 {
				deferred = append(deferred, item)
				continue
			}
			selected = append(selected, item)
			chapterCounts[item.Chapter]++
			if len(selected) == maxCount {
				break
			}
		}
		for _, item := range deferred {
			if len(selected) == maxCount {
				break
			}
			selected = append(selected, item)
		}
		state.Evidence = selected
		state.Trace.RetrievedCount = len(selected)
		return state, nil
	}
}

func fuseEvidence(bm25 []retrieval.Evidence, vector []retrieval.Evidence, topK int) []retrieval.Evidence {
	if len(vector) == 0 {
		result := append([]retrieval.Evidence(nil), bm25...)
		if len(result) > topK {
			result = result[:topK]
		}
		return result
	}
	type ranked struct {
		evidence retrieval.Evidence
		score    float64
		sources  map[string]bool
	}
	items := map[string]*ranked{}
	for _, list := range [][]retrieval.Evidence{bm25, vector} {
		for rank, item := range list {
			entry, ok := items[item.ChunkID]
			if !ok {
				entry = &ranked{evidence: item, sources: map[string]bool{}}
				items[item.ChunkID] = entry
			}
			entry.score += 1 / float64(60+rank+1)
			entry.sources[item.Source] = true
		}
	}
	result := make([]retrieval.Evidence, 0, len(items))
	for _, item := range items {
		item.evidence.Score = item.score
		item.evidence.Source = joinSources(item.sources)
		result = append(result, item.evidence)
	}
	sortEvidence(result)
	if len(result) > topK {
		result = result[:topK]
	}
	return result
}

func expandAdjacentChunks(docs []retrieval.Document, hits []retrieval.Evidence, limit int) []retrieval.Evidence {
	if limit <= 0 || len(hits) == 0 {
		return hits
	}
	byID := map[string]int{}
	for index, doc := range docs {
		byID[doc.ID] = index
	}
	result := append([]retrieval.Evidence(nil), hits...)
	seen := map[string]bool{}
	for _, hit := range hits {
		seen[hit.ChunkID] = true
	}
	for _, hit := range hits {
		index, ok := byID[hit.ChunkID]
		if !ok {
			continue
		}
		for _, adjacent := range []int{index - 1, index + 1} {
			if adjacent < 0 || adjacent >= len(docs) || seen[docs[adjacent].ID] || docs[adjacent].ChapterID != docs[index].ChapterID {
				continue
			}
			doc := docs[adjacent]
			result = append(result, retrieval.Evidence{
				ChunkID: doc.ID,
				BookID:  doc.BookID,
				Chapter: doc.ChapterTitle,
				Text:    doc.Text,
				Score:   hit.Score * 0.85,
				Source:  "expanded",
			})
			seen[doc.ID] = true
			if len(result) >= limit {
				return result
			}
		}
	}
	return result
}

func validEvidence(items []retrieval.Evidence, bookID string) []retrieval.Evidence {
	result := make([]retrieval.Evidence, 0, len(items))
	for _, item := range items {
		if item.BookID == bookID && item.ChunkID != "" {
			result = append(result, item)
		}
	}
	return result
}

func validGraphHits(items []GraphEvidence, bookID string) []GraphEvidence {
	result := make([]GraphEvidence, 0, len(items))
	for _, item := range items {
		if item.BookID == bookID && item.EvidenceChunkID != "" {
			result = append(result, item)
		}
	}
	return result
}

func mergeEvidence(items map[string]retrieval.Evidence, item retrieval.Evidence) {
	if existing, ok := items[item.ChunkID]; ok {
		if item.Score > existing.Score {
			existing.Score = item.Score
		}
		if !strings.Contains(existing.Source, item.Source) {
			existing.Source += "+" + item.Source
		}
		items[item.ChunkID] = existing
		return
	}
	items[item.ChunkID] = item
}

func sortEvidence(items []retrieval.Evidence) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score == items[j].Score {
			return items[i].ChunkID < items[j].ChunkID
		}
		return items[i].Score > items[j].Score
	})
}

func joinSources(sources map[string]bool) string {
	values := make([]string, 0, len(sources))
	for source := range sources {
		if source != "" {
			values = append(values, source)
		}
	}
	sort.Strings(values)
	return strings.Join(values, "+")
}

func sourceForText(state SearchState) string {
	if len(state.VectorHits) > 0 {
		return "bm25+vector"
	}
	return "bm25"
}
