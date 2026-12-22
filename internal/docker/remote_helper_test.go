package docker

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Execute the exact safely quoted SSH remote command through a local POSIX
// shell. Tests opt into a fixture Docker executable, never the real CLI.
type filesystemRemote struct {
	calls   int
	argv    [][]string
	execute bool
	env     []string
}

func (r *filesystemRemote) Run(ctx context.Context, args ...string) ([]byte, error) {
	r.calls++
	r.argv = append(r.argv, append([]string{}, args...))
	if r.execute {
		return (Process{Path: "/bin/sh", Env: r.env, Limit: remoteWireLimit}).Run(ctx, "-c", args[len(args)-1])
	}
	if strings.HasSuffix(args[len(args)-1], "'ps' '--all' '--format' 'json'") {
		return []byte("[]"), nil
	}
	return []byte("fixture output"), nil
}
func (r *filesystemRemote) RunInput(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	r.calls++
	return (Process{Path: "/bin/sh", Env: r.env, Limit: remoteWireLimit}).RunInput(ctx, input, "-c", args[len(args)-1])
}

// Exercise the actual file channel, not a simulated SFTP filesystem.
func TestRemoteHelperRejectsSymlinkParent(t *testing.T) {
	s, _, _ := remoteSourceFixture(t)
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "compose.yml"), []byte("private fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	r := &filesystemRemote{}
	s.exec = r
	s.Directory = dir
	s.Files = []string{filepath.Join(dir, "link", "compose.yml")}
	s.sealCapture()
	if _, err := s.fetchFile(context.Background(), s.Files[0]); err == nil {
		t.Fatal("symlinked remote parent read accepted")
	}
}
func filesystemSource(t *testing.T) (*RemoteSource, *filesystemRemote, string) {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "compose.yml")
	if e := os.WriteFile(p, []byte("services: {}\n"), 0640); e != nil {
		t.Fatal(e)
	}
	s, _, _ := remoteSourceFixture(t)
	r := &filesystemRemote{}
	s.Directory = dir
	s.Files = []string{p}
	s.exec = r
	s.sealCapture()
	return s, r, p
}

func TestRemoteHelperSaveActualFilesystem(t *testing.T) {
	s, _, p := filesystemSource(t)
	ctx := context.Background()
	if _, e := s.fetchFile(ctx, p); e != nil {
		t.Fatal(e)
	}
	before, e := os.Stat(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Save(ctx, p, []byte("services: {}\n")); e != nil {
		t.Fatal(e)
	}
	after, _ := os.Stat(p)
	if !os.SameFile(before, after) {
		t.Fatal("no-op replaced inode")
	}
	// Fixed legacy suffixes, including symlinks, must never be touched.
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("sentinel"), 0600)
	for _, suffix := range []string{".dockdock-tmp", ".bak"} {
		if e = os.Symlink(victim, p+suffix); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.Save(ctx, p, []byte("services: {web: {}}\n")); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "services: {web: {}}\n" {
		t.Fatal("wrong saved bytes")
	}
	info, _ := os.Stat(p)
	if info.Mode().Perm() != 0640 {
		t.Fatal("permissions lost", info.Mode())
	}
	b, _ = os.ReadFile(victim)
	if string(b) != "sentinel" {
		t.Fatal("preexisting backup/stage symlink overwritten")
	}
	backups, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".dockdock-backup-*"))
	if len(backups) != 1 {
		t.Fatal("expected unique backup", backups)
	}
	b, _ = os.ReadFile(backups[0])
	if string(b) != "services: {}\n" {
		t.Fatal("backup wrong")
	}
}

// Faults wrap real Python syscalls around the exact embedded production helper.
// No fake transfer protocol or in-memory remote filesystem is involved.
type faultRemote struct {
	filesystemRemote
	prefix string
}

func (r *faultRemote) RunInput(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	r.calls++
	return (Process{Path: "/bin/sh", Limit: remoteWireLimit, Timeout: 20 * time.Second}).RunInput(ctx, input, "-c", quoteRemote("python3", "-c", r.prefix+"\n"+remoteHelper))
}

