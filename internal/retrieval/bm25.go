package retrieval

import (
	"math"
	"sort"
)

type BM25 struct {
	k1 float64
	b  float64
}

func NewBM25() BM25 {
	return BM25{k1: 1.5, b: 0.75}
}

func (b BM25) Search(docs []Document, query string, topK int) []Evidence {
	if topK <= 0 {
		topK = 5
	}
	queryTerms := tokenize(query)
	if len(queryTerms) == 0 || len(docs) == 0 {
		return nil
	}

	docTerms := make([][]string, len(docs))
	docFreq := map[string]int{}
	totalLen := 0
	for i, doc := range docs {
		terms := tokenize(doc.Text)
		docTerms[i] = terms
		totalLen += len(terms)
		seen := map[string]bool{}
		for _, term := range terms {
			if !seen[term] {
				docFreq[term]++
				seen[term] = true
			}
		}
	}
	avgLen := float64(totalLen) / float64(len(docs))
	if avgLen == 0 {
		avgLen = 1
	}

	var hits []Evidence
	for i, terms := range docTerms {
		score := b.score(terms, queryTerms, docFreq, len(docs), avgLen)
		if score <= 0 {
			continue
		}
		doc := docs[i]
		hits = append(hits, Evidence{
			ChunkID: doc.ID,
			BookID:  doc.BookID,
			Chapter: doc.ChapterTitle,
			Text:    doc.Text,
			Score:   score,
			Source:  "bm25",
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score == hits[j].Score {
			return hits[i].ChunkID < hits[j].ChunkID
		}
		return hits[i].Score > hits[j].Score
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

func (b BM25) score(docTerms []string, queryTerms []string, docFreq map[string]int, docCount int, avgLen float64) float64 {
	tf := map[string]int{}
	for _, term := range docTerms {
		tf[term]++
	}

	score := 0.0
	for _, term := range queryTerms {
		freq := tf[term]
		if freq == 0 {
			continue
		}
		df := docFreq[term]
		idf := math.Log(1 + (float64(docCount-df)+0.5)/(float64(df)+0.5))
		docLen := float64(len(docTerms))
		score += idf * (float64(freq) * (b.k1 + 1)) / (float64(freq) + b.k1*(1-b.b+b.b*docLen/avgLen))
	}
	return score
}
