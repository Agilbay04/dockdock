package tui

import (
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"context"
	"dockdock/internal/docker"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"os"
	"strings"
	"testing"
	"unicode"
)

func sourceColor(c *canvas, x, y int) string {
	return fmt.Sprint(c.styles[c.cells[y*c.w+x].style].GetForeground())
}

func TestComposeSyntaxLexicalCategoriesAndQuotedDelimiters(t *testing.T) {
	text := `image: "example:#tag:still" # comment
replicas: 12
ready: true
missing: null
list: [false, 3.5, "# :"]
{"services":{"web":{"image":"example:test", "ready":true}}}
command: plain#literal
single: 'it''s # literal: yes'
escaped: "quote\" # still string"
`
	e := &composeEditor{text: text}
	lines := e.highlightedLines()
	for _, tc := range []struct {
		row          int
		token, color string
	}{
		{0, "image", "#67e8f9"}, {0, "#tag", "#86efac"}, {0, "# comment", "#94a3b8"},
		{1, "12", "#fdba74"}, {2, "true", "#c4b5fd"}, {3, "null", "#c4b5fd"},
		{4, "[", "#94a3b8"}, {4, "false", "#c4b5fd"}, {4, "3.5", "#fdba74"}, {4, "# :", "#86efac"},
		{5, "\"services\"", "#67e8f9"}, {5, "\"example:test\"", "#86efac"},
		{6, "#literal", "#cbd5e1"}, {7, "# literal", "#86efac"}, {8, "# still", "#86efac"},
	} {
		col := strings.Index(lines[tc.row].text, tc.token)
		if col < 0 {
			t.Fatal("bad test token", tc)
		}
		got := fmt.Sprint(yamlStyles[lines[tc.row].kinds[col]].GetForeground())
		if got != fmt.Sprint(lipgloss.Color(tc.color)) {
			t.Fatalf("row %d token %q color %s want %s", tc.row, tc.token, got, tc.color)
		}
	}
}

func TestComposeSyntaxBlockScalarsAndMultilineQuotes(t *testing.T) {
	text := "command: |- # script\n  echo hello\n  fake: true # not YAML\n\nimage: example:test\nfolded: >2-\n  another: false\nnext: \"multi\n  quoted # : text\n  end\" # comment\nready: false\n"
	e := &composeEditor{text: text}
	lines := e.highlightedLines()
	for _, tc := range []struct {
		row   int
		token string
		kind  yamlKind
	}{
		{2, "fake", yamlString}, {2, "true", yamlString}, {2, "#", yamlString},
		{4, "image", yamlKey}, {6, "another", yamlString}, {8, "quoted", yamlString},
		{8, "#", yamlString}, {9, "#", yamlComment}, {10, "false", yamlLiteral},
	} {
		col := strings.Index(lines[tc.row].text, tc.token)
		if got := lines[tc.row].kinds[col]; got != tc.kind {
			t.Fatalf("row %d token %s kind %d want %d", tc.row, tc.token, got, tc.kind)
		}
	}
}

func TestComposeSyntaxCaretVisibleAtHorizontalEnd(t *testing.T) {
	text := "image: \"" + strings.Repeat("界1️⃣👩‍💻", 30) + "\"\r\n"
	m := NewModel(context.Background(), &fakeBackend{}, "fixture", "endpoint")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}, cursor: len([]rune(strings.TrimSuffix(text, "\r\n")))}
	c := newCanvas(76, 22)
	m.drawSource(c)
	found := false
	for x := 11; x < 71; x++ {
		cell := c.cells[5*c.w+x]
		if cell.text == "▏" {
			found = true
			if fmt.Sprint(c.styles[cell.style].GetBackground()) != fmt.Sprint(selectedStyle.GetBackground()) {
				t.Fatal("caret style lost to syntax")
			}
		}
	}
	if !found {
		t.Fatal("caret hidden at horizontally scrolled End")
	}
	if m.source.text != text {
		t.Fatal("raw Unicode/CRLF changed")
	}
}