func TestRemoteHelperFilesystemGuards(t *testing.T) {
	for _, mode := range []string{"file-symlink", "directory-symlink", "oversize", "invalid-utf8", "external-edit", "mode-change", "inode-replacement", "directory-replacement", "special-permissions", "missing", "fifo"} {
		t.Run(mode, func(t *testing.T) {
			s, _, p := filesystemSource(t)
			ctx := context.Background()
			if _, e := s.fetchFile(ctx, p); e != nil {
				t.Fatal(e)
			}
			switch mode {
			case "file-symlink":
				os.Remove(p)
				victim := filepath.Join(t.TempDir(), "outside.yml")
				os.WriteFile(victim, []byte("services: {}\n"), 0600)
				os.Symlink(victim, p)
			case "directory-symlink":
				old := s.Directory + "-moved"
				os.Rename(s.Directory, old)
				os.Symlink(old, s.Directory)
				t.Cleanup(func() { os.RemoveAll(old) })
			case "oversize":
				os.WriteFile(p, []byte(strings.Repeat("x", remoteSourceLimit+1)), 0640)
			case "invalid-utf8":
				os.WriteFile(p, []byte{255, 254}, 0640)
			case "external-edit":
				os.WriteFile(p, []byte("services: {outside: {}}\n"), 0640)
			case "mode-change":
				os.Chmod(p, 0600)
			case "inode-replacement":
				os.Rename(p, p+".old")
				os.WriteFile(p, []byte("services: {}\n"), 0640)
			case "directory-replacement":
				old := s.Directory + "-moved"
				os.Rename(s.Directory, old)
				t.Cleanup(func() { os.RemoveAll(old) })
				os.Mkdir(s.Directory, 0700)
				os.WriteFile(p, []byte("services: {}\n"), 0640)
			case "special-permissions":
				os.Chmod(p, os.ModeSetuid|0640)
			case "missing":
				os.Remove(p)
			case "fifo":
				os.Remove(p)
				prefix := fmt.Sprintf("import os; os.mkfifo(%q)", p)
				if _, e := (Process{Path: "python3"}).Run(ctx, "-c", prefix); e != nil {
					t.Fatal(e)
				}
			}
			started := time.Now()
			if e := s.Save(ctx, p, []byte("services: {web: {}}\n")); e == nil {
				t.Fatal("unsafe/conflicting save accepted")
			}
			if time.Since(started) > 3*time.Second {
				t.Fatal("nonregular source blocked")
			}
			entries, _ := filepath.Glob(filepath.Join(s.Directory, ".dockdock-*"))
			if len(entries) != 0 {
				t.Fatal("prepublication failure left stages", entries)
			}
			if mode == "oversize" || mode == "invalid-utf8" || mode == "file-symlink" || mode == "directory-symlink" || mode == "fifo" {
				if _, e := s.fetchFile(ctx, p); e == nil {
					t.Fatal("unsafe read accepted")
				}
			}
		})
	}
}

