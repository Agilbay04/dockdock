package docker

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed remote_helper.py
var remoteHelper string

const remoteWireLimit = 3 * 1024 * 1024

type remoteInputExecutor interface {
	RunInput(context.Context, []byte, ...string) ([]byte, error)
}

type remoteReply struct {
	OK      bool            `json:"ok"`
	Status  string          `json:"status"`
	Content []byte          `json:"content"`
	Version json.RawMessage `json:"version"`
}

// OpenSSH executes the remote command through the account's shell. Quote every
// token, including the fixed program; local invocation remains typed argv.
func quoteRemote(tokens ...string) string {
	quoted := make([]string, len(tokens))
	for i, token := range tokens {
		quoted[i] = "'" + strings.ReplaceAll(token, "'", "'\"'\"'") + "'"
	}
	return strings.Join(quoted, " ")
}

func (s *RemoteSource) sshArgs(command string) []string {
	target := s.Target.Host
	if s.Target.User != "" {
		target = s.Target.User + "@" + target
	}
	args := []string{"-o", "BatchMode=yes", "-T"}
	if s.Target.Port != "" {
		args = append(args, "-p", s.Target.Port)
	}
	return append(args, "--", target, command)
}

func (s *RemoteSource) helper(ctx context.Context, req any) (remoteReply, error) {
	var reply remoteReply
	runner, ok := s.exec.(remoteInputExecutor)
	if !ok {
		return reply, fmt.Errorf("remote file channel unavailable; requires bounded stdin transport and server Python 3 POSIX support")
	}
	input, err := json.Marshal(req)
	if err != nil || len(input) > remoteWireLimit {
		return reply, fmt.Errorf("remote request exceeds safety byte limit")
	}
	out, err := runner.RunInput(ctx, input, s.sshArgs(quoteRemote("python3", "-I", "-S", "-c", remoteHelper))...)
	if err != nil || len(out) > remoteWireLimit || json.Unmarshal(out, &reply) != nil || !reply.OK {
		return reply, fmt.Errorf("remote source operation failed; server Python 3 POSIX support required; source contents omitted")
	}
	if len(reply.Content) > remoteSourceLimit {
		return remoteReply{}, fmt.Errorf("remote source exceeds safety byte limit")
	}
	return reply, nil
}
