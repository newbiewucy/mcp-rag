package retrieval

import "testing"

func TestBM25FindsChineseRelationChunk(t *testing.T) {
	docs := []Document{
		{ID: "1", BookID: "book", ChapterTitle: "向量", Text: "向量数据库用于相似度检索。"},
		{ID: "2", BookID: "book", ChapterTitle: "图谱", Text: "知识图谱适合表达实体关系和上下游链路。"},
	}

	hits := NewBM25().Search(docs, "实体关系 图谱", 2)
	if len(hits) == 0 {
		t.Fatal("expected hits")
	}
	if hits[0].ChunkID != "2" {
		t.Fatalf("expected graph chunk first, got %s", hits[0].ChunkID)
	}
}

func TestBM25FindsEnglishChunk(t *testing.T) {
	docs := []Document{
		{ID: "1", BookID: "book", ChapterTitle: "A", Text: "retrieval augmented generation uses external evidence"},
		{ID: "2", BookID: "book", ChapterTitle: "B", Text: "database indexing stores structured records"},
	}

	hits := NewBM25().Search(docs, "external retrieval evidence", 1)
	if len(hits) != 1 || hits[0].ChunkID != "1" {
		t.Fatalf("unexpected hits: %+v", hits)
	}
}

func TestBuildExtractiveAnswerRefusesWithoutEvidence(t *testing.T) {
	answer := BuildExtractiveAnswer("不存在的问题", nil)
	if len(answer.Citations) != 0 {
		t.Fatalf("expected no citations: %+v", answer)
	}
	if answer.Conclusion == "" {
		t.Fatal("expected safe conclusion")
	}
}