func TestRemoteHelperActualSyscallFailures(t *testing.T) {
	tests := map[string]string{
		"zero-write": `import os
_original_write=os.write
def broken_write(fd,data):
    _original_write(fd,data[:1])
    return 0
os.write=broken_write`,
		"fsync": `import os
def broken_sync(fd):
    raise OSError('private fixture error')
os.fsync=broken_sync`,
		"rename": `import os
def broken_replace(*args,**kwargs):
    raise OSError('private fixture error')
os.replace=broken_replace`,
		"short-write": `import os
_original_write=os.write
def short_write(fd,data):
    return _original_write(fd,data[:max(1,len(data)//2)])
os.write=short_write`,
		"backup-failure": `import os
_original_open=os.open
def broken_open(name,*args,**kwargs):
    if isinstance(name,str) and name.startswith('.dockdock-backup-'):
        raise PermissionError('private fixture error')
    return _original_open(name,*args,**kwargs)
os.open=broken_open`,
		"concurrent-readback": `import os
_original_replace=os.replace
def replace_then_external(src,dst,*args,**kwargs):
    _original_replace(src,dst,*args,**kwargs)
    fd=os.open('.external',os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o640,dir_fd=kwargs['dst_dir_fd'])
    os.write(fd,b'external writer')
    os.close(fd)
    _original_replace('.external',dst,src_dir_fd=kwargs['dst_dir_fd'],dst_dir_fd=kwargs['dst_dir_fd'])
os.replace=replace_then_external`,
	}
	for mode, prefix := range tests {
		t.Run(mode, func(t *testing.T) {
			s, _, p := filesystemSource(t)
			ctx := context.Background()
			if _, e := s.fetchFile(ctx, p); e != nil {
				t.Fatal(e)
			}
			s.exec = &faultRemote{prefix: prefix}
			e := s.Save(ctx, p, []byte("services: {web: {}}\n"))
			b, _ := os.ReadFile(p)
			if mode == "short-write" {
				if e != nil || string(b) != "services: {web: {}}\n" {
					t.Fatal("full-write loop failed", e)
				}
				return
			}
			if e == nil || strings.Contains(e.Error(), "private fixture") || strings.Contains(e.Error(), "restored") {
				t.Fatal("failure not honest/secret-safe", e)
			}
			if mode == "concurrent-readback" {
				if string(b) != "external writer" {
					t.Fatal("clobbered concurrent writer", string(b))
				}
			} else if string(b) != "services: {}\n" {
				t.Fatal("old bytes lost", string(b))
			}
			stages, _ := filepath.Glob(filepath.Join(s.Directory, ".dockdock-stage-*"))
			if len(stages) != 0 {
				t.Fatal("owned stage left", stages)
			}
			backups, _ := filepath.Glob(filepath.Join(s.Directory, ".dockdock-backup-*"))
			if mode == "rename" || mode == "concurrent-readback" {
				if len(backups) != 1 {
					t.Fatal("uncertain publication lost backup", backups)
				}
			} else if len(backups) != 0 {
				t.Fatal("prepublication backup left", backups)
			}
		})
	}
}

func TestRemoteHelperUniqueCollisionNeverClobbers(t *testing.T) {
	for _, prefix := range []string{".dockdock-stage-", ".dockdock-backup-"} {
		t.Run(prefix, func(t *testing.T) {
			s, _, p := filesystemSource(t)
			ctx := context.Background()
			if _, e := s.fetchFile(ctx, p); e != nil {
				t.Fatal(e)
			}
			victim := filepath.Join(t.TempDir(), "victim")
			os.WriteFile(victim, []byte("sentinel"), 0600)
			collision := filepath.Join(s.Directory, prefix+strings.Repeat("a", 32))
			os.Symlink(victim, collision)
			s.exec = &faultRemote{prefix: "import secrets\nsecrets.token_hex=lambda n: '" + strings.Repeat("a", 32) + "'"}
			if e := s.Save(ctx, p, []byte("services: {web: {}}\n")); e == nil {
				t.Fatal("collision accepted")
			}
			b, _ := os.ReadFile(victim)
			if string(b) != "sentinel" {
				t.Fatal("collision symlink followed")
			}
			info, e := os.Lstat(collision)
			if e != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatal("foreign collision removed")
			}
		})
	}
}

