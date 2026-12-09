package tui

import (
	"strconv"
	"strings"

	"dockdock/internal/safetext"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

type yamlKind uint8

const (
	yamlPlain yamlKind = iota
	yamlKey
	yamlString
	yamlComment
	yamlNumber
	yamlLiteral
	yamlPunctuation
)

type yamlLine struct {
	text  string
	kinds []yamlKind // byte-indexed; rendering always segments whole graphemes
}

var yamlStyles = []lipgloss.Style{
	slate,
	bright,
	slate.Foreground(lipgloss.Color("#86efac")),
	muted.Italic(true),
	slate.Foreground(lipgloss.Color("#fdba74")),
	slate.Foreground(lipgloss.Color("#c4b5fd")),
	muted,
}

// Cache lexical coloring by exact document text. Caret, focus and resize do not
// re-lex the file; no parser, interpolation, filesystem or Docker access occurs.
func (e *composeEditor) highlightedLines() []yamlLine {
	if e.yamlLines != nil && e.yamlText == e.text {
		return e.yamlLines
	}
	e.yamlText = e.text
	raw := strings.Split(e.text, "\n")
	e.yamlLines = make([]yamlLine, len(raw))
	blockParent, blockContent := -1, -1
	var quote byte
	for n, line := range raw {
		line = safetext.Safe(line)
		kinds := make([]yamlKind, len(line))
		paint := func(start, end int, kind yamlKind) {
			for j := start; j < end; j++ {
				kinds[j] = kind
			}
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if blockParent >= 0 {
			blank := strings.TrimSpace(line) == ""
			if !blank && blockContent < 0 && indent > blockParent {
				blockContent = indent
			}
			if blank || (indent > blockParent && indent >= blockContent) {
				paint(0, len(line), yamlString)
				e.yamlLines[n] = yamlLine{line, kinds}
				continue
			}
			blockParent, blockContent = -1, -1
		}
		for i := 0; i < len(line); {
			if quote == 0 && line[i] == ' ' {
				i++
				continue
			}
			if quote == 0 && line[i] == '#' && (i == 0 || line[i-1] == ' ') {
				paint(i, len(line), yamlComment)
				break
			}
			if quote != 0 || line[i] == '\'' || line[i] == '"' {
				start := i
				if quote == 0 {
					quote = line[i]
					i++
				}
				for i < len(line) {
					if line[i] == quote {
						i++
						if quote == '\'' && i < len(line) && line[i] == '\'' {
							i++
							continue
						}
						quote = 0
						break
					}
					if quote == '"' && line[i] == '\\' && i+1 < len(line) {
						i++
					}
					i++
				}
				kind := yamlString
				next := i
				for next < len(line) && line[next] == ' ' {
					next++
				}
				if next < len(line) && line[next] == ':' {
					kind = yamlKey
				}
				paint(start, i, kind)
				continue
			}
			if strings.ContainsRune("{}[],:", rune(line[i])) || (line[i] == '-' && (i+1 == len(line) || line[i+1] == ' ')) {
				paint(i, i+1, yamlPunctuation)
				i++
				continue
			}
			start := i
			for i < len(line) && line[i] != ' ' && !strings.ContainsRune("{}[],", rune(line[i])) {
				if line[i] == ':' && (i+1 == len(line) || line[i+1] == ' ') {
					break
				}
				i++
			}
			kind := yamlPlain
			next := i
			for next < len(line) && line[next] == ' ' {
				next++
			}
			if next < len(line) && line[next] == ':' {
				kind = yamlKey
			} else {
				token := strings.ToLower(line[start:i])
				if (strings.HasPrefix(token, "|") || strings.HasPrefix(token, ">")) && strings.Trim(token[1:], "+-123456789") == "" {
					previous := start - 1
					for previous >= 0 && line[previous] == ' ' {
						previous--
					}
					if previous < 0 || line[previous] == ':' || line[previous] == '-' {
						blockParent, blockContent = indent, -1
						for _, r := range token[1:] {
							if r >= '1' && r <= '9' {
								blockContent = indent + int(r-'0')
							}
						}
						kind = yamlPunctuation
					}
				}
				switch token {
				case "true", "false", "null", "~":
					kind = yamlLiteral
				default:
					if _, err := strconv.ParseFloat(strings.ReplaceAll(token, "_", ""), 64); err == nil {
						kind = yamlNumber
					}
				}
			}
			paint(start, i, kind)
		}
		e.yamlLines[n] = yamlLine{line, kinds}
	}
	return e.yamlLines
}

func yamlDisplayWidth(text string) int {
	width := 0
	it := graphemes.FromString(safetext.Safe(text))
	for it.Next() {
		width += max(1, ansi.StringWidth(it.Value()))
	}
	return width
}

func (c *canvas) yamlSourceLine(x, y, width, horizontal int, line yamlLine, cursor int) {
	c.put(x, y, width, "", slate)
	position, offset := 0, 0
	draw := func(text string, w int, style lipgloss.Style) {
		if position >= horizontal && position+w <= horizontal+width {
			c.put(x+position-horizontal, y, w, text, style)
		}
		position += w
	}
	it := graphemes.FromString(line.text)
	for it.Next() {
		if position == cursor {
			draw("▏", 1, selectedStyle.Bold(true))
			cursor = -1
		}
		cluster := it.Value()
		w := ansi.StringWidth(cluster)
		if w == 0 {
			cluster = "◌" + cluster
			w = 1
		}
		draw(cluster, w, yamlStyles[line.kinds[offset]])
		offset += len(it.Value())
		if position >= horizontal+width {
			return
		}
	}
	if position == cursor {
		draw("▏", 1, selectedStyle.Bold(true))
	}
}
