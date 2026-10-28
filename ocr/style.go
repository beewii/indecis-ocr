package ocr

import (
	"strings"
	"unicode"
)

// A Style is how a PDF's text layer draws a line, for the Markdown output:
// its size, and its bold, italic and monospaced text.
type Style struct {
	Size float64 `json:"size"` // the font size of most of its characters, in points
	// Bold, Italic and Mono are the whole line's style, when Spans is nil.
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Mono   bool   `json:"mono,omitempty"`
	Spans  []Span `json:"spans,omitempty"` // a line of mixed styles, piece by piece: they add up to its text
}

// A Span is a piece of a line in one style.
type Span struct {
	Text string `json:"text"`
	spanStyle
}

type spanStyle struct {
	Bold   bool `json:"bold,omitempty"`
	Italic bool `json:"italic,omitempty"`
	Mono   bool `json:"mono,omitempty"`
}

// check keeps the spans when they add up to text, the line's text once
// formulas are joined, and sets the line's style when it has one style.
func (s *Style) check(text string) {
	spans := s.Spans
	s.Spans = nil
	if len(spans) == 0 {
		return
	}
	spans[0].Text = strings.TrimLeft(spans[0].Text, " ")
	spans[len(spans)-1].Text = strings.TrimRight(spans[len(spans)-1].Text, " ")
	var sb strings.Builder
	for i, sp := range spans {
		t := sp.Text
		if i > 0 && strings.HasSuffix(sb.String(), " ") {
			t = strings.TrimLeft(t, " ")
		}
		sb.WriteString(t)
		spans[i].Text = t
	}
	if sb.String() != text {
		return
	}
	var kept []Span
	for _, sp := range spans {
		if sp.Text != "" {
			kept = append(kept, sp)
		}
	}
	if len(kept) == 1 {
		s.Bold, s.Italic, s.Mono = kept[0].Bold, kept[0].Italic, kept[0].Mono
		return
	}
	s.Spans = kept
}

// collapseSpaces makes each run of spaces one space, the ends kept: spaces
// of all widths, as NormalizeText folds them in the line's text.
func collapseSpaces(s string) string {
	var sb strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !space {
				sb.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		sb.WriteRune(r)
	}
	return sb.String()
}

// bullets are the bullets of symbol fonts (Symbol, Wingdings), which their
// text maps to Unicode's private use area: a list's marks (and Symbol's
// minus sign).
var bullets = map[string]string{
	"\uF0B7": "•", "\uF0A7": "▪", "\uF06C": "●", "\uF06E": "■", "\uF071": "❑", "\uF076": "❖",
	"\uF0D8": "➢", "\uF0E8": "➔", "\uF0FC": "✓", "\uF0A8": "◆", "\uF02D": "−",
}