func TestRemoteHelperDirectorySwapAtReadbackIsUncertain(t *testing.T) {
	s, _, p := filesystemSource(t)
	ctx := context.Background()
	if _, e := s.fetchFile(ctx, p); e != nil {
		t.Fatal(e)
	}
	moved := s.Directory + "-moved"
	t.Cleanup(func() { os.RemoveAll(moved) })
	quoted, _ := json.Marshal(s.Directory)
	renamed, _ := json.Marshal(moved)
	s.exec = &faultRemote{prefix: fmt.Sprintf(`import os
_original_replace=os.replace
def swap_after_replace(src,dst,*args,**kwargs):
    _original_replace(src,dst,*args,**kwargs)
    os.rename(%s,%s)
    os.mkdir(%s)
os.replace=swap_after_replace`, quoted, renamed, quoted)}
	if e := s.Save(ctx, p, []byte("services: {web: {}}\n")); e == nil {
		t.Fatal("readback reported success for replaced project directory")
	}
	b, _ := os.ReadFile(filepath.Join(moved, "compose.yml"))
	if string(b) != "services: {web: {}}\n" {
		t.Fatal("uncertain publication overwritten")
	}
}
func TestRemoteHelperStageSwapCannotClaimForeignInode(t *testing.T) {
	s, _, p := filesystemSource(t)
	ctx := context.Background()
	if _, e := s.fetchFile(ctx, p); e != nil {
		t.Fatal(e)
	}
	marker := filepath.Join(t.TempDir(), "foreign-name")
	quoted, _ := json.Marshal(marker)
	s.exec = &faultRemote{prefix: fmt.Sprintf(`import os
_original_open=os.open
_original_sync=os.fsync
_original_replace=os.replace
_owned={}
def track_open(name,*args,**kwargs):
    fd=_original_open(name,*args,**kwargs)
    if isinstance(name,str) and name.startswith('.dockdock-stage-'):
        _owned[fd]=(name,kwargs['dir_fd'])
    return fd
def swap_sync(fd):
    _original_sync(fd)
    if fd in _owned:
        name,parent=_owned.pop(fd)
        foreign=_original_open('.foreign',os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o640,dir_fd=parent)
        os.write(foreign,b'services: {web: {}}\n')
        os.close(foreign)
        _original_replace('.foreign',name,src_dir_fd=parent,dst_dir_fd=parent)
        with open(%s,'w') as f:
            f.write(name)
os.open=track_open
os.fsync=swap_sync`, quoted)}
	if e := s.Save(ctx, p, []byte("services: {web: {}}\n")); e == nil {
		t.Fatal("foreign stage inode accepted")
	}
	b, _ := os.ReadFile(marker)
	foreign := filepath.Join(s.Directory, string(b))
	if _, e := os.Stat(foreign); e != nil {
		t.Fatal("foreign stage inode deleted", e)
	}
	b, _ = os.ReadFile(p)
	if string(b) != "services: {}\n" {
		t.Fatal("target changed")
	}
}

