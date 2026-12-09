package safetext

import (
	"strings"
	"unicode"
)

// Safe strips terminal control sequences, C0/C1 controls and bidi overrides.
// Newlines are kept for readable bounded detail and log panes.
func Safe(s string) string {
	var b strings.Builder
	state := 0
	for _, r := range s {
		switch state {
		case 1:
			switch r {
			case '[':
				state = 2
			case ']', 'P', '^', '_':
				state = 3
			default:
				state = 0
			}
			continue
		case 2:
			if r >= 0x40 && r <= 0x7e {
				state = 0
			}
			continue
		case 3:
			if r == 7 {
				state = 0
			} else if r == 27 {
				state = 4
			}
			continue
		case 4:
			if r == '\\' {
				state = 0
			} else {
				state = 3
			}
			continue
		}
		if r == 27 {
			state = 1
			continue
		}
		if r == '\n' {
			b.WriteRune(r)
			continue
		}
		if unicode.IsControl(r) || r == 0x061c || r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			continue
		}
		if r == unicode.ReplacementChar {
			b.WriteRune('�')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func OneLine(s string) string { return strings.ReplaceAll(Safe(s), "\n", " ") }
