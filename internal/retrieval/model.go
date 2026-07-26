package retrieval

type Document struct {
	ID           string
	BookID       string
	ChapterID    string
	ChapterTitle string
	Index        int
	Text         string
	TokenSize    int
}

type Evidence struct {
	ChunkID string  `json:"chunk_id" jsonschema:"source chunk id"`
	BookID  string  `json:"book_id" jsonschema:"owning book id"`
	Chapter string  `json:"chapter" jsonschema:"source chapter title"`
	Text    string  `json:"text" jsonschema:"evidence text"`
	Score   float64 `json:"score" jsonschema:"retrieval score"`
	Source  string  `json:"source" jsonschema:"retrieval source"`
}

type Answer struct {
	Conclusion string     `json:"conclusion" jsonschema:"grounded answer conclusion"`
	Reasoning  []string   `json:"reasoning" jsonschema:"brief retrieval reasoning"`
	Citations  []Evidence `json:"citations" jsonschema:"source citations"`
}