func TestRemoteHelperCancelAfterPublicationNeverClaimsRollback(t *testing.T) {
	s, _, p := filesystemSource(t)
	if _, e := s.fetchFile(context.Background(), p); e != nil {
		t.Fatal(e)
	}
	marker := filepath.Join(t.TempDir(), "published")
	quoted, _ := json.Marshal(marker)
	s.exec = &faultRemote{prefix: fmt.Sprintf(`import os,time
_original_replace=os.replace
def publish_then_wait(*args,**kwargs):
    _original_replace(*args,**kwargs)
    with open(%s,'w') as f:
        f.write('published')
    time.sleep(10)
os.replace=publish_then_wait`, quoted)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- s.Save(ctx, p, []byte("services: {web: {}}\n")) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, e := os.Stat(marker); e == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("publication fixture never reached")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case e := <-result:
		if e == nil || !errors.Is(e, context.Canceled) || !strings.Contains(e.Error(), "uncertain") || strings.Contains(e.Error(), "restored") {
			t.Fatal("dishonest cancellation", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop helper")
	}
	b, _ := os.ReadFile(p)
	if string(b) != "services: {web: {}}\n" {
		t.Fatal("canceled publication blindly rolled back")
	}
	backups, _ := filepath.Glob(filepath.Join(s.Directory, ".dockdock-backup-*"))
	if len(backups) != 1 {
		t.Fatal("uncertain save backup missing")
	}
}
func TestRemoteEditSaveUpActualProtocol(t *testing.T) {
	d, p, _, remote := remoteDockerFixture(t)
	ctx := context.Background()
	bin := t.TempDir()
	argvFile := filepath.Join(t.TempDir(), "argv")
	// No Docker daemon or real Docker executable: an owned executable captures
	// the actual server-shell argv after helper-backed Open and Save.
	if e := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nprintf 'fixture-compose-ok\\n'\nprintf '%s\\n' \"$@\" > \"$FIXTURE_ARGV\"\n"), 0700); e != nil {
		t.Fatal(e)
	}
	remote.execute = true
	remote.env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "FIXTURE_ARGV="+argvFile)
	doc, e := d.RemoteComposeOpen(ctx, p, 0)
	if e != nil {
		t.Fatal(e)
	}
	saved, e := d.RemoteComposeSave(ctx, *doc, "services: {web: {image: fixture}}\n")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(argvFile); !os.IsNotExist(e) {
		t.Fatal("Save implicitly ran Compose")
	}
	b, _ := os.ReadFile(p.Files[0])
	if string(b) != saved.Text {
		t.Fatal("Save not materialized")
	}
	again, e := d.RemoteComposeSave(ctx, *saved, "services: {web: {image: fixture2}}\n")
	if e != nil {
		t.Fatal("updated private version unusable", e)
	}
	if _, e = d.RemoteComposeSave(ctx, *doc, doc.Text); e == nil {
		t.Fatal("old editor overwrote saved version")
	}
	b, _ = os.ReadFile(p.Files[0])
	if string(b) != again.Text {
		t.Fatal("stale save changed source")
	}
	out, e := d.RemoteComposeVerb(ctx, p, "up")
	if e != nil || strings.TrimSpace(out) != "fixture-compose-ok" {
		t.Fatal("server Compose fixture failed", out, e)
	}
	b, e = os.ReadFile(argvFile)
	if e != nil {
		t.Fatal(e)
	}
	want := []string{"compose", "--project-directory", p.Directory, "-p", p.Name, "-f", p.Files[0], "-f", p.Files[1], "up", "--detach", "--no-build", "--pull", "missing", "--remove-orphans=false"}
	if string(b) != strings.Join(want, "\n")+"\n" {
		t.Fatalf("actual server argv %q", string(b))
	}
}
func TestRemoteComposePreservesOrphansWithInheritedEnvironment(t *testing.T) {
	for _, verb := range []string{"up", "down"} {
		t.Run(verb, func(t *testing.T) {
			d, p, _, remote := remoteDockerFixture(t)
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(p.Directory, ".env"), []byte("COMPOSE_REMOVE_ORPHANS=true\n"), 0600); err != nil {
				t.Fatal(err)
			}
			const shim = `#!/bin/sh
printf '%s\n' "$COMPOSE_REMOVE_ORPHANS"
while [ "$#" -gt 0 ]; do
  case "$1" in
    up|down) shift; printf '%s\n' "$@"; exit 0 ;;
  esac
  shift
done
exit 1
`
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(shim), 0700); err != nil {
				t.Fatal(err)
			}
			remote.execute = true
			remote.env = []string{"PATH=" + bin + ":/usr/bin:/bin", "COMPOSE_REMOVE_ORPHANS=true"}
			out, err := d.RemoteComposeVerb(context.Background(), p, verb)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(out), "\n")
			flags := flag.NewFlagSet(verb, flag.ContinueOnError)
			// Boolean flags must use --flag=false, not --flag false.
			remove := flags.Bool("remove-orphans", lines[0] != "false", "")
			volumes := flags.Bool("volumes", false, "")
			flags.Bool("detach", false, "")
			noBuild := flags.Bool("no-build", false, "")
			pull := flags.String("pull", "", "")
			flags.Int("timeout", 0, "")
			if err := flags.Parse(lines[1:]); err != nil || flags.NArg() != 0 || *remove || *volumes || lines[0] != "false" || !strings.Contains(out, "\n--remove-orphans=false\n") {
				t.Fatalf("unsafe effective environment/flags: %q (%v)", out, err)
			}
			if verb == "up" && (!*noBuild || *pull != "missing") {
				t.Fatalf("Up must not build and must pull only missing images: %q", out)
			}
		})
	}
}

