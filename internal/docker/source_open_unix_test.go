//go:build unix

package docker

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestSourceFingerprintRejectsRacedFIFOWithoutWaitingForWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(path, []byte("owned regular fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	swapped := make(chan struct{})
	ctx := &swapSourceContext{Context: context.Background(), swap: func() {
		if err := os.Rename(path, path+".original"); err != nil {
			panic(err)
		}
		if err := syscall.Mkfifo(path, 0600); err != nil {
			panic(err)
		}
		close(swapped)
	}}
	done := make(chan error, 1)
	go func() { _, err := sourceDigest(ctx, path); done <- err }()
	<-swapped
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("raced FIFO accepted")
		}
	case <-time.After(time.Second):
		// Release the old blocking implementation so the regression never leaks a
		// blocked test goroutine or relies on terminating the test process.
		writer, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Fatal(err)
		}
		writer.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("fingerprint did not recover after FIFO release")
		}
		t.Fatal("fingerprint blocked awaiting a FIFO writer before its type/identity checks")
	}
}
