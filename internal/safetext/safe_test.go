package safetext

import (
	"strings"
	"testing"
)

func TestSafeTerminal(t *testing.T) {
	got := Safe("demo\x1b]52;c;secret\a-web\x1b[31m 红🙂\u202eevil\x00\u0085\nnext")
	if got != "demo-web 红🙂evil\nnext" {
		t.Fatalf("unsafe or damaged text: %q", got)
	}
	if strings.Contains(Safe(strings.Repeat("x", 100000)), "\x1b") {
		t.Fatal("escape")
	}
}
