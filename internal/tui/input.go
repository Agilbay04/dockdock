package tui

import (
	"strings"
	"unicode/utf8"

	"dockdock/internal/safetext"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Cursors are rune indices on whole-text grapheme boundaries after every edit.
func editLine(value *string, cursor *int, key, text string, limit int) {
	*cursor = snapGrapheme(*value, *cursor, true)
	r := []rune(*value)
	switch key {
	case "left":
		*cursor = graphemeStep(*value, *cursor, -1)
	case "right":
		*cursor = graphemeStep(*value, *cursor, 1)
	case "home":
		*cursor = 0
	case "end":
		*cursor = len(r)
	case "ctrl+u":
		*value = ""
		*cursor = 0
	case "backspace":
		prev := graphemeStep(*value, *cursor, -1)
		*value = string(r[:prev]) + string(r[*cursor:])
		*cursor = snapGrapheme(*value, prev, true)
	case "delete":
		next := graphemeStep(*value, *cursor, 1)
		*value = string(r[:*cursor]) + string(r[next:])
		*cursor = snapGrapheme(*value, *cursor, true)
	default:
		// CRLF is normalized together, never left half-present in a single-line field.
		text = safetext.OneLine(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", " "), "\n", " "))
		if !utf8.ValidString(text) || len(*value)+len(text) > limit {
			return
		}
		*value = string(r[:*cursor]) + text + string(r[*cursor:])
		*cursor = snapGrapheme(*value, *cursor+utf8.RuneCountInString(text), true)
	}
}

func lineView(value string, cursor, width int, focused, secret bool) string {
	cursor = snapGrapheme(value, cursor, true)
	r := []rune(value)
	before, after := string(r[:cursor]), string(r[cursor:])
	if secret {
		before = maskLine(before)
		after = maskLine(after)
	}
	if !focused {
		return ansi.Truncate(before+after, max(1, width), "…")
	}
	start := max(0, ansi.StringWidth(before)-max(1, width-2))
	return ansi.Cut(before+"▏"+after, start, start+max(1, width))
}

func maskLine(s string) string {
	n := 0
	it := graphemes.FromString(s)
	for it.Next() {
		n++
	}
	return strings.Repeat("•", n)
}

func (m *Model) editSearch(key, text string) {
	v := m.filter[m.section]
	editLine(&v, &m.filterCursor[m.section], key, text, 256)
	m.filter[m.section] = v
}

func (f *operationForm) cursor(key string) int {
	if f.cursors == nil {
		f.cursors = map[string]int{}
	}
	v, ok := f.cursors[key]
	if !ok {
		v = utf8.RuneCountInString(f.values[key])
		f.cursors[key] = v
	}
	return v
}
