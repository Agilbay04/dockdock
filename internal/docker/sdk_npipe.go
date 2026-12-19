package docker

import (
	"fmt"
	"net/url"
	"strings"
)

// sdkNamedPipePath accepts only an unambiguous, local named-pipe endpoint.
func sdkNamedPipePath(u *url.URL) (string, error) {
	const prefix = "//./pipe/"
	if u.Host != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || !strings.HasPrefix(u.Path, prefix) {
		return "", fmt.Errorf("unsupported SDK named pipe")
	}
	name := strings.TrimPrefix(u.Path, prefix)
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("unsupported SDK named pipe")
	}
	for _, c := range name {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.') {
			return "", fmt.Errorf("unsupported SDK named pipe")
		}
	}
	return `\\.\pipe\` + name, nil
}
