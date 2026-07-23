package ingest

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var chapterTitleRE = regexp.MustCompile(`(?i)^\s*(#{1,3}\s+.+|chapter\s+[0-9ivxlcdm]+.*|第[一二三四五六七八九十百千万零〇两0-9]+[章节篇回].*)$`)

func SplitChapters(text string) []Chapter {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")

	var chapters []Chapter
	title := "全文"
	var buf strings.Builder

	flush := func() {
		body := strings.TrimSpace(buf.String())
		if body == "" {
			return
		}
		chapters = append(chapters, Chapter{
			Title: cleanChapterTitle(title),
			Order: len(chapters) + 1,
			Text:  body,
		})
		buf.Reset()
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if isChapterTitle(trimmed) {
			flush()
			title = trimmed
			continue
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	flush()
	return chapters
}

func isChapterTitle(line string) bool {
	return line != "" && utf8.RuneCountInString(line) <= 80 && chapterTitleRE.MatchString(line)
}

func cleanChapterTitle(title string) string {
	title = strings.TrimSpace(title)
	title = strings.TrimLeft(title, "#")
	return strings.TrimSpace(title)
}