func TestComposeSyntaxCacheUnicodeControlsAndIncompleteTyping(t *testing.T) {
	text := "services:\r\n\tweb: {image: \"界1️⃣👩‍💻é\"}\r\n# \x1b]52;c;hidden\a safe\x1b[31m\r\n"
	m := NewModel(context.Background(), &fakeBackend{}, "fixture", "endpoint")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}, preview: true}
	first := m.source.highlightedLines()
	for _, size := range [][2]int{{76, 22}, {144, 42}, {80, 24}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		c := newCanvas(size[0], size[1])
		m.drawSource(c)
		for _, row := range strings.Split(ansi.Strip(c.render()), "\n") {
			if ansi.StringWidth(row) != size[0] {
				t.Fatalf("misaligned Unicode source width %d", ansi.StringWidth(row))
			}
		}
		for _, cell := range c.cells {
			for _, r := range cell.text {
				if unicode.IsControl(r) {
					t.Fatal("control reached canvas")
				}
			}
		}
		cached := m.source.highlightedLines()
		if &first[0] != &cached[0] {
			t.Fatal("resize/focus re-lexed unchanged document")
		}
	}
	if m.source.text != text || m.source.dirty() {
		t.Fatal("sanitizing display modified raw text")
	}
	m.source.preview = false
	for _, fragment := range []string{"[", "\"unfinished", "\\", "\n# in quote", "\"", ":", "界"} {
		m.source.cursor = len([]rune(m.source.text))
		m.source.insert(fragment)
		c := newCanvas(m.width, m.height)
		m.drawSource(c)
		if m.source.yamlText != m.source.text {
			t.Fatal("edited syntax cache stale")
		}
	}
	if !m.source.dirty() {
		t.Fatal("typing dirty marker lost")
	}
}

func TestComposeSyntaxRenderingThenSavePreservesRawBytes(t *testing.T) {
	d, p := editorFixture(t)
	doc, err := d.OpenComposeFile(context.Background(), p, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := "services:\r\n  web:\r\n    image: \"example:界\" # comment\r\n    environment: {READY: true, COUNT: 2}\r\n"
	m := NewModel(context.Background(), &fakeBackend{}, "fixture", "endpoint")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.source = &composeEditor{text: text, doc: doc}
	m.drawSource(newCanvas(76, 22))
	saved, err := d.SaveComposeFile(context.Background(), *doc, m.source.text)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p.Files[0])
	if err != nil || string(raw) != text || saved.Text != text || strings.ContainsRune(string(raw), '\x1b') {
		t.Fatal("syntax colors leaked into saved document", err)
	}
}

func TestComposeSyntaxLeadingCombiningCaretAlignment(t *testing.T) {
	text := "́a: true"
	m := NewModel(context.Background(), &fakeBackend{}, "fixture", "endpoint")
	m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
	m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text}, cursor: 1}
	c := newCanvas(76, 22)
	m.drawSource(c)
	if c.cells[5*c.w+11].text != "◌́" || c.cells[5*c.w+12].text != "▏" {
		t.Fatal("caret did not follow orphan combining grapheme")
	}
}

func BenchmarkComposeSyntaxCached(b *testing.B) {
	line := "  web: {image: \"example:test\", enabled: true} # note\n"
	e := &composeEditor{text: strings.Repeat(line, docker.ComposeFileLimit/len(line))}
	e.highlightedLines()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		e.highlightedLines()
	}
}

func TestComposeSyntaxBoundedLargeDocumentCache(t *testing.T) {
	line := "  web: {image: \"example:test\", enabled: true} # note\n"
	e := &composeEditor{text: strings.Repeat(line, docker.ComposeFileLimit/len(line))}
	first := e.highlightedLines()
	if len(first) != strings.Count(e.text, "\n")+1 {
		t.Fatal("large file line count")
	}
	for range 20 {
		cached := e.highlightedLines()
		if &first[0] != &cached[0] {
			t.Fatal("unchanged large file re-lexed")
		}
	}
	e.text += "#"
	next := e.highlightedLines()
	if &first[0] == &next[0] || next[len(next)-1].kinds[0] != yamlComment {
		t.Fatal("large file edit did not invalidate cache")
	}
}

func TestComposeSyntaxHighlightPreviewAndEdit(t *testing.T) {
	text := "services:\n  web:\n    image: \"example:test\" # note\n"
	for _, preview := range []bool{true, false} {
		m := NewModel(context.Background(), &fakeBackend{}, "fixture", "endpoint")
		m.Update(tea.WindowSizeMsg{Width: 76, Height: 22})
		m.source = &composeEditor{text: text, doc: &docker.ComposeDocument{Text: text, Path: "compose.yaml"}, preview: preview, cursor: len([]rune(text))}
		c := newCanvas(76, 22)
		m.drawSource(c)
		plain := fmt.Sprint(slate.GetForeground())
		if sourceColor(c, 11, 5) == plain {
			t.Fatalf("preview=%v: key has no syntax color", preview)
		}
		if sourceColor(c, 22, 7) == plain || sourceColor(c, 22, 7) == sourceColor(c, 15, 7) {
			t.Fatalf("preview=%v: string not colored independently", preview)
		}
		if m.source.text != text || m.source.doc.Text != text || m.source.dirty() || strings.ContainsRune(m.source.text, '\x1b') {
			t.Fatal("highlight changed raw source")
		}
	}
}
