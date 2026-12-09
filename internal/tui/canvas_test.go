package tui

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestCanvasKeepsGraphemeCellWidths(t *testing.T) {
	for _, text := range []string{"demo-web", "界界界", "cafe\u0301", "🇮🇩 hello", "👩🏽 demo", "\u0301demo", "1️⃣abc", "#️⃣abc", "*️⃣abc"} {
		t.Run(text, func(t *testing.T) {
			c := newCanvas(12, 2)
			c.put(0, 0, 12, text, bright)
			c.put(4, 1, 5, text, muted)
			for _, line := range strings.Split(ansi.Strip(c.render()), "\n") {
				if width := ansi.StringWidth(line); width != 12 {
					t.Fatalf("width %d for %q", width, line)
				}
			}
		})
	}
}

func TestCanvasOverlayClearsPartialWideGlyph(t *testing.T) {
	for _, glyph := range []string{"界", "1️⃣", "#️⃣", "*️⃣"} {
		for _, x := range []int{0, 1} {
			c := newCanvas(6, 1)
			c.put(0, 0, 6, glyph+"abc", bright)
			c.put(x, 0, 1, "x", danger)
			got := ansi.Strip(c.render())
			if ansi.StringWidth(got) != 6 || strings.Contains(got, glyph) {
				t.Fatalf("orphan wide glyph: %q", got)
			}
		}
	}
}
