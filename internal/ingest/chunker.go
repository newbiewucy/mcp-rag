package ingest

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	DefaultChunkSize    = 900
	DefaultChunkOverlap = 120
)

func ChunkDocument(bookID string, chapters []Chapter, chunkSize int, overlap int) []Chunk {
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}
	if overlap < 0 || overlap >= chunkSize {
		overlap = DefaultChunkOverlap
	}

	var chunks []Chunk
	for _, chapter := range chapters {
		chapterID := stableID(bookID, "chapter", chapter.Title, fmt.Sprint(chapter.Order))
		for _, text := range chunkText(chapter.Text, chunkSize, overlap) {
			chunks = append(chunks, Chunk{
				ID:           stableID(bookID, "chunk", chapterID, fmt.Sprint(len(chunks)), text),
				BookID:       bookID,
				ChapterID:    chapterID,
				ChapterTitle: chapter.Title,
				Index:        len(chunks),
				Text:         text,
				TokenSize:    roughTokenSize(text),
			})
		}
	}
	return chunks
}

func chunkText(text string, chunkSize int, overlap int) []string {
	paragraphs := splitParagraphs(text)
	var chunks []string
	var current strings.Builder

	flush := func() {
		body := strings.TrimSpace(current.String())
		if body != "" {
			chunks = append(chunks, body)
		}
		current.Reset()
	}

	for _, paragraph := range paragraphs {
		if utf8.RuneCountInString(paragraph) > chunkSize {
			flush()
			chunks = append(chunks, splitLongText(paragraph, chunkSize, overlap)...)
			continue
		}
		nextLen := utf8.RuneCountInString(current.String()) + utf8.RuneCountInString(paragraph) + 2
		if current.Len() > 0 && nextLen > chunkSize {
			flush()
		}
		if current.Len() > 0 {
			current.WriteString("\n\n")
		}
		current.WriteString(paragraph)
	}
	flush()
	return chunks
}

func splitParagraphs(text string) []string {
	raw := strings.Split(strings.TrimSpace(text), "\n\n")
	paragraphs := make([]string, 0, len(raw))
	for _, paragraph := range raw {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph != "" {
			paragraphs = append(paragraphs, paragraph)
		}
	}
	return paragraphs
}

func splitLongText(text string, chunkSize int, overlap int) []string {
	runes := []rune(text)
	var chunks []string
	for start := 0; start < len(runes); {
		end := start + chunkSize
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, strings.TrimSpace(string(runes[start:end])))
		if end == len(runes) {
			break
		}
		start = end - overlap
	}
	return chunks
}

func roughTokenSize(text string) int {
	runeCount := utf8.RuneCountInString(text)
	if runeCount == 0 {
		return 0
	}
	return (runeCount + 1) / 2
}

func stableID(parts ...string) string {
	sum := sha1.Sum([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:16]
}
