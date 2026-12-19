package docker

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"

	"dockdock/internal/safetext"

	"github.com/distribution/reference"
	"github.com/docker/cli/cli/config/types"
	bkclient "github.com/moby/buildkit/client"
	"github.com/moby/buildkit/session"
	"github.com/moby/buildkit/session/auth/authprovider"
	"github.com/moby/buildkit/session/upload/uploadprovider"
)

// sdkBuildSolve is a low-level primitive. Its caller must verify the operation's
// source guards and reconcile daemon caches even on failure or cancellation.
func sdkBuildSolve(ctx context.Context, t *sdkTransport, directory, dockerfile, tag string, resolve sdkRegistryResolver) (string, error) {
	if _, err := reference.ParseNormalizedNamed(tag); err != nil {
		return "", errors.New("invalid image reference")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if t == nil {
		return "", errors.New("SDK build transport unavailable")
	}
	archive, filename, err := sdkBuildContext(ctx, directory, dockerfile)
	if err != nil {
		return "", err
	}
	defer archive.Close()
	control, closeControl, err := newSDKBuildControlDialer(t)
	if err != nil {
		return "", err
	}
	defer closeControl()
	dialSession, closeSession, err := newSDKBuildSessionDialer(t)
	if err != nil {
		return "", err
	}
	defer closeSession()
	// gRPC may create its dial context independently of the solve context.
	// Bind each handshake to both so a stalled HTTP upgrade is cancellable.
	pinnedControl := func(dialCtx context.Context, address string) (net.Conn, error) {
		child, cancel := context.WithCancel(dialCtx)
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		defer cancel()
		return control(child, address)
	}
	pinnedSession := func(dialCtx context.Context, proto string, metadata map[string][]string) (net.Conn, error) {
		child, cancel := context.WithCancel(dialCtx)
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		defer cancel()
		return dialSession(child, proto, metadata)
	}
	c, err := bkclient.New(ctx, "", bkclient.WithContextDialer(pinnedControl), bkclient.WithSessionDialer(pinnedSession))
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("build service unavailable")
	}
	defer c.Close()
	up := uploadprovider.New()
	source := up.Add(archive)
	auth := authprovider.NewDockerAuthProvider(authprovider.DockerAuthProviderConfig{AuthConfigProvider: func(ctx context.Context, host string, _ []string, _ authprovider.ExpireCachedAuthCheck) (types.AuthConfig, error) {
		if resolve == nil {
			return types.AuthConfig{}, nil
		}
		if host == "registry-1.docker.io" {
			host = "docker.io"
		}
		a, err := resolve(ctx, host)
		if err != nil {
			return types.AuthConfig{}, err
		}
		return types.AuthConfig{Username: a.Username, Password: a.Password, IdentityToken: a.IdentityToken, RegistryToken: a.RegistryToken, ServerAddress: a.ServerAddress}, nil
	}})
	statusCh := make(chan *bkclient.SolveStatus, 64)
	var out strings.Builder
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		collectSDKBuildStatus(statusCh, &out)
	}()
	_, err = c.Solve(ctx, nil, bkclient.SolveOpt{Frontend: "dockerfile.v0", FrontendAttrs: map[string]string{"context": source, "filename": filename}, Exports: []bkclient.ExportEntry{{Type: "moby", Attrs: map[string]string{"name": tag}}}, Session: []session.Attachable{up, auth}}, statusCh)
	wg.Wait()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("image build failed")
	}
	return strings.TrimSpace(out.String()), nil
}

func collectSDKBuildStatus(ch <-chan *bkclient.SolveStatus, out *strings.Builder) {
	seen := make(map[string]bool)
	appendLine := func(line string) {
		line = safetext.Safe(strings.TrimRight(line, "\r\n"))
		if line == "" || out.Len() >= OutputLimit {
			return
		}
		if out.Len() > 0 {
			if out.Len()+1 > OutputLimit {
				return
			}
			out.WriteByte('\n')
		}
		rem := OutputLimit - out.Len()
		if len(line) > rem {
			line = line[:rem]
		}
		out.WriteString(line)
	}
	for st := range ch {
		if st == nil {
			continue
		}
		for _, v := range st.Vertexes {
			if v == nil || v.Name == "" {
				continue
			}
			key := v.Digest.String() + "|" + v.Name
			if !seen[key] && (v.Started != nil || v.Completed != nil || v.Error != "") {
				seen[key] = true
				appendLine(v.Name)
			}
		}
		for _, l := range st.Logs {
			if l != nil && len(l.Data) > 0 {
				appendLine(string(l.Data))
			}
		}
	}
}
