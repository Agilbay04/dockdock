package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSDKRegistryEnvRejectsWholeInvalidDocument(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("PATH", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"auths":{"example.test":{"auth":"dXNlcjpmaWxl"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{
		`{"auths":{"example.test":{"auth":"dXNlcjplbnY="},"other.test":{"auth":"invalid!"}}}`,
		`{"auths":{"example.test":{"auth":"dXNlcjplbnY="}}} {}`,
		`{"auths":{"example.test":{"auth":"dXNlcjplbnY="},"other.test":null}}`,
		`{"auths":{"example.test":{"auth":"dXNlcjplbnY="},"other.test":{"auth":""}}}`,
	} {
		t.Setenv("DOCKER_AUTH_CONFIG", env)
		a, err := resolveSDKRegistryAuth(context.Background(), "example.test")
		if err != nil || a.Password != "file" {
			t.Fatalf("invalid environment should fall back: %v", err)
		}
	}
}

func TestSDKRegistryInvalidFileCannotBeBypassedByEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("DOCKER_AUTH_CONFIG", `{"auths":{"example.test":{"auth":"dXNlcjplbnY="}}}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{invalid`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSDKRegistryAuth(context.Background(), "example.test"); err == nil {
		t.Fatal("invalid file must not be bypassed")
	}
}

func TestSDKRegistryHubAlternateKeyAndUnrelatedMalformed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"auths":{"index.docker.io":{"auth":"dXNlcjpzeW50aGV0aWM="},"other.test":{"auth":"invalid!"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := resolveSDKRegistryAuth(context.Background(), "docker.io")
	if err != nil || a.Username != "user" || a.Password != "synthetic" {
		t.Fatalf("Hub auth failed: %v", err)
	}
}

func TestSDKRegistryEmptyFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "config.json"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	_, err := resolveSDKRegistryAuth(context.Background(), "example.test")
	if err != nil {
		t.Fatalf("empty config: %v", err)
	}
}

func TestSDKRegistryLegacyURLIgnoresUserinfo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"auths":{"https://ignored@example.test/v1/":{"auth":"dXNlcjpzeW50aGV0aWM="}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := resolveSDKRegistryAuth(context.Background(), "example.test")
	if err != nil || a.Password != "synthetic" {
		t.Fatal("legacy URL did not resolve")
	}
}

func TestSDKRegistryLegacyURLIPv6Hostname(t *testing.T) {
	if got := sdkAuthHostname("https://[::1]/v1/"); got != "::1" {
		t.Fatalf("legacy IPv6 hostname mismatch: %q", got)
	}
}

func TestSDKRegistryAuthFileDockerHub(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"auths":{"https://index.docker.io/v1/":{"auth":"dXNlcjpzeW50aGV0aWM="}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := resolveSDKRegistryAuth(context.Background(), "docker.io")
	if err != nil || got.Username != "user" || got.Password != "synthetic" {
		t.Fatalf("unexpected credentials or error: %v", err)
	}
}

func TestSDKRegistryHelperOutputLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir, bin := t.TempDir(), t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"credsStore":"fixture"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, redirect := range []string{"", " >&2"} {
		script := "#!/bin/sh\ni=0\nwhile [ $i -lt 3000 ]; do printf '%s' 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789'" + redirect + "; i=$((i+1)); done\n"
		if err := os.WriteFile(filepath.Join(bin, "docker-credential-fixture"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		_, err := resolveSDKRegistryAuth(context.Background(), "example.test")
		if !errors.Is(err, ErrOutputLimit) {
			t.Fatalf("expected output limit: %v", err)
		}
	}
}

func TestSDKRegistryHelperRejectsIncompleteOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir, bin := t.TempDir(), t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"credsStore":"fixture"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "docker-credential-fixture"), []byte("#!/bin/sh\nprintf '%s' '{\"Username\":\"synthetic-secret\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := resolveSDKRegistryAuth(context.Background(), "example.test")
	if err == nil || strings.Contains(err.Error(), "synthetic-secret") {
		t.Fatalf("incomplete output accepted or leaked: %v", err)
	}
}

func TestSDKRegistryHelperCancellationAndRedaction(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	bin := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"credsStore":"fixture"}`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(bin, "docker-credential-fixture")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho synthetic-secret >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := resolveSDKRegistryAuth(context.Background(), "example.test")
	if err == nil || strings.Contains(err.Error(), "synthetic-secret") {
		t.Fatalf("unsafe error %v", err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec /bin/sleep 5\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = resolveSDKRegistryAuth(ctx, "example.test")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected cancellation got %v", err)
	}
}

func TestSDKRegistryHelperDoesNotReuseFileSecrets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir, bin := t.TempDir(), t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"auths":{"example.test":{"identitytoken":"synthetic-file-token","registrytoken":"synthetic-registry-token"}},"credsStore":"fixture"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "docker-credential-fixture"), []byte("#!/bin/sh\nprintf '%s' '{\"Username\":\"user\",\"Secret\":\"helper\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	a, err := resolveSDKRegistryAuth(context.Background(), "example.test")
	if err != nil || a.Password != "helper" || a.IdentityToken != "" || a.RegistryToken != "" {
		t.Fatal("helper auth retained file secrets or failed")
	}
}

func TestSDKRegistryHelperSpecificPrecedence(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	bin := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("DOCKER_AUTH_CONFIG", "")
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"credsStore":"missing","credHelpers":{"https://index.docker.io/v1/":"fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nread registry\n[ \"$registry\" = 'https://index.docker.io/v1/' ] || exit 2\nprintf '%s' '{\"Username\":\"<token>\",\"Secret\":\"synthetic\"}'\n"
	if err := os.WriteFile(filepath.Join(bin, "docker-credential-fixture"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	a, err := resolveSDKRegistryAuth(context.Background(), "docker.io")
	if err != nil || a.IdentityToken != "synthetic" || a.ServerAddress != "https://index.docker.io/v1/" {
		t.Fatalf("helper failed: %v", err)
	}
}

func TestSDKRegistryEnvOverridesHelper(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("DOCKER_AUTH_CONFIG", `{"auths":{"example.test":{"auth":"dXNlcjplbnY="}}}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"credsStore":"missing"}`), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := resolveSDKRegistryAuth(context.Background(), "example.test")
	if err != nil || a.Username != "user" || a.Password != "env" {
		t.Fatalf("env not selected: %v", err)
	}
}
