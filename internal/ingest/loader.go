package ingest

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type BookLoader interface {
	Load(path string, title string) (Document, error)
}

type FileLoader struct{}

func NewFileLoader() FileLoader {
	return FileLoader{}
}

func (FileLoader) Load(path string, title string) (Document, error) {
	abs, err := filepath.Abs(strings.TrimSpace(path))
	if err != nil {
		return Document{}, err
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
	}

	ext := strings.ToLower(filepath.Ext(abs))
	var text string
	switch ext {
	case ".txt", ".md", ".markdown":
		content, err := os.ReadFile(abs)
		if err != nil {
			return Document{}, err
		}
		text = string(content)
	case ".epub":
		text, err = readEPUBText(abs)
		if err != nil {
			return Document{}, err
		}
	case ".pdf":
		return Document{}, errors.New("PDF parsing is planned after the TXT/Markdown/EPUB ingest path is stable")
	default:
		return Document{}, fmt.Errorf("unsupported book format %q", ext)
	}

	chapters := SplitChapters(text)
	if len(chapters) == 0 {
		return Document{}, errors.New("book has no readable text")
	}
	return Document{
		Title:    strings.TrimSpace(title),
		Format:   strings.TrimPrefix(ext, "."),
		Path:     abs,
		Chapters: chapters,
	}, nil
}

func readEPUBText(path string) (string, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer reader.Close()

	files := map[string]*zip.File{}
	var names []string
	for _, file := range reader.File {
		lower := strings.ToLower(file.Name)
		if strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".xhtml") || strings.HasSuffix(lower, ".htm") {
			files[file.Name] = file
			names = append(names, file.Name)
		}
	}
	sort.Strings(names)

	var out bytes.Buffer
	for _, name := range names {
		rc, err := files[name].Open()
		if err != nil {
			return "", err
		}
		content, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil {
			return "", readErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		out.WriteString(stripHTML(string(content)))
		out.WriteString("\n\n")
	}
	if out.Len() == 0 {
		return "", errors.New("epub contains no html/xhtml text")
	}
	return out.String(), nil
}

var (
	htmlTagRE    = regexp.MustCompile(`(?s)<[^>]+>`)
	htmlScriptRE = regexp.MustCompile(`(?is)<script.*?</script>`)
	htmlStyleRE  = regexp.MustCompile(`(?is)<style.*?</style>`)
	spaceRE      = regexp.MustCompile(`[ \t\r\f\v]+`)
)

func stripHTML(input string) string {
	input = htmlScriptRE.ReplaceAllString(input, " ")
	input = htmlStyleRE.ReplaceAllString(input, " ")
	input = htmlTagRE.ReplaceAllString(input, "\n")
	input = html.UnescapeString(input)
	input = spaceRE.ReplaceAllString(input, " ")
	return strings.TrimSpace(input)
}
