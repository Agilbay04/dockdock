package tui

import (
	"dockdock/internal/docker"
	"strings"
	"testing"
)

func TestDisabledMenuItemRetainsVisibleKeyboardFocus(t *testing.T) {
	m := uxModel()
	r := m.rows[docker.Containers][0]
	r.State = "running"
	m.rows[docker.Containers] = []docker.Resource{r}
	m.menu = true
	m.menuIndex = 0
	c := newCanvas(m.width, m.height)
	m.drawMenu(c)
	var focused *hitRegion
	for i := range c.hits {
		if c.hits[i].id == "op:legacy:start" {
			focused = &c.hits[i]
			break
		}
	}
	if focused == nil || focused.disabled == "" {
		t.Fatal("fixture must focus unavailable Start")
	}
	lines := renderedCellGrid(c.render())
	for x := focused.x; x < focused.x+focused.w; x++ {
		cell := lines[focused.y][x]
		if !equalRenderedColor(cell.Style.Bg, selectedStyle.GetBackground()) || !equalRenderedColor(cell.Style.Fg, muted.GetForeground()) {
			t.Fatalf("disabled focus lost at %d: %+v", x, cell.Style)
		}
	}
	if cmd := key(m, "enter"); cmd != nil || m.pending != nil || m.form != nil || m.preparing {
		t.Fatal("focused disabled action became executable")
	}
	if !strings.Contains(m.status, "requires") {
		t.Fatal("disabled reason missing")
	}
}

func TestFormHighlightsOnlyTheFocusedInput(t *testing.T) {
	m := uxModel()
	m.form = &operationForm{spec: operationSpec{kind: "image.build", label: "Demo input", fields: []fieldSpec{field("first", "First", ""), field("second", "Second", "")}}, values: map[string]string{"first": "demo", "second": "example"}}
	for focus := 0; focus < 4; focus++ {
		if m.form.focus != focus {
			t.Fatal("Tab focus mismatch")
		}
		c := newCanvas(m.width, m.height)
		m.drawForm(c)
		lines := renderedCellGrid(c.render())
		fieldHits := 0
		for _, hit := range c.hits {
			if !strings.HasPrefix(hit.id, "field:") {
				continue
			}
			fieldHits++
			wantSelected := hit.id == "field:"+string(rune('0'+focus)) && focus < 2
			for x := hit.x; x < hit.x+hit.w; x++ {
				got := equalRenderedColor(lines[hit.y+1][x].Style.Bg, selectedStyle.GetBackground())
				if got != wantSelected {
					t.Fatalf("focus %d, %s x=%d selection=%v", focus, hit.id, x, got)
				}
			}
		}
		if fieldHits != 2 {
			t.Fatalf("expected two rendered field hit regions, got %d", fieldHits)
		}
		if focus < 3 {
			key(m, "tab")
		}
	}
}

func TestEditorCaretBelongsOnlyToTextFocus(t *testing.T) {
	m := uxModel()
	text := "services:\n  demo:\n    image: example:latest\n"
	m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text, Path: "/demo/compose.yaml"}}
	for focus := 0; focus < 3; focus++ {
		if m.source.focus != focus {
			t.Fatal("editor Tab focus mismatch")
		}
		c := newCanvas(m.width, m.height)
		m.drawSource(c)
		carets := 0
		for _, cell := range c.cells {
			if cell.text == "▏" {
				carets++
			}
		}
		want := 0
		if focus == 0 {
			want = 1
		}
		if carets != want {
			t.Fatalf("editor focus=%d shows %d carets, want %d", focus, carets, want)
		}
		if m.source.text != text || m.source.saving {
			t.Fatal("focus change modified/saved source")
		}
		if focus < 2 {
			key(m, "tab")
		}
	}
}
