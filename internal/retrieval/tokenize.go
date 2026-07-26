package retrieval

import (
	"strings"
	"unicode"
)

func tokenize(text string) []string {
	text = strings.ToLower(text)
	var terms []string
	var ascii strings.Builder
	var cjk []rune

	flushASCII := func() {
		if ascii.Len() > 0 {
			terms = append(terms, ascii.String())
			ascii.Reset()
		}
	}
	flushCJK := func() {
		if len(cjk) == 1 {
			terms = append(terms, string(cjk[0]))
		}
		// Chinese text has no spaces; bigrams keep matching simple and explainable.
		for i := 0; i+1 < len(cjk); i++ {
			terms = append(terms, string(cjk[i:i+2]))
		}
		cjk = cjk[:0]
	}

	for _, r := range text {
		switch {
		case r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			flushCJK()
			ascii.WriteRune(r)
		case isCJK(r):
			flushASCII()
			cjk = append(cjk, r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return terms
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0xF900 && r <= 0xFAFF)
}
