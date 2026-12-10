package buildinfo

import (
	"image/png"
	"os"
	"strings"
	"testing"
)

func TestLogoMatchesSuppliedPixelGrid(t *testing.T) {
	rows := []string{
		"#          #              ",
		"#####  #####              ",
		" #++=##@@@#               ",
		"  #++====#                ",
		"   ######                 ",
		"     ##                   ",
		"     #####################",
		"     #+===@@@@@@@@@@@@@@=#",
		"     #++===@@@@@@@##@@===#",
		"     ##++===@@@@@@##=====#",
		"      #++====@@@====######",
		"      #+++========##....##",
		"      ##+++======#......# ",
		"       ##++++===#......## ",
		"        ########......##  ",
		"         ##..........##   ",
		"          ##........##    ",
		"            ########      ",
	}
	got := strings.Split(Logo, "\n")
	if len(got) != 18 {
		t.Fatalf("logo height=%d; opaque tail outline must be retained", len(got))
	}
	for y, row := range rows {
		if len(got[y]) != 52 {
			t.Fatalf("row %d width=%d", y, len(got[y]))
		}
		var expected strings.Builder
		for _, r := range row {
			expected.WriteRune(r)
			expected.WriteRune(r)
		}
		if got[y] != expected.String() {
			t.Fatalf("pixel row %d: %q want %q", y, got[y], expected.String())
		}
	}
	if Banner() != Logo+"\n\ndockdock v1.0.1\n" {
		t.Fatal("unstable about banner contract")
	}
}

func TestLogoTailIsConnectedToBody(t *testing.T) {
	rows := strings.Split(Logo, "\n")
	type point struct{ x, y int }
	seen := map[point]bool{}
	components := 0
	for y, row := range rows {
		for x := range row {
			start := point{x, y}
			if row[x] == ' ' || seen[start] {
				continue
			}
			components++
			queue := []point{start}
			seen[start] = true
			for len(queue) > 0 {
				p := queue[0]
				queue = queue[1:]
				for _, next := range []point{{p.x - 1, p.y}, {p.x + 1, p.y}, {p.x, p.y - 1}, {p.x, p.y + 1}} {
					if next.y < 0 || next.y >= len(rows) || next.x < 0 || next.x >= len(rows[next.y]) || rows[next.y][next.x] == ' ' || seen[next] {
						continue
					}
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
	}
	if components != 1 {
		t.Fatalf("whale tail/body split into %d pieces; opaque black is not transparency", components)
	}
}

func TestBrandingAssetsMatchLogoAndStripMetadata(t *testing.T) {
	for _, asset := range []struct {
		name          string
		width, height int
	}{{"logo-source.png", 2250, 2250}, {"logo.png", 1904, 1338}} {
		data, err := os.ReadFile("../../assets/branding/" + asset.name)
		if err != nil {
			t.Fatal(err)
		}
		for _, chunk := range []string{"tEXt", "iTXt", "zTXt", "eXIf", "tIME", "pHYs"} {
			if strings.Contains(string(data), chunk) {
				t.Fatalf("metadata %s in %s", chunk, asset.name)
			}
		}
		f, err := os.Open("../../assets/branding/" + asset.name)
		if err != nil {
			t.Fatal(err)
		}
		im, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if im.Bounds().Dx() != asset.width || im.Bounds().Dy() != asset.height {
			t.Fatalf("%s bounds=%v", asset.name, im.Bounds())
		}
		if asset.name != "logo-source.png" {
			continue
		}
		rows := strings.Split(Logo, "\n")
		if len(rows) != 18 {
			t.Fatal("opaque outline crop requires 18 rows")
		}
		for y := 0; y < 18; y++ {
			for x := 0; x < 26; x++ {
				r, g, b, a := im.At(205+int((float64(x)+0.5)*1840/26), 488+int((float64(y)+0.5)*1274/18)).RGBA()
				cell := byte(' ')
				switch {
				case a < 32768:
				case r < 10280 && g < 10280 && b < 10280:
					cell = '#'
				case r > 59110 && g > 59110 && b > 59110:
					cell = '@'
				case r == g && g == b:
					cell = '.'
				case g < 37265:
					cell = '+'
				default:
					cell = '='
				}
				if rows[y][x*2] != cell {
					t.Fatalf("image grid (%d,%d)=%c logo=%c", x, y, cell, rows[y][x*2])
				}
			}
		}
	}
}
