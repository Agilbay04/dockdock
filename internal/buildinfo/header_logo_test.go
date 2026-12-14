package buildinfo

import (
	"strings"
	"testing"
)

func TestHeaderLogoIsCompactASCIIWhale(t *testing.T) {
	rows := strings.Split(HeaderLogo, "\n")
	if len(rows) != HeaderLogoHeight || HeaderLogoHeight != 3 || HeaderLogoWidth != 13 {
		t.Fatalf("header dimensions %dx%d: %q", HeaderLogoWidth, HeaderLogoHeight, HeaderLogo)
	}
	for _, row := range rows {
		if len(row) != HeaderLogoWidth {
			t.Fatalf("unstable width: %q", row)
		}
		for _, c := range row {
			if c < 32 || c > 126 {
				t.Fatalf("not plain ASCII: %q", c)
			}
		}
	}
	if !strings.HasPrefix(rows[0], `\__/`) || !strings.Contains(rows[1], "o") || !strings.Contains(rows[2], `\_______/`) {
		t.Fatalf("lost tail/body/head details: %q", HeaderLogo)
	}
	if !strings.HasPrefix(Logo, "##                    ##") || !strings.HasSuffix(Logo, "################            ") {
		t.Fatal("canonical full-size whale changed")
	}
}