func TestRemoteComposePsWhitelistsOutputAndBoundsFailures(t *testing.T) {
	const row = `{"Name":"app-web-1","Service":"web","State":"running","ExitCode":0,"Command":"fixture-secret","Labels":{"private":"fixture-secret"}}`
	for _, tc := range []struct {
		name, body               string
		fail, rejected, wantName bool
	}{
		{name: "array", body: "[" + row + "]", wantName: true},
		{name: "records", body: row + "\n" + row, wantName: true},
		{name: "malformed", body: `{fixture-secret}`, rejected: true},
		{name: "non-scalar-whitelisted-field", body: `[{"Name":{"fixture-secret":1}}]`},
		{name: "failed-command", body: row, fail: true, rejected: true},
		{name: "oversized", body: strings.Repeat(" ", remoteSourceLimit) + row, rejected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, p, _, remote := remoteDockerFixture(t)
			bin := t.TempDir()
			body := filepath.Join(bin, "body")
			if err := os.WriteFile(body, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			const shim = `#!/bin/sh
cat "$FIXTURE_BODY"
if [ -n "$FIXTURE_FAIL" ]; then
  printf 'fixture-secret\n' >&2
  exit 7
fi
`
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(shim), 0700); err != nil {
				t.Fatal(err)
			}
			remote.execute = true
			remote.env = []string{"PATH=" + bin + ":/usr/bin:/bin", "FIXTURE_BODY=" + body}
			if tc.fail {
				remote.env = append(remote.env, "FIXTURE_FAIL=1")
			}
			out, err := d.RemoteComposeVerb(context.Background(), p, "ps")
			if tc.rejected {
				if err == nil || out != "" || strings.Contains(err.Error(), "fixture-secret") {
					t.Fatalf("bad output not safely rejected: len %d, error %v", len(out), err)
				}
				return
			}
			want, localErr := composePSOutput([]byte(tc.body))
			if err != nil || localErr != nil || out != want || strings.Contains(out, "fixture-secret") || (tc.wantName && !strings.Contains(out, "app-web-1")) {
				t.Fatalf("output did not match local whitelist: %q (%v), want %q (%v)", out, err, want, localErr)
			}
		})
	}
}

func TestRemoteHelperReadRechecksMaterializedParents(t *testing.T) {
	s, _, p := filesystemSource(t)
	moved := s.Directory + "-moved"
	t.Cleanup(func() { os.RemoveAll(moved) })
	dir, _ := json.Marshal(s.Directory)
	to, _ := json.Marshal(moved)
	s.exec = &faultRemote{prefix: fmt.Sprintf(`import os
_original_read=os.read
_swapped=False
def read_then_swap(fd,n):
    global _swapped
    data=_original_read(fd,n)
    if data and not _swapped:
        _swapped=True
        os.rename(%s,%s)
        os.mkdir(%s)
    return data
os.read=read_then_swap`, dir, to, dir)}
	if _, e := s.fetchFile(context.Background(), p); e == nil {
		t.Fatal("detached source directory read accepted")
	}
}

func TestRemoteHelperReadbackRechecksPermissions(t *testing.T) {
	s, _, p := filesystemSource(t)
	ctx := context.Background()
	if _, e := s.fetchFile(ctx, p); e != nil {
		t.Fatal(e)
	}
	s.exec = &faultRemote{prefix: `import os
_original_replace=os.replace
def replace_then_chmod(src,dst,*args,**kwargs):
    _original_replace(src,dst,*args,**kwargs)
    os.chmod(dst,0o600,dir_fd=kwargs['dst_dir_fd'])
os.replace=replace_then_chmod`}
	if e := s.Save(ctx, p, []byte("services: {web: {}}\n")); e == nil {
		t.Fatal("readback accepted concurrent permission change")
	}
	info, _ := os.Stat(p)
	if info.Mode().Perm() != 0600 {
		t.Fatal("foreign permission change rolled back")
	}
}
func TestRemoteHelperGrowingReadIsBounded(t *testing.T) {
	s, _, p := filesystemSource(t)
	marker := filepath.Join(t.TempDir(), "read-count")
	path, _ := json.Marshal(p)
	count, _ := json.Marshal(marker)
	s.exec = &faultRemote{prefix: fmt.Sprintf(`import os
_original_read=os.read
_grew=False
_total=0
def bounded_probe(fd,n):
    global _grew,_total
    if not _grew:
        _grew=True
        append=os.open(%s,os.O_WRONLY|os.O_APPEND)
        os.write(append,b'x'*(4*1024*1024))
        os.close(append)
    data=_original_read(fd,n)
    _total+=len(data)
    with open(%s,'w') as record:
        record.write(str(_total))
    return data
os.read=bounded_probe`, path, count)}
	if _, e := s.fetchFile(context.Background(), p); e == nil {
		t.Fatal("growing oversized read accepted")
	}
	b, e := os.ReadFile(marker)
	if e != nil {
		t.Fatal(e)
	}
	var total int
	if _, e = fmt.Sscanf(string(b), "%d", &total); e != nil {
		t.Fatal(e)
	}
	if total > remoteSourceLimit+1 || total < remoteSourceLimit {
		t.Fatal("read not bounded at stream", total)
	}
}

