package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"

	"dockdock/internal/safetext"
)

// LastConnection is the minimal persisted memory of the last successfully
// connected SSH server: context name + definition identity fingerprint only.
// No host, address, credential or SSH material is ever persisted.
type LastConnection struct {
	Name     string `json:"name"`
	Identity string `json:"identity"`
}

type lastDocument struct {
	Version  int    `json:"version"`
	Name     string `json:"name"`
	Identity string `json:"identity"`
}

// LastStore is a private, bounded, strictly-schema'd state file beside the
// Compose registry state. Unknown or corrupt content is never trusted: readers
// report "no state" instead of prompting or failing loudly.
type LastStore struct {
	Path string
	mu   sync.Mutex
}

const lastConnectionLimit = 4096

// LastStorePath sits beside RegistryPath with the same config-dir semantics.
func LastStorePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "dockdock", "last-connection.json"), nil
}

func validLastConnection(c LastConnection) bool {
	return c.Name != "" && c.Name != "default" && existingConnectionName.MatchString(c.Name) &&
		c.Identity != "" && len(c.Identity) <= 256 && safetext.OneLine(c.Identity) == c.Identity
}

// Read returns the remembered connection only for intact, schema-exact,
// private state; everything else reads as "no state" without error.
func (s *LastStore) Read() (LastConnection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// privateLastInfo checks ownership from the descriptor's native stat. Platforms
// without a Unix uid/private-mode contract (including native Windows) fail closed.
func privateLastInfo(info os.FileInfo) bool {
	return info != nil && info.Mode().Perm()&0077 == 0 && ownedUnixInfo(info)
}

func ownedUnixInfo(info os.FileInfo) bool {
	if info == nil || os.Getuid() < 0 {
		return false
	}
	v := reflect.ValueOf(info.Sys())
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return false
	}
	uid := v.Elem().FieldByName("Uid")
	return uid.IsValid() && uid.CanUint() && uid.Uint() == uint64(os.Getuid())
}

func (s *LastStore) root(create bool) (*os.Root, error) {
	dir := filepath.Dir(s.Path)
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || !privateLastInfo(info) {
		return nil, fmt.Errorf("state directory must be private and owned")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) || !privateLastInfo(opened) {
		root.Close()
		return nil, fmt.Errorf("state directory changed")
	}
	return root, nil
}

func (s *LastStore) read() (LastConnection, bool) {
	root, err := s.root(false)
	if err != nil {
		return LastConnection{}, false
	}
	defer root.Close()
	return readLastAt(root, filepath.Base(s.Path))
}
func readLastAt(root *os.Root, name string) (LastConnection, bool) {
	// Bind every validation and bounded read to one no-follow, nonblocking fd.
	f, err := openFingerprintFile(root, name)
	if err != nil {
		return LastConnection{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !privateLastInfo(info) || info.Size() <= 0 || info.Size() > lastConnectionLimit {
		return LastConnection{}, false
	}
	b, err := io.ReadAll(io.LimitReader(f, lastConnectionLimit+1))
	if err != nil || len(b) > lastConnectionLimit || int64(len(b)) != info.Size() {
		return LastConnection{}, false
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(info, after) || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) || !privateLastInfo(after) {
		return LastConnection{}, false
	}
	var doc lastDocument
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF {
		return LastConnection{}, false
	}
	c := LastConnection{Name: doc.Name, Identity: doc.Identity}
	if doc.Version != 1 || !validLastConnection(c) {
		return LastConnection{}, false
	}
	return c, true
}

// Write publishes the memory atomically (temp file + rename + directory sync)
// and reads it back before reporting success. Callers must invoke it only
// after a successful Connect.
func (s *LastStore) Write(ctx context.Context, c LastConnection) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validLastConnection(c) {
		return fmt.Errorf("invalid last-connection metadata")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.root(true)
	if err != nil {
		return err
	}
	defer root.Close()
	temp := ".last-connection-" + rand.Text()
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err = enc.Encode(lastDocument{Version: 1, Name: c.Name, Identity: c.Identity}); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	name := filepath.Base(s.Path)
	if err = root.Rename(temp, name); err != nil {
		return err
	}
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	err = d.Sync()
	d.Close()
	if err != nil {
		return err
	}
	if got, ok := readLastAt(root, name); !ok || got != c {
		return fmt.Errorf("last-connection readback mismatch")
	}
	// A moved/replaced parent must not be reported as a published path.
	if got, ok := s.read(); !ok || got != c {
		return fmt.Errorf("last-connection path changed")
	}
	return nil
}

// Clear honors cancellation and removes only the entry in a verified root.
func (s *LastStore) Clear(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.root(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if err = ctx.Err(); err != nil {
		return err
	}
	name := filepath.Base(s.Path)
	if err = root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err = root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("last-connection clear readback mismatch")
	}
	return nil
}

// lastStore resolves the state file beside the configured registry state, or
// beside the default registry path when no registry is configured.
func (d Docker) lastStore() (*LastStore, error) {
	if d.Store != nil {
		return &LastStore{Path: filepath.Join(filepath.Dir(d.Store.Path), "last-connection.json")}, nil
	}
	path, err := RegistryPath()
	if err != nil {
		return nil, err
	}
	return &LastStore{Path: filepath.Join(filepath.Dir(path), "last-connection.json")}, nil
}

// LastConnection reports the remembered server, if the state is intact.
func (d Docker) LastConnection() (LastConnection, bool) {
	store, err := d.lastStore()
	if err != nil {
		return LastConnection{}, false
	}
	return store.Read()
}

// RememberConnection persists the minimal memory of a successful SSH Connect
// and clears it when the session is Local again (switching back to Local means
// no startup prompt next time). Never call this for Test or failed Connect.
func (d Docker) RememberConnection(ctx context.Context, c Connection) error {
	store, err := d.lastStore()
	if err != nil {
		return err
	}
	if c.Kind != "SSH" || c.Name == "" || c.Identity == "" {
		return store.Clear(ctx)
	}
	return store.Write(ctx, LastConnection{Name: c.Name, Identity: c.Identity})
}

// ForgetLastConnection silently drops stale remembered state.
func (d Docker) ForgetLastConnection(ctx context.Context) error {
	store, err := d.lastStore()
	if err != nil {
		return err
	}
	return store.Clear(ctx)
}
