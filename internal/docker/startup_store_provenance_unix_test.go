//go:build unix

package docker

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLastStoreDescriptorReadNeverFollowsSymlinkOrWaitsForFIFO(t *testing.T) {
	dir := privateLastFixtureDir(t)
	name := filepath.Join(dir, "last-connection.json")
	good := filepath.Join(dir, "good")
	outside := filepath.Join(privateLastFixtureDir(t), "outside")
	fifo := filepath.Join(dir, "fifo")
	if err := os.WriteFile(good, []byte(`{"version":1,"name":"lab","identity":"id"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte(`{"version":1,"name":"outside","identity":"outside-id"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	s := &LastStore{Path: name}
	for _, kind := range []string{"symlink", "fifo"} {
		if kind == "symlink" {
			if err := os.Symlink(outside, name); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.Link(fifo, name); err != nil {
				t.Fatal(err)
			}
		}
		done := make(chan bool, 1)
		go func() { _, ok := s.Read(); done <- ok }()
		select {
		case ok := <-done:
			if ok {
				t.Fatal("unsafe entry accepted", kind)
			}
		case <-time.After(time.Second):
			t.Fatal("state read blocked", kind)
		}
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	// Race final-entry replacements. Validation must apply to the opened fd,
	// not to the regular inode a preceding Lstat happened to observe.
	stop := make(chan struct{})
	swapped := make(chan struct{})
	go func() {
		defer close(swapped)
		for {
			select {
			case <-stop:
				return
			default:
			}
			os.Remove(name)
			os.Link(good, name)
			os.Remove(name)
			os.Link(fifo, name)
			os.Remove(name)
			os.Symlink(outside, name)
		}
	}()
	done := make(chan string, 1)
	go func() {
		for i := 0; i < 1000; i++ {
			if got, ok := s.Read(); ok && got.Name != "lab" {
				done <- got.Name
				return
			}
		}
		done <- ""
	}()
	select {
	case bad := <-done:
		close(stop)
		<-swapped
		if bad != "" {
			t.Fatal("followed substituted symlink", bad)
		}
	case <-time.After(3 * time.Second):
		close(stop)
		<-swapped
		// Release a legacy blocking reader when validating this regression
		// against the old pathname implementation; never leak it into cleanup.
		if fd, err := syscall.Open(fifo, syscall.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			syscall.Close(fd)
		}
		select {
		case <-done:
		case <-time.After(time.Second):
		}
		t.Fatal("descriptor read blocked during FIFO replacement")
	}
}
