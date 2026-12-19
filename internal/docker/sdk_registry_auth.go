package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/moby/moby/api/types/registry"
)

var errSDKRegistryAuth = errors.New("registry credential resolution failed")

const sdkRegistryConfigLimit = 2 * 1024 * 1024
const sdkRegistryHelperLimit = 128 * 1024
const sdkRegistryHelperTimeout = 10 * time.Second

type sdkRegistryConfig struct {
	Auths   map[string]registry.AuthConfig `json:"auths"`
	Store   string                         `json:"credsStore"`
	Helpers map[string]string              `json:"credHelpers"`
}

// resolveSDKRegistryAuth resolves Docker CLI configuration without exposing
// credentials or helper diagnostics in errors. The caller supplies a normalized
// image registry domain and controls cancellation.
func resolveSDKRegistryAuth(ctx context.Context, host string) (registry.AuthConfig, error) {
	var empty registry.AuthConfig
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	key := host
	isHub := key == "docker.io" || key == "index.docker.io" || key == "registry-1.docker.io"
	if isHub {
		key = "https://index.docker.io/v1/"
	}
	dir := os.Getenv("DOCKER_CONFIG")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return empty, errSDKRegistryAuth
		}
		dir = filepath.Join(home, ".docker")
	}
	var cfg sdkRegistryConfig
	f, err := os.Open(filepath.Join(dir, "config.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return empty, errSDKRegistryAuth
	}
	if err == nil {
		b, readErr := io.ReadAll(io.LimitReader(f, sdkRegistryConfigLimit+1))
		closeErr := f.Close()
		if readErr != nil || closeErr != nil || len(b) > sdkRegistryConfigLimit || (len(b) != 0 && json.Unmarshal(b, &cfg) != nil) {
			return empty, errSDKRegistryAuth
		}
	}
	if env := os.Getenv("DOCKER_AUTH_CONFIG"); env != "" && len(env) <= sdkRegistryConfigLimit {
		var data struct {
			Auths map[string]*struct {
				Auth string `json:"auth"`
			} `json:"auths"`
		}
		dec := json.NewDecoder(strings.NewReader(env))
		dec.DisallowUnknownFields()
		valid := dec.Decode(&data) == nil
		var trailing any
		valid = valid && dec.Decode(&trailing) == io.EOF
		for _, entry := range data.Auths {
			if entry == nil {
				valid = false
				continue
			}
			if entry.Auth == "" {
				valid = false
				continue
			}
			decoded, err := base64.StdEncoding.DecodeString(entry.Auth)
			u, _, ok := strings.Cut(string(decoded), ":")
			if err != nil || !ok || u == "" {
				valid = false
			}
		}
		if valid {
			if entry, ok := data.Auths[key]; ok && entry.Auth != "" {
				decoded, err := base64.StdEncoding.DecodeString(entry.Auth)
				if err == nil {
					u, p, ok := strings.Cut(string(decoded), ":")
					if ok && u != "" {
						return registry.AuthConfig{Username: u, Password: strings.Trim(p, "\x00"), ServerAddress: key}, nil
					}
				}
			}
		}
	}
	auth, matchedKey, found := sdkLookupRegistryAuth(cfg.Auths, host, key, isHub)
	if found {
		if auth.Auth != "" {
			decoded, err := base64.StdEncoding.DecodeString(auth.Auth)
			if err != nil {
				return empty, errSDKRegistryAuth
			}
			u, p, ok := strings.Cut(string(decoded), ":")
			if !ok || u == "" {
				return empty, errSDKRegistryAuth
			}
			auth.Username = u
			auth.Password = strings.Trim(p, "\x00")
		}
		auth.Auth = ""
		if auth.ServerAddress == "" {
			auth.ServerAddress = matchedKey
		}
	}
	store := cfg.Store
	if h, ok := cfg.Helpers[key]; ok {
		store = h
	}
	if len(cfg.Auths) == 0 && cfg.Store == "" && len(cfg.Helpers) == 0 {
		store = sdkDefaultCredentialStore()
	}
	if store == "" {
		return auth, nil
	}
	// Docker resolves names from PATH; reject separators rather than allowing a
	// config-controlled path to execute an unrelated arbitrary binary.
	if strings.ContainsAny(store, `/\`) || store == "." || store == ".." {
		return empty, errSDKRegistryAuth
	}
	child, cancel := context.WithTimeout(ctx, sdkRegistryHelperTimeout)
	defer cancel()
	cmd := exec.CommandContext(child, "docker-credential-"+store, "get")
	cmd.Stdin = strings.NewReader(key)
	configureCapturedProcess(cmd)
	cmd.WaitDelay = 200 * time.Millisecond
	out := &boundedBuffer{limit: sdkRegistryHelperLimit}
	stderr := &boundedBuffer{limit: sdkRegistryHelperLimit}
	cmd.Stdout = out
	cmd.Stderr = stderr
	err = cmd.Run()
	if child.Err() != nil {
		return empty, child.Err()
	}
	if out.exceeded || stderr.exceeded {
		return empty, ErrOutputLimit
	}
	if err != nil {
		if strings.Contains(out.String(), "credentials not found in native keychain") {
			return registry.AuthConfig{}, nil
		}
		return empty, errSDKRegistryAuth
	}
	var result struct {
		Username *string
		Secret   *string
	}
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Username == nil || result.Secret == nil {
		return empty, errSDKRegistryAuth
	}
	// Do not combine helper credentials with secrets from the file store.
	auth = registry.AuthConfig{ServerAddress: key}
	if *result.Username == "<token>" {
		auth.IdentityToken = *result.Secret
	} else {
		auth.Username = *result.Username
		auth.Password = *result.Secret
	}
	return auth, nil
}

func sdkLookupRegistryAuth(auths map[string]registry.AuthConfig, host, key string, isHub bool) (registry.AuthConfig, string, bool) {
	if v, ok := auths[key]; ok {
		return v, key, true
	}
	if isHub {
		for _, candidate := range []string{"index.docker.io", "docker.io", "registry-1.docker.io"} {
			if v, ok := auths[candidate]; ok {
				return v, candidate, true
			}
		}
		for k, v := range auths {
			switch sdkAuthHostname(k) {
			case "index.docker.io", "docker.io", "registry-1.docker.io":
				return v, k, true
			}
		}
		return registry.AuthConfig{}, "", false
	}
	if v, ok := auths[host]; ok {
		return v, host, true
	}
	for k, v := range auths {
		if sdkAuthHostname(k) == key {
			return v, k, true
		}
	}
	return registry.AuthConfig{}, "", false
}

func sdkAuthHostname(s string) string {
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			if u.Port() != "" {
				return net.JoinHostPort(u.Hostname(), u.Port())
			}
			return u.Hostname()
		}
	}
	h, _, _ := strings.Cut(s, "/")
	return h
}
func sdkDefaultCredentialStore() string {
	name := ""
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("pass"); err == nil {
			name = "pass"
		} else {
			name = "secretservice"
		}
	case "darwin":
		name = "osxkeychain"
	case "windows":
		name = "wincred"
	}
	if name != "" {
		if _, err := exec.LookPath("docker-credential-" + name); err == nil {
			return name
		}
	}
	return ""
}