func TestRemoteCapturedSourceRejectsFieldTampering(t *testing.T) {
	for _, mode := range []string{"name", "target", "directory", "ordered-files", "missing-capture"} {
		t.Run(mode, func(t *testing.T) {
			s, r, p := filesystemSource(t)
			before := r.calls
			switch mode {
			case "name":
				s.Name = "other"
			case "target":
				s.Target.Host = "changed.example.test"
			case "directory":
				s.Directory = filepath.Dir(s.Directory)
			case "ordered-files":
				s.Files = append(s.Files, p)
			case "missing-capture":
				s.capture = nil
			}
			if _, e := s.fetchFile(context.Background(), p); e == nil {
				t.Fatal("tampered capture read accepted")
			}
			if e := s.Save(context.Background(), p, []byte("services: {}\n")); e == nil {
				t.Fatal("tampered capture save accepted")
			}
			if _, e := s.ExecCompose(context.Background(), "up"); e == nil {
				t.Fatal("tampered capture exec accepted")
			}
			if r.calls != before {
				t.Fatal("tampered capture reached channel")
			}
		})
	}
}
func TestRemoteHelperMissingRuntimeFailsClosed(t *testing.T) {
	s, _, p := filesystemSource(t)
	s.exec = &filesystemRemote{env: []string{"PATH=/nonexistent-fixture-bin"}, execute: true}
	if _, e := s.fetchFile(context.Background(), p); e == nil || !strings.Contains(e.Error(), "Python 3") {
		t.Fatal("missing Python accepted or prerequisite omitted", e)
	}
	s.exec = &faultRemote{prefix: "import os\ndel os.O_NOFOLLOW"}
	if _, e := s.fetchFile(context.Background(), p); e == nil {
		t.Fatal("missing POSIX no-follow support accepted")
	}
	b, _ := os.ReadFile(p)
	if string(b) != "services: {}\n" {
		t.Fatal("missing runtime altered source")
	}
}
func TestRemoteFetchCannotHideRemovedCapturedFiles(t *testing.T) {
	s, r, _ := filesystemSource(t)
	s.Files = nil
	if _, e := s.Fetch(context.Background()); e == nil {
		t.Fatal("removed captured file list accepted as empty Fetch")
	}
	if r.calls != 0 {
		t.Fatal("invalid capture reached file channel")
	}
}

func TestRemoteSourceRejectsUncapturedPathsBeforeIO(t *testing.T) {
	s, r, p := filesystemSource(t)
	ctx := context.Background()
	for _, bad := range []string{"/etc/passwd", filepath.Join(s.Directory, "other.yml"), p + ".bak", p + ".dockdock-tmp"} {
		if _, e := s.fetchFile(ctx, bad); e == nil {
			t.Fatal("uncaptured read accepted", bad)
		}
		if e := s.Save(ctx, bad, []byte("services: {}\n")); e == nil {
			t.Fatal("uncaptured save accepted", bad)
		}
	}
	if r.calls != 0 {
		t.Fatal("uncaptured path reached channel")
	}
}
func TestRemoteHelperUsesIsolatedStandardLibrary(t *testing.T) {
	s, _, p := filesystemSource(t)
	dir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "unexpected-module")
	// A remote PYTHONPATH/cwd must not replace the fixed helper's stdlib.
	if e := os.WriteFile(filepath.Join(dir, "json.py"), []byte(fmt.Sprintf("open(%q,'w').write('unexpected')\nraise RuntimeError('fixture module')\n", marker)), 0600); e != nil {
		t.Fatal(e)
	}
	s.exec = &filesystemRemote{env: append(os.Environ(), "PYTHONPATH="+dir)}
	if _, e := s.fetchFile(context.Background(), p); e != nil {
		t.Fatal("helper imported ambient modules", e)
	}
	if _, e := os.Stat(marker); !os.IsNotExist(e) {
		t.Fatal("untrusted ambient module executed")
	}
}
