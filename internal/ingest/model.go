package ingest

type Document struct {
	Title    string
	Format   string
	Path     string
	Chapters []Chapter
}

type Chapter struct {
	Title string
	Order int
	Page  int
	Text  string
}

type Chunk struct {
	ID           string
	BookID       string
	ChapterID    string
	ChapterTitle string
	Index        int
	Text         string
	TokenSize    int
}
