package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"dockdock/internal/docker"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"math/rand"
	"testing"
)

func TestComposeEditorCursorInvariantAcrossMixedEdits(t *testing.T) {
	seeds := []string{"🇺x🇸", "👩\u200d💻", "ab\r\nxyz\r\n", "1️⃣cafe\u0301\n新", "\r\n", "🇺🇸🇮🇩", "", "a\u0301\u0308b"}
	inserts := []string{"x", "\u200d", "👩", "💻", "🇺", "🇸", "\u0301", "\r\n", "1️⃣", "\n"}
	rng := rand.New(rand.NewSource(42))
	for seedIndex, text := range seeds {
		m := NewModel(context.Background(), &fakeBackend{}, "default", "endpoint")
		m.width, m.height = 144, 42
		m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}}
		for step := 0; step < 256; step++ {
			action := rng.Intn(12)
			switch action {
			case 0:
				physical(m, tea.KeyLeft, 0)
			case 1:
				physical(m, tea.KeyRight, 0)
			case 2:
				physical(m, tea.KeyUp, 0)
			case 3:
				physical(m, tea.KeyDown, 0)
			case 4:
				physical(m, tea.KeyHome, 0)
			case 5:
				physical(m, tea.KeyEnd, 0)
			case 6:
				physical(m, tea.KeyHome, tea.ModCtrl)
			case 7:
				physical(m, tea.KeyEnd, tea.ModCtrl)
			case 8:
				physical(m, tea.KeyBackspace, 0)
			case 9:
				physical(m, tea.KeyDelete, 0)
			case 10:
				m.Update(tea.PasteMsg{Content: inserts[rng.Intn(len(inserts))]})
			case 11:
				physical(m, tea.KeyEnter, 0)
			}
			boundaries := map[int]bool{0: true}
			it := graphemes.FromString(m.source.text)
			n := 0
			for it.Next() {
				n += len([]rune(it.Value()))
				boundaries[n] = true
			}
			if !boundaries[m.source.cursor] {
				t.Fatalf("seed=%d step=%d action=%d cursor=%d splits %q", seedIndex, step, action, m.source.cursor, m.source.text)
			}
		}
		m.cancel()
	}
}
