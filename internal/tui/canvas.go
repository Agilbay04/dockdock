package tui

import (
	"strings"

	"dockdock/internal/safetext"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Store plain grapheme cells while composing the frame. Repeatedly cutting and
// joining already-styled ANSI rows amplifies escape sequences and allocations.
// Each final style run is rendered once, after all overlays have been applied.
type canvasCell struct {
	text         string
	style        int
	continuation bool
}

func newCanvas(w, h int) *canvas {
	w, h = max(1, w), max(1, h)
	return &canvas{w: w, h: h, cells: make([]canvasCell, w*h), styles: []lipgloss.Style{slate}}
}

func (c *canvas) put(x, y, w int, text string, style lipgloss.Style) {
	if y < 0 || y >= c.h || x < 0 || x >= c.w || w <= 0 {
		return
	}
	w = min(w, c.w-x)
	row := c.cells[y*c.w : (y+1)*c.w]
	// An overlay may intersect one half of an existing two-cell grapheme.
	// Clear the other half too, so no orphan wide glyph shifts later columns.
	if row[x].continuation && x > 0 {
		row[x-1] = canvasCell{style: row[x-1].style}
	}
	end := x + w
	if end < c.w && row[end].continuation {
		row[end] = canvasCell{style: row[end].style}
	}
	id := len(c.styles)
	c.styles = append(c.styles, style)
	for i := x; i < end; i++ {
		row[i] = canvasCell{style: id}
	}
	text = ansi.Truncate(safetext.OneLine(text), w, "…")
	pos := x
	// Segment complete graphemes before measuring: ASCII bases can form keycaps.
	clusters := graphemes.FromString(text)
	for clusters.Next() && pos < end {
		cluster := clusters.Value()
		width := ansi.StringWidth(cluster)
		if width <= 0 {
			if pos > x {
				previous := pos - 1
				if row[previous].continuation {
					previous--
				}
				row[previous].text += cluster
				continue
			}
			cluster, width = "◌"+cluster, 1
		}
		if pos+width > end {
			break
		}
		row[pos] = canvasCell{text: cluster, style: id}
		for i := 1; i < width; i++ {
			row[pos+i] = canvasCell{style: id, continuation: true}
		}
		pos += width
	}
}

func (c *canvas) render() string {
	var output strings.Builder
	output.Grow(c.w*c.h + c.h*64)
	for y := 0; y < c.h; y++ {
		if y > 0 {
			output.WriteByte('\n')
		}
		row := c.cells[y*c.w : (y+1)*c.w]
		for x := 0; x < c.w; {
			id := row[x].style
			var run strings.Builder
			for x < c.w && row[x].style == id {
				if !row[x].continuation {
					if row[x].text == "" {
						run.WriteByte(' ')
					} else {
						run.WriteString(row[x].text)
					}
				}
				x++
			}
			output.WriteString(c.styles[id].Render(run.String()))
		}
	}
	return output.String()
}
